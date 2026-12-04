package keyreminder

import (
	"testing"
	"time"
)

func TestCurrentThresholds(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		left time.Duration
		want string
	}{
		{30 * day, ""},
		{14*day + time.Second, ""},
		{14 * day, Threshold14d},
		{7*day + time.Second, Threshold14d},
		{7 * day, Threshold7d},
		{3*day + time.Second, Threshold7d},
		{3 * day, Threshold3d},
		{day + time.Second, Threshold3d},
		{day, Threshold1d},
		{time.Second, Threshold1d},
		{0, ThresholdExpired},
		{-5 * day, ThresholdExpired},
	}
	for _, c := range cases {
		if got := Current(now.Add(c.left), now); got != c.want {
			t.Errorf("Current(%s left) = %q, want %q", c.left, got, c.want)
		}
	}
}

func TestDueOnlyOncePerThreshold(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	exp := now.Add(10 * day)
	sent := map[string]bool{}
	isSent := func(t string) bool { return sent[t] }

	if got := Due(exp, now, isSent); got != Threshold14d {
		t.Fatalf("first = %q", got)
	}
	sent[Threshold14d] = true
	if got := Due(exp, now.Add(time.Hour), isSent); got != "" {
		t.Errorf("repeat within the same threshold = %q, want none", got)
	}
	if got := Due(exp, exp.Add(-7*day), isSent); got != Threshold7d {
		t.Errorf("at 7 days = %q", got)
	}
}

func TestDueSkipsMissedEarlierThresholds(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	// down through the 14- and 7-day marks: only the current mail goes
	if got := Due(now.Add(2*day), now, func(string) bool { return false }); got != Threshold3d {
		t.Errorf("got %q, want 3d", got)
	}
}

func TestDaysLeft(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	if d := DaysLeft(now.Add(3*day+time.Hour), now); d != 3 {
		t.Errorf("3d+1h = %d", d)
	}
	if d := DaysLeft(now.Add(-2*day-time.Hour), now); d != -2 {
		t.Errorf("-2d-1h = %d", d)
	}
}
