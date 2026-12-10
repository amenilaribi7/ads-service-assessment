package http

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
)

const quotaCaller = "00000000-0000-0000-0000-000000000001"

var validAd = createAdBody{Title: "bike", PriceCents: 100, PhotoURL: "https://example.com/b.jpg"}

func TestCreateAdTellsThePlacesLeft(t *testing.T) {
	t.Run("on success, in the RateLimit headers", func(t *testing.T) {
		srv := newCreateAdServer(func(context.Context, usecase.CreateAdRequest) (usecase.CreateAdResult, error) {
			return usecase.CreateAdResult{AdID: 7, Quota: domain.QuotaStatus{Limit: 5, Remaining: 3, ResetsIn: 3*time.Hour + 12*time.Minute}}, nil
		})
		defer srv.Close()

		resp := postJSON(t, srv.URL+"/ads", validAd, quotaCaller)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		assert.Equal(t, "5", resp.Header.Get("RateLimit-Limit"))
		assert.Equal(t, "3", resp.Header.Get("RateLimit-Remaining"))
		assert.Equal(t, "11520", resp.Header.Get("RateLimit-Reset"), "3 h 12 min, in seconds")
	})

	t.Run("without a reset time when nothing was published before", func(t *testing.T) {
		srv := newCreateAdServer(func(context.Context, usecase.CreateAdRequest) (usecase.CreateAdResult, error) {
			return usecase.CreateAdResult{AdID: 1, Quota: domain.QuotaStatus{Limit: 5, Remaining: 5}}, nil
		})
		defer srv.Close()

		resp := postJSON(t, srv.URL+"/ads", validAd, quotaCaller)
		defer resp.Body.Close()

		assert.Equal(t, "5", resp.Header.Get("RateLimit-Remaining"))
		assert.Empty(t, resp.Header.Get("RateLimit-Reset"))
	})
}

func TestCreateAdAnswers429WhenTheQuotaIsUsed(t *testing.T) {
	srv := newCreateAdServer(func(context.Context, usecase.CreateAdRequest) (usecase.CreateAdResult, error) {
		return usecase.CreateAdResult{}, fmt.Errorf("wrapped: %w", &domain.QuotaExceededError{
			Status: domain.DefaultPublicationQuota.Measure(5, 3*time.Hour+12*time.Minute),
		})
	})
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/ads", validAd, quotaCaller)
	defer resp.Body.Close()

	require.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
	assert.Equal(t, "11520", resp.Header.Get("Retry-After"), "for programs, in seconds")
	assert.Equal(t, "0", resp.Header.Get("RateLimit-Remaining"))
	assert.Equal(t, "5", resp.Header.Get("RateLimit-Limit"))
	assert.Empty(t, resp.Header.Get("Location"), "nothing was created")

	body := readProblem(t, resp)
	assert.Equal(t, "quota_exceeded", body.Code)
	assert.Equal(t, "you can publish at most 5 ads per 24 hours; you can publish again in 3 hours 12 minutes", body.Detail, "for the user, in words")
}

func TestCreateAd429SaysTheLimitAndWindowOfTheConfiguredQuota(t *testing.T) {
	quota := domain.PublicationQuota{Limit: 2, Window: 90 * time.Minute}
	srv := newCreateAdServer(func(context.Context, usecase.CreateAdRequest) (usecase.CreateAdResult, error) {
		return usecase.CreateAdResult{}, &domain.QuotaExceededError{Status: quota.Measure(2, 20*time.Minute)}
	})
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/ads", validAd, quotaCaller)
	defer resp.Body.Close()

	require.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
	assert.Equal(t, "2", resp.Header.Get("RateLimit-Limit"), "the limit of the quota, not a fixed 5")
	assert.Equal(t, "1200", resp.Header.Get("Retry-After"))
	assert.Equal(t, "you can publish at most 2 ads per 1 hour 30 minutes; you can publish again in 20 minutes", readProblem(t, resp).Detail)
}

func TestWholeSeconds(t *testing.T) {
	assert.Equal(t, 90, wholeSeconds(90*time.Second))
	assert.Equal(t, 2, wholeSeconds(1500*time.Millisecond), "rounded up, never down: a client must not come back too early")
	assert.Equal(t, 1, wholeSeconds(0), "never zero: it would be retried at once and refused again")
	assert.Equal(t, 1, wholeSeconds(-time.Second))
}

func TestDescribeWait(t *testing.T) {
	cases := map[time.Duration]string{
		0:                                "a minute",
		30 * time.Second:                 "a minute",
		time.Minute:                      "a minute",
		61 * time.Second:                 "2 minutes",
		45 * time.Minute:                 "45 minutes",
		time.Hour:                        "1 hour",
		time.Hour + time.Minute:          "1 hour 1 minute",
		3*time.Hour + 12*time.Minute:     "3 hours 12 minutes",
		3*time.Hour + 12*time.Minute + 1: "3 hours 13 minutes",
		24 * time.Hour:                   "24 hours",
	}

	for wait, want := range cases {
		assert.Equal(t, want, describeWait(wait), wait.String())
	}
}
