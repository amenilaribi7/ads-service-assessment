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

// writeQuotaHeaders sets the IETF RateLimit headers so a screen can show "3 ads left".
// RateLimit-Reset is left out when nothing was published in the window.
func writeQuotaHeaders(rw http.ResponseWriter, quota domain.QuotaStatus) {
	rw.Header().Set("RateLimit-Limit", strconv.Itoa(quota.Limit))
	rw.Header().Set("RateLimit-Remaining", strconv.Itoa(quota.Remaining))

	if quota.ResetsIn > 0 {
		rw.Header().Set("RateLimit-Reset", strconv.Itoa(wholeSeconds(quota.ResetsIn)))
	}
}

func writeQuotaExceeded(rw http.ResponseWriter, quota domain.QuotaStatus) {
	writeQuotaHeaders(rw, quota)
	rw.Header().Set("Retry-After", strconv.Itoa(wholeSeconds(quota.ResetsIn)))

	problem.Write(rw, http.StatusTooManyRequests, "quota_exceeded",
		fmt.Sprintf("you can publish at most %d ads per %s; you can publish again in %s",
			quota.Limit, describeWait(quota.Window), describeWait(quota.ResetsIn)))
}

// wholeSeconds rounds up, never below one: zero would make the client retry at once.
func wholeSeconds(d time.Duration) int {
	return max(1, int(math.Ceil(d.Seconds())))
}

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
