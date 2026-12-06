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

// Steps for features/visitor_sees_no_home_time_and_a_position_the_ride_allows.feature.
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

func initVisitorPositionScenarios(t *testing.T, sc *godog.ScenarioContext) {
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

	sc.Step(`^a play (\d+) (minutes|hours) ago and a trail point \d+ (?:minutes|hours) ago (?:on the road|further back)$`, func(n int, unit string) error {
		age := time.Duration(n) * time.Minute
		la, ln, title := 41.346, -101.346, "Recent Song"
		if unit == "hours" {
			age = time.Duration(n) * time.Hour
			la, ln, title = 41.123, -101.123, "Older Song"
		}
		at := utcString(time.Now().Add(-age))
		w.key++
		if err := w.app.store.AddPlay(Play{Ride: fixtureSlug, User: "kris", AlbumID: 7, Album: "Invented Album", Artist: "Invented Band",
			TrackIdx: 0, Title: title, StartedAt: at, TZ: "America/Chicago", Lat: &la, Lng: &ln, StartKey: w.key}); err != nil {
			return err
		}
		legs := mustLegs(t, w.app, fixtureSlug)
		return w.app.store.AddTrailPoint(TrailPoint{RideSlug: fixtureSlug, LegID: legs[0].ID, OccurredAt: at, TZ: "America/Chicago",
			Lat: la, Lng: ln, Source: trailSourcePlay})
	})
	sc.Step(`^the trip-keeper sets the ride's visitor position to coarse$`, func() error {
		return w.set(w.kris, url.Values{"mode": {"coarse"}}, true)
	})
	sc.Step(`^the trip-keeper sets the ride's visitor position to a delay of (\d+) hours$`, func(h string) error {
		return w.set(w.kris, url.Values{"mode": {"delay"}, "hours": {h}}, h != "0")
	})
	sc.Step(`^the trip-keeper sets the ride's visitor position to "([^"]*)"$`, func(m string) error {
		return w.set(w.kris, url.Values{"mode": {m}}, false)
	})
	sc.Step(`^a visitor tries to set the ride's visitor position to live$`, func() error {
		return w.set(nil, url.Values{"mode": {"live"}}, false)
	})
	sc.Step(`^the setting is refused$`, func() error {
		if w.code == http.StatusOK {
			return fmt.Errorf("the setting was taken")
		}
		return nil
	})
	sc.Step(`^the ride's visitor position is "([^"]*)"$`, func(want string) error {
		rec := doAs(t, w.app, w.kris, "GET", "/driver/rides.json", nil)
		var doc struct {
			Rides []struct {
				Slug            string `json:"slug"`
				VisitorPosition string `json:"visitor_position"`
			} `json:"rides"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			return fmt.Errorf("rides.json: %v: %s", err, rec.Body.String())
		}
		for _, r := range doc.Rides {
			if r.Slug == fixtureSlug {
				if r.VisitorPosition != want {
					return fmt.Errorf("visitor_position %q, want %q", r.VisitorPosition, want)
				}
				return nil
			}
		}
		return fmt.Errorf("rides.json does not list %s", fixtureSlug)
	})
	sc.Step(`^a visitor reads the play's point at ([-0-9.]+), ([-0-9.]+)$`, func(la, ln string) error {
		return w.playAt(nil, "Recent Song", la, ln)
	})
	sc.Step(`^the trip-keeper reads the play's point at ([-0-9.]+), ([-0-9.]+)$`, func(la, ln string) error {
		return w.playAt(w.kris, "Recent Song", la, ln)
	})
	sc.Step(`^a visitor reads the play from 5 hours ago at ([-0-9.]+), ([-0-9.]+)$`, func(la, ln string) error {
		return w.playAt(nil, "Older Song", la, ln)
	})
	sc.Step(`^a visitor reads no point on the play from 30 minutes ago$`, func() error {
		p, err := w.play(nil, "Recent Song")
		if err != nil {
			return err
		}
		if p.Lat != nil || p.Lng != nil {
			return fmt.Errorf("a delayed play tells a visitor %v, %v", *p.Lat, *p.Lng)
		}
		return nil
	})
	sc.Step(`^a visitor's driven line passes ([-0-9.]+), ([-0-9.]+)$`, func(la, ln string) error {
		ok, err := w.linePasses(la, ln)
		if err == nil && !ok {
			err = fmt.Errorf("the visitor's driven line does not pass %s, %s", la, ln)
		}
		return err
	})
	sc.Step(`^a visitor's driven line does not pass ([-0-9.]+), ([-0-9.]+)$`, func(la, ln string) error {
		ok, err := w.linePasses(la, ln)
		if err == nil && ok {
			err = fmt.Errorf("the visitor's driven line passes %s, %s, which the delay should hold back", la, ln)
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

func (w *vpWorld) set(c *http.Cookie, form url.Values, mustTake bool) error {
	rec := doAs(w.t, w.app, c, "POST", "/driver/ride/"+fixtureSlug+"/visitor-position", form)
	w.code = rec.Code
	if mustTake && rec.Code != http.StatusOK {
		return fmt.Errorf("the setting answered %d: %s", rec.Code, rec.Body.String())
	}
	return nil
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
