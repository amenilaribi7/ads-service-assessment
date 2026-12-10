// Package httpserver runs an HTTP server the way a production service needs it: bounded timeouts at every stage of a request, and a graceful shutdown that first tells the load balancer to stop sending traffic.
package httpserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os/signal"
	"syscall"
	"time"
)

// Config tunes the server. Every timeout exists because a client that is slow, or malicious, would otherwise hold a connection, and the memory behind it, for as long as it likes.
type Config struct {
	Addr string
	// ReadHeaderTimeout bounds the time a client has to send the request headers (it stops slowloris attacks).
	ReadHeaderTimeout time.Duration
	// ReadTimeout bounds the time to read the whole request, body included.
	ReadTimeout time.Duration
	// WriteTimeout bounds the time to handle the request and write the response. It must be longer than the slowest legitimate request.
	WriteTimeout time.Duration
	// IdleTimeout bounds how long a connection that carries no request is kept open.
	IdleTimeout time.Duration
	// MaxHeaderBytes bounds the size of the request headers.
	MaxHeaderBytes int

	// OnShutdown is called as soon as the process is asked to stop, before anything else. A service uses it to start answering "not ready", so that the load balancer stops sending it requests.
	OnShutdown func()
	// ShutdownDelay is the time to wait, once OnShutdown was called, for the load balancer to notice, before connections are refused. Zero when there is no load balancer to wait for.
	ShutdownDelay time.Duration
	// ShutdownTimeout is the time given to the requests in flight to complete.
	ShutdownTimeout time.Duration
}

// DefaultConfig returns the timeouts used when a service does not choose its own.
func DefaultConfig(addr string) Config {
	return Config{
		Addr:              addr,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
		ShutdownTimeout:   5 * time.Second,
	}
}

// Run serves handler on addr with the default configuration until the process receives SIGINT or SIGTERM, then gives in-flight requests a few seconds to complete.
func Run(ctx context.Context, addr string, handler http.Handler) error {
	return Serve(ctx, DefaultConfig(addr), handler)
}

// Serve serves handler until the process receives SIGINT or SIGTERM, then shuts down in order: OnShutdown, the delay for the load balancer, and finally the requests in flight are given ShutdownTimeout to complete.
func Serve(ctx context.Context, cfg Config, handler http.Handler) error {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	server := newServer(cfg, handler)

	serverErrors := make(chan error, 1)

	go func() {
		slog.Info("listening", "address", cfg.Addr)
		serverErrors <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErrors:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("unable to serve: %w", err)
		}

		return nil
	case <-ctx.Done():
		slog.Info("shutting down")
	}

	if cfg.OnShutdown != nil {
		cfg.OnShutdown()
	}

	if cfg.ShutdownDelay > 0 {
		slog.Info("waiting for the load balancer to stop sending traffic", "delay", cfg.ShutdownDelay.String())
		time.Sleep(cfg.ShutdownDelay)
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("unable to shut down gracefully: %w", err)
	}

	return nil
}

func newServer(cfg Config, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    cfg.MaxHeaderBytes,
	}
}
