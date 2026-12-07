package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

// Steps for features/a_leg_is_judged_in_the_zone_it_starts_in.feature. The
// trip is the embedded seed, read back through Store.Legs, the one place a
// leg's zone is set.
type legZoneWorld struct {
	app  *App
	legs []Leg
	i    int
}

func initLegStartZoneScenarios(t *testing.T, sc *godog.ScenarioContext) {
	w := &legZoneWorld{}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*w = legZoneWorld{i: -1}
		return ctx, nil
	})
	sc.Step(`^the embedded seed trip as stored$`, func() error {
		w.app = testApp(t)
		legs, err := w.app.store.Legs(w.app.rideSlug)
		if err != nil {
			return err
		}
		w.legs = legs
		return nil
	})
	sc.Step(`^a leg after the first whose start and end are in different zones$`, func() error {
		for i := 1; i < len(w.legs); i++ {
			from, to := legOrigin(w.legs, i), legTerminus(w.legs[i])
			if from != nil && to != nil && w.legs[i].Date != "" && from.TZ != to.TZ {
				w.i = i
				return nil
			}
		}
		return fmt.Errorf("the seed has no later leg that crosses a zone line")
	})
	sc.Step(`^that leg's zone is the zone of the stop it leaves from$`, func() error {
		l := w.legs[w.i]
		if want := legOrigin(w.legs, w.i).TZ; l.TZ != want {
			return fmt.Errorf("leg %d %q: zone %q, want %q (where it starts); it ends in %q",
				l.Ord, l.Name, l.TZ, want, legTerminus(l).TZ)
		}
		return nil
	})
	sc.Step(`^at an instant on the leg's date where it starts, but not where it ends, that leg is today$`, func() error {
		l := w.legs[w.i]
		from, to := loadLoc(legOrigin(w.legs, w.i).TZ), loadLoc(legTerminus(l).TZ)
		var now time.Time
		for _, hm := range [][2]int{{0, 30}, {23, 30}} {
			d, err := time.ParseInLocation("2006-01-02", l.Date, from)
			if err != nil {
				return err
			}
			at := time.Date(d.Year(), d.Month(), d.Day(), hm[0], hm[1], 0, 0, from)
			if at.In(to).Format("2006-01-02") != l.Date {
				now = at
				break
			}
		}
		if now.IsZero() {
			return fmt.Errorf("leg %d: no half-hour near midnight is on %s in %s but not in %s", l.Ord, l.Date, from, to)
		}
		ride, err := w.app.store.Ride(w.app.rideSlug)
		if err != nil {
			return err
		}
		d := dayOf(ride, w.legs, now)
		if d.Today == nil || d.Today.ID != l.ID {
			got := "no leg"
			if d.Today != nil {
				got = fmt.Sprintf("leg %d %q", d.Today.Ord, d.Today.Name)
			}
			return fmt.Errorf("at %s (%s where it starts) today is %s, want leg %d %q",
				now.UTC().Format(time.RFC3339), now.Format("2006-01-02 15:04 MST"), got, l.Ord, l.Name)
		}
		return nil
	})
}
