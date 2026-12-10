package domain

import (
	"errors"
	"fmt"
	"time"
)

type PublicationQuota struct {
	Limit int
	// Window is a rolling period ending now, not a calendar day.
	Window time.Duration
}

var DefaultPublicationQuota = PublicationQuota{Limit: 5, Window: 24 * time.Hour}

type AdSource string

const (
	// SourceManual is an ad published through POST /ads. Only these count against the quota.
	SourceManual AdSource = "manual"
	SourceImport AdSource = "import"
)

type QuotaStatus struct {
	Limit     int
	Remaining int
	Window    time.Duration
	ResetsIn  time.Duration
}

// Admit decides whether a user with `published` manual ads in the window may publish one more. It
// returns the status after that ad, or a *QuotaExceededError with the current one.
func (q PublicationQuota) Admit(published int, oldestLeavesIn time.Duration) (QuotaStatus, error) {
	if published >= q.Limit {
		return QuotaStatus{}, &QuotaExceededError{Status: q.Measure(published, oldestLeavesIn)}
	}

	// The new ad is the oldest only when it is the first one.
	resetsIn := oldestLeavesIn
	if published == 0 {
		resetsIn = q.Window
	}

	return q.Measure(published+1, resetsIn), nil
}

func (q PublicationQuota) Measure(published int, resetsIn time.Duration) QuotaStatus {
	return QuotaStatus{
		Limit:     q.Limit,
		Remaining: max(0, q.Limit-published),
		Window:    q.Window,
		ResetsIn:  resetsIn,
	}
}

var ErrQuotaExceeded = errors.New("publication quota exceeded")

type QuotaExceededError struct {
	Status QuotaStatus
}

func (e *QuotaExceededError) Error() string {
	return fmt.Sprintf("%v: %d ads per %s, a place is free in %s", ErrQuotaExceeded, e.Status.Limit, e.Status.Window, e.Status.ResetsIn.Round(time.Second))
}

func (e *QuotaExceededError) Is(target error) bool { return target == ErrQuotaExceeded }
