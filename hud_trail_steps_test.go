package main

import (
	"fmt"
	"net/http"
	"reflect"

	"github.com/cucumber/godog"
)

// Steps for features/driver_screen_drops_passed_routing_points.feature, on the
// routing world (its fixture, its trip-keeper token) and the Ride page steps of
// waze_passed_steps_test.go.
func registerHUDTrailSteps(sc *godog.ScenarioContext, rw *routingWorld) {
	var noted []Post
	poll := func(moving bool, where string) error {
		fx, ok := wazePassedFixes[where]
		if !ok {
			return fmt.Errorf("no position named %q", where)
		}
		q := fmt.Sprintf("/driver/hud.json?lat=%.4f&lng=%.4f", fx[0], fx[1])
		if moving {
			q += "&moving=1"
		}
		if rec := send(rw.t, rw.app, "GET", q, testToken, "", nil); rec.Code != http.StatusOK {
			return fmt.Errorf("hud.json answered %d: %s", rec.Code, rec.Body.String())
		}
		return nil
	}
	sc.Step(`^the driver screen is polled with a moving phone fix (.+)$`, func(where string) error { return poll(true, where) })
	sc.Step(`^the driver screen is polled with a parked phone fix (.+)$`, func(where string) error { return poll(false, where) })
	sc.Step(`^the ride holds (one|no) driver-screen points?$`, func(want string) error {
		pts, err := rw.app.store.TrailPoints(rw.app.activeSlug())
		if err != nil {
			return err
		}
		n := 0
		for _, p := range pts {
			if p.Source == trailSourceHUD {
				n++
			}
		}
		if w := map[string]int{"one": 1, "no": 0}[want]; n != w {
			return fmt.Errorf("the ride holds %d driver-screen points, want %d", n, w)
		}
		return nil
	})
	// The public trail: what the map's been-here line, the waypoint list and an
	// old photo's place are drawn from for anyone not the trip-keeper.
	sc.Step(`^the trail a visitor sees is noted$`, func() error {
		noted = rw.app.withTrail(rw.app.activeSlug(), nil)
		return nil
	})
	sc.Step(`^the trail a visitor sees is unchanged$`, func() error {
		if got := rw.app.withTrail(rw.app.activeSlug(), nil); !reflect.DeepEqual(got, noted) {
			return fmt.Errorf("the public trail changed: %d points, was %d", len(got), len(noted))
		}
		return nil
	})
}
