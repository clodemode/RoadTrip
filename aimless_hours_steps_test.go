package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

// Steps for features/picks_are_open_when_the_car_gets_there.feature. TomTom
// is the ttStub of freelance_test.go and the Messages API the apiStub of
// chester_test.go.

type aimlessHoursWorld struct {
	t     *testing.T
	tt    *ttStub
	stub  *apiStub
	app   *App
	c     *http.Cookie
	near  []string
	outs  []freePicksOut
	reqs  []int // how many Messages API requests had been made after each tap
	clock string
}

func initAimlessHoursScenarios(t *testing.T, sc *godog.ScenarioContext) {
	w := &aimlessHoursWorld{t: t}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*w = aimlessHoursWorld{t: t}
		return ctx, nil
	})
	sc.Step(`^an Aimless driver with Chester on$`, func() error {
		w.tt = newTT(t)
		w.stub = newAPIStub(t, messageJSON(`{"picks":[]}`))
		w.app, w.c = aimlessApp(t, w.tt)
		w.app.chester = newChester(chesterEnv(t, w.stub, nil))
		w.tt.nearBody["coffee shop"] = `{"results":[]}`
		return nil
	})
	sc.Step(`^TomTom finds nearby the coffee shop "([^"]*)" ([\d.]+) km away, closing (\d+) minutes from now$`, func(name string, km float64, mins int) error {
		// The hours are on the clock of the ride's zone, the zone Aimless reads them in.
		now := w.app.free.now().In(loadLoc(w.app.rideZone(w.app.activeSlug())))
		end := now.Add(time.Duration(mins) * time.Minute)
		hours := fmt.Sprintf(`,"openingHours":{"mode":"nextSevenDays","timeRanges":[{"startTime":{"date":%q,"hour":0,"minute":0},"endTime":{"date":%q,"hour":%d,"minute":%d}}]}`,
			now.Format("2006-01-02"), end.Format("2006-01-02"), end.Hour(), end.Minute())
		w.addNear(name, km, hours)
		return nil
	})
	sc.Step(`^TomTom finds nearby the coffee shop "([^"]*)" ([\d.]+) km away, with no opening hours$`, func(name string, km float64) error {
		w.addNear(name, km, "")
		return nil
	})
	sc.Step(`^the Aimless driver taps Find picks$`, func() error {
		w.tt.nearBody["coffee shop"] = `{"results":[` + strings.Join(w.near, ",") + `]}`
		w.outs = append(w.outs, findPicksAt(t, w.app, w.c, "35.0000", "-90.0000"))
		return nil
	})
	sc.Step(`^the nearby search asked TomTom for opening hours$`, func() error {
		w.tt.mu.Lock()
		defer w.tt.mu.Unlock()
		for i, r := range w.tt.nearReq {
			if r["q"] == "coffee shop" && w.tt.nearHours[i] == "nextSevenDays" {
				return nil
			}
		}
		return fmt.Errorf("the nearby coffee search never asked for opening hours: %v", w.tt.nearHours)
	})
	sc.Step(`^the Aimless ask told Chester about "([^"]*)"$`, func(name string) error {
		if !strings.Contains(w.told(0, -1), name) {
			return fmt.Errorf("Chester was not told about %q", name)
		}
		return nil
	})
	sc.Step(`^the Aimless ask did not tell Chester about "([^"]*)"$`, func(name string) error {
		if strings.Contains(w.told(0, -1), name) {
			return fmt.Errorf("Chester was told about %q", name)
		}
		return nil
	})
	sc.Step(`^the Aimless ask told Chester about "([^"]*)" with "([^"]*)"$`, func(name, mark string) error {
		for _, l := range strings.Split(w.told(0, -1), `\n`) {
			if strings.Contains(l, name) {
				if !strings.Contains(l, mark) {
					return fmt.Errorf("Chester's line for %q is %q, want %q", name, l, mark)
				}
				return nil
			}
		}
		return fmt.Errorf("Chester was not told about %q", name)
	})

	sc.Step(`^a Destined driver heading to "([^"]*)" at "([^"]*)" with Chester on$`, func(dest, clock string) error {
		w.tt = newTT(t)
		w.stub = newAPIStub(t, messageJSON(`{"picks":[]}`), messageJSON(`{"picks":[]}`))
		w.app, w.c = picksApp(t, w.tt, w.stub)
		clockAt(w.app, clock)
		return nil
	})
	sc.Step(`^TomTom finds along the route the coffee shop "([^"]*)" open until "([^"]*)" today$`, func(name, until string) error {
		h, m := 0, 0
		fmt.Sscanf(until, "%d:%d", &h, &m)
		hours := fmt.Sprintf(`,"openingHours":{"mode":"nextSevenDays","timeRanges":[{"startTime":{"date":"2026-11-07","hour":6,"minute":0},"endTime":{"date":"2026-11-07","hour":%d,"minute":%d}}]}`, h, m)
		w.tt.alongBody["coffee shop"] = `{"results":[` + place(name, 30.31, 130, hours) + `]}`
		return nil
	})
	sc.Step(`^the Destined driver taps Find picks$`, func() error {
		w.outs = append(w.outs, findPicks(t, w.app, w.c, true))
		w.reqs = append(w.reqs, len(w.stub.requests()))
		return nil
	})
	sc.Step(`^the Destined driver taps Find picks again at "([^"]*)"$`, func(clock string) error {
		clockAt(w.app, clock)
		w.outs = append(w.outs, findPicks(t, w.app, w.c, true))
		w.reqs = append(w.reqs, len(w.stub.requests()))
		return nil
	})
	sc.Step(`^TomTom was searched along the route for coffee once$`, func() error {
		n := 0
		w.tt.mu.Lock()
		for _, q := range w.tt.alongReq {
			if strings.HasPrefix(q, "coffee shop|") {
				n++
			}
		}
		w.tt.mu.Unlock()
		if n != 1 {
			return fmt.Errorf("TomTom was searched for coffee %d time(s), want once: the set must come from the cache", n)
		}
		return nil
	})
	sc.Step(`^the first picks request named "([^"]*)"$`, func(name string) error {
		if !strings.Contains(w.told(0, w.reqs[0]), name) {
			return fmt.Errorf("the first tap did not tell Chester about %q", name)
		}
		return nil
	})
	sc.Step(`^the second tap offers no coffee, and Chester was not told about "([^"]*)" again$`, func(name string) error {
		for _, c := range w.outs[1].Cats {
			if c.Key == "coffee" && c.State != "empty" {
				return fmt.Errorf("the second tap's coffee is %q with %+v, want empty", c.State, c.Picks)
			}
		}
		if strings.Contains(w.told(w.reqs[0], -1), name) {
			return fmt.Errorf("the second tap told Chester about %q, closed by then", name)
		}
		return nil
	})
}

func (w *aimlessHoursWorld) addNear(name string, km float64, hours string) {
	w.near = append(w.near, fmt.Sprintf(`{"poi":{"name":%q%s},"address":{"municipality":"Liberty Hill","countrySubdivision":"TX"},"position":{"lat":35.01,"lon":-90.01},"dist":%.0f}`,
		name, hours, km*1000))
}

// told is the bodies of the Messages API requests from..to (-1: the end).
func (w *aimlessHoursWorld) told(from, to int) string {
	reqs := w.stub.requests()
	if to < 0 || to > len(reqs) {
		to = len(reqs)
	}
	var b strings.Builder
	for _, r := range reqs[from:to] {
		b.Write(r.Body)
	}
	return b.String()
}
