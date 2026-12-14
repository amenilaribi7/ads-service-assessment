package identity

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

// stubDirectory is the "users service": it answers from a function and counts how often it is asked.
type stubDirectory struct {
	calls  atomic.Int32
	answer func(id domain.UserID) (string, error)
}

func (s *stubDirectory) FindNickname(_ context.Context, id domain.UserID) (string, error) {
	s.calls.Add(1)

	return s.answer(id)
}

func alwaysAlice(domain.UserID) (string, error) { return "alice", nil }

// newTestCache returns a cache whose clock is controlled by the test.
func newTestCache(next *stubDirectory) (*Cache, *time.Time) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	cache := NewCache(next, testTTL)
	cache.now = func() time.Time { return now }

	return cache, &now
}

const testTTL = time.Minute

func TestCache(t *testing.T) {
	ctx := context.Background()

	t.Run("asks the users service once while the answer is fresh", func(t *testing.T) {
		next := &stubDirectory{answer: alwaysAlice}
		cache, _ := newTestCache(next)

		for range 5 {
			got, err := cache.FindNickname(ctx, "u1")
			require.NoError(t, err)
			assert.Equal(t, "alice", got)
		}

		assert.EqualValues(t, 1, next.calls.Load())
	})

	t.Run("asks again once the answer has expired", func(t *testing.T) {
		next := &stubDirectory{answer: alwaysAlice}
		cache, now := newTestCache(next)

		_, _ = cache.FindNickname(ctx, "u1")
		*now = now.Add(time.Minute - time.Nanosecond)
		_, _ = cache.FindNickname(ctx, "u1")
		assert.EqualValues(t, 1, next.calls.Load(), "still fresh just before the TTL")

		*now = now.Add(time.Nanosecond)
		_, _ = cache.FindNickname(ctx, "u1")
		assert.EqualValues(t, 2, next.calls.Load(), "expired at the TTL")
	})

	t.Run("caches users separately", func(t *testing.T) {
		next := &stubDirectory{answer: func(id domain.UserID) (string, error) { return "nick-" + string(id), nil }}
		cache, _ := newTestCache(next)

		a, _ := cache.FindNickname(ctx, "u1")
		b, _ := cache.FindNickname(ctx, "u2")

		assert.Equal(t, "nick-u1", a)
		assert.Equal(t, "nick-u2", b)
		assert.EqualValues(t, 2, next.calls.Load())
	})

	t.Run("remembers that a user does not exist, for a shorter time", func(t *testing.T) {
		next := &stubDirectory{answer: func(domain.UserID) (string, error) { return "", domain.ErrUserNotFound }}
		cache, now := newTestCache(next)

		for range 3 {
			_, err := cache.FindNickname(ctx, "ghost")
			assert.ErrorIs(t, err, domain.ErrUserNotFound)
		}
		assert.EqualValues(t, 1, next.calls.Load())

		*now = now.Add(maxNegativeTTL)
		_, _ = cache.FindNickname(ctx, "ghost")
		assert.EqualValues(t, 2, next.calls.Load(), "unknown users are asked about again after the negative TTL")
	})

	t.Run("a user who signs up after being unknown is accepted at once by the write view", func(t *testing.T) {
		signedUp := false
		next := &stubDirectory{answer: func(domain.UserID) (string, error) {
			if signedUp {
				return "alice", nil
			}

			return "", domain.ErrUserNotFound
		}}
		cache, _ := newTestCache(next)

		_, err := cache.FindNickname(ctx, "u1")
		require.ErrorIs(t, err, domain.ErrUserNotFound)

		signedUp = true

		_, err = cache.FindNickname(ctx, "u1")
		assert.ErrorIs(t, err, domain.ErrUserNotFound, "a read still trusts the remembered answer")

		got, err := cache.ForWrites().FindNickname(ctx, "u1")
		require.NoError(t, err)
		assert.Equal(t, "alice", got)

		got, err = cache.FindNickname(ctx, "u1")
		require.NoError(t, err)
		assert.Equal(t, "alice", got, "the fresh answer replaces the remembered one for reads too")
	})

	t.Run("never caches an error, so an outage is forgotten when it ends", func(t *testing.T) {
		outage := true
		next := &stubDirectory{answer: func(domain.UserID) (string, error) {
			if outage {
				return "", errors.New("identity service answered 503")
			}

			return "alice", nil
		}}
		cache, _ := newTestCache(next)

		_, err := cache.FindNickname(ctx, "u1")
		require.Error(t, err)
		_, err = cache.FindNickname(ctx, "u1")
		require.Error(t, err)
		assert.EqualValues(t, 2, next.calls.Load(), "each request retried the users service")

		outage = false
		got, err := cache.FindNickname(ctx, "u1")
		require.NoError(t, err)
		assert.Equal(t, "alice", got)
	})

	t.Run("keeps a bounded number of entries", func(t *testing.T) {
		next := &stubDirectory{answer: alwaysAlice}
		cache, _ := newTestCache(next)
		cache.maxEntries = 3

		for _, id := range []domain.UserID{"u1", "u2", "u3", "u4", "u5"} {
			_, _ = cache.FindNickname(ctx, id)
		}

		assert.LessOrEqual(t, len(cache.entries), 3)
	})

	t.Run("makes room by dropping expired entries first", func(t *testing.T) {
		next := &stubDirectory{answer: alwaysAlice}
		cache, now := newTestCache(next)
		cache.maxEntries = 2

		_, _ = cache.FindNickname(ctx, "old1")
		_, _ = cache.FindNickname(ctx, "old2")
		*now = now.Add(2 * time.Minute)
		_, _ = cache.FindNickname(ctx, "new")

		assert.Len(t, cache.entries, 1, "both expired entries were dropped")
		assert.Contains(t, cache.entries, domain.UserID("new"))
	})

	t.Run("keeps an unknown user for less time than a nickname, but never more than the nickname", func(t *testing.T) {
		assert.Equal(t, maxNegativeTTL, NewCache(&stubDirectory{}, time.Hour).negativeTTL)
		assert.Equal(t, time.Second, NewCache(&stubDirectory{}, time.Second).negativeTTL)
	})

	t.Run("sets the size bound", func(t *testing.T) {
		cache := NewCache(&stubDirectory{answer: alwaysAlice}, time.Minute)

		assert.Equal(t, maxEntries, cache.maxEntries)
	})
}

func TestCacheSharesConcurrentCalls(t *testing.T) {
	ctx := context.Background()
	entered := make(chan struct{})
	release := make(chan struct{})

	next := &stubDirectory{answer: func(domain.UserID) (string, error) {
		close(entered)
		<-release // the users service is slow

		return "alice", nil
	}}
	cache, _ := newTestCache(next)

	const callers = 20

	var wg sync.WaitGroup
	results := make([]string, callers)

	for i := range callers {
		wg.Add(1)

		go func() {
			defer wg.Done()

			results[i], _ = cache.FindNickname(ctx, "popular")
		}()
	}

	<-entered // the first caller is waiting on the users service while the others pile up
	close(release)
	wg.Wait()

	assert.EqualValues(t, 1, next.calls.Load(), "twenty requests, one call to the users service")

	for _, got := range results {
		assert.Equal(t, "alice", got)
	}
}

func TestCacheCallerCanGiveUpWithoutBreakingTheSharedCall(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})

	next := &stubDirectory{answer: func(domain.UserID) (string, error) {
		close(entered)
		<-release

		return "alice", nil
	}}
	cache, _ := newTestCache(next)

	impatient, cancel := context.WithCancel(context.Background())
	errs := make(chan error, 1)

	go func() {
		_, err := cache.FindNickname(impatient, "u1")
		errs <- err
	}()

	<-entered
	cancel()
	assert.ErrorIs(t, <-errs, context.Canceled, "the impatient caller returns at once")

	close(release)

	// The shared call was not cancelled with its first caller: its answer ends up in the cache.
	require.Eventually(t, func() bool {
		_, cached := cache.findFresh("u1")

		return cached
	}, time.Second, time.Millisecond)

	got, err := cache.FindNickname(context.Background(), "u1")
	require.NoError(t, err)
	assert.Equal(t, "alice", got)
	assert.EqualValues(t, 1, next.calls.Load())
}
