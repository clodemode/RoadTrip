package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/cucumber/godog"
)

// Steps for features/waypoints_are_shown.feature. They share the routing world
// (the invented routing fixture, pushed over HTTP, the push token as the
// trip-keeper) and the Ride page the Waze feature reads.

var (
	cpSectionRe   = regexp.MustCompile(`(?s)<section class="checkpoints">.*?</section>`)
	rideScriptRe  = regexp.MustCompile(`window\.RIDE = (.*);</script>`)
	hudWaysRe     = regexp.MustCompile(`(?s)<ol class="hud-ways"[^>]*>(.*?)</ol>`)
	hudWayNameRe  = regexp.MustCompile(`<li class="(?:passed|ahead)">Waypoint (.*?) &middot;`)
	hudViaRe      = regexp.MustCompile(`<p class="hud-s" id="hud-via"([^>]*)>Navigate goes to <b id="hud-via-name">([^<]*)</b> first</p>`)
	waypointRowRe = regexp.MustCompile(`(?s)<li class="cp waypoint[^"]*" data-waypoint="([^"]*)".*?</li>`)
)

type waypointsWorld struct {
	w      *routingWorld
	p      *wazePassedWorld
	ride   string // a visitor's Ride page, when one was read
	driver string // the driver screen
	plan   string // the Plan page
	pj     string // /plan.json
}

func (x *waypointsWorld) ridePage() string {
	if x.ride != "" {
		return x.ride
	}
	return x.p.page
}

func (x *waypointsWorld) get(target, token string) (string, error) {
	rec := send(x.w.t, x.w.app, "GET", target, token, "", nil)
	if rec.Code != http.StatusOK {
		return "", fmt.Errorf("%s answered %d", target, rec.Code)
	}
	return rec.Body.String(), nil
}

func splitNames(s string) []string {
	var out []string
	for _, n := range strings.Split(s, ",") {
		out = append(out, strings.TrimSpace(n))
	}
	return out
}

func sameNames(got, want []string) error {
	if strings.Join(got, "|") != strings.Join(want, "|") {
		return fmt.Errorf("got %q, want %q", got, want)
	}
	return nil
}

func registerWaypointsShownSteps(sc *godog.ScenarioContext, rw *routingWorld, pw *wazePassedWorld) {
	x := &waypointsWorld{w: rw, p: pw}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*x = waypointsWorld{w: rw, p: pw}
		return ctx, nil
	})

	sc.Step(`^the Ride page (?:still )?lists the waypoint "([^"]*)" between "([^"]*)" and "([^"]*)"$`, func(wp, a, b string) error {
		sec := cpSectionRe.FindString(x.ridePage())
		if sec == "" {
			return fmt.Errorf("the Ride page has no stop list")
		}
		ia := strings.Index(sec, `class="cp-name">`+a+`<`)
		iw := strings.Index(sec, `data-waypoint="`+wp+`"`)
		ib := strings.Index(sec, `class="cp-name">`+b+`<`)
		if ia < 0 || iw < 0 || ib < 0 || !(ia < iw && iw < ib) {
			return fmt.Errorf("the stop list does not put waypoint %q between %q and %q (at %d, %d, %d)", wp, a, b, ia, iw, ib)
		}
		return nil
	})
	sc.Step(`^the Ride page says the waypoint "([^"]*)" is (ahead|passed)$`, func(wp, state string) error {
		for _, m := range waypointRowRe.FindAllStringSubmatch(cpSectionRe.FindString(x.ridePage()), -1) {
			if m[1] != wp {
				continue
			}
			want := map[string]string{"ahead": "Ahead", "passed": "Passed"}[state]
			if !strings.Contains(m[0], `waypoint-state">`+want+`<`) {
				return fmt.Errorf("the waypoint %q row does not say %s: %s", wp, want, m[0])
			}
			return nil
		}
		return fmt.Errorf("the Ride page lists no waypoint %q", wp)
	})
	sc.Step(`^no waypoint on the Ride page offers a check-in$`, func() error {
		rows := waypointRowRe.FindAllString(cpSectionRe.FindString(x.ridePage()), -1)
		if len(rows) == 0 {
			return fmt.Errorf("the Ride page lists no waypoint")
		}
		for _, r := range rows {
			if strings.Contains(r, "Check in") || strings.Contains(r, "/driver/post") || strings.Contains(r, "/arrive") {
				return fmt.Errorf("a waypoint row offers a check-in: %s", r)
			}
		}
		return nil
	})
	sc.Step(`^the Ride page says Navigate goes to "([^"]*)" first$`, func(wp string) error {
		if sec := dayEndRe.FindString(x.ridePage()); !strings.Contains(sec, "Navigate goes to "+wp+" first") {
			return fmt.Errorf("the Day's end card does not say Navigate goes to %q first", wp)
		}
		return nil
	})
	rideMap := func() (mapJS, error) {
		var m mapJS
		sm := rideScriptRe.FindStringSubmatch(x.ridePage())
		if sm == nil {
			return m, fmt.Errorf("no window.RIDE on the Ride page")
		}
		return m, json.Unmarshal([]byte(sm[1]), &m)
	}
	sc.Step(`^the Ride map carries the waypoints "([^"]*)"$`, func(names string) error {
		m, err := rideMap()
		if err != nil {
			return err
		}
		var got []string
		for _, w := range m.Waypoints {
			got = append(got, w.Name)
		}
		return sameNames(got, splitNames(names))
	})
	sc.Step(`^no waypoint is among the Ride map's stops$`, func() error {
		m, err := rideMap()
		if err != nil {
			return err
		}
		for _, c := range m.Checkpoints {
			for _, w := range m.Waypoints {
				if c.Name == w.Name {
					return fmt.Errorf("the waypoint %q is drawn as a stop", w.Name)
				}
			}
		}
		return nil
	})

	sc.Step(`^the trip-keeper opens the driver screen on the routing trip$`, func() (err error) {
		x.driver, err = x.get("/driver", testToken)
		return err
	})
	sc.Step(`^the driver screen lists the waypoints "([^"]*)" in order$`, func(names string) error {
		ol := hudWaysRe.FindStringSubmatch(x.driver)
		if ol == nil {
			return fmt.Errorf("the driver screen has no waypoint list")
		}
		if strings.Contains(hudWaysRe.FindString(x.driver), " hidden>") {
			return fmt.Errorf("the driver screen's waypoint list is hidden")
		}
		var got []string
		for _, m := range hudWayNameRe.FindAllStringSubmatch(ol[1], -1) {
			got = append(got, m[1])
		}
		return sameNames(got, splitNames(names))
	})
	sc.Step(`^the driver screen says Navigate goes to "([^"]*)" first$`, func(wp string) error {
		m := hudViaRe.FindStringSubmatch(x.driver)
		if m == nil || m[2] != wp || strings.Contains(m[1], "hidden") {
			return fmt.Errorf("the driver screen does not say Navigate goes to %q first (%q)", wp, m)
		}
		return nil
	})
	sc.Step(`^the driver screen's live answer says "([^"]*)" is passed and "([^"]*)" is ahead$`, func(passed, ahead string) error {
		body, err := x.get(fmt.Sprintf("/driver/hud.json?lat=%v&lng=%v", rw.fix[0], rw.fix[1]), testToken)
		if err != nil {
			return err
		}
		var h hudView
		if err := json.Unmarshal([]byte(body), &h); err != nil {
			return err
		}
		state := map[string]bool{}
		seen := map[string]bool{}
		for _, w := range h.Waypoints {
			state[w.Name], seen[w.Name] = w.Passed, true
		}
		if !seen[passed] || !state[passed] {
			return fmt.Errorf("%q is not said to be passed: %+v", passed, h.Waypoints)
		}
		if !seen[ahead] || state[ahead] {
			return fmt.Errorf("%q is not said to be ahead: %+v", ahead, h.Waypoints)
		}
		return nil
	})

	sc.Step(`^a visitor reads /plan\.json$`, func() (err error) {
		x.pj, err = x.get("/plan.json", "")
		return err
	})
	sc.Step(`^a visitor reads /plan\.json for the valley road$`, func() (err error) {
		x.pj, err = x.get("/plan.json?opt-day1=valley", "")
		return err
	})
	planDays := func() ([]planDay, error) {
		var out struct {
			Plan planSummary `json:"plan"`
		}
		err := json.Unmarshal([]byte(x.pj), &out)
		return out.Plan.Days, err
	}
	dayWays := func(n int) ([]string, error) {
		days, err := planDays()
		if err != nil {
			return nil, err
		}
		for _, d := range days {
			if d.Day == n {
				if d.Waypoints == nil {
					return nil, fmt.Errorf("day %d carries no waypoints list", n)
				}
				var got []string
				for _, w := range d.Waypoints {
					got = append(got, w.Name)
				}
				return got, nil
			}
		}
		return nil, fmt.Errorf("the plan has no day %d", n)
	}
	sc.Step(`^day (\d+) of the plan lists the waypoints "([^"]*)"$`, func(n int, names string) error {
		got, err := dayWays(n)
		if err != nil {
			return err
		}
		return sameNames(got, splitNames(names))
	})
	sc.Step(`^day (\d+) of the plan lists no waypoint$`, func(n int) error {
		got, err := dayWays(n)
		if err != nil {
			return err
		}
		if len(got) != 0 {
			return fmt.Errorf("day %d lists %q", n, got)
		}
		return nil
	})
	sc.Step(`^the Plan page gives its map the waypoints "([^"]*)"$`, func(names string) error {
		page, err := x.get("/plan", "")
		if err != nil {
			return err
		}
		m := planScriptRE.FindStringSubmatch(page)
		if m == nil {
			return fmt.Errorf("no window.PLAN on the Plan page")
		}
		var plan struct {
			Doc planDoc `json:"doc"`
		}
		if err := json.Unmarshal([]byte(m[1]), &plan); err != nil {
			return err
		}
		var got []string
		for _, w := range plan.Doc.Waypoints {
			got = append(got, w.Name)
		}
		return sameNames(got, splitNames(names))
	})

	// A point kept from before a stop was made private: written straight to
	// the store, as no add path would take it now. Invented, like the rest.
	sc.Step(`^a waypoint "([^"]*)" is held beside the private start$`, func(name string) error {
		for _, l := range mustLegs(rw.t, rw.app, rw.slug) {
			if l.Slug == "day-1-ridge" {
				_, err := rw.app.store.db.Exec(`INSERT INTO routing_points (leg_id,after_ord,name,lat,lng,source) VALUES (?,?,?,?,?,?)`,
					l.ID, 1, name, 40.125, -100.433, routingFromRoad)
				return err
			}
		}
		return fmt.Errorf("no day-1-ridge leg")
	})
	sc.Step(`^a signed-out visitor reads the Ride page, the Plan page and /plan\.json$`, func() (err error) {
		if x.ride, err = x.get("/", ""); err != nil {
			return err
		}
		if x.plan, err = x.get("/plan", ""); err != nil {
			return err
		}
		x.pj, err = x.get("/plan.json", "")
		return err
	})
	sc.Step(`^none of them names "([^"]*)"$`, func(name string) error {
		for what, body := range map[string]string{"Ride page": x.ride, "Plan page": x.plan, "/plan.json": x.pj} {
			if body == "" {
				return fmt.Errorf("the %s was not read", what)
			}
			if strings.Contains(body, name) {
				return fmt.Errorf("the %s names %q", what, name)
			}
		}
		return nil
	})
	sc.Step(`^none of them carries a coordinate of "Door Lane"$`, func() error {
		for what, body := range map[string]string{"Ride page": x.ride, "Plan page": x.plan, "/plan.json": x.pj} {
			for _, s := range []string{"40.125", "100.433"} {
				if strings.Contains(body, s) {
					return fmt.Errorf("the %s carries %q", what, s)
				}
			}
		}
		return nil
	})
}
