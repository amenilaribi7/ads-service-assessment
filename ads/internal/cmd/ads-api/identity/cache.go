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
	maxEntries = 10_000
	// maxNegativeTTL is short: a user can be created at any time.
	maxNegativeTTL = 10 * time.Second
)

var _ usecase.UserDirectory = (*Cache)(nil)

// Cache is a decorator that remembers a UserDirectory's answers: nicknames rarely change and a
// few owners publish most ads.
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

func (c *Cache) FindNickname(ctx context.Context, id domain.UserID) (string, error) {
	return c.find(ctx, id, true)
}

// ForWrites returns a view that never answers "not found" from memory, so a user who has just signed
// up is not refused for the length of the negative TTL.
func (c *Cache) ForWrites() usecase.UserDirectory { return writeView{c} }

type writeView struct{ cache *Cache }

func (v writeView) FindNickname(ctx context.Context, id domain.UserID) (string, error) {
	return v.cache.find(ctx, id, false)
}

func (c *Cache) find(ctx context.Context, id domain.UserID, trustNotFound bool) (string, error) {
	if cached, ok := c.findFresh(id); ok && (trustNotFound || !cached.notFound) {
		return cached.answer()
	}

	answers := c.group.DoChan(id.String(), func() (any, error) {
		// Check again: another call may have filled the cache meanwhile.
		if cached, ok := c.findFresh(id); ok && (trustNotFound || !cached.notFound) {
			return cached.answer()
		}

		// Shared by every waiting request, so it must not die with the first to give up.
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

// makeRoom evicts expired entries, then an arbitrary one: not an LRU, the bound only protects
// memory. The caller holds the lock.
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
