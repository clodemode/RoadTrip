package main

// What a signed-out visitor is told about when a private place was left.
// Ruled 2026-12-06 (todo-roadtrip-audit-2026-11-16-kris-rules-whether-the-
// public-site-may-show-the-cars-live-position-to-100-m-and-the-time-home-was-
// left), option (c): a visitor never sees a clock time at a fuzzed checkpoint
// (the home start, a host's stop). The row still says Left or Arrived; the time
// is the trip-keeper's alone. A signed-in person (a session or the push token)
// sees every time.

// hideClock says whether a checkpoint's clock time is kept from this viewer:
// a visitor at a fuzzed checkpoint.
func hideClock(c Checkpoint, authed bool) bool {
	return !authed && c.Precision == precisionFuzzed
}

// hideMapClocks blanks the arrival text of every fuzzed checkpoint in a map
// payload a visitor is sent.
func hideMapClocks(m mapJS, authed bool) mapJS {
	if authed {
		return m
	}
	for i := range m.Checkpoints {
		if m.Checkpoints[i].Precision == precisionFuzzed {
			m.Checkpoints[i].Arrived = ""
		}
	}
	return m
}
