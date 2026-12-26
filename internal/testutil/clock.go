package testutil

import "time"

// FakeClock devolve um relógio controlado pelo teste.
func FakeClock(start time.Time) (now func() time.Time, advance func(time.Duration)) {
	cur := start
	return func() time.Time { return cur }, func(d time.Duration) { cur = cur.Add(d) }
}

var SetupT0 = time.Date(2026, 11, 20, 21, 0, 0, 0, time.UTC)
