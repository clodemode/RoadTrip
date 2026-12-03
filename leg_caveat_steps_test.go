package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strings"
	"testing"

	"github.com/cucumber/godog"
)

// Steps for features/leg_caveat_is_shown.feature: the fixture trip pushed over
// HTTP, with or without a caveat on its first leg's roads.

type caveatWorld struct {
	t    *testing.T
	app  *App
	page string
}

func initLegCaveatScenarios(t *testing.T, sc *godog.ScenarioContext) {
	w := &caveatWorld{t: t}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*w = caveatWorld{t: t}
		return ctx, nil
	})
	sc.Step(`^the fixture trip is pushed with the caveat "([^"]*)" on its first leg$`, func(c string) error { return w.push(c) })
	sc.Step(`^the fixture trip is pushed as it is$`, func() error { return w.push("") })
	sc.Step(`^the trip-keeper opens the first leg's page$`, func() error {
		legs := mustLegs(t, w.app, w.app.activeSlug())
		rec := doAs(t, w.app, nil, "GET", "/legs/"+legs[0].Slug, nil)
		if rec.Code != http.StatusOK {
			return fmt.Errorf("the leg page answered %d", rec.Code)
		}
		w.page = rec.Body.String()
		return nil
	})
	sc.Step(`^the page shows "([^"]*)"$`, func(want string) error {
		if !strings.Contains(html.UnescapeString(w.page), want) {
			return fmt.Errorf("the leg page does not show %q", want)
		}
		return nil
	})
	sc.Step(`^the page has no caveat line$`, func() error {
		if strings.Contains(w.page, `class="leg-caveat"`) {
			return fmt.Errorf("the leg page has a caveat line")
		}
		return nil
	})
	sc.Step(`^the route data's first leg carries the caveat "([^"]*)"$`, func(want string) error {
		rec := doAs(t, w.app, asUser(t, w.app, "root", roleAdmin), "GET", "/route.geojson", nil)
		if rec.Code != http.StatusOK {
			return fmt.Errorf("route.geojson answered %d", rec.Code)
		}
		var doc struct {
			Features []struct {
				Props map[string]any `json:"properties"`
			} `json:"features"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			return err
		}
		for _, f := range doc.Features {
			if f.Props["kind"] == "leg" && fmt.Sprint(f.Props["leg"]) == "1" {
				if got, _ := f.Props["caveat"].(string); got != want {
					return fmt.Errorf("leg 1's caveat is %q, want %q", got, want)
				}
				return nil
			}
		}
		return fmt.Errorf("the route data has no leg 1")
	})
}

func (w *caveatWorld) push(caveat string) error {
	var doc map[string]any
	if err := json.Unmarshal(fixtureTrip(w.t), &doc); err != nil {
		return err
	}
	if caveat != "" {
		for _, f := range doc["features"].([]any) {
			fm := f.(map[string]any)
			p, _ := fm["properties"].(map[string]any)
			if g, _ := fm["geometry"].(map[string]any); g["type"] == "LineString" && fmt.Sprint(p["leg"]) == "1" {
				p["caveat"] = caveat
			}
		}
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	w.app = tokenApp(w.t, testToken)
	if rec := pushTrip(w.t, w.app, raw, "?activate=1"); rec.Code != http.StatusOK {
		return fmt.Errorf("push: %d %s", rec.Code, rec.Body.String())
	}
	return nil
}
