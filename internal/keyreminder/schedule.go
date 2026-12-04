// Package keyreminder warns admins before a Headscale API key expires, as
// notifications (in-app, and by e-mail through the notification system).
//
// Headboard's own key matters most: when it expires every poll gets 401 and the
// console goes stale, while SMTP keeps working, so a mail is the one warning
// that still arrives. Other keys are watched only when asked for.
package keyreminder

import "time"

// Threshold names. Each one is raised at most once per key and expiration.
const (
	ThresholdExpired = "expired"
	Threshold1d      = "1d"
	Threshold3d      = "3d"
	Threshold7d      = "7d"
	Threshold14d     = "14d"
)

// Thresholds in the order a key reaches them.
var Thresholds = []string{Threshold14d, Threshold7d, Threshold3d, Threshold1d, ThresholdExpired}

const day = 24 * time.Hour

var windows = []struct {
	name   string
	before time.Duration
}{
	{Threshold1d, 1 * day},
	{Threshold3d, 3 * day},
	{Threshold7d, 7 * day},
	{Threshold14d, 14 * day},
}

// Current is the threshold a key sits in at now: the most urgent one whose
// window it has entered, or "" when it is further than 14 days out. Only the
// current threshold is ever mailed, so a server that was down through the
// 7-day mark sends the 3-day mail, not both.
func Current(expiration, now time.Time) string {
	left := expiration.Sub(now)
	if left <= 0 {
		return ThresholdExpired
	}

	for _, w := range windows {
		if left <= w.before {
			return w.name
		}
	}

	return ""
}

// Due returns the threshold to mail now, or "" for none: the current one,
// unless it was already sent.
func Due(expiration, now time.Time, sent func(threshold string) bool) string {
	t := Current(expiration, now)
	if t == "" || sent(t) {
		return ""
	}

	return t
}

// DaysLeft is the whole days until expiration, negative once expired.
func DaysLeft(expiration, now time.Time) int {
	left := expiration.Sub(now)
	if left < 0 {
		return -int((-left) / day)
	}

	return int(left / day)
}
