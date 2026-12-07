package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"
)

// Steps for features/day_count_is_by_travel_day.feature. The trips are built
// in memory from invented places and handed to buildHUD and dayOf, the two
// readers of "which day is it".
type dayCountWorld struct {
	ride *Ride
	legs []Leg
	hud  hudView
	di   dayInfo
}

type dcPlace struct {
	name     string
	lat, lng float64
	tz       string
}

var (
	dcElmsford  = dcPlace{"Elmsford", 31.10, -97.20, "America/Chicago"}
	dcBrackett  = dcPlace{"Brackett Field", 31.40, -97.70, "America/Chicago"}
	dcHalverton = dcPlace{"Halverton", 33.20, -84.10, "America/New_York"}
	dcSaltmere  = dcPlace{"Saltmere", 19.20, -64.40, "America/Halifax"}
	dcCorvo     = dcPlace{"Corvo Bay", 19.50, -64.10, "America/Halifax"}
)

// dcLeg is one leg from one place to another; the first leg of a trip also
// carries its start, as a stored trip does.
func dcLeg(id int64, from, to dcPlace, date, travel string, first bool) Leg {
	mid := []float64{(from.lng + to.lng) / 2, (from.lat + to.lat) / 2}
	line, _ := json.Marshal([][]float64{{from.lng, from.lat}, mid, {to.lng, to.lat}})
	l := Leg{ID: id, Ord: int(id), Slug: "leg-" + strconv.FormatInt(id, 10), Name: from.name + " to " + to.name,
		Date: date, Travel: travel, TZ: from.tz, Line: line}
	cp := func(cid int64, p dcPlace, ord int) Checkpoint {
		return Checkpoint{ID: cid, LegID: id, Ord: ord, Name: p.name, Lat: p.lat, Lng: p.lng, TZ: p.tz}
	}
	if first {
		l.Checkpoints = append(l.Checkpoints, cp(id*10, from, 0))
	}
	l.Checkpoints = append(l.Checkpoints, cp(id*10+1, to, 1))
	return l
}

func initDayCountScenarios(sc *godog.ScenarioContext) {
	w := &dayCountWorld{}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*w = dayCountWorld{}
		return ctx, nil
	})
	sc.Step(`^a flying trip out on December 6 in four legs and home on December 14 in one$`, func() error {
		out, home := "2026-12-06", "2026-12-14"
		w.ride = &Ride{Slug: "dc-flying", StartDate: out, EndDate: home}
		w.legs = []Leg{
			dcLeg(1, dcElmsford, dcBrackett, out, travelTransfer, true),
			dcLeg(2, dcBrackett, dcHalverton, out, travelFlight, false),
			dcLeg(3, dcHalverton, dcSaltmere, out, travelFlight, false),
			dcLeg(4, dcSaltmere, dcCorvo, out, travelTransfer, false),
			dcLeg(5, dcCorvo, dcBrackett, home, travelFlight, false),
		}
		return nil
	})
	sc.Step(`^every stop of the outbound legs is arrived at$`, func() error {
		at := time.Date(2026, 12, 6, 13, 0, 0, 0, time.UTC)
		for i := 0; i < 4; i++ {
			for j := range w.legs[i].Checkpoints {
				w.legs[i].Checkpoints[j].ArrivedAt = at.Format(time.RFC3339)
				at = at.Add(2 * time.Hour)
			}
		}
		return nil
	})
	sc.Step(`^a road trip of 4 legs on 4 days in a row from December 6$`, func() error {
		ps := []dcPlace{
			{"Ashwick", 30.10, -97.90, "America/Chicago"},
			{"Fenner Gap", 31.00, -100.10, "America/Chicago"},
			{"Dunmore Flats", 32.00, -102.40, "America/Chicago"},
			{"Kestrel Lake", 33.00, -104.60, "America/Chicago"},
			{"Orrin Springs", 34.00, -106.80, "America/Chicago"},
		}
		w.ride = &Ride{Slug: "dc-road", StartDate: "2026-12-06", EndDate: "2026-12-09"}
		w.legs = nil
		for i := 0; i < 4; i++ {
			date := time.Date(2026, 12, 6+i, 0, 0, 0, 0, time.UTC).Format(dateLayout)
			w.legs = append(w.legs, dcLeg(int64(i+1), ps[i], ps[i+1], date, "", i == 0))
		}
		return nil
	})
	draw := func(day int, fix *[2]float64) {
		// Midday where the trip starts, as the phone would see it.
		now := time.Date(2026, 12, day, 18, 0, 0, 0, time.UTC)
		var lat, lng *float64
		if fix != nil {
			lat, lng = &fix[0], &fix[1]
		}
		w.hud = buildHUD(w.ride, w.legs, now, lat, lng, false)
		w.di = dayOf(w.ride, w.legs, now)
	}
	sc.Step(`^the driver screen is drawn on December (\d+)$`, func(day int) error {
		draw(day, nil)
		return nil
	})
	sc.Step(`^the driver screen is drawn on December (\d+) with a position on the third leg$`, func(day int) error {
		a, b := dcHalverton, dcSaltmere
		fix := [2]float64{(a.lat + b.lat) / 2, (a.lng + b.lng) / 2}
		draw(day, &fix)
		if w.hud.LegSlug != w.legs[2].Slug {
			return fmt.Errorf("the position picked leg %q, not the third leg", w.hud.LegSlug)
		}
		return nil
	})
	sc.Step(`^the driver screen reads "([^"]*)"$`, func(want string) error {
		// As driver.html and hud.js draw the gauge.
		got := "—"
		if w.hud.DayN > 0 {
			got = "Day " + strconv.Itoa(w.hud.DayN) + " of " + strconv.Itoa(w.hud.DayTotal)
			if w.hud.DayTotal == 1 {
				got = "Today"
			}
		}
		if got != want {
			return fmt.Errorf("the driver screen reads %q, want %q", got, want)
		}
		return nil
	})
	sc.Step(`^the home page badge reads "([^"]*)"$`, func(want string) error {
		if w.di.Badge != want {
			return fmt.Errorf("the home page badge reads %q, want %q", w.di.Badge, want)
		}
		return nil
	})
	sc.Step(`^the driver screen says it is staying at "([^"]*)", with no leg under way and no next stop$`, func(place string) error {
		h := w.hud
		if !h.Stay || h.LegSlug != "" || !strings.Contains(h.LegName, place) || h.TonightName != place {
			return fmt.Errorf("a stay day must name %q and no leg: stay=%v leg=%q %q tonight=%q", place, h.Stay, h.LegSlug, h.LegName, h.TonightName)
		}
		if h.HasNext || h.Waze != "" || h.HaveMiles || h.ETA != "—" {
			return fmt.Errorf("a stay day has nothing under way: next=%v %q waze=%q miles=%v eta=%q", h.HasNext, h.NextName, h.Waze, h.HaveMiles, h.ETA)
		}
		return nil
	})
	sc.Step(`^the ride page marks are drawn$`, func() error {
		// A day's last stop ends the day, as a trip document marks it.
		for i := range w.legs {
			last := i+1 == len(w.legs) || w.legs[i+1].Date != w.legs[i].Date
			if cps := w.legs[i].Checkpoints; last && len(cps) > 0 {
				cps[len(cps)-1].IsTerminal = true
			}
		}
		markCheckpoints(w.legs)
		return nil
	})
	sc.Step(`^the legs read "([^"]*)"$`, func(want string) error {
		got := make([]string, len(w.legs))
		for i, l := range w.legs {
			got[i] = "d" + strconv.Itoa(l.Day)
		}
		if g := strings.Join(got, ", "); g != want {
			return fmt.Errorf("the legs read %q, want %q", g, want)
		}
		return nil
	})
	sc.Step(`^the stop "([^"]*)" is marked "([^"]*)"$`, func(name, want string) error {
		for _, l := range w.legs {
			for _, c := range l.Checkpoints {
				if c.Name == name && c.IsTerminal {
					if c.Mark != want {
						return fmt.Errorf("%s is marked %q, want %q", name, c.Mark, want)
					}
					return nil
				}
			}
		}
		return fmt.Errorf("no day's-end stop named %q", name)
	})
	sc.Step(`^the driver screen's next stop is "([^"]*)"$`, func(name string) error {
		if !w.hud.HasNext || w.hud.NextName != name {
			return fmt.Errorf("next stop %q (has_next %v), want %q", w.hud.NextName, w.hud.HasNext, name)
		}
		return nil
	})
}
