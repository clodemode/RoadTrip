package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/cucumber/godog"
)

// The driver screen built from a synthetic one-day leg on one meridian:
// Elm Harbour (start) at 44.0, Birch Gate at 45.0, Cedar Falls (tonight) at 47.0.
func initMilesLeftScenarios(sc *godog.ScenarioContext) {
	var legs []Leg
	var ride *Ride
	var h hudView
	now := time.Date(2026, 11, 11, 20, 0, 0, 0, time.UTC)
	const lng = -75.0
	sc.Step(`^a one-day drive from Elm Harbour by Birch Gate to Cedar Falls, with Birch Gate checked in and Cedar Falls not$`, func() error {
		line, _ := json.Marshal([][]float64{{lng, 44.0}, {lng, 45.0}, {lng, 46.0}, {lng, 47.0}})
		date := now.Format("2006-01-02")
		legs = []Leg{{ID: 1, Ord: 1, Slug: "day-1", Name: "Day 1", Date: date, TZ: "UTC", EstMiles: 207, EstHours: 4, Line: line,
			Checkpoints: []Checkpoint{
				{ID: 1, LegID: 1, Ord: 1, Name: "Elm Harbour", Label: "Start", Lat: 44.0, Lng: lng, TZ: "UTC", Precision: precisionApprox, ArrivedAt: "2026-11-11T13:00:00Z"},
				{ID: 2, LegID: 1, Ord: 2, Name: "Birch Gate", Label: "Waypoint", Lat: 45.0, Lng: lng, TZ: "UTC", Precision: precisionApprox, ArrivedAt: "2026-11-11T15:00:00Z"},
				{ID: 3, LegID: 1, Ord: 3, Name: "Cedar Falls", Label: "Night 1", Lat: 47.0, Lng: lng, TZ: "UTC", Precision: precisionApprox, IsTerminal: true},
			}}}
		ride = &Ride{Slug: "miles-left", StartDate: date, EndDate: date}
		return nil
	})
	sc.Step(`^the driver screen is drawn with no phone fix$`, func() error {
		h = buildHUD(ride, legs, now, nil, nil, false)
		return nil
	})
	sc.Step(`^the driver screen is drawn with a moving fix halfway between Birch Gate and Cedar Falls$`, func() error {
		lat, lg := 46.0, lng
		h = buildHUD(ride, legs, now, &lat, &lg, true)
		return nil
	})
	sc.Step(`^miles left reads "([^"]*)"$`, func(want string) error {
		if !strings.HasSuffix(h.MilesLeft, want) || !strings.HasPrefix(h.MilesLeft, "1") {
			return fmt.Errorf("miles left is %q, want a figure then %q", h.MilesLeft, want)
		}
		return nil
	})
	sc.Step(`^the screen claims no live miles$`, func() error {
		if h.HaveMiles || h.MilesDone != "—" || h.NextMiles != "—" || (h.ETA != "" && h.ETA != "—") {
			return fmt.Errorf("live miles drawn from a check-in: have=%v done=%q next=%q eta=%q", h.HaveMiles, h.MilesDone, h.NextMiles, h.ETA)
		}
		return nil
	})
	sc.Step(`^miles left is a plain live figure$`, func() error {
		if !h.HaveMiles || !strings.HasSuffix(h.MilesLeft, " mi") || h.Source != "position" {
			return fmt.Errorf("with a fix: have=%v left=%q source=%q", h.HaveMiles, h.MilesLeft, h.Source)
		}
		return nil
	})
}
