package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao/postgres"
)

// Config holds what a deployment chooses; the rest is a documented constant.
type Config struct {
	// HTTPAddr is the address the API listens on, for example ":8080".
	HTTPAddr string
	Database postgres.Config
}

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
