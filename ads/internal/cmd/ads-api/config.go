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

// Config holds everything the API needs to start. What a deployment really chooses is here; the rest (timeouts of the server, size of a page, ...) is a documented constant.
type Config struct {
	// HTTPAddr is the address the API listens on, for example ":8080".
	HTTPAddr string
	// ShutdownDelay is the time the API keeps serving, while answering "not ready", after it was asked to stop, so that a load balancer stops sending it requests before connections are refused. Zero when there is none.
	ShutdownDelay time.Duration
	// Database is the PostgreSQL connection and its pool.
	Database postgres.Config
	// IdentityURL is the base URL of the users service.
	IdentityURL string
	// IdentityTimeout bounds every call to the users service. It sits on the read path of GET /ads/{id}, so it is kept short: a slow users service must not make ad reads slow.
	IdentityTimeout time.Duration
	// IdentityCacheTTL is how long a nickname is cached. Zero disables the cache.
	IdentityCacheTTL time.Duration
	// PublicationQuota is how many ads a user can publish by hand in any rolling window of time.
	PublicationQuota domain.PublicationQuota
}

// loadConfig reads the configuration from the environment. A setting that is present but invalid stops the start with an error naming it, and every invalid setting is reported at once: guessing a default for a value someone wrote on purpose would hide the mistake until it did damage.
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

// settings reads values from the environment and remembers every problem it meets, so that a deployment with several wrong settings learns about all of them from one failed start instead of one per restart.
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

// readText returns the value of a setting, or the fallback when it is not set.
func (s *settings) readText(name, fallback string) string {
	if value := strings.TrimSpace(s.getenv(name)); value != "" {
		return value
	}

	return fallback
}

// readURL returns the value of a setting that must be an absolute http or https URL.
func (s *settings) readURL(name, fallback string) string {
	value := s.readText(name, fallback)

	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		s.report("%s %q is not an absolute http or https URL", name, value)

		return fallback
	}

	return value
}

// readInteger returns the value of a setting that must be an integer of at least minimum, or the fallback when it is not set.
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

// readDuration returns the value of a setting that must be a duration of at least minimum, such as 500ms or 2h, or the fallback when it is not set.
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
