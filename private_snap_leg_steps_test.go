package main

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/cucumber/godog"
)

// Steps for features/a_post_snapped_to_a_private_stop_takes_that_stops_leg.feature.
// The trip is the embedded seed: its first leg ends at a private (fuzzed) stop.
type snapLegWorld struct {
	app    *App
	cookie *http.Cookie
	legs   []Leg
	stop   Checkpoint
	rec    *httptest.ResponseRecorder
}

func initPrivateSnapLegScenarios(t *testing.T, sc *godog.ScenarioContext) {
	w := &snapLegWorld{}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*w = snapLegWorld{}
		return ctx, nil
	})
	sc.Step(`^the embedded seed trip with kris signed in$`, func() error {
		w.app = testApp(t)
		w.cookie = asUser(t, w.app, "kris", roleAdmin)
		legs, err := w.app.store.Legs(w.app.rideSlug)
		if err != nil {
			return err
		}
		w.legs = legs
		if len(legs) < 2 {
			return fmt.Errorf("the seed has %d leg(s)", len(legs))
		}
		end := legTerminus(legs[0])
		if end == nil || end.Precision != precisionFuzzed {
			return fmt.Errorf("the seed's first leg does not end at a private stop")
		}
		w.stop = *end
		return nil
	})
	sc.Step(`^kris posts a note on leg 2 with the phone at the private stop that ends leg 1$`, func() error {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for k, v := range map[string]string{
			"kind": "note", "title": "From the driveway", "body": "x",
			"leg_id":     strconv.FormatInt(w.legs[1].ID, 10),
			"pin_source": "browser",
			"lat":        strconv.FormatFloat(w.stop.Lat, 'f', 4, 64),
			"lng":        strconv.FormatFloat(w.stop.Lng, 'f', 4, 64),
		} {
			_ = mw.WriteField(k, v)
		}
		_ = mw.Close()
		req := httptest.NewRequest("POST", "/driver/post", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.AddCookie(w.cookie)
		w.rec = httptest.NewRecorder()
		w.app.routes().ServeHTTP(w.rec, req)
		if w.rec.Code >= 400 {
			return fmt.Errorf("post answered %d: %s", w.rec.Code, firstLine(w.rec.Body.String()))
		}
		return nil
	})
	post := func() (Post, error) {
		ps, err := w.app.store.Posts(w.app.rideSlug, 0)
		if err != nil {
			return Post{}, err
		}
		for _, p := range ps {
			if p.Title == "From the driveway" {
				return p, nil
			}
		}
		return Post{}, fmt.Errorf("the note was not saved (answer %d)", w.rec.Code)
	}
	sc.Step(`^the post is published at that stop's point$`, func() error {
		p, err := post()
		if err != nil {
			return err
		}
		if p.Lat == nil || p.Lng == nil || *p.Lat != w.stop.Lat || *p.Lng != w.stop.Lng {
			return fmt.Errorf("post pinned at %v,%v, want the stop's %v,%v", p.Lat, p.Lng, w.stop.Lat, w.stop.Lng)
		}
		return nil
	})
	sc.Step(`^the post is filed on leg 1 at that stop$`, func() error {
		p, err := post()
		if err != nil {
			return err
		}
		if p.CheckpointID != w.stop.ID {
			return fmt.Errorf("post's stop is %v, want %d", p.CheckpointID, w.stop.ID)
		}
		if p.LegID != w.legs[0].ID {
			return fmt.Errorf("post filed on leg id %d, want leg 1 (id %d), the stop's leg", p.LegID, w.legs[0].ID)
		}
		return nil
	})
}
