package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

type countingPurger struct {
	calls atomic.Int32
	err   error
}

func (p *countingPurger) PurgeExpiredImports(context.Context) (int64, error) {
	p.calls.Add(1)

	return 3, p.err
}

func TestThePurgeRunsAtOnceThenEveryInterval(t *testing.T) {
	purger := &countingPurger{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		purgeExpiredImportsEvery(ctx, purger, 5*time.Millisecond)
		close(done)
	}()

	assert.Eventually(t, func() bool { return purger.calls.Load() >= 3 }, time.Second, time.Millisecond)

	cancel()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("the purge did not stop with its context")
	}
}

func TestAFailedPurgeIsRetriedAtTheNextTick(t *testing.T) {
	purger := &countingPurger{err: errors.New("database down")}
	ctx, cancel := context.WithCancel(context.Background())

	defer cancel()

	go purgeExpiredImportsEvery(ctx, purger, 5*time.Millisecond)

	assert.Eventually(t, func() bool { return purger.calls.Load() >= 2 }, time.Second, time.Millisecond)
}
