package http

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/problem"
)

// writeQuotaHeaders tells a client where it stands, in the RateLimit headers of the IETF draft for HTTP APIs, so that a screen can show "3 ads left" before the user reaches the limit. RateLimit-Reset is the time before a place is free again, and is left out when the user has published nothing in the window.
func writeQuotaHeaders(rw http.ResponseWriter, quota domain.QuotaStatus) {
	rw.Header().Set("RateLimit-Limit", strconv.Itoa(quota.Limit))
	rw.Header().Set("RateLimit-Remaining", strconv.Itoa(quota.Remaining))

	if quota.ResetsIn > 0 {
		rw.Header().Set("RateLimit-Reset", strconv.Itoa(wholeSeconds(quota.ResetsIn)))
	}
}

// writeQuotaExceeded answers 429 with the time to wait, both for programs (Retry-After, in seconds) and for the user, in words.
func writeQuotaExceeded(rw http.ResponseWriter, quota domain.QuotaStatus) {
	writeQuotaHeaders(rw, quota)
	rw.Header().Set("Retry-After", strconv.Itoa(wholeSeconds(quota.ResetsIn)))

	problem.Write(rw, http.StatusTooManyRequests, "quota_exceeded",
		fmt.Sprintf("you can publish at most %d ads per %s; you can publish again in %s",
			quota.Limit, describeWait(quota.Window), describeWait(quota.ResetsIn)))
}

// wholeSeconds rounds a duration up to a whole number of seconds, never below one: a client told to retry in zero seconds would retry at once and be refused again.
func wholeSeconds(d time.Duration) int {
	return max(1, int(math.Ceil(d.Seconds())))
}

// describeWait says a duration the way a person would, rounded up to the minute: "24 hours", "3 hours 12 minutes", "a minute".
func describeWait(d time.Duration) string {
	hours, minutes := int(math.Ceil(d.Minutes()))/60, int(math.Ceil(d.Minutes()))%60

	switch {
	case hours == 0 && minutes <= 1:
		return "a minute"
	case hours == 0:
		return plural(minutes, "minute")
	case minutes == 0:
		return plural(hours, "hour")
	default:
		return plural(hours, "hour") + " " + plural(minutes, "minute")
	}
}

func plural(count int, unit string) string {
	if count == 1 {
		return "1 " + unit
	}

	return fmt.Sprintf("%d %ss", count, unit)
}
