package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

// Steps for features/visitor_sees_no_clock_time_at_a_private_place_and_the_live_position.feature.
// The trip is testdata/trip-fixture.geojson: invented places, a fuzzed start
// (ord 1) and a public waypoint (ord 2). A visitor sends no cookie and no
// token; the trip-keeper is the admin "kris" with a session cookie.

type vpWorld struct {
	t       *testing.T
	app     *App
	kris    *http.Cookie
	start   Checkpoint
	first   Checkpoint
	leftAt  time.Time
	firstAt time.Time
	body    string
	code    int
	key     int64
}

// The fixed times the start was left and the first stop reached.
var (
	vpLeft    = time.Date(2026, 11, 20, 13, 5, 0, 0, time.UTC)
	vpArrived = time.Date(2026, 11, 20, 16, 40, 0, 0, time.UTC)
)

type vpMap struct {
	Checkpoints []struct {
		ID        int64  `json:"id"`
		Arrived   string `json:"arrived"`
		Precision string `json:"precision"`
	} `json:"checkpoints"`
	Tracks []struct {
		Line [][]float64 `json:"line"`
	} `json:"tracks"`
}

var vpRideJSON = regexp.MustCompile(`window\.RIDE = (.*?);</script>`)

func initVisitorClockScenarios(t *testing.T, sc *godog.ScenarioContext) {
	w := &vpWorld{t: t}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*w = vpWorld{t: t, key: 1770000000000}
		return ctx, nil
	})
	sc.Step(`^the fixture trip is active, left from its private start and arrived at its first public stop$`, func() error {
		w.app = activeTripApp(t)
		w.kris = asUser(t, w.app, "kris", roleAdmin)
		w.start, w.first = cpByOrd(t, w.app, 1), cpByOrd(t, w.app, 2)
		if w.start.Precision != precisionFuzzed || w.first.Precision == precisionFuzzed {
			return fmt.Errorf("the fixture's start should be fuzzed and its first stop not: %q, %q", w.start.Precision, w.first.Precision)
		}
		if err := w.app.store.SetArrived(w.start.ID, vpLeft, nil); err != nil {
			return err
		}
		return w.app.store.SetArrived(w.first.ID, vpArrived, nil)
	})
	sc.Step(`^only the start has been left$`, func() error {
		return w.app.store.SetArrived(w.first.ID, time.Time{}, nil)
	})
	sc.Step(`^a visitor opens the fixture Ride page$`, func() error { return w.open(nil) })
	sc.Step(`^the trip-keeper opens the fixture Ride page$`, func() error { return w.open(w.kris) })

	sc.Step(`^the start row says "Left" with no clock time$`, func() error {
		row := w.row(w.start.ID)
		if !strings.Contains(row, "Left") {
			return fmt.Errorf("the start row does not say Left: %s", row)
		}
		if at := w.leftText(); strings.Contains(row, at) {
			return fmt.Errorf("the start row tells a visitor %q", at)
		}
		if strings.Contains(w.body, w.leftText()) {
			return fmt.Errorf("the visitor's page carries the time the start was left, %q", w.leftText())
		}
		return nil
	})
	sc.Step(`^the start row carries the time it was left$`, func() error {
		if row := w.row(w.start.ID); !strings.Contains(row, "Left "+w.leftText()) {
			return fmt.Errorf("the trip-keeper's start row does not carry %q: %s", w.leftText(), row)
		}
		return nil
	})
	sc.Step(`^the first public stop's row carries its arrival time$`, func() error {
		at := localFmt(utcString(vpArrived), w.first.TZ, fmtLocal)
		if row := w.row(w.first.ID); !strings.Contains(row, "Arrived "+at) {
			return fmt.Errorf("the public stop's row does not carry %q: %s", at, row)
		}
		return nil
	})
	sc.Step(`^the visitor's map payload carries no arrival time at the start$`, func() error {
		m, err := w.mapOf()
		if err != nil {
			return err
		}
		seen := 0
		for _, c := range m.Checkpoints {
			switch c.ID {
			case w.start.ID:
				seen++
				if c.Arrived != "" {
					return fmt.Errorf("the map tells a visitor the start was left %q", c.Arrived)
				}
			case w.first.ID:
				seen++
				if c.Arrived == "" {
					return fmt.Errorf("the map lost the public stop's arrival; the check would pass on nothing")
				}
			}
		}
		if seen != 2 {
			return fmt.Errorf("the map carried %d of the two checkpoints", seen)
		}
		return nil
	})
	sc.Step(`^the latest point names the start with no clock time$`, func() error {
		tile := w.latestTile()
		if !strings.Contains(tile, w.start.Name) {
			return fmt.Errorf("the latest point is not the start: %s", tile)
		}
		if strings.Contains(tile, w.leftText()) || strings.Contains(tile, "<time") {
			return fmt.Errorf("the latest point tells a visitor when the start was left: %s", tile)
		}
		return nil
	})
	sc.Step(`^the latest point names the start with the time it was left$`, func() error {
		if tile := w.latestTile(); !strings.Contains(tile, w.start.Name) || !strings.Contains(tile, w.leftText()) {
			return fmt.Errorf("the trip-keeper's latest point does not carry %q: %s", w.leftText(), tile)
		}
		return nil
	})

	sc.Step(`^a play (\d+) minutes ago and a trail point \d+ minutes ago on the road$`, func(n int) error {
		la, ln, title := 41.346, -101.346, "Recent Song"
		at := utcString(time.Now().Add(-time.Duration(n) * time.Minute))
		w.key++
		if err := w.app.store.AddPlay(Play{Ride: fixtureSlug, User: "kris", AlbumID: 7, Album: "Invented Album", Artist: "Invented Band",
			TrackIdx: 0, Title: title, StartedAt: at, TZ: "America/Chicago", Lat: &la, Lng: &ln, StartKey: w.key}); err != nil {
			return err
		}
		legs := mustLegs(t, w.app, fixtureSlug)
		return w.app.store.AddTrailPoint(TrailPoint{RideSlug: fixtureSlug, LegID: legs[0].ID, OccurredAt: at, TZ: "America/Chicago",
			Lat: la, Lng: ln, Source: trailSourcePlay})
	})
	sc.Step(`^the trip-keeper asks for a visitor position delay of (\d+) hours$`, func(h string) error {
		rec := doAs(t, w.app, w.kris, "POST", "/driver/ride/"+fixtureSlug+"/visitor-position", url.Values{"mode": {"delay"}, "hours": {h}})
		w.code = rec.Code
		return nil
	})
	sc.Step(`^there is no visitor position route$`, func() error {
		if w.code != http.StatusNotFound && w.code != http.StatusMethodNotAllowed {
			return fmt.Errorf("POST /driver/ride/%s/visitor-position answered %d; the setting is removed and should answer 404 or 405", fixtureSlug, w.code)
		}
		return nil
	})
	sc.Step(`^the rides list carries no visitor position$`, func() error {
		rec := doAs(t, w.app, w.kris, "GET", "/driver/rides.json", nil)
		var doc struct {
			Rides []map[string]any `json:"rides"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			return fmt.Errorf("rides.json: %v: %s", err, rec.Body.String())
		}
		if len(doc.Rides) == 0 {
			return fmt.Errorf("rides.json lists no ride; the check would pass on nothing")
		}
		for _, r := range doc.Rides {
			if v, ok := r["visitor_position"]; ok {
				return fmt.Errorf("rides.json still carries visitor_position %v for %v", v, r["slug"])
			}
		}
		return nil
	})
	sc.Step(`^a visitor reads the play's point at ([-0-9.]+), ([-0-9.]+)$`, func(la, ln string) error {
		return w.playAt(nil, "Recent Song", la, ln)
	})
	sc.Step(`^a visitor's driven line passes ([-0-9.]+), ([-0-9.]+)$`, func(la, ln string) error {
		ok, err := w.linePasses(la, ln)
		if err == nil && !ok {
			err = fmt.Errorf("the visitor's driven line does not pass %s, %s", la, ln)
		}
		return err
	})
}

func (w *vpWorld) leftText() string { return localFmt(utcString(vpLeft), w.start.TZ, fmtLocal) }

func (w *vpWorld) open(c *http.Cookie) error {
	rec := doAs(w.t, w.app, c, "GET", "/", nil)
	if rec.Code != http.StatusOK {
		return fmt.Errorf("the Ride page answered %d", rec.Code)
	}
	w.body = rec.Body.String()
	return nil
}

func (w *vpWorld) row(id int64) string {
	re := regexp.MustCompile(`(?s)<li class="cp[^"]*" id="cp-` + strconv.FormatInt(id, 10) + `".*?</li>`)
	return re.FindString(w.body)
}

func (w *vpWorld) latestTile() string {
	return regexp.MustCompile(`(?s)<a class="latest-tile latest-point".*?</a>`).FindString(w.body)
}

func (w *vpWorld) mapOf() (vpMap, error) {
	var m vpMap
	sub := vpRideJSON.FindStringSubmatch(w.body)
	if sub == nil {
		return m, fmt.Errorf("the page carries no map payload")
	}
	if err := json.Unmarshal([]byte(sub[1]), &m); err != nil {
		return m, fmt.Errorf("map payload: %v", err)
	}
	return m, nil
}

func (w *vpWorld) play(c *http.Cookie, title string) (npTrack, error) {
	rec := doAs(w.t, w.app, c, "GET", "/tracks.json", nil)
	var d npDoc
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		return npTrack{}, fmt.Errorf("tracks.json: %v", err)
	}
	for _, p := range d.Tracks {
		if p.Track == title {
			return p, nil
		}
	}
	return npTrack{}, fmt.Errorf("tracks.json lists no %q", title)
}

func (w *vpWorld) playAt(c *http.Cookie, title, la, ln string) error {
	p, err := w.play(c, title)
	if err != nil {
		return err
	}
	wantLa, _ := strconv.ParseFloat(la, 64)
	wantLn, _ := strconv.ParseFloat(ln, 64)
	if p.Lat == nil || p.Lng == nil || *p.Lat != wantLa || *p.Lng != wantLn {
		return fmt.Errorf("%q is at %v, %v; want %v, %v", title, p.Lat, p.Lng, wantLa, wantLn)
	}
	return nil
}

func (w *vpWorld) linePasses(la, ln string) (bool, error) {
	if err := w.open(nil); err != nil {
		return false, err
	}
	m, err := w.mapOf()
	if err != nil {
		return false, err
	}
	wantLa, _ := strconv.ParseFloat(la, 64)
	wantLn, _ := strconv.ParseFloat(ln, 64)
	for _, tr := range m.Tracks {
		for _, p := range tr.Line {
			if len(p) == 2 && p[0] == wantLn && p[1] == wantLa {
				return true, nil
			}
		}
	}
	return false, nil
}
