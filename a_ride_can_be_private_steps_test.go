package main

import (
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

// initPrivateRideScenarios binds features/a_ride_can_be_private.feature.
// Every ride, place and song in it is invented.
func initPrivateRideScenarios(t *testing.T, sc *godog.ScenarioContext) {
	const hidden = "hidden-cove-escape"
	var (
		app   *App
		kris  *http.Cookie
		rec   *httptest.ResponseRecorder
		photo *Post
		code  int
	)
	// Everything a visitor must never be told about the private ride: its
	// name, its slug, its stops, its start date and the photo on it.
	needles := []string{"Hidden Cove Escape", hidden, "Cove Harbor", "Secret Jetty", "2031-02-13", "Feb 13", "Harbour Lights", "The Cove Band"}

	tripDoc := func(slug, name, start, first, last, visibility string) []byte {
		line := [][]float64{{-101.0, 41.0}, {-101.0, 41.5}}
		stop := func(ord int, nm string, c []float64) map[string]any {
			return map[string]any{"type": "Feature", "geometry": map[string]any{"type": "Point", "coordinates": c},
				"properties": map[string]any{"kind": "checkpoint", "nav": "point", "leg": 1, "order": ord, "name": nm, "precision": "approx",
					"is_terminal": true, "tz": "America/Chicago"}}
		}
		ride := map[string]any{"slug": slug, "name": name, "start_date": start, "mode": "CAR"}
		if visibility != "" {
			ride["visibility"] = visibility
		}
		doc, _ := json.Marshal(map[string]any{"type": "FeatureCollection", "name": name, "avg_mph": 60,
			"ride": ride,
			"features": []any{
				map[string]any{"type": "Feature", "geometry": map[string]any{"type": "LineString", "coordinates": line},
					"properties": map[string]any{"leg": 1, "day": 1, "slug": "d1-" + slug, "name": first + " to " + last, "est_miles": 35.0, "mode": "CAR", "kind": "PLANNED"}},
				stop(1, first, line[0]), stop(2, last, line[1])}})
		return doc
	}
	pushDoc := func(doc []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/driver/trip", strings.NewReader(string(doc)))
		req.Header.Set("Content-Type", "application/geo+json")
		req.AddCookie(kris)
		w := httptest.NewRecorder()
		app.routes().ServeHTTP(w, req)
		return w
	}
	push := func(slug, name, start, first, last, visibility string) error {
		if w := pushDoc(tripDoc(slug, name, start, first, last, visibility)); w.Code != 200 {
			return fmt.Errorf("push %s answered %d: %s", slug, w.Code, w.Body)
		}
		return nil
	}
	answer := func() string { return rec.Body.String() + "\n" + rec.Header().Get("Location") }

	sc.Step(`^a public ride "([^"]*)" and a private ride "([^"]*)" the site shows$`, func(pub, priv string) error {
		app = testApp(t)
		kris = asUser(t, app, "kris", roleAdmin)
		if err := push("pine-ridge-loop", pub, "2031-01-05", "Pine Start", "Pine End", ""); err != nil {
			return err
		}
		if err := push(hidden, priv, "2031-02-13", "Secret Jetty", "Cove Harbor", "private"); err != nil {
			return err
		}
		return app.store.SetMeta(metaActiveRide, hidden)
	})
	sc.Step(`^a private ride visitor opens "([^"]*)"$`, func(p string) {
		rec = doAs(t, app, nil, "GET", p, nil)
	})
	sc.Step(`^the private ride keeper opens "([^"]*)"$`, func(p string) {
		rec = doAs(t, app, kris, "GET", p, nil)
	})
	namesNothing := func() error {
		got := answer()
		for _, n := range needles {
			if strings.Contains(got, n) {
				return fmt.Errorf("the answer (%d) names %q of the private ride", rec.Code, n)
			}
		}
		return nil
	}
	sc.Step(`^the answer names nothing of the private ride$`, namesNothing)
	sc.Step(`^the answer names "([^"]*)"$`, func(s string) error {
		if !strings.Contains(answer(), s) {
			return fmt.Errorf("the answer (%d) does not name %q", rec.Code, s)
		}
		return nil
	})
	sc.Step(`^the answer does not name "([^"]*)"$`, func(s string) error {
		if strings.Contains(answer(), s) {
			return fmt.Errorf("the answer (%d) names %q", rec.Code, s)
		}
		return nil
	})
	sc.Step(`^the answer is a (\d+)$`, func(c int) error {
		if rec.Code != c {
			return fmt.Errorf("the answer is a %d, want %d: %.200s", rec.Code, c, rec.Body)
		}
		return nil
	})
	sc.Step(`^the answer is a 404 that names nothing of the private ride$`, func() error {
		if rec.Code != http.StatusNotFound {
			return fmt.Errorf("the answer is a %d, want 404", rec.Code)
		}
		return namesNothing()
	})
	pick := func() string {
		page := rec.Body.String()
		i := strings.Index(page, `class="ride-pick"`)
		if i < 0 {
			return ""
		}
		return page[i : i+strings.Index(page[i:], "</form>")]
	}
	sc.Step(`^the ride picker on the answer offers "([^"]*)"$`, func(name string) error {
		if !strings.Contains(pick(), ">"+name) {
			return fmt.Errorf("the picker does not offer %s: %q", name, pick())
		}
		return nil
	})
	sc.Step(`^the ride picker on the answer does not offer the private ride$`, func() error {
		if p := pick(); strings.Contains(p, "Hidden Cove Escape") || strings.Contains(p, hidden) {
			return fmt.Errorf("the picker offers the private ride: %q", p)
		}
		return nil
	})

	// A photo on the private ride, its two files on the public media path.
	sc.Step(`^the private ride has a photo titled "([^"]*)"$`, func(title string) error {
		photo = putTestPhoto(t, app, 640, 480, 7, title, "")
		if photo.Photo == nil {
			p, err := app.store.Post(photo.ID)
			if err != nil {
				return err
			}
			photo = p
		}
		if photo.Photo == nil {
			return fmt.Errorf("the post has no photo")
		}
		return nil
	})
	photoPath := func(which string) string {
		switch which {
		case "photo page":
			return "/photo/" + strconv.FormatInt(photo.ID, 10)
		case "photo card":
			return "/og/photo/" + strconv.FormatInt(photo.ID, 10) + ".jpg"
		case "photo file":
			return "/media/" + photo.Photo.Path
		default:
			return "/media/" + photo.Photo.ThumbPath
		}
	}
	sc.Step(`^a private ride visitor opens the private ride's (photo page|photo card|photo file|thumbnail file)$`, func(which string) {
		rec = doAs(t, app, nil, "GET", photoPath(which), nil)
	})
	sc.Step(`^the private ride keeper opens the private ride's (photo page|photo card|photo file|thumbnail file)$`, func(which string) {
		rec = doAs(t, app, kris, "GET", photoPath(which), nil)
	})

	sc.Step(`^a song "([^"]*)" by "([^"]*)" was played on the private ride$`, func(title, artist string) error {
		return app.store.AddPlay(Play{Ride: hidden, User: "kris", AlbumID: 4242, Album: "Tide Tables", Artist: artist, Year: 1999,
			Title: title, StartedAt: utcString(time.Now().Add(-10 * time.Minute)), TZ: "America/Chicago", StartKey: 1})
	})

	sc.Step(`^the trip-keeper marks every other ride private$`, func() error {
		rides, err := app.store.Rides()
		if err != nil {
			return err
		}
		for _, c := range rides {
			if c.Slug == hidden {
				continue
			}
			w := doAs(t, app, kris, "POST", "/driver/ride/"+c.Slug+"/visibility", url.Values{"visibility": {"private"}})
			if w.Code != 200 {
				return fmt.Errorf("marking %s private answered %d: %s", c.Slug, w.Code, w.Body)
			}
		}
		return nil
	})
	sc.Step(`^the answer is a plain page that names no ride$`, func() error {
		if rec.Code != 200 {
			return fmt.Errorf("the plain page is a %d", rec.Code)
		}
		names := []string{"Pine Ridge Loop"}
		if rd, err := app.store.Ride(app.rideSlug); err == nil {
			names = append(names, rd.Name)
		}
		for _, n := range names {
			if strings.Contains(answer(), n) {
				return fmt.Errorf("the plain page names %q", n)
			}
		}
		return namesNothing()
	})
	// The trip switch is the <select id="trip-switch-slug"> on /plan and
	// /driver; its private mark is "🔒 private" on the option's own line.
	switchOption := func(name string) (string, error) {
		body := rec.Body.String()
		i := strings.Index(body, `id="trip-switch-slug"`)
		if i < 0 {
			return "", fmt.Errorf("the answer (%d) carries no trip switch", rec.Code)
		}
		sel := body[i:]
		if j := strings.Index(sel, "</select>"); j >= 0 {
			sel = sel[:j]
		}
		for _, opt := range strings.Split(sel, "<option") {
			if strings.Contains(opt, ">"+name) {
				return opt, nil
			}
		}
		return "", fmt.Errorf("the trip switch has no option for %q", name)
	}
	sc.Step(`^the trip switch marks "([^"]*)" private$`, func(name string) error {
		opt, err := switchOption(name)
		if err != nil {
			return err
		}
		if !strings.Contains(opt, "🔒 private") {
			return fmt.Errorf("the option for %q is not marked private: %s", name, opt)
		}
		return nil
	})
	sc.Step(`^the trip switch does not mark "([^"]*)" private$`, func(name string) error {
		opt, err := switchOption(name)
		if err != nil {
			return err
		}
		if strings.Contains(opt, "private") {
			return fmt.Errorf("the option for %q is marked private: %s", name, opt)
		}
		return nil
	})
	sc.Step(`^the trip switch offers "([^"]*)"$`, func(label string) error {
		body := rec.Body.String()
		if !strings.Contains(body, `action="/driver/ride/`+hidden+`/visibility"`) || !strings.Contains(body, ">"+label+"</button>") {
			return fmt.Errorf("the answer (%d) offers no button %q posting to the shown trip's visibility", rec.Code, label)
		}
		return nil
	})
	sc.Step(`^the trip-keeper presses "Make [^"]* (public|private)" on "([^"]*)"$`, func(v, back string) {
		rec = doAs(t, app, kris, "POST", "/driver/ride/"+hidden+"/visibility", url.Values{"visibility": {v}, "back": {back}})
	})
	sc.Step(`^the keeper is sent back to "([^"]*)"$`, func(p string) error {
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != p {
			return fmt.Errorf("answered %d to %q, want 303 to %q: %s", rec.Code, rec.Header().Get("Location"), p, rec.Body)
		}
		return nil
	})
	sc.Step(`^the trip-keeper made the shown trip public$`, func() error {
		if w := doAs(t, app, kris, "POST", "/driver/ride/"+hidden+"/visibility", url.Values{"visibility": {"public"}}); w.Code != 200 {
			return fmt.Errorf("making it public answered %d", w.Code)
		}
		return nil
	})
	sc.Step(`^the rides list says "([^"]*)" is "([^"]*)" and "([^"]*)" is "([^"]*)"$`, func(s1, v1, s2, v2 string) error {
		var doc struct {
			Rides []struct {
				Slug       string `json:"slug"`
				Visibility string `json:"visibility"`
			} `json:"rides"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			return fmt.Errorf("rides.json: %v (%d)", err, rec.Code)
		}
		want := map[string]string{s1: v1, s2: v2}
		for _, r := range doc.Rides {
			if v, ok := want[r.Slug]; ok {
				if r.Visibility != v {
					return fmt.Errorf("%s is %q, want %q", r.Slug, r.Visibility, v)
				}
				delete(want, r.Slug)
			}
		}
		if len(want) > 0 {
			return fmt.Errorf("rides.json does not list %v", want)
		}
		return nil
	})
	sc.Step(`^the trip-keeper re-pushes "([^"]*)" without a visibility$`, func(name string) error {
		return push(hidden, name, "2031-02-13", "Secret Jetty", "Cove Harbor", "")
	})
	sc.Step(`^the trip-keeper pushes a ride "([^"]*)" with no visibility and the site shows it$`, func(name string) error {
		if err := push("open-prairie-run", name, "2031-04-01", "Prairie Start", "Prairie End", ""); err != nil {
			return err
		}
		return app.store.SetMeta(metaActiveRide, "open-prairie-run")
	})
	sc.Step(`^the site shows a later public ride "([^"]*)"$`, func(name string) error {
		if err := push("summit-dawn-run", name, "2031-03-01", "Summit Start", "Summit End", "public"); err != nil {
			return err
		}
		return app.store.SetMeta(metaActiveRide, "summit-dawn-run")
	})
	sc.Step(`^the trip-keeper pushes a ride whose visibility is "([^"]*)"$`, func(v string) {
		code = pushDoc(tripDoc("odd-lantern-run", "Odd Lantern Run", "2031-05-01", "Lantern Start", "Lantern End", v)).Code
	})
	sc.Step(`^the push is refused with a (\d+)$`, func(c int) error {
		if code != c {
			return fmt.Errorf("the push answered %d, want %d", code, c)
		}
		if _, err := app.store.Ride("odd-lantern-run"); err == nil {
			return fmt.Errorf("the refused ride was stored")
		}
		return nil
	})
}
