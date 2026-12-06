package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

// plannerWorld is trip_planner_ideas.feature's own state. It shares the audit
// world (the app, the cookies, the last answer) and the token world (each
// client's forged secret). Every step drives the site over HTTP: the change
// API with a token or a cookie, /mcp, and the pages.
type plannerWorld struct {
	answer   map[string]any
	op       string
	args     map[string]any
	hash     string
	visitor  string // a visitor's plan page, as kept
	lastList []map[string]any
}

// Invented places: two city centres, never an address.
var (
	plannerVelmora    = []float64{-8.6, 39.2}
	plannerPortAnselm = []float64{13.1, 42.3}
	plannerCastrel    = []float64{14.2, 41.1}
)

func initTripPlannerScenarios(t *testing.T, sc *godog.ScenarioContext, w *auditWorld, tw *tokenWorld) {
	pw := &plannerWorld{}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*pw = plannerWorld{}
		return ctx, nil
	})

	// call sends a JSON body to the change API as a signed-in person (by a
	// cookie the audit world holds) or as a client (by label).
	call := func(who, method, target string, body any) *httptest.ResponseRecorder {
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		if c, ok := w.users[who]; ok {
			req := httptest.NewRequest(method, target, bytes.NewReader(raw))
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(c)
			rec := httptest.NewRecorder()
			w.app.routes().ServeHTTP(rec, req)
			return rec
		}
		return send(t, w.app, method, target, tw.secrets[who], "application/json", raw)
	}
	keep := func(rec *httptest.ResponseRecorder) {
		w.rec = rec
		pw.answer = nil
		_ = json.Unmarshal(rec.Body.Bytes(), &pw.answer)
		if h, ok := pw.answer["plan_hash"].(string); ok {
			pw.hash = h
		}
	}
	plan := func(who, op string, args map[string]any) {
		pw.op, pw.args, pw.hash = op, args, ""
		keep(call(who, "POST", changeAPIPrefix+"/ops/"+op+"/plan", map[string]any{"args": args}))
	}
	apply := func(who string) {
		keep(call(who, "POST", changeAPIPrefix+"/ops/"+pw.op+"/apply", map[string]any{"args": pw.args, "plan_hash": pw.hash}))
	}
	refusals := func() []string {
		var out []string
		raw, _ := pw.answer["refusals"].([]any)
		for _, r := range raw {
			if s, ok := r.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	// do plans op and applies it with the plan's hash, and says why when
	// either does not go through.
	do := func(who, op string, args map[string]any) error {
		plan(who, op, args)
		if w.rec.Code != http.StatusOK || pw.hash == "" {
			return fmt.Errorf("%s plan answered %d: %s", op, w.rec.Code, firstLine(w.rec.Body.String()))
		}
		if rs := refusals(); len(rs) > 0 {
			return fmt.Errorf("%s plan refused: %v", op, rs)
		}
		apply(who)
		if w.rec.Code != http.StatusOK {
			return fmt.Errorf("%s apply answered %d: %s", op, w.rec.Code, firstLine(w.rec.Body.String()))
		}
		return nil
	}
	// read is trip.read's answer as kris's client sees it.
	read := func(trip string) (map[string]any, error) {
		rec := call("planner", "POST", changeAPIPrefix+"/ops/trip.read/plan", map[string]any{"args": map[string]any{"trip": trip}})
		if rec.Code != http.StatusOK {
			return nil, fmt.Errorf("trip.read %s answered %d: %s", trip, rec.Code, firstLine(rec.Body.String()))
		}
		var doc struct {
			Before map[string]any `json:"before"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			return nil, err
		}
		return doc.Before, nil
	}
	list := func(m map[string]any, key string) []map[string]any {
		raw, _ := m[key].([]any)
		var out []map[string]any
		for _, r := range raw {
			if x, ok := r.(map[string]any); ok {
				out = append(out, x)
			}
		}
		return out
	}
	// ideas is every idea trip.read answers, with the date it is listed under.
	ideas := func(trip string) ([]map[string]any, error) {
		doc, err := read(trip)
		if err != nil {
			return nil, err
		}
		var out []map[string]any
		for _, day := range list(doc, "ideas") {
			for _, i := range list(day, "ideas") {
				i["listed_on"] = day["date"]
				out = append(out, i)
			}
		}
		return out, nil
	}
	idea := func(trip, title string) (map[string]any, error) {
		all, err := ideas(trip)
		if err != nil {
			return nil, err
		}
		for _, i := range all {
			if i["title"] == title {
				return i, nil
			}
		}
		return nil, fmt.Errorf("trip %s has no idea %q", trip, title)
	}
	ideaID := func(title string) (float64, error) {
		i, err := idea("tour-2031-05", title)
		if err != nil {
			for _, trip := range []string{"show-2026-01"} {
				if j, e := idea(trip, title); e == nil {
					return j["id"].(float64), nil
				}
			}
			return 0, err
		}
		return i["id"].(float64), nil
	}
	tripOfIdea := func(title string) string {
		if _, err := idea("tour-2031-05", title); err == nil {
			return "tour-2031-05"
		}
		return "show-2026-01"
	}
	page := func(cookie *http.Cookie) string {
		return doAs(t, w.app, cookie, "GET", "/plan", nil).Body.String()
	}
	createArgs := func(slug, title string) map[string]any {
		return map[string]any{"trip": slug, "title": title, "mode": "FLY", "start_date": "2031-05-10", "end_date": "2031-05-24",
			"origin": "Velmora", "origin_lat": plannerVelmora[1], "origin_lng": plannerVelmora[0], "origin_tz": "Europe/Lisbon",
			"destination": "Port Anselm", "destination_lat": plannerPortAnselm[1], "destination_lng": plannerPortAnselm[0],
			"destination_tz": "Europe/Rome"}
	}
	hotelArgs := func(trip, title string, amount int) map[string]any {
		return map[string]any{"trip": trip, "kind": "lodging", "title": title, "place": "Port Anselm", "date": "2031-05-10",
			"end_date": "2031-05-13", "tz": "Europe/Rome", "amount_minor": amount, "currency": "EUR",
			"link": "https://example.com/stay/" + strings.ReplaceAll(strings.ToLower(title), " ", "-"), "provider": "Invented Stays"}
	}

	sc.Step(`^a public trip "([^"]*)" under way, which is the ride the site shows$`, func(slug string) error {
		r := send(t, w.app, "POST", "/driver/trip", testToken, "application/geo+json", loopTripDoc(slug, "2026-01-10"))
		if r.Code != http.StatusOK {
			return fmt.Errorf("push %s answered %d: %s", slug, r.Code, firstLine(r.Body.String()))
		}
		return w.app.store.SetMeta(metaActiveRide, slug)
	})
	sc.Step(`^"([^"]*)" creates the planning trip "([^"]*)" "([^"]*)" flying from Velmora to Port Anselm, 2031-05-10 to 2031-05-24$`, func(who, slug, title string) error {
		return do(who, "trip.create", createArgs(slug, title))
	})
	sc.Step(`^the planning trip "([^"]*)" exists$`, func(slug string) error {
		return do("planner", "trip.create", createArgs(slug, "Velmora and the coast"))
	})
	sc.Step(`^the planning trip "([^"]*)" with hotel ideas "([^"]*)" and "([^"]*)"$`, func(slug, a, b string) error {
		if err := do("planner", "trip.create", createArgs(slug, "Velmora and the coast")); err != nil {
			return err
		}
		if err := do("planner", "idea.add", hotelArgs(slug, a, 60000)); err != nil {
			return err
		}
		return do("planner", "idea.add", hotelArgs(slug, b, 72000))
	})
	sc.Step(`^trip "([^"]*)" is private and in planning$`, func(slug string) error {
		doc, err := read(slug)
		if err != nil {
			return err
		}
		if doc["state"] != "planning" || doc["visibility"] != "private" {
			return fmt.Errorf("trip %s is %v and %v", slug, doc["state"], doc["visibility"])
		}
		return nil
	})
	sc.Step(`^kris is assigned to trip "([^"]*)" and owns it$`, func(slug string) error {
		u, ok := w.app.auth.users.get("kris")
		if !ok {
			return fmt.Errorf("no user kris")
		}
		found := false
		for _, r := range u.Rides {
			found = found || r == slug
		}
		owner, _ := w.app.store.Meta(rideOwnerKey(slug))
		if !found || owner != "kris" {
			return fmt.Errorf("kris rides %v and the owner is %q", u.Rides, owner)
		}
		return nil
	})
	sc.Step(`^the ride the site shows is still "([^"]*)"$`, func(slug string) error {
		if got := w.app.activeSlug(); got != slug {
			return fmt.Errorf("the site shows %q", got)
		}
		return nil
	})
	sc.Step(`^"([^"]*)" plans creating the planning trip "([^"]*)"$`, func(who, slug string) {
		plan(who, "trip.create", createArgs(slug, "Anything"))
	})
	sc.Step(`^the plan is refused saying "([^"]*)"$`, func(says string) error {
		if w.rec.Code != http.StatusOK {
			return fmt.Errorf("the plan answered %d: %s", w.rec.Code, firstLine(w.rec.Body.String()))
		}
		for _, r := range refusals() {
			if strings.Contains(r, says) {
				return nil
			}
		}
		return fmt.Errorf("the plan's refusals %v do not say %q", refusals(), says)
	})
	sc.Step(`^"([^"]*)" applying that plan is refused with (\d+)$`, func(who string, code int) error {
		apply(who)
		if w.rec.Code != code {
			return fmt.Errorf("the apply answered %d: %s", w.rec.Code, firstLine(w.rec.Body.String()))
		}
		return nil
	})

	sc.Step(`^a signed-in driver dana assigned only to "([^"]*)"$`, func(slug string) error {
		w.users["dana"] = asUser(t, w.app, "dana", roleEditor)
		return w.app.auth.users.setRides("dana", []string{slug})
	})
	listTrips := func(who string) error {
		plan(who, "trip.list", map[string]any{})
		if w.rec.Code != http.StatusOK {
			return fmt.Errorf("trip.list answered %d: %s", w.rec.Code, firstLine(w.rec.Body.String()))
		}
		before, _ := pw.answer["before"].(map[string]any)
		pw.lastList = list(before, "trips")
		return nil
	}
	sc.Step(`^"([^"]*)" lists the trips$`, listTrips)
	sc.Step(`^dana lists the trips in the browser$`, func() error { return listTrips("dana") })
	sc.Step(`^the list holds "([^"]*)" as active and "([^"]*)" as planning and private$`, func(a, b string) error {
		got := map[string]map[string]any{}
		for _, tr := range pw.lastList {
			got[tr["slug"].(string)] = tr
		}
		if got[a] == nil || got[a]["state"] != "active" {
			return fmt.Errorf("the list has %s as %v", a, got[a])
		}
		if got[b] == nil || got[b]["state"] != "planning" || got[b]["visibility"] != "private" {
			return fmt.Errorf("the list has %s as %v", b, got[b])
		}
		return nil
	})
	sc.Step(`^the list holds only "([^"]*)"$`, func(slug string) error {
		var slugs []string
		for _, tr := range pw.lastList {
			slugs = append(slugs, tr["slug"].(string))
		}
		if len(slugs) != 1 || slugs[0] != slug {
			return fmt.Errorf("the list holds %v", slugs)
		}
		return nil
	})

	sc.Step(`^"([^"]*)" adds a flight idea "([^"]*)" on "([^"]*)" from (\w+) (\S+) (\S+) to (\w+) (\S+) (\S+) for (\d+) (\w+)$`,
		func(who, title, trip, from, start, tz, to, end, endTZ string, amount int, cur string) error {
			return do(who, "idea.add", map[string]any{"trip": trip, "kind": "flight", "title": title, "place": "Velmora",
				"from": from, "to": to, "start": start, "tz": tz, "end": end, "end_tz": endTZ,
				"amount_minor": amount, "currency": cur, "link": "https://example.com/fly/1", "provider": "Invented Air"})
		})
	sc.Step(`^"([^"]*)" adds a lodging idea "([^"]*)" in Port Anselm on "([^"]*)" from 2031-05-10 to 2031-05-13 for (\d+) EUR$`,
		func(who, title, trip string, amount int) error {
			return do(who, "idea.add", hotelArgs(trip, title, amount))
		})
	sc.Step(`^"([^"]*)" adds a (tour|day_trip|rail|dining) idea "([^"]*)" in ([\w ]+) on "([^"]*)" on (\S+) for (\d+) (\w+)( per person for (\d+))?$`,
		func(who, kind, title, place, trip, date string, amount int, cur, perPerson, people string) error {
			args := map[string]any{"trip": trip, "kind": kind, "title": title, "place": place, "date": date,
				"tz": "Europe/Rome", "amount_minor": amount, "currency": cur}
			if trip == "show-2026-01" {
				args["tz"] = "America/Chicago"
			}
			if perPerson != "" {
				n, _ := strconv.Atoi(people)
				args["price_basis"], args["people"] = "per_person", n
			}
			return do(who, "idea.add", args)
		})
	sc.Step(`^trip "([^"]*)" reads the idea "([^"]*)" on (\S+) as a (\w+)( from (\w+) to (\w+))? at "([^"]*)", status (\w+)$`,
		func(trip, title, date, kind, _, from, to, price, status string) error {
			i, err := idea(trip, title)
			if err != nil {
				return err
			}
			if i["listed_on"] != date || i["kind"] != kind || i["price_shown"] != price || i["status"] != status {
				return fmt.Errorf("the idea reads %v", i)
			}
			if from != "" && (i["from"] != from || i["to"] != to) {
				return fmt.Errorf("the idea flies %v to %v", i["from"], i["to"])
			}
			return nil
		})
	sc.Step(`^the idea "([^"]*)" departs at "([^"]*)" and arrives at "([^"]*)"$`, func(title, start, end string) error {
		i, err := idea("tour-2031-05", title)
		if err != nil {
			return err
		}
		if i["start"] != start || i["end"] != end {
			return fmt.Errorf("the idea runs %v to %v", i["start"], i["end"])
		}
		return nil
	})
	sc.Step(`^trip "([^"]*)" reads (\d+) ideas on (\S+), each status (\w+)$`, func(trip string, n int, date, status string) error {
		all, err := ideas(trip)
		if err != nil {
			return err
		}
		got := 0
		for _, i := range all {
			if i["listed_on"] == date {
				got++
				if i["status"] != status {
					return fmt.Errorf("idea %v is %v", i["title"], i["status"])
				}
			}
		}
		if got != n {
			return fmt.Errorf("%d ideas on %s, want %d", got, date, n)
		}
		return nil
	})
	bookings := func(trip string) ([]map[string]any, error) {
		doc, err := read(trip)
		if err != nil {
			return nil, err
		}
		return list(doc, "bookings"), nil
	}
	sc.Step(`^trip "([^"]*)" has no bookings$`, func(trip string) error {
		bs, err := bookings(trip)
		if err != nil {
			return err
		}
		if len(bs) != 0 {
			return fmt.Errorf("trip %s has %d bookings", trip, len(bs))
		}
		return nil
	})
	sc.Step(`^"([^"]*)" sets idea "([^"]*)" to "([^"]*)"$`, func(who, title, status string) error {
		id, err := ideaID(title)
		if err != nil {
			return err
		}
		return do(who, "idea.update", map[string]any{"trip": tripOfIdea(title), "idea": id, "status": status})
	})
	sc.Step(`^the idea "([^"]*)" is "([^"]*)" and the idea "([^"]*)" is "([^"]*)"$`, func(a, sa, b, sb string) error {
		for _, p := range [][2]string{{a, sa}, {b, sb}} {
			i, err := idea("tour-2031-05", p[0])
			if err != nil {
				return err
			}
			if i["status"] != p[1] {
				return fmt.Errorf("idea %s is %v, want %s", p[0], i["status"], p[1])
			}
		}
		return nil
	})
	sc.Step(`^"([^"]*)" books idea "([^"]*)"$`, func(who, title string) error {
		id, err := ideaID(title)
		if err != nil {
			return err
		}
		return do(who, "idea.book", map[string]any{"trip": tripOfIdea(title), "idea": id})
	})
	sc.Step(`^"([^"]*)" plans booking idea "([^"]*)"$`, func(who, title string) error {
		id, err := ideaID(title)
		if err != nil {
			return err
		}
		plan(who, "idea.book", map[string]any{"trip": tripOfIdea(title), "idea": id})
		return nil
	})
	sc.Step(`^trip "([^"]*)" has a (\w+) booking "([^"]*)" from the idea, status booked$`, func(trip, kind, title string) error {
		bs, err := bookings(trip)
		if err != nil {
			return err
		}
		i, err := idea(trip, title)
		if err != nil {
			return err
		}
		for _, b := range bs {
			if b["title"] == title {
				if b["kind"] != kind || b["status"] != "booked" || b["id"] != i["booking"] || i["booking"] == "" {
					return fmt.Errorf("the booking reads %v, the idea %v", b, i)
				}
				return nil
			}
		}
		return fmt.Errorf("trip %s has no booking %q: %v", trip, title, bs)
	})
	sc.Step(`^trip "([^"]*)" has no booking "([^"]*)"$`, func(trip, title string) error {
		bs, err := bookings(trip)
		if err != nil {
			return err
		}
		for _, b := range bs {
			if b["title"] == title {
				return fmt.Errorf("trip %s has a booking %q", trip, title)
			}
		}
		return nil
	})
	sc.Step(`^trip "([^"]*)" has bookings of kinds "([^"]*)", "([^"]*)" and "([^"]*)"$`, func(trip, a, b, c string) error {
		bs, err := bookings(trip)
		if err != nil {
			return err
		}
		var kinds []string
		for _, bk := range bs {
			kinds = append(kinds, bk["kind"].(string))
		}
		if strings.Join(kinds, ",") != strings.Join([]string{a, b, c}, ",") {
			return fmt.Errorf("the bookings are of kinds %v", kinds)
		}
		return nil
	})
	sc.Step(`^the Today page of "([^"]*)" labels "([^"]*)" as "([^"]*)"$`, func(trip, title, label string) error {
		r := doAs(t, w.app, w.users["kris"], "POST", "/driver/ride/mine", url.Values{"ride": {trip}})
		if r.Code != http.StatusSeeOther && r.Code != http.StatusOK {
			return fmt.Errorf("choosing %s answered %d", trip, r.Code)
		}
		body := doAs(t, w.app, w.users["kris"], "GET", "/driver/today", nil).Body.String()
		for _, li := range regexp.MustCompile(`(?s)<li[^>]*>.*?</li>`).FindAllString(body, -1) {
			if strings.Contains(li, title) && strings.Contains(li, ">"+label) {
				return nil
			}
		}
		return fmt.Errorf("the Today page does not label %s as %s", title, label)
	})
	costs := func(trip, key string) ([]string, error) {
		doc, err := read(trip)
		if err != nil {
			return nil, err
		}
		cost, _ := doc["cost"].(map[string]any)
		raw, _ := cost[key].([]any)
		var out []string
		for _, r := range raw {
			out = append(out, fmt.Sprint(r))
		}
		return out, nil
	}
	sc.Step(`^trip "([^"]*)" costs "([^"]*)" booked$`, func(trip, want string) error {
		got, err := costs(trip, "booked_shown")
		if err != nil {
			return err
		}
		if strings.Join(got, ",") != want {
			return fmt.Errorf("booked costs %v", got)
		}
		return nil
	})
	sc.Step(`^trip "([^"]*)" costs "([^"]*)" and "([^"]*)" booked plus shortlisted$`, func(trip, a, b string) error {
		got, err := costs(trip, "with_shortlisted_shown")
		if err != nil {
			return err
		}
		if strings.Join(got, ",") != a+","+b {
			return fmt.Errorf("booked plus shortlisted costs %v", got)
		}
		return nil
	})
	sc.Step(`^"([^"]*)" plans adding a lodging idea "([^"]*)" on "([^"]*)"$`, func(who, title, trip string) {
		plan(who, "idea.add", hotelArgs(trip, title, 60000))
	})
	sc.Step(`^the plan answers a hash and trip "([^"]*)" has no ideas$`, func(trip string) error {
		if w.rec.Code != http.StatusOK || pw.hash == "" {
			return fmt.Errorf("the plan answered %d: %s", w.rec.Code, firstLine(w.rec.Body.String()))
		}
		saved := pw.answer
		all, err := ideas(trip)
		pw.answer = saved
		if err != nil {
			return err
		}
		if len(all) != 0 {
			return fmt.Errorf("trip %s has %d ideas after a plan", trip, len(all))
		}
		return nil
	})
	sc.Step(`^"([^"]*)" applies that idea plan with its hash$`, func(who string) error {
		apply(who)
		if w.rec.Code != http.StatusOK {
			return fmt.Errorf("the apply answered %d: %s", w.rec.Code, firstLine(w.rec.Body.String()))
		}
		return nil
	})
	sc.Step(`^"([^"]*)" plans adding an idea on "([^"]*)" with (link|amount_minor) (\S+)$`, func(who, trip, field, value string) {
		args := hotelArgs(trip, "Harbour Inn", 60000)
		if field == "link" {
			args["link"] = value
		} else {
			args["amount_minor"] = json.RawMessage(value)
		}
		plan(who, "idea.add", args)
	})
	sc.Step(`^"([^"]*)" removes idea "([^"]*)"$`, func(who, title string) error {
		id, err := ideaID(title)
		if err != nil {
			return err
		}
		return do(who, "idea.remove", map[string]any{"trip": tripOfIdea(title), "idea": id})
	})
	sc.Step(`^"([^"]*)" plans removing idea "([^"]*)"$`, func(who, title string) error {
		id, err := ideaID(title)
		if err != nil {
			return err
		}
		plan(who, "idea.remove", map[string]any{"trip": tripOfIdea(title), "idea": id})
		return nil
	})
	sc.Step(`^trip "([^"]*)" has no idea "([^"]*)"$`, func(trip, title string) error {
		if _, err := idea(trip, title); err == nil {
			return fmt.Errorf("trip %s still has idea %q", trip, title)
		}
		return nil
	})

	sc.Step(`^kris has chosen "([^"]*)" in the browser$`, func(trip string) error {
		r := doAs(t, w.app, w.users["kris"], "POST", "/driver/ride/mine", url.Values{"ride": {trip}})
		if r.Code != http.StatusSeeOther && r.Code != http.StatusOK {
			return fmt.Errorf("choosing %s answered %d: %s", trip, r.Code, firstLine(r.Body.String()))
		}
		return nil
	})
	sc.Step(`^a visitor's plan page of the site is kept$`, func() { pw.visitor = page(nil) })
	sc.Step(`^a visitor's plan page of the site is unchanged and names no "([^"]*)"$`, func(text string) error {
		now := page(nil)
		if strings.Contains(now, text) {
			return fmt.Errorf("a visitor's plan page names %q", text)
		}
		if now != pw.visitor {
			return fmt.Errorf("a visitor's plan page changed")
		}
		return nil
	})
	ideaLine := func(body, title string) (string, error) {
		re := regexp.MustCompile(`(?s)<li[^>]*class="[^"]*plan-idea[^"]*"[^>]*>.*?</li>`)
		for _, li := range re.FindAllString(body, -1) {
			if strings.Contains(li, title) {
				return li, nil
			}
		}
		return "", fmt.Errorf("the plan page has no idea %q", title)
	}
	sc.Step(`^kris's plan page shows the idea "([^"]*)" at "([^"]*)", status (\w+)$`, func(title, price, status string) error {
		li, err := ideaLine(page(w.users["kris"]), title)
		if err != nil {
			return err
		}
		if !strings.Contains(li, price) || !strings.Contains(li, status) {
			return fmt.Errorf("the idea line reads %s", li)
		}
		return nil
	})
	sc.Step(`^kris's plan page links the idea "([^"]*)" to "([^"]*)"$`, func(title, link string) error {
		li, err := ideaLine(page(w.users["kris"]), title)
		if err != nil {
			return err
		}
		if !strings.Contains(li, `href="`+link+`"`) {
			return fmt.Errorf("the idea line reads %s", li)
		}
		return nil
	})
	sc.Step(`^kris's plan page groups the ideas under "([^"]*)"$`, func(day string) error {
		body := page(w.users["kris"])
		re := regexp.MustCompile(`(?s)class="[^"]*plan-idea-day[^"]*"[^>]*>.{0,200}?` + regexp.QuoteMeta(day))
		if !re.MatchString(body) {
			return fmt.Errorf("the plan page has no idea day %q", day)
		}
		return nil
	})
	sc.Step(`^kris's plan page shows the note "([^"]*)"$`, func(text string) error {
		if !strings.Contains(page(w.users["kris"]), text) {
			return fmt.Errorf("kris's plan page does not show the note")
		}
		return nil
	})
	sc.Step(`^a visitor's plan page names neither "([^"]*)" nor "([^"]*)"$`, func(a, b string) error {
		body := page(nil)
		if strings.Contains(body, a) || strings.Contains(body, b) {
			return fmt.Errorf("a visitor's plan page names %q or %q", a, b)
		}
		return nil
	})
	sc.Step(`^dana's plan page names neither "([^"]*)" nor "([^"]*)"$`, func(a, b string) error {
		body := page(w.users["dana"])
		if strings.Contains(body, a) || strings.Contains(body, b) {
			return fmt.Errorf("dana's plan page names %q or %q", a, b)
		}
		return nil
	})
	sc.Step(`^dana reads trip "([^"]*)" in the browser$`, func(trip string) {
		plan("dana", "trip.read", map[string]any{"trip": trip})
	})
	sc.Step(`^dana plans an idea on "([^"]*)" in the browser$`, func(trip string) {
		plan("dana", "idea.add", hotelArgs(trip, "Dana's pick", 100))
	})
	sc.Step(`^trip "([^"]*)" is finished$`, func(trip string) error {
		legs, err := w.app.store.Legs(trip)
		if err != nil {
			return err
		}
		cps := rideCheckpoints(legs)
		at := time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)
		if err := w.app.store.SetArrived(cps[0].ID, at, nil); err != nil {
			return err
		}
		return w.app.store.SetArrived(cps[len(cps)-1].ID, at.Add(3*time.Hour), nil)
	})

	stopNames := func(trip string) (string, error) {
		doc, err := read(trip)
		if err != nil {
			return "", err
		}
		var names []string
		for _, d := range list(doc, "days") {
			for _, s := range list(d, "stops") {
				names = append(names, s["name"].(string))
			}
		}
		return strings.Join(names, ", "), nil
	}
	sc.Step(`^"([^"]*)" adds the stop "([^"]*)" on "([^"]*)" on (\S+) at (\d\d:\d\d) (\S+) as an (\w+)$`, func(who, name, trip, date, hm, tz, kind string) error {
		return do(who, "stop.upsert", map[string]any{"trip": trip, "name": name, "lat": plannerCastrel[1], "lng": plannerCastrel[0],
			"tz": tz, "date": date, "planned_arrive": date + "T" + hm, "kind": kind})
	})
	sc.Step(`^trip "([^"]*)" reads the stops "([^"]*)"$`, func(trip, want string) error {
		got, err := stopNames(trip)
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("trip %s reads the stops %q", trip, got)
		}
		return nil
	})
	sc.Step(`^"([^"]*)" renames stop (\d+) of "([^"]*)" to "([^"]*)"$`, func(who string, n int, trip, name string) error {
		return do(who, "stop.upsert", map[string]any{"trip": trip, "stop": n, "name": name})
	})
	sc.Step(`^"([^"]*)" removes stop (\d+) of "([^"]*)"$`, func(who string, n int, trip string) error {
		return do(who, "stop.remove", map[string]any{"trip": trip, "stop": n})
	})
	sc.Step(`^"([^"]*)" plans removing stop (\d+) of "([^"]*)"$`, func(who string, n int, trip string) {
		plan(who, "stop.remove", map[string]any{"trip": trip, "stop": n})
	})
	sc.Step(`^stop (\d+) of "([^"]*)" is arrived$`, func(n int, trip string) error {
		legs, err := w.app.store.Legs(trip)
		if err != nil {
			return err
		}
		cps := rideCheckpoints(legs)
		return w.app.store.SetArrived(cps[n-1].ID, time.Now().Add(-time.Hour), nil)
	})
	sc.Step(`^"([^"]*)" plans adding the stop "([^"]*)" on "([^"]*)" on (\S+)$`, func(who, name, trip, date string) {
		plan(who, "stop.upsert", map[string]any{"trip": trip, "name": name, "lat": plannerCastrel[1], "lng": plannerCastrel[0],
			"tz": "America/Chicago", "date": date})
	})
	sc.Step(`^"([^"]*)" posts the note "([^"]*)" on "([^"]*)"$`, func(who, text, trip string) error {
		return do(who, "note.post", map[string]any{"trip": trip, "text": text})
	})
	sc.Step(`^trip "([^"]*)" reads the note "([^"]*)" by "([^"]*)"$`, func(trip, text, by string) error {
		doc, err := read(trip)
		if err != nil {
			return err
		}
		for _, n := range list(doc, "notes") {
			if n["text"] == text && n["by"] == by {
				return nil
			}
		}
		return fmt.Errorf("trip %s reads the notes %v", trip, doc["notes"])
	})

	var tools []map[string]any
	sc.Step(`^"([^"]*)" lists the MCP tools from an Anthropic address$`, func(who string) error {
		raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
		req := httptest.NewRequest("POST", mcpPath, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", "Bearer "+tw.secrets[who])
		req.Header.Set("Fly-Client-IP", mcpTestInside)
		rec := httptest.NewRecorder()
		w.app.routes().ServeHTTP(rec, req)
		w.rec = rec
		var doc struct {
			Result struct {
				Tools []map[string]any `json:"tools"`
			} `json:"result"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil || len(doc.Result.Tools) == 0 {
			return fmt.Errorf("tools/list answered %d: %s", rec.Code, firstLine(rec.Body.String()))
		}
		tools = doc.Result.Tools
		return nil
	})
	toolNamed := func(op string) map[string]any {
		for _, tl := range tools {
			if tl["name"] == "roadtrip_"+strings.ReplaceAll(op, ".", "_") {
				return tl
			}
		}
		return nil
	}
	sc.Step(`^the MCP tools include every planner op: (.*)$`, func(names string) error {
		for _, q := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(names, -1) {
			if toolNamed(q[1]) == nil {
				return fmt.Errorf("no tool for %s", q[1])
			}
		}
		return nil
	})
	sc.Step(`^the place arguments of "([^"]*)" and "([^"]*)" say "([^"]*)"$`, func(a, b, says string) error {
		for _, op := range []string{a, b} {
			tl := toolNamed(op)
			if tl == nil {
				return fmt.Errorf("no tool for %s", op)
			}
			schema, _ := tl["inputSchema"].(map[string]any)
			props, _ := schema["properties"].(map[string]any)
			found := false
			for _, key := range []string{"place", "name"} {
				if p, ok := props[key].(map[string]any); ok {
					if d, _ := p["description"].(string); strings.Contains(d, says) {
						found = true
					}
				}
			}
			if !found {
				return fmt.Errorf("tool %s's place argument does not say %q", op, says)
			}
		}
		return nil
	})
	sc.Step(`^no tool description names "([^"]*)", "([^"]*)" or "([^"]*)"$`, func(a, b, c string) error {
		raw, _ := json.Marshal(tools)
		for _, name := range []string{a, b, c} {
			if strings.Contains(string(raw), name) {
				return fmt.Errorf("a tool names %q", name)
			}
		}
		return nil
	})
}
