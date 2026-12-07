package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

// Steps for features/a_renamed_stop_drops_its_unscored_eta.feature. The trip
// is testdata/trip-fixture.geojson, pushed through POST /driver/trip, which
// writes the plan through refreshPlan.
type etaPlanWorld struct {
	app *App
}

func (w *etaPlanWorld) stop(name string) (Checkpoint, error) {
	legs, err := w.app.store.Legs(w.app.activeSlug())
	if err != nil {
		return Checkpoint{}, err
	}
	for _, c := range rideCheckpoints(legs) {
		if c.Name == name {
			return c, nil
		}
	}
	return Checkpoint{}, fmt.Errorf("no stop named %q", name)
}

func (w *etaPlanWorld) etas(cp int64) (int, error) {
	var n int
	err := w.app.store.db.QueryRow(`SELECT COUNT(*) FROM eta_predictions WHERE checkpoint_id=?`, cp).Scan(&n)
	return n, err
}

func initETAPlanChangeScenarios(t *testing.T, sc *godog.ScenarioContext) {
	w := &etaPlanWorld{}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*w = etaPlanWorld{}
		return ctx, nil
	})
	sc.Step(`^the fixture trip is pushed and shown$`, func() error {
		w.app = activeTripApp(t)
		return nil
	})
	sc.Step(`^an ETA is recorded for "([^"]*)" and one for "([^"]*)"$`, func(a, b string) error {
		at := time.Date(2026, 11, 13, 16, 0, 0, 0, time.UTC)
		for _, name := range []string{a, b} {
			c, err := w.stop(name)
			if err != nil {
				return err
			}
			if _, err := w.app.store.RecordETA(w.app.activeSlug(), c.ID, "kris", at, at.Add(3*time.Hour), "plan"); err != nil {
				return err
			}
		}
		return nil
	})
	sc.Step(`^the trip is pushed again with "([^"]*)" renamed "([^"]*)"$`, func(from, to string) error {
		body := bytes.ReplaceAll(fixtureTrip(t), []byte(`"`+from+`"`), []byte(`"`+to+`"`))
		if rec := pushTrip(t, w.app, body, ""); rec.Code != http.StatusOK {
			return fmt.Errorf("re-push answered %d: %s", rec.Code, firstLine(rec.Body.String()))
		}
		return nil
	})
	sc.Step(`^the stop now named "([^"]*)" has no ETA$`, func(name string) error {
		c, err := w.stop(name)
		if err != nil {
			return err
		}
		if n, err := w.etas(c.ID); err != nil || n != 0 {
			return fmt.Errorf("stop %q (id %d) holds %d ETA(s) made for its old place (%v)", name, c.ID, n, err)
		}
		return nil
	})
	sc.Step(`^"([^"]*)" still has its ETA$`, func(name string) error {
		c, err := w.stop(name)
		if err != nil {
			return err
		}
		if n, err := w.etas(c.ID); err != nil || n != 1 {
			return fmt.Errorf("stop %q holds %d ETA(s), want 1 (%v)", name, n, err)
		}
		return nil
	})
}
