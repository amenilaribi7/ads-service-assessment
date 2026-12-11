package identity

import (
	"context"
	"errors"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
)

const (
	// maxEntries bounds the memory used by the cache.
	maxEntries = 10_000
	// maxNegativeTTL bounds how long "this user does not exist" is kept. It is shorter than a nickname because a user can be created at any time, but long enough to stop the users service being asked again and again about the same unknown owner.
	maxNegativeTTL = 10 * time.Second
)

var _ usecase.UserDirectory = (*Cache)(nil)

// Cache is a UserDirectory that remembers the answers of another one. It is a decorator: callers cannot tell it from the directory it wraps. A nickname rarely changes and a few owners publish most ads, so a short TTL removes almost every call to the users service on the read path.
//
// Three rules keep it simple and safe:
//   - a nickname and a "not found" answer are cached, an error is never cached, so a short outage of the users service is forgotten as soon as it ends;
//   - concurrent requests for the same user share a single call to the users service (singleflight), so a popular owner cannot cause a stampede when its entry expires;
//   - the number of entries is bounded.
type Cache struct {
	next        usecase.UserDirectory
	ttl         time.Duration
	negativeTTL time.Duration
	maxEntries  int
	now         func() time.Time // replaced in tests

	mu      sync.Mutex
	entries map[domain.UserID]entry
	group   singleflight.Group
}

// entry is a cached answer: a nickname, or the fact that the user does not exist.
type entry struct {
	nickname  string
	notFound  bool
	expiresAt time.Time
}

func (e entry) answer() (string, error) {
	if e.notFound {
		return "", domain.ErrUserNotFound
	}

	return e.nickname, nil
}

// NewCache wraps next with a cache that keeps a nickname for ttl.
func NewCache(next usecase.UserDirectory, ttl time.Duration) *Cache {
	return &Cache{
		next:        next,
		ttl:         ttl,
		negativeTTL: min(ttl, maxNegativeTTL),
		maxEntries:  maxEntries,
		now:         time.Now,
		entries:     make(map[domain.UserID]entry),
	}
}

// FindNickname answers from the cache when it can, and asks the wrapped directory otherwise.
func (c *Cache) FindNickname(ctx context.Context, id domain.UserID) (string, error) {
	if cached, ok := c.findFresh(id); ok {
		return cached.answer()
	}

	answers := c.group.DoChan(id.String(), func() (any, error) {
		// Another call may have filled the cache between our first lookup and the moment we became the one asking: check again so the users service is never called twice for nothing.
		if cached, ok := c.findFresh(id); ok {
			return cached.answer()
		}

		// The call is shared by every waiting request, so it must not die with the first one that gave up. The users client enforces its own timeout.
		nickname, err := c.next.FindNickname(context.WithoutCancel(ctx), id)
		c.remember(id, nickname, err)

		return nickname, err
	})

	select {
	case answer := <-answers:
		nickname, _ := answer.Val.(string)

		return nickname, answer.Err
	case <-ctx.Done():
		// This caller stops waiting; the shared call carries on for the others.
		return "", ctx.Err()
	}
}

func (c *Cache) findFresh(id domain.UserID) (entry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	cached, ok := c.entries[id]
	if !ok || !c.now().Before(cached.expiresAt) {
		return entry{}, false
	}

	return cached, true
}

// remember keeps an answer. Errors other than "user not found" are transient and are not kept.
func (c *Cache) remember(id domain.UserID, nickname string, err error) {
	var ttl time.Duration

	switch {
	case err == nil:
		ttl = c.ttl
	case errors.Is(err, domain.ErrUserNotFound):
		ttl = c.negativeTTL
	default:
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if _, known := c.entries[id]; !known && len(c.entries) >= c.maxEntries {
		c.makeRoom()
	}

	c.entries[id] = entry{nickname: nickname, notFound: err != nil, expiresAt: c.now().Add(ttl)}
}

// makeRoom frees one slot: expired entries go first, then an arbitrary one. It is deliberately not an LRU: with a handful of hot owners and a short TTL, the bound only exists to protect memory, and simple code is easier to trust. The caller holds the lock.
func (c *Cache) makeRoom() {
	now := c.now()

	for id, cached := range c.entries {
		if !now.Before(cached.expiresAt) {
			delete(c.entries, id)
		}
	}

	if len(c.entries) < c.maxEntries {
		return
	}

	for id := range c.entries {
		delete(c.entries, id)

		return
	}
}
