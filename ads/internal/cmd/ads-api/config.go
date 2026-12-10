package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao/postgres"
)

// Config holds everything the API needs to start. What a deployment really chooses is here; the rest (timeouts of the server, size of a page, ...) is a documented constant.
type Config struct {
	// HTTPAddr is the address the API listens on, for example ":8080".
	HTTPAddr string
	// Database is the PostgreSQL connection and its pool.
	Database postgres.Config
}

// loadConfig reads the configuration from the environment. A setting that is present but invalid stops the start with an error naming it, and every invalid setting is reported at once: guessing a default for a value someone wrote on purpose would hide the mistake until it did damage.
func loadConfig(getenv func(string) string) (Config, error) {
	s := &settings{getenv: getenv}

	database := postgres.DefaultConfig(s.readText("DATABASE_URL", "postgres://ads:ads@localhost:5432/ads?sslmode=disable"))
	database.MaxOpenConns = s.readInteger("DB_MAX_OPEN_CONNS", database.MaxOpenConns, 1)
	database.MaxIdleConns = min(database.MaxIdleConns, database.MaxOpenConns)

	cfg := Config{
		HTTPAddr: s.readText("HTTP_ADDR", ":8080"),
		Database: database,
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
