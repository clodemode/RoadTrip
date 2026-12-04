package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

// initConcurrentTravellerScenarios binds features/concurrent_travellers.feature.
// Every ride, place and person in it is invented: Hill Loop, Lake Run and
// Coast Week, and drivers ann, bob and carol. It shares the audit world
// (audit_security_steps_test.go): "bob sends a new post to", "the site
// answers", "bob drops a pin at" and "that post is unchanged" are worded the
// same in both features and are bound once, there.
func initConcurrentTravellerScenarios(t *testing.T, sc *godog.ScenarioContext, w *auditWorld) {
	slugOf := func(name string) string { return strings.ReplaceAll(strings.ToLower(name), " ", "-") }
	day := func(offset int) string { return time.Now().UTC().AddDate(0, 0, offset).Format("2006-01-02") }

	tripDoc := func(name, start string) []byte {
		slug := slugOf(name)
		line := [][]float64{{-101.0, 35.0}, {-101.0, 35.5}}
		stop := func(ord int, nm string, c []float64) map[string]any {
			return map[string]any{"type": "Feature", "geometry": map[string]any{"type": "Point", "coordinates": c},
				"properties": map[string]any{"kind": "checkpoint", "nav": "point", "leg": 1, "order": ord, "name": nm, "precision": "approx",
					"is_terminal": true, "tz": "America/Chicago"}}
		}
		doc, _ := json.Marshal(map[string]any{"type": "FeatureCollection", "name": name, "avg_mph": 60,
			"ride": map[string]any{"slug": slug, "name": name, "start_date": start, "mode": "CAR"},
			"features": []any{
				map[string]any{"type": "Feature", "geometry": map[string]any{"type": "LineString", "coordinates": line},
					"properties": map[string]any{"leg": 1, "day": 1, "slug": "d1-" + slug, "name": name + " day one", "est_miles": 35.0, "mode": "CAR", "kind": "PLANNED"}},
				stop(1, name+" Start", line[0]), stop(2, name+" End", line[1])}})
		return doc
	}
	as := func(who, method, target string, form url.Values) *httptest.ResponseRecorder {
		return doAs(t, w.app, w.users[who], method, target, form)
	}
	postsOn := func(name string) []Post {
		ps, err := w.app.store.Posts(slugOf(name), 0)
		if err != nil {
			t.Fatal(err)
		}
		return ps
	}
	countBy := func(name, title string) int {
		n := 0
		for _, p := range postsOn(name) {
			if p.Title == title {
				n++
			}
		}
		return n
	}
	// The masthead title is the name of the ride the page is drawn from.
	mastRE := regexp.MustCompile(`<span class="mast-title">([^<]*)</span>`)
	mastName := func(r *httptest.ResponseRecorder) string {
		m := mastRE.FindStringSubmatch(r.Body.String())
		if m == nil {
			return ""
		}
		return m[1]
	}
	choose := func(who, name string, jsonCaller bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/driver/ride/mine", strings.NewReader(url.Values{"ride": {slugOf(name)}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if jsonCaller {
			req.Header.Set("Accept", "application/json")
		} else {
			req.Header.Set("Accept", "text/html")
		}
		req.AddCookie(w.users[who])
		rec := httptest.NewRecorder()
		w.app.routes().ServeHTTP(rec, req)
		return rec
	}

	sc.Step(`^a site that shows "([^"]*)", with an active trip "([^"]*)" and a planning trip "([^"]*)"$`, func(shown, active, planning string) error {
		w.app = tokenApp(t, testToken)
		w.users["kris"] = asUser(t, w.app, "kris", roleAdmin)
		for _, d := range []struct {
			name string
			off  int
		}{{shown, -3}, {active, -1}, {planning, 40}} {
			req := httptest.NewRequest("POST", "/driver/trip", strings.NewReader(string(tripDoc(d.name, day(d.off)))))
			req.Header.Set("Content-Type", "application/geo+json")
			req.AddCookie(w.users["kris"])
			rec := httptest.NewRecorder()
			w.app.routes().ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				return fmt.Errorf("push %s answered %d: %s", d.name, rec.Code, rec.Body)
			}
		}
		return w.app.store.SetMeta(metaActiveRide, slugOf(shown))
	})
	sc.Step(`^driver (ann|bob|carol) is assigned to "([^"]*)"(?: and "([^"]*)")?$`, func(who, a, b string) error {
		w.users[who] = asUser(t, w.app, who, roleEditor)
		rides := []string{slugOf(a)}
		if b != "" {
			rides = append(rides, slugOf(b))
		}
		return w.app.auth.users.setRides(who, rides)
	})
	sc.Step(`^kris is an admin$`, func() error {
		w.users["kris"] = asUser(t, w.app, "kris", roleAdmin)
		return nil
	})
	sc.Step(`^(ann|bob|carol) opens the driver screen$`, func(who string) {
		w.rec = as(who, "GET", "/driver", nil)
	})
	sc.Step(`^kris opens his driver screen$`, func() {
		w.rec = as("kris", "GET", "/driver", nil)
	})
	sc.Step(`^it names "([^"]*)"$`, func(name string) error {
		if got := mastName(w.rec); got != name {
			return fmt.Errorf("the screen (%d) names %q, want %q", w.rec.Code, got, name)
		}
		return nil
	})
	sc.Step(`^(\w+)'s driver screen (?:still )?names "([^"]*)"$`, func(who, name string) error {
		r := as(who, "GET", "/driver", nil)
		if r.Code != http.StatusOK {
			return fmt.Errorf("%s's driver screen answered %d", who, r.Code)
		}
		if got := mastName(r); got != name {
			return fmt.Errorf("%s's driver screen names %q, want %q", who, got, name)
		}
		return nil
	})
	sc.Step(`^a visitor is (?:still |now )?shown "([^"]*)"$`, func(name string) error {
		r := doAs(t, w.app, nil, "GET", "/", nil)
		if got := mastName(r); got != name {
			return fmt.Errorf("a visitor is shown %q, want %q", got, name)
		}
		return nil
	})

	newPost := func(who string) error {
		title := "written by " + who
		r := postNote(t, w.app, w.users[who], "", "/driver/post", title)
		if r.Code >= 400 || strings.Contains(r.Header().Get("Location"), "error=") {
			return fmt.Errorf("%s's post answered %d: %s", who, r.Code, firstLine(r.Body.String()))
		}
		return nil
	}
	sc.Step(`^ann and bob each send a new post$`, func() error {
		w.snapshotRides()
		if err := newPost("ann"); err != nil {
			return err
		}
		return newPost("bob")
	})
	sc.Step(`^"([^"]*)" has one new post by (\w+)$`, func(name, who string) error {
		if n := countBy(name, "written by "+who); n != 1 {
			return fmt.Errorf("%s has %d post(s) by %s, want 1", name, n, who)
		}
		return nil
	})
	sc.Step(`^the push token sends a new post$`, func() {
		w.snapshotRides()
		w.sent = "written by the push token"
		w.rec = postNote(t, w.app, nil, testToken, "/driver/post", w.sent)
	})
	sc.Step(`^"([^"]*)" has no new post$`, func(name string) error {
		if n := len(postsOn(name)); n != w.beforeBy[slugOf(name)] {
			return fmt.Errorf("%s had %d post(s) and now has %d", name, w.beforeBy[slugOf(name)], n)
		}
		return nil
	})
	sc.Step(`^"([^"]*)" has the post$`, func(name string) error {
		if n := countBy(name, w.sent); n != 1 || len(postsOn(name)) != w.beforeBy[slugOf(name)]+1 {
			return fmt.Errorf("%s does not hold the post %q (answer %d: %s)", name, w.sent, w.rec.Code, firstLine(w.rec.Body.String()))
		}
		return nil
	})

	trailCount := func(name string) int {
		pts, err := w.app.store.TrailPoints(slugOf(name))
		if err != nil {
			t.Fatal(err)
		}
		return len(pts)
	}
	sc.Step(`^"([^"]*)" has one trail point$`, func(name string) error {
		if n := trailCount(name); n != 1 {
			return fmt.Errorf("%s has %d trail point(s), want 1", name, n)
		}
		return nil
	})
	sc.Step(`^"([^"]*)" has no trail point$`, func(name string) error {
		if n := trailCount(name); n != 0 {
			return fmt.Errorf("%s has %d trail point(s), want none", name, n)
		}
		return nil
	})

	sc.Step(`^a post by ann on "([^"]*)"$`, func(name string) error { return w.makePost(slugOf(name)) })
	sc.Step(`^bob sends "([^"]*)" to that post's "([^"]*)"$`, func(method, action string) {
		w.rec = as("bob", method, fmt.Sprintf("/driver/post/%d/%s", w.post.ID, action), url.Values{"kind": {"note"}, "title": {"rewritten by bob"}})
	})

	sc.Step(`^(\w+) chooses "([^"]*)" as (?:his|her) trip$`, func(who, name string) {
		w.rec = choose(who, name, false)
	})
	sc.Step(`^(\w+) chooses "([^"]*)" as his trip, asking for JSON$`, func(who, name string) {
		w.rec = choose(who, name, true)
	})
	sc.Step(`^the answer says the trip is "([^"]*)"$`, func(slug string) error {
		var body map[string]any
		if err := json.Unmarshal(w.rec.Body.Bytes(), &body); err != nil {
			return fmt.Errorf("the answer is not JSON: %v: %s", err, firstLine(w.rec.Body.String()))
		}
		if body["ride"] != slug {
			return fmt.Errorf("the answer says ride %v, want %s", body["ride"], slug)
		}
		return nil
	})
	sc.Step(`^(\w+) has chosen "([^"]*)"$`, func(who, name string) error {
		if r := choose(who, name, true); r.Code != http.StatusOK {
			return fmt.Errorf("%s choosing %s answered %d: %s", who, name, r.Code, firstLine(r.Body.String()))
		}
		return nil
	})
	sc.Step(`^(ann|bob|carol) signs in again$`, func(who string) {
		w.users[who] = asUser(t, w.app, who, roleEditor)
	})
	sc.Step(`^the trip-keeper switches the site to "([^"]*)"$`, func(name string) error {
		r := as("kris", "POST", "/driver/ride/active", url.Values{"slug": {slugOf(name)}})
		if r.Code != http.StatusOK {
			return fmt.Errorf("the switch answered %d: %s", r.Code, firstLine(r.Body.String()))
		}
		return nil
	})
	sc.Step(`^the trip-keeper deletes "([^"]*)"$`, func(name string) error {
		r := as("kris", "POST", "/driver/ride/"+slugOf(name)+"/delete", nil)
		if r.Code != http.StatusOK {
			return fmt.Errorf("the delete answered %d: %s", r.Code, firstLine(r.Body.String()))
		}
		return nil
	})

	myTrip := func(name string) (string, bool) {
		re := regexp.MustCompile(`<span class="my-trip-name">` + regexp.QuoteMeta(name) + `</span>\s*<span class="trip-state[^"]*">([a-z]+)</span>`)
		m := re.FindStringSubmatch(w.rec.Body.String())
		if m == nil {
			return "", false
		}
		return m[1], true
	}
	sc.Step(`^my trips list "([^"]*)" as "([^"]*)"$`, func(name, state string) error {
		got, ok := myTrip(name)
		if !ok {
			return fmt.Errorf("my trips (%d) do not list %s", w.rec.Code, name)
		}
		if got != state {
			return fmt.Errorf("my trips list %s as %q, want %q", name, got, state)
		}
		return nil
	})
	sc.Step(`^my trips do not list "([^"]*)"$`, func(name string) error {
		if _, ok := myTrip(name); ok {
			return fmt.Errorf("my trips list %s", name)
		}
		return nil
	})

	sc.Step(`^"([^"]*)" is private$`, func(name string) error {
		r := as("kris", "POST", "/driver/ride/"+slugOf(name)+"/visibility", url.Values{"visibility": {"private"}})
		if r.Code != http.StatusOK {
			return fmt.Errorf("marking %s private answered %d", name, r.Code)
		}
		return nil
	})
	sc.Step(`^(ann|bob|carol) looks at "([^"]*)"$`, func(who, target string) {
		w.rec = as(who, "GET", target, nil)
	})
	sc.Step(`^the page names nothing of "([^"]*)"$`, func(name string) error {
		body := w.rec.Body.String() + "\n" + w.rec.Header().Get("Location")
		for _, n := range []string{name, slugOf(name)} {
			if strings.Contains(body, n) {
				return fmt.Errorf("the page (%d) names %q", w.rec.Code, n)
			}
		}
		return nil
	})
	sc.Step(`^the page names "([^"]*)"$`, func(name string) error {
		if !strings.Contains(w.rec.Body.String(), name) {
			return fmt.Errorf("the page (%d) does not name %q", w.rec.Code, name)
		}
		return nil
	})
}

// postNote sends a note post the way the post form does (multipart: the
// handler refuses any other body), signed in with cookie c or, when c is nil
// and token is set, with the push token.
func postNote(t *testing.T, app *App, c *http.Cookie, token, target, title string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range map[string]string{"kind": "note", "title": title, "body": "x"} {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", target, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if c != nil {
		req.AddCookie(c)
	} else if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	app.routes().ServeHTTP(rec, req)
	return rec
}
