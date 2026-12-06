package main

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

// Steps for features/traveller_screen_for_a_flying_trip.feature. The flying
// trip is flyTrip (travel_test.go): invented airports and an invented resort,
// mode FLY, with bookings. The road trip is testdata/trip-fixture.geojson.
// kris is the admin, signed in with a session cookie, on the active ride.

type travellerWorld struct {
	t    *testing.T
	app  *App
	kris *http.Cookie
	page string
}

var (
	trMenuRe   = regexp.MustCompile(`(?s)<span class="mast-links">(.*?)</span>\s*</nav>`)
	trCrumbsRe = regexp.MustCompile(`(?s)<nav class="crumbs"[^>]*>(.*?)</nav>`)
	trH1Re     = regexp.MustCompile(`(?s)<div class="pagehead">.*?<h1>(.*?)</h1>`)
	trTitleRe  = regexp.MustCompile(`(?s)<title>(.*?)</title>`)
	trTodayRe  = regexp.MustCompile(`(?s)<section class="hud-today"[^>]*>(.*?)</section>`)
	trCardRe   = regexp.MustCompile(`(?s)<section class="hud-tracks" id="rt-card"[^>]*>\s*<h2 class="hud-k">(.*?)</h2>`)
	trRoadRe   = regexp.MustCompile(`(?s)<section class="hud-road" aria-label="Road ahead">(.*?)</section>`)
	trTagRe    = regexp.MustCompile(`<[^>]*>`)
)

func trText(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(trTagRe.ReplaceAllString(s, " "))), " ")
}

func initTravellerScreenScenarios(t *testing.T, sc *godog.ScenarioContext) {
	w := &travellerWorld{t: t}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*w = travellerWorld{t: t}
		return ctx, nil
	})
	setup := func(doc []byte) error {
		w.app = tokenApp(t, testToken)
		if rec := pushTrip(t, w.app, doc, "?activate=1"); rec.Code != http.StatusOK {
			return fmt.Errorf("push: status %d: %s", rec.Code, rec.Body.String())
		}
		w.app.tracks = newRoadtracks(rtKey, newMO(t).srv.URL)
		w.kris = asUser(t, w.app, "kris", roleAdmin)
		return nil
	}
	sc.Step(`^the flying fixture trip is active and kris is on it$`, func() error { return setup([]byte(flyTrip)) })
	sc.Step(`^the road fixture trip is active and kris is on it$`, func() error { return setup(fixtureTrip(t)) })
	sc.Step(`^every stop of the flight out is arrived at$`, func() error {
		legs, err := w.app.store.Legs("fly-test")
		if err != nil {
			return err
		}
		at := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
		n := 0
		for _, l := range legs {
			if l.Date > "2026-12-06" {
				continue
			}
			for _, c := range l.Checkpoints {
				if err := w.app.store.SetArrived(c.ID, at, nil); err != nil {
					return err
				}
				at = at.Add(3 * time.Hour)
				n++
			}
		}
		if n < 3 {
			return fmt.Errorf("only %d stops of the flight out were stamped", n)
		}
		return nil
	})
	sc.Step(`^kris opens the driver screen on December (\d+)$`, func(day int) error {
		// Mid-afternoon in Larkspur on the 6th: the first flight has landed.
		w.app.clockFn = func() time.Time { return time.Date(2026, 12, day, 15, 30, 0, 0, time.UTC) }
		// As the player shell's frame loads it: once the trip is under way a
		// top-level /driver is the shell around this page.
		rec := doAs(t, w.app, w.kris, "GET", "/driver?embed=1", nil)
		if rec.Code != http.StatusOK {
			return fmt.Errorf("GET /driver answered %d", rec.Code)
		}
		w.page = rec.Body.String()
		return nil
	})

	sc.Step(`^the masthead menu reads "([^"]*)" and not "([^"]*)"$`, func(want, not string) error {
		m := trMenuRe.FindStringSubmatch(w.page)
		if m == nil {
			return fmt.Errorf("the page has no masthead menu")
		}
		menu := trText(m[1])
		if !regexp.MustCompile(`\b`+want+`\b`).MatchString(menu) || regexp.MustCompile(`\b`+not+`\b`).MatchString(menu) {
			return fmt.Errorf("the masthead menu reads %q: want %q, not %q", menu, want, not)
		}
		return nil
	})
	sc.Step(`^the breadcrumb and the page heading read "([^"]*)"$`, func(want string) error {
		c := trCrumbsRe.FindStringSubmatch(w.page)
		h := trH1Re.FindStringSubmatch(w.page)
		if c == nil || h == nil {
			return fmt.Errorf("the page has no breadcrumb or no heading")
		}
		if crumbs := trText(c[1]); !strings.HasSuffix(crumbs, "› "+want) {
			return fmt.Errorf("the breadcrumb reads %q, want it to end at %q", crumbs, want)
		}
		if got := trText(h[1]); got != want {
			return fmt.Errorf("the page heading reads %q, want %q", got, want)
		}
		return nil
	})
	sc.Step(`^the page title starts with "([^"]*)"$`, func(want string) error {
		m := trTitleRe.FindStringSubmatch(w.page)
		if m == nil || !strings.HasPrefix(trText(m[1]), want) {
			return fmt.Errorf("the page title is %q, want it to start with %q", m, want)
		}
		return nil
	})
	sc.Step(`^the screen leads with today's bookings, naming "([^"]*)"$`, func(title string) error {
		m := trTodayRe.FindStringSubmatch(w.page)
		if m == nil {
			return fmt.Errorf("the Traveller screen carries no bookings section")
		}
		if !strings.Contains(trText(m[1]), title) {
			return fmt.Errorf("today's bookings do not name %q: %s", title, trText(m[1]))
		}
		hud := strings.Index(w.page, `id="hud"`)
		first := regexp.MustCompile(`(?s)id="hud"[^>]*>\s*<(section|header|nav)\b[^>]*class="([^"]*)"`).FindStringSubmatch(w.page[hud-20:])
		if first == nil || first[2] != "hud-today" {
			return fmt.Errorf("the driver screen does not lead with today's bookings: first block %v", first)
		}
		return nil
	})
	sc.Step(`^today's bookings come before the stop row$`, func() error {
		b, s := strings.Index(w.page, `class="hud-today"`), strings.Index(w.page, `class="stop-row"`)
		if b < 0 || s < 0 || b > s {
			return fmt.Errorf("bookings at %d, stop row at %d", b, s)
		}
		return nil
	})
	sc.Step(`^the stop row carries Check in and Post a photo$`, func() error {
		for _, id := range []string{`id="stop-checkin"`, `id="stop-post"`} {
			if !strings.Contains(w.page, id) {
				return fmt.Errorf("the stop row lacks %s", id)
			}
		}
		return nil
	})
	sc.Step(`^the screen carries the clocks-change strip, the ETA and the music card$`, func() error {
		for _, id := range []string{`id="hud-cross"`, `id="hud-eta"`, `id="rt-card"`} {
			if !strings.Contains(w.page, id) {
				return fmt.Errorf("the Traveller screen lost %s", id)
			}
		}
		return nil
	})
	sc.Step(`^the screen carries no Navigate, no maps-app choice and no miles done or left$`, func() error {
		for _, id := range []string{`id="stop-navigate"`, `class="stop-maps"`, `id="hud-done"`, `id="hud-left"`, `id="hud-via"`} {
			if strings.Contains(w.page, id) {
				return fmt.Errorf("the Traveller screen still carries %s", id)
			}
		}
		return nil
	})
	sc.Step(`^the screen carries Navigate, the maps-app choice and the miles done and left$`, func() error {
		for _, id := range []string{`id="stop-navigate"`, `class="stop-maps"`, `id="hud-done"`, `id="hud-left"`} {
			if !strings.Contains(w.page, id) {
				return fmt.Errorf("the road trip's driver screen lost %s", id)
			}
		}
		return nil
	})
	sc.Step(`^the screen carries no miles-ahead line$`, func() error {
		if strings.Contains(w.page, `id="hud-nextmi"`) {
			return fmt.Errorf("the Traveller screen still carries the miles-ahead line")
		}
		return nil
	})
	sc.Step(`^the screen carries the miles-ahead line$`, func() error {
		if !strings.Contains(w.page, `id="hud-nextmi"`) {
			return fmt.Errorf("the road trip's driver screen lost the miles-ahead line")
		}
		return nil
	})
	sc.Step(`^the music card is titled "([^"]*)"$`, func(want string) error {
		m := trCardRe.FindStringSubmatch(w.page)
		if m == nil {
			return fmt.Errorf("the screen carries no music card")
		}
		if got := trText(m[1]); got != want {
			return fmt.Errorf("the music card is titled %q, want %q", got, want)
		}
		return nil
	})
	sc.Step(`^the screen carries no bookings section$`, func() error {
		if strings.Contains(w.page, `class="hud-today"`) {
			return fmt.Errorf("a road trip's driver screen carries the bookings section")
		}
		return nil
	})
	road := func() (string, error) {
		m := trRoadRe.FindStringSubmatch(w.page)
		if m == nil {
			return "", fmt.Errorf("the screen has no road section")
		}
		return m[1], nil
	}
	sc.Step(`^the centre of the screen reads "([^"]*)" and "([^"]*)"$`, func(k, place string) error {
		r, err := road()
		if err != nil {
			return err
		}
		gk := trText(regexp.MustCompile(`(?s)<p class="hud-k" id="hud-k">(.*?)</p>`).FindStringSubmatch(r + `<p class="hud-k" id="hud-k"></p>`)[1])
		gn := trText(regexp.MustCompile(`(?s)<p class="hud-next" id="hud-next">(.*?)</p>`).FindStringSubmatch(r + `<p class="hud-next" id="hud-next"></p>`)[1])
		if gk != k || gn != place {
			return fmt.Errorf("the centre reads %q then %q, want %q then %q", gk, gn, k, place)
		}
		return nil
	})
	sc.Step(`^the centre of the screen does not read "([^"]*)"$`, func(not string) error {
		r, err := road()
		if err != nil {
			return err
		}
		if strings.Contains(trText(r), not) {
			return fmt.Errorf("the centre still reads %q", not)
		}
		return nil
	})
	sc.Step(`^the live screen's centre text for that stay reads "([^"]*)" and "([^"]*)"$`, func(k, place string) error {
		// hud.js repaints the centre from /driver/hud.json every refresh: the
		// same words must come out of its pure centreText for the live answer.
		h, _, err := w.app.hudData("fly-test", w.app.todayNow(), nil, nil, false, nil)
		if err != nil {
			return err
		}
		js := fmt.Sprintf(`const vm=require('vm'),fs=require('fs');const mod={exports:{}};
vm.runInNewContext(fs.readFileSync('static/js/hud.js','utf8'),{module:mod,document:{getElementById:()=>null,addEventListener(){}},window:{addEventListener(){}},navigator:{}});
const c=mod.exports.centreText({stay:%v,drive_started:%v,has_next:%v,tonight_name:%q,next_name:%q});
process.stdout.write(c.k+'\n'+c.next);`, h.Stay, h.DriveStarted, h.HasNext, h.TonightName, h.NextName)
		out, err := exec.Command("node", "-e", js).CombinedOutput()
		if err != nil {
			return fmt.Errorf("node: %v: %s", err, out)
		}
		got := strings.SplitN(string(out), "\n", 2)
		if len(got) != 2 || got[0] != k || got[1] != place {
			return fmt.Errorf("hud.js paints the centre %q, want %q then %q", got, k, place)
		}
		return nil
	})
}
