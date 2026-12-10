package main

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao/postgres"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

// Config holds what a deployment chooses; the rest is a documented constant.
type Config struct {
	// HTTPAddr is the address the API listens on, for example ":8080".
	HTTPAddr string
	// ShutdownDelay is how long the API keeps serving, answering "not ready", after a stop request,
	// so the load balancer stops sending traffic first.
	ShutdownDelay time.Duration
	Database      postgres.Config
	IdentityURL   string
	// IdentityTimeout is short: a slow users service must not slow down ad reads.
	IdentityTimeout  time.Duration
	IdentityCacheTTL time.Duration
	PublicationQuota domain.PublicationQuota
}

func loadConfig(getenv func(string) string) (Config, error) {
	s := &settings{getenv: getenv}

	database := postgres.DefaultConfig(s.readText("DATABASE_URL", "postgres://ads:ads@localhost:5432/ads?sslmode=disable"))
	database.MaxOpenConns = s.readInteger("DB_MAX_OPEN_CONNS", database.MaxOpenConns, 1)
	database.MaxIdleConns = min(database.MaxIdleConns, database.MaxOpenConns)

	cfg := Config{
		HTTPAddr:         s.readText("HTTP_ADDR", ":8080"),
		ShutdownDelay:    s.readDuration("SHUTDOWN_DELAY", 0, 0),
		Database:         database,
		IdentityURL:      s.readURL("IDENTITY_URL", "http://localhost:8081"),
		IdentityTimeout:  s.readDuration("IDENTITY_TIMEOUT", 500*time.Millisecond, time.Millisecond),
		IdentityCacheTTL: s.readDuration("IDENTITY_CACHE_TTL", time.Minute, 0),
		PublicationQuota: domain.PublicationQuota{
			Limit:  s.readInteger("PUBLICATION_QUOTA_LIMIT", domain.DefaultPublicationQuota.Limit, 1),
			Window: s.readDuration("PUBLICATION_QUOTA_WINDOW", domain.DefaultPublicationQuota.Window, time.Minute),
		},
	}

	if err := s.failure(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

// settings remembers every problem, so one failed start reports them all.
type settings struct {
	getenv   func(string) string
	problems []error
}

func (s *settings) failure() error {
	if len(s.problems) == 0 {
		return nil
	}

	return fmt.Errorf("invalid configuration: %w", errors.Join(s.problems...))
}

func (s *settings) report(format string, args ...any) {
	s.problems = append(s.problems, fmt.Errorf(format, args...))
}

func (s *settings) readText(name, fallback string) string {
	if value := strings.TrimSpace(s.getenv(name)); value != "" {
		return value
	}

	return fallback
}

func (s *settings) readURL(name, fallback string) string {
	value := s.readText(name, fallback)

	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		s.report("%s %q is not an absolute http or https URL", name, value)

		return fallback
	}

	return value
}

func (s *settings) readInteger(name string, fallback, minimum int) int {
	raw := strings.TrimSpace(s.getenv(name))
	if raw == "" {
		return fallback
	}

	value, err := strconv.Atoi(raw)
	if err != nil {
		s.report("%s %q is not an integer", name, raw)

		return fallback
	}

	if value < minimum {
		s.report("%s %d is too small: the minimum is %d", name, value, minimum)

		return fallback
	}

	return value
}

func (s *settings) readDuration(name string, fallback, minimum time.Duration) time.Duration {
	raw := strings.TrimSpace(s.getenv(name))
	if raw == "" {
		return fallback
	}

	value, err := time.ParseDuration(raw)
	if err != nil {
		s.report("%s %q is not a duration such as 500ms or 2h", name, raw)

		return fallback
	}

	if value < minimum {
		s.report("%s %s is too short: the minimum is %s", name, value, minimum)

		return fallback
	}

	return value
}
