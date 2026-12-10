package httpserver

import (
	"context"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultConfigBoundsEveryStageOfARequest(t *testing.T) {
	cfg := DefaultConfig(":8080")

	assert.Equal(t, ":8080", cfg.Addr)
	assert.Positive(t, cfg.ReadHeaderTimeout)
	assert.Positive(t, cfg.ReadTimeout)
	assert.Positive(t, cfg.WriteTimeout)
	assert.Positive(t, cfg.IdleTimeout)
	assert.Positive(t, cfg.MaxHeaderBytes)
	assert.Positive(t, cfg.ShutdownTimeout)
	assert.Zero(t, cfg.ShutdownDelay, "nothing to wait for unless the service says so")
	assert.Less(t, cfg.ReadHeaderTimeout, cfg.ReadTimeout, "the headers come first, so they get less time")
	assert.Less(t, cfg.ReadTimeout, cfg.WriteTimeout)
}

func TestNewServerAppliesTheConfig(t *testing.T) {
	cfg := Config{
		Addr: ":1234", ReadHeaderTimeout: time.Second, ReadTimeout: 2 * time.Second,
		WriteTimeout: 3 * time.Second, IdleTimeout: 4 * time.Second, MaxHeaderBytes: 5,
	}

	server := newServer(cfg, http.NotFoundHandler())

	assert.Equal(t, ":1234", server.Addr)
	assert.Equal(t, time.Second, server.ReadHeaderTimeout)
	assert.Equal(t, 2*time.Second, server.ReadTimeout)
	assert.Equal(t, 3*time.Second, server.WriteTimeout)
	assert.Equal(t, 4*time.Second, server.IdleTimeout)
	assert.Equal(t, 5, server.MaxHeaderBytes)
}

// freeAddress returns a local address nobody listens on.
func freeAddress(t *testing.T) string {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	address := listener.Addr().String()
	require.NoError(t, listener.Close())

	return address
}

func waitUntilServing(t *testing.T, address string) {
	t.Helper()

	require.Eventually(t, func() bool {
		conn, err := net.Dial("tcp", address)
		if err != nil {
			return false
		}

		_ = conn.Close()

		return true
	}, 2*time.Second, 10*time.Millisecond)
}

func TestServeServesThenShutsDownInOrder(t *testing.T) {
	address := freeAddress(t)

	var events []string

	cfg := DefaultConfig(address)
	cfg.OnShutdown = func() { events = append(events, "not ready") }
	cfg.ShutdownDelay = 50 * time.Millisecond

	handler := http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = rw.Write([]byte("hello"))
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)

	go func() { done <- Serve(ctx, cfg, handler) }()

	waitUntilServing(t, address)

	resp, err := http.Get("http://" + address)
	require.NoError(t, err)

	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()

	assert.Equal(t, "hello", string(body))

	start := time.Now()
	cancel() // the process is asked to stop

	select {
	case err := <-done:
		require.NoError(t, err, "a requested shutdown is not an error")
	case <-time.After(3 * time.Second):
		t.Fatal("the server did not stop")
	}

	assert.Equal(t, []string{"not ready"}, events, "the service is told first")
	assert.GreaterOrEqual(t, time.Since(start), cfg.ShutdownDelay, "connections stay open while the load balancer is given time to notice")

	resp, err = http.Get("http://" + address)
	if err == nil {
		_ = resp.Body.Close()
	}

	assert.Error(t, err, "nothing is served once it has stopped")
}

func TestServeLetsARequestInFlightFinish(t *testing.T) {
	address := freeAddress(t)
	started := make(chan struct{})

	handler := http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		close(started)
		time.Sleep(200 * time.Millisecond) // a request that is still running when the shutdown starts
		_, _ = rw.Write([]byte("done"))
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)

	go func() { done <- Serve(ctx, DefaultConfig(address), handler) }()

	waitUntilServing(t, address)

	responses := make(chan string, 1)

	go func() {
		resp, err := http.Get("http://" + address)
		if err != nil {
			responses <- err.Error()

			return
		}

		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		responses <- string(body)
	}()

	<-started
	cancel()

	assert.Equal(t, "done", <-responses, "the request in flight was completed, not cut")
	require.NoError(t, <-done)
}

func TestServeReportsAnAddressItCannotListenOn(t *testing.T) {
	var onShutdownCalled atomic.Bool

	cfg := DefaultConfig("256.0.0.1:99999") // not an address
	cfg.OnShutdown = func() { onShutdownCalled.Store(true) }

	err := Serve(context.Background(), cfg, http.NotFoundHandler())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "unable to serve")
	assert.False(t, onShutdownCalled.Load(), "a server that never started has nothing to announce")
}
