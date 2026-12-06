package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

// changeWorld is change_api.feature's own state. It shares the audit world
// (the app, kris's cookie, the last answer, "the site answers") and the
// token world (each client's forged secret).
type changeWorld struct {
	hash   string         // the plan hash last answered
	args   map[string]any // the arguments last planned
	op     string
	answer map[string]any
	screen string
}

// changeStops are the stops each invented trip has, in order, by the name the
// feature calls them.
var changeStops = map[string][]string{
	"isle-2026-01": {"airport A", "airport B", "resort C"},
	"loop-2027-02": {"P", "Q", "R"},
}

// changePrivateAddress is an invented address kept in the private overlay for
// stop P: trip.read must never carry it.
const changePrivateAddress = "12 Invented Lane"

func changeStopNumber(trip, name string) (int, error) {
	for i, n := range changeStops[trip] {
		if n == name {
			return i + 1, nil
		}
	}
	return 0, fmt.Errorf("trip %s has no stop %q", trip, name)
}

// islandTripDoc is an invented Island Trip: a flight from airport A to
// airport B, then a transfer to resort C.
func islandTripDoc(slug, start string) []byte {
	pt := func(order, leg int, name, tz string, c []float64, terminal bool) map[string]any {
		return map[string]any{"type": "Feature", "geometry": map[string]any{"type": "Point", "coordinates": c},
			"properties": map[string]any{"kind": "checkpoint", "order": order, "leg": leg, "name": name, "tz": tz, "nav": "point", "is_terminal": terminal}}
	}
	a, b, c := []float64{-97.0, 30.0}, []float64{-81.0, 35.0}, []float64{-80.5, 34.6}
	doc, _ := json.Marshal(map[string]any{"type": "FeatureCollection", "synthetic": true, "avg_mph": 40,
		"ride": map[string]any{"slug": slug, "name": "Isle Hop", "start_date": start, "mode": "FLY"},
		"features": []any{
			map[string]any{"type": "Feature", "geometry": map[string]any{"type": "LineString", "coordinates": [][]float64{a, b}},
				"properties": map[string]any{"leg": 1, "day": 1, "name": "A to B", "travel": "flight", "est_hours": 2.5}},
			map[string]any{"type": "Feature", "geometry": map[string]any{"type": "LineString", "coordinates": [][]float64{b, c}},
				"properties": map[string]any{"leg": 2, "day": 1, "name": "B to C", "travel": "transfer", "est_hours": 1}},
			pt(1, 1, "airport A", "America/Chicago", a, false),
			pt(2, 1, "airport B", "America/New_York", b, true),
			pt(3, 2, "resort C", "America/New_York", c, true),
		}})
	return doc
}

// loopTripDoc is an invented CAR trip with stops P, Q and R on one day.
func loopTripDoc(slug, start string) []byte {
	line := [][]float64{{-101.0, 35.0}, {-101.0, 35.3}, {-101.0, 35.6}}
	stop := func(ord int, nm string, c []float64) map[string]any {
		return map[string]any{"type": "Feature", "geometry": map[string]any{"type": "Point", "coordinates": c},
			"properties": map[string]any{"kind": "checkpoint", "nav": "point", "leg": 1, "order": ord, "name": nm, "precision": "approx",
				"is_terminal": ord == 3, "tz": "America/Chicago"}}
	}
	doc, _ := json.Marshal(map[string]any{"type": "FeatureCollection", "synthetic": true, "avg_mph": 60,
		"ride": map[string]any{"slug": slug, "name": "Loop Run", "start_date": start, "mode": "CAR"},
		"features": []any{
			map[string]any{"type": "Feature", "geometry": map[string]any{"type": "LineString", "coordinates": line},
				"properties": map[string]any{"leg": 1, "day": 1, "slug": "d1-" + slug, "name": "Loop day one", "est_miles": 40.0, "mode": "CAR", "kind": "PLANNED"}},
			stop(1, "P", line[0]), stop(2, "Q", line[1]), stop(3, "R", line[2])}})
	return doc
}

func initChangeAPIScenarios(t *testing.T, sc *godog.ScenarioContext, w *auditWorld, tw *tokenWorld) {
	cw := &changeWorld{}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*cw = changeWorld{}
		return ctx, nil
	})

	// call sends a JSON body to the change API as a client (by label) or, with
	// label "kris", as kris's browser session.
	call := func(label, method, target string, body any) *httptest.ResponseRecorder {
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		if label == "kris" {
			req := httptest.NewRequest(method, target, bytes.NewReader(raw))
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(w.users["kris"])
			rec := httptest.NewRecorder()
			w.app.routes().ServeHTTP(rec, req)
			return rec
		}
		return send(t, w.app, method, target, tw.secrets[label], "application/json", raw)
	}
	keep := func(rec *httptest.ResponseRecorder) {
		w.rec = rec
		cw.answer = nil
		_ = json.Unmarshal(rec.Body.Bytes(), &cw.answer)
		if h, ok := cw.answer["plan_hash"].(string); ok {
			cw.hash = h
		}
	}
	plan := func(label, op string, args map[string]any) {
		cw.op, cw.args = op, args
		keep(call(label, "POST", changeAPIPrefix+"/ops/"+op+"/plan", map[string]any{"args": args}))
	}
	apply := func(label, hash string) {
		body := map[string]any{"args": cw.args}
		if hash != "" {
			body["plan_hash"] = hash
		}
		keep(call(label, "POST", changeAPIPrefix+"/ops/"+cw.op+"/apply", body))
	}
	stop := func(trip, name string) (*Checkpoint, error) {
		n, err := changeStopNumber(trip, name)
		if err != nil {
			return nil, err
		}
		legs, err := w.app.store.Legs(trip)
		if err != nil {
			return nil, err
		}
		cps := rideCheckpoints(legs)
		if n > len(cps) {
			return nil, fmt.Errorf("trip %s has %d stops", trip, len(cps))
		}
		return &cps[n-1], nil
	}
	clock := func(cp *Checkpoint) string {
		at, err := time.Parse(time.RFC3339, cp.ArrivedAt)
		if err != nil {
			return ""
		}
		return at.In(loadLoc(cp.TZ)).Format("15:04")
	}
	planned := func() error {
		if w.rec.Code != http.StatusOK || cw.hash == "" {
			return fmt.Errorf("the plan answered %d: %s", w.rec.Code, firstLine(w.rec.Body.String()))
		}
		return nil
	}
	auditBy := func(caller string) []changeAuditRow {
		rows, _ := w.app.store.changeAudit()
		var out []changeAuditRow
		for _, r := range rows {
			if r.Caller == caller {
				out = append(out, r)
			}
		}
		return out
	}
	lastApplySnapshot := func() (changeRowsView, error) {
		var v changeRowsView
		id, ok := cw.answer["snapshot_id"].(float64)
		if !ok {
			return v, fmt.Errorf("the apply named no snapshot: %v", cw.answer)
		}
		snap, err := w.app.store.changeSnapshotGet(int64(id))
		if err != nil {
			return v, err
		}
		return v, json.Unmarshal(snap.Before, &v)
	}

	sc.Step(`^a site with an admin kris$`, func() error {
		w.app = tokenApp(t, testToken)
		if err := w.app.auth.LoadTokens(w.app.dataDir); err != nil {
			return err
		}
		w.users["kris"] = asUser(t, w.app, "kris", roleAdmin)
		return nil
	})
	sc.Step(`^an Island Trip "([^"]*)" from airport A by flight to airport B, then a transfer to resort C$`, func(slug string) error {
		r := send(t, w.app, "POST", "/driver/trip", testToken, "application/geo+json", islandTripDoc(slug, "2026-01-10"))
		if r.Code != http.StatusOK {
			return fmt.Errorf("push %s answered %d: %s", slug, r.Code, firstLine(r.Body.String()))
		}
		return nil
	})
	sc.Step(`^a CAR trip "([^"]*)" with stops P, Q and R$`, func(slug string) error {
		r := send(t, w.app, "POST", "/driver/trip", testToken, "application/geo+json", loopTripDoc(slug, "2027-02-01"))
		if r.Code != http.StatusOK {
			return fmt.Errorf("push %s answered %d: %s", slug, r.Code, firstLine(r.Body.String()))
		}
		pd, err := loadPrivate(w.app.dataDir)
		if err != nil {
			return err
		}
		pd.setRide(slug, w.app.rideSlug, map[string]privateCheckpoint{"1": {Address: changePrivateAddress, Notes: "invented host note"}})
		return savePrivate(w.app.dataDir, pd)
	})
	sc.Step(`^"([^"]*)" is the ride the site shows$`, func(slug string) error {
		return w.app.store.SetMeta(metaActiveRide, slug)
	})
	register := func(label, scope, ride string) error {
		tw.secrets[label] = forgeSecret(t)
		form := url.Values{"label": {label}, "hash": {tokenHash(tw.secrets[label])}, "scope": {scope}}
		if ride != "" {
			form.Set("ride", ride)
		}
		r := doAs(t, w.app, w.users["kris"], "POST", "/driver/tokens", form)
		if r.Code != http.StatusFound {
			return fmt.Errorf("registering %s answered %d: %s", label, r.Code, firstLine(r.Body.String()))
		}
		return nil
	}
	sc.Step(`^kris has registered client "([^"]*)" with scope "([^"]*)"$`, func(label, scope string) error {
		return register(label, scope, "")
	})
	sc.Step(`^kris has registered client "([^"]*)" with scope "([^"]*)" bound to "([^"]*)"$`, register)

	sc.Step(`^"([^"]*)" lists the change ops$`, func(label string) {
		keep(call(label, "GET", changeAPIPrefix+"/ops", nil))
	})
	sc.Step(`^the list holds "([^"]*)", "([^"]*)" and "([^"]*)"$`, func(a, b, c string) error {
		if w.rec.Code != http.StatusOK {
			return fmt.Errorf("the list answered %d: %s", w.rec.Code, firstLine(w.rec.Body.String()))
		}
		for _, name := range []string{a, b, c} {
			if !strings.Contains(w.rec.Body.String(), `"name": "`+name+`"`) {
				return fmt.Errorf("the list does not hold %s", name)
			}
		}
		return nil
	})
	sc.Step(`^each op names its arguments and whether it writes$`, func() error {
		var doc struct {
			Ops []struct {
				Name   string            `json:"name"`
				Args   []json.RawMessage `json:"args"`
				Writes *bool             `json:"writes"`
			} `json:"ops"`
		}
		if err := json.Unmarshal(w.rec.Body.Bytes(), &doc); err != nil {
			return err
		}
		for _, op := range doc.Ops {
			if len(op.Args) == 0 || op.Writes == nil {
				return fmt.Errorf("op %s names no arguments or does not say whether it writes", op.Name)
			}
			if wantWrites := op.Name != "trip.read" && op.Name != "trip.list"; *op.Writes != wantWrites {
				return fmt.Errorf("op %s says writes=%v", op.Name, *op.Writes)
			}
		}
		return nil
	})

	sc.Step(`^"([^"]*)" reads trip "([^"]*)"$`, func(label, trip string) {
		plan(label, "trip.read", map[string]any{"trip": trip})
	})
	sc.Step(`^the answer names stops P, Q and R in order and the state "([^"]*)"$`, func(state string) error {
		if err := planned(); err != nil {
			return err
		}
		var doc struct {
			Before tripRead `json:"before"`
		}
		if err := json.Unmarshal(w.rec.Body.Bytes(), &doc); err != nil {
			return err
		}
		var names []string
		for _, d := range doc.Before.Days {
			for _, s := range d.Stops {
				names = append(names, s.Name)
			}
		}
		if strings.Join(names, ",") != "P,Q,R" {
			return fmt.Errorf("the stops are %v", names)
		}
		if doc.Before.State != state {
			return fmt.Errorf("the state is %q, want %q", doc.Before.State, state)
		}
		return nil
	})
	sc.Step(`^no private address is in the answer$`, func() error {
		body := w.rec.Body.String()
		if strings.Contains(body, changePrivateAddress) || strings.Contains(body, "invented host note") {
			return fmt.Errorf("the answer carries the private overlay")
		}
		return nil
	})

	departArgs := func(trip, at string) map[string]any { return map[string]any{"trip": trip, "at": at} }
	sc.Step(`^"([^"]*)" plans "trip\.depart" on "([^"]*)" at "([^"]*)"$`, func(label, trip, at string) {
		plan(label, "trip.depart", departArgs(trip, at))
	})
	sc.Step(`^"([^"]*)" has planned "trip\.depart" on "([^"]*)" at "([^"]*)"$`, func(label, trip, at string) error {
		plan(label, "trip.depart", departArgs(trip, at))
		return planned()
	})
	arriveArgs := func(trip, name, at string) (map[string]any, error) {
		n, err := changeStopNumber(trip, name)
		if err != nil {
			return nil, err
		}
		return map[string]any{"trip": trip, "stop": n, "at": at}, nil
	}
	sc.Step(`^"([^"]*)" has planned "stop\.arrive" at (airport B|stop P) on "([^"]*)" at "([^"]*)"$`, func(label, name, trip, at string) error {
		args, err := arriveArgs(trip, strings.TrimPrefix(name, "stop "), at)
		if err != nil {
			return err
		}
		plan(label, "stop.arrive", args)
		return planned()
	})
	sc.Step(`^"([^"]*)" plans "stop\.arrive" at (airport B|stop P) on "([^"]*)" at "([^"]*)"$`, func(label, name, trip, at string) error {
		args, err := arriveArgs(trip, strings.TrimPrefix(name, "stop "), at)
		if err != nil {
			return err
		}
		plan(label, "stop.arrive", args)
		return nil
	})
	sc.Step(`^"([^"]*)" has planned "stop\.arrive" at airport B on "([^"]*)" with clear$`, func(label, trip string) error {
		n, err := changeStopNumber(trip, "airport B")
		if err != nil {
			return err
		}
		plan(label, "stop.arrive", map[string]any{"trip": trip, "stop": n, "clear": true})
		return planned()
	})
	sc.Step(`^the answer has a plan hash$`, planned)
	sc.Step(`^the summary says "([^"]*)"$`, func(want string) error {
		if got, _ := cw.answer["summary"].(string); got != want {
			return fmt.Errorf("the summary says %q, want %q", got, want)
		}
		return nil
	})
	sc.Step(`^airport A is not departed$`, func() error {
		cp, err := stop("isle-2026-01", "airport A")
		if err != nil {
			return err
		}
		if cp.ArrivedAt != "" {
			return fmt.Errorf("airport A is departed at %s", cp.ArrivedAt)
		}
		return nil
	})
	sc.Step(`^"([^"]*)" applies it with that plan hash$`, func(label string) { apply(label, cw.hash) })
	sc.Step(`^"([^"]*)" applies "trip\.depart" on "([^"]*)" with no plan hash$`, func(label, trip string) {
		cw.op, cw.args = "trip.depart", map[string]any{"trip": trip}
		apply(label, "")
	})
	sc.Step(`^airport A is departed at (\d\d:\d\d) in (\S+)$`, func(hm, tz string) error {
		cp, err := stop("isle-2026-01", "airport A")
		if err != nil {
			return err
		}
		if cp.TZ != tz || clock(cp) != hm {
			return fmt.Errorf("airport A reads %q in %s (answer %d: %s)", cp.ArrivedAt, cp.TZ, w.rec.Code, firstLine(w.rec.Body.String()))
		}
		return nil
	})
	sc.Step(`^the audit holds a plan row and an apply row by "([^"]*)" for "([^"]*)"$`, func(caller, op string) error {
		var plans, applies int
		for _, r := range auditBy(caller) {
			if r.Op != op {
				continue
			}
			switch {
			case r.Phase == "plan":
				plans++
			case r.Phase == "apply" && r.Outcome == "applied":
				applies++
			}
		}
		if plans == 0 || applies == 0 {
			return fmt.Errorf("the audit by %s holds %d plan and %d apply rows for %s", caller, plans, applies, op)
		}
		return nil
	})
	sc.Step(`^the audit holds an apply row by "([^"]*)" for "([^"]*)"$`, func(caller, op string) error {
		for _, r := range auditBy(caller) {
			if r.Op == op && r.Phase == "apply" && r.Outcome == "applied" && r.CallerKind == callerUser {
				return nil
			}
		}
		return fmt.Errorf("the audit holds no apply row by %s for %s", caller, op)
	})
	sc.Step(`^the audit holds no row by "([^"]*)"$`, func(caller string) error {
		if rows := auditBy(caller); len(rows) > 0 {
			return fmt.Errorf("the audit holds %d row(s) by %s", len(rows), caller)
		}
		return nil
	})
	sc.Step(`^the apply's snapshot holds airport A with no departure$`, func() error {
		v, err := lastApplySnapshot()
		if err != nil {
			return err
		}
		if len(v.Stops) != 1 || v.Stops[0].Name != "airport A" || v.Stops[0].ArrivedAt != "" {
			return fmt.Errorf("the snapshot holds %+v", v.Stops)
		}
		return nil
	})
	sc.Step(`^the apply's snapshot holds airport B arrived at (\d\d:\d\d)$`, func(hm string) error {
		v, err := lastApplySnapshot()
		if err != nil {
			return err
		}
		if len(v.Stops) != 1 || v.Stops[0].Name != "airport B" || clock(&v.Stops[0]) != hm {
			return fmt.Errorf("the snapshot holds %+v", v.Stops)
		}
		return nil
	})
	sc.Step(`^kris stamps airport B arrived at "([^"]*)" in the browser$`, func(at string) error {
		cp, err := stop("isle-2026-01", "airport B")
		if err != nil {
			return err
		}
		r := doAs(t, w.app, w.users["kris"], "POST", "/driver/checkpoint/"+strconv.FormatInt(cp.ID, 10)+"/arrive", url.Values{"at": {at}})
		if r.Code != http.StatusSeeOther {
			return fmt.Errorf("the browser stamp answered %d: %s", r.Code, firstLine(r.Body.String()))
		}
		return nil
	})
	sc.Step(`^airport B is arrived at "([^"]*)"$`, func(at string) error {
		cp, err := stop("isle-2026-01", "airport B")
		if err != nil {
			return err
		}
		when, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return err
		}
		return w.app.store.SetArrived(cp.ID, when, nil)
	})
	sc.Step(`^the answer is (\d+) and says "([^"]*)"$`, func(code int, says string) error {
		if w.rec.Code != code || !strings.Contains(w.rec.Body.String(), says) {
			return fmt.Errorf("answered %d %s, want %d saying %q", w.rec.Code, firstLine(w.rec.Body.String()), code, says)
		}
		return nil
	})
	sc.Step(`^airport B is arrived at (\d\d:\d\d)$`, func(hm string) error {
		cp, err := stop("isle-2026-01", "airport B")
		if err != nil {
			return err
		}
		if clock(cp) != hm {
			return fmt.Errorf("airport B reads %q", cp.ArrivedAt)
		}
		return nil
	})
	sc.Step(`^airport B is not arrived$`, func() error {
		cp, err := stop("isle-2026-01", "airport B")
		if err != nil {
			return err
		}
		if cp.ArrivedAt != "" {
			return fmt.Errorf("airport B is arrived at %s (answer %d: %s)", cp.ArrivedAt, w.rec.Code, firstLine(w.rec.Body.String()))
		}
		return nil
	})
	// "<client> sending <method> to <path> is the same answer as no token" is
	// bound in backup_capture_steps_test.go, on the same worlds.

	sc.Step(`^kris is signed in to the browser$`, func() {})
	sc.Step(`^kris plans and applies "trip\.depart" on "([^"]*)" at "([^"]*)"$`, func(trip, at string) error {
		plan("kris", "trip.depart", departArgs(trip, at))
		if err := planned(); err != nil {
			return err
		}
		apply("kris", cw.hash)
		if w.rec.Code != http.StatusOK {
			return fmt.Errorf("the apply answered %d: %s", w.rec.Code, firstLine(w.rec.Body.String()))
		}
		return nil
	})
	sc.Step(`^each trip was opened by a Start post and has not left its start$`, func() error {
		for slug := range changeStops {
			if err := w.app.openTrip(slug, time.Now()); err != nil {
				return err
			}
		}
		return nil
	})
	sc.Step(`^kris opens the driver screen on "([^"]*)"$`, func(trip string) error {
		r := doAs(t, w.app, w.users["kris"], "POST", "/driver/ride/mine", url.Values{"ride": {trip}})
		if r.Code != http.StatusOK && r.Code != http.StatusSeeOther {
			return fmt.Errorf("choosing %s answered %d: %s", trip, r.Code, firstLine(r.Body.String()))
		}
		r = doAs(t, w.app, w.users["kris"], "GET", "/driver", nil)
		if r.Code != http.StatusOK {
			return fmt.Errorf("the driver screen answered %d", r.Code)
		}
		cw.screen = r.Body.String()
		return nil
	})
	sc.Step(`^the driver screen offers "([^"]*)" and not "([^"]*)"$`, func(want, not string) error {
		if !strings.Contains(cw.screen, `id="hud-depart">`+want+`<`) {
			return fmt.Errorf("the driver screen does not offer %q", want)
		}
		if strings.Contains(cw.screen, not) {
			return fmt.Errorf("the driver screen says %q", not)
		}
		return nil
	})
}
