package domain

import (
	"errors"
	"fmt"
	"time"
)

// PublicationQuota is the rule on the ads a user can publish by hand: at most Limit of them in any rolling Window.
type PublicationQuota struct {
	// Limit is how many ads a user can publish by hand in any Window.
	Limit int
	// Window is the rolling period the limit applies to: it always ends now and starts a window ago, it is not a calendar day.
	Window time.Duration
}

// DefaultPublicationQuota is 5 ads in any rolling 24 hours. A deployment can choose another quota in its configuration.
var DefaultPublicationQuota = PublicationQuota{Limit: 5, Window: 24 * time.Hour}

// AdSource says how an ad was published.
type AdSource string

const (
	// SourceManual is an ad published one at a time, through POST /ads. Only these count against the quota.
	SourceManual AdSource = "manual"
	// SourceImport is an ad published by the bulk import, a separate process the quota does not concern.
	SourceImport AdSource = "import"
)

// QuotaStatus tells a user where they stand: how many ads they may still publish, and when a place frees up.
type QuotaStatus struct {
	Limit     int
	Remaining int
	// Window is the rolling period the limit applies to.
	Window time.Duration
	// ResetsIn is the time before a place is free again, that is before the oldest ad of the window leaves it. Zero when the user has published nothing in the window.
	ResetsIn time.Duration
}

// Admit decides whether a user who has published the given number of ads by hand in the window, the oldest of which leaves it in oldestLeavesIn, may publish one more. It returns the status the user will be in once that ad is published, or a *QuotaExceededError carrying the status they are in now. It knows nothing of the database: counting the ads and inserting the new one is the business of the use case.
func (q PublicationQuota) Admit(published int, oldestLeavesIn time.Duration) (QuotaStatus, error) {
	if published >= q.Limit {
		return QuotaStatus{}, &QuotaExceededError{Status: q.Measure(published, oldestLeavesIn)}
	}

	// The oldest ad of the window is still the oldest, unless the new ad is the first one: then it is the one that will leave first.
	resetsIn := oldestLeavesIn
	if published == 0 {
		resetsIn = q.Window
	}

	return q.Measure(published+1, resetsIn), nil
}

// Measure returns the status of a user who has published the given number of ads by hand in the window, the oldest leaving it in resetsIn.
func (q PublicationQuota) Measure(published int, resetsIn time.Duration) QuotaStatus {
	return QuotaStatus{
		Limit:     q.Limit,
		Remaining: max(0, q.Limit-published),
		Window:    q.Window,
		ResetsIn:  resetsIn,
	}
}

// ErrQuotaExceeded matches, with errors.Is, every QuotaExceededError.
var ErrQuotaExceeded = errors.New("publication quota exceeded")

// QuotaExceededError is returned when a user already published as many ads by hand as the window allows. It carries what the caller needs to tell the user when to come back.
type QuotaExceededError struct {
	Status QuotaStatus
}

// Error implements the error interface.
func (e *QuotaExceededError) Error() string {
	return fmt.Sprintf("%v: %d ads per %s, a place is free in %s", ErrQuotaExceeded, e.Status.Limit, e.Status.Window, e.Status.ResetsIn.Round(time.Second))
}

// Is reports whether target is ErrQuotaExceeded.
func (e *QuotaExceededError) Is(target error) bool { return target == ErrQuotaExceeded }
