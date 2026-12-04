package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Drivers are assigned to rides (Kris, 2026-11-07). The active ride of
// activeTripApp is fixtureSlug; the other ride in its database is app.rideSlug.

func ridesApp(t *testing.T) (app *App, ann, bob, admin *http.Cookie) {
	t.Helper()
	app = activeTripApp(t)
	ann = asUser(t, app, "ann", roleEditor)
	bob = asUser(t, app, "bob", roleEditor)
	admin = asUser(t, app, "root", roleAdmin)
	if err := app.auth.users.setRides("ann", []string{fixtureSlug}); err != nil {
		t.Fatal(err)
	}
	if err := app.auth.users.setRides("bob", []string{app.rideSlug}); err != nil {
		t.Fatal(err)
	}
	return
}

// shownPostCount is how many posts the ride the site shows holds.
func shownPostCount(t *testing.T, app *App) int {
	t.Helper()
	ps, err := app.store.Posts(app.activeSlug(), 0)
	if err != nil {
		t.Fatal(err)
	}
	return len(ps)
}

// A driver on no ride is refused every driver read and write; a driver of
// another ride works on that ride (my ride, my_ride.go) and nothing they send
// reaches the ride the site shows; an admin and the push token are on every
// ride. Concurrent travellers, 2026-12-03: bob used to get a 403 here too.
func TestDriverIsRefusedOnARideTheyAreNotAssignedTo(t *testing.T) {
	app, ann, bob, admin := ridesApp(t)
	zed := asUser(t, app, "zed", roleEditor)
	if err := app.auth.users.setRides("zed", []string{}); err != nil {
		t.Fatal(err)
	}
	reads := []string{"/route.geojson", "/driver/post", "/driver/posts.json", "/driver/lodging"}
	for _, p := range reads {
		if w := doAs(t, app, ann, "GET", p, nil); w.Code != http.StatusOK {
			t.Errorf("ann (on the ride) GET %s: %d, want 200", p, w.Code)
		}
		if w := doAs(t, app, zed, "GET", p, nil); w.Code != http.StatusForbidden {
			t.Errorf("zed (on no ride) GET %s: %d, want 403", p, w.Code)
		}
		if w := doAs(t, app, admin, "GET", p, nil); w.Code != http.StatusOK {
			t.Errorf("admin GET %s: %d, want 200", p, w.Code)
		}
		if w := send(t, app, "GET", p, testToken, "", nil); w.Code != http.StatusOK {
			t.Errorf("push token GET %s: %d, want 200", p, w.Code)
		}
	}
	// bob's posts.json is his own ride's: none of the shown ride's posts.
	if w := doAs(t, app, bob, "GET", "/driver/posts.json", nil); w.Code != http.StatusOK || strings.Contains(w.Body.String(), fixtureSlug) {
		t.Errorf("bob's posts.json: %d, or it names the shown ride", w.Code)
	}
	writes := []string{"/driver/post", "/driver/lodging", "/driver/plan", "/driver/checkpoint/1/arrive",
		"/driver/post/1/delete", "/driver/post/1/pin", "/driver/post/1/edit"}
	before := shownPostCount(t, app)
	for _, p := range writes {
		if w := doAs(t, app, zed, "POST", p, url.Values{"x": {"1"}}); w.Code != http.StatusForbidden {
			t.Errorf("zed POST %s: %d, want 403", p, w.Code)
		}
		_ = postNote(t, app, bob, "", p, "written by bob")
		if w := doAs(t, app, ann, "POST", p, url.Values{"x": {"1"}}); w.Code == http.StatusForbidden {
			t.Errorf("ann POST %s: refused as not her ride", p)
		}
	}
	if got := shownPostCount(t, app); got != before {
		t.Errorf("the shown ride went from %d post(s) to %d while bob wrote", before, got)
	}
	if w := doAs(t, app, zed, "GET", "/driver/post/1/edit", nil); w.Code != http.StatusForbidden {
		t.Errorf("zed GET post edit: %d, want 403", w.Code)
	}
}

// Naming a ride in the address changes nothing: a request works on its
// sender's own ride. Naming the shown ride lets neither a driver on no ride
// in, nor a driver of another ride write to it (it used to: the named ride was
// checked and the shown ride was written).
func TestDriverCannotReachAnotherRideByNamingIt(t *testing.T) {
	app, ann, bob, _ := ridesApp(t)
	other := app.rideSlug
	zed := asUser(t, app, "zed", roleEditor)
	if err := app.auth.users.setRides("zed", []string{}); err != nil {
		t.Fatal(err)
	}
	if w := doAs(t, app, ann, "GET", "/driver/posts.json?ride="+other, nil); w.Code != http.StatusOK {
		t.Errorf("ann on the shown ride, naming %s: %d, want 200 (the name is ignored)", other, w.Code)
	}
	for _, p := range []string{"/driver/posts.json?ride=" + fixtureSlug, "/driver/post?ride=" + fixtureSlug, "/route.geojson?ride=" + fixtureSlug} {
		if w := doAs(t, app, zed, "GET", p, nil); w.Code != http.StatusForbidden {
			t.Errorf("zed naming the shown ride on GET %s: %d, want 403", p, w.Code)
		}
	}
	if w := doAs(t, app, bob, "GET", "/driver/posts.json?ride="+fixtureSlug, nil); strings.Contains(w.Body.String(), fixtureSlug) {
		t.Errorf("bob naming the shown ride was answered from it")
	}
	before := shownPostCount(t, app)
	_ = postNote(t, app, bob, "", "/driver/post?ride="+fixtureSlug, "written by bob")
	if got := shownPostCount(t, app); got != before {
		t.Errorf("bob POST /driver/post?ride=%s reached the shown ride", fixtureSlug)
	}
}

// The nav and tool bar show a driver only what their ride has: a driver on no
// ride gets no tools; bob's front page is his own ride, not the shown one.
func TestNavShowsOnlyTheDriversRides(t *testing.T) {
	app, ann, bob, admin := ridesApp(t)
	zed := asUser(t, app, "zed", roleEditor)
	if err := app.auth.users.setRides("zed", []string{}); err != nil {
		t.Fatal(err)
	}
	tools := []string{`href="/driver/post"`}
	for _, c := range []struct {
		who  string
		ck   *http.Cookie
		want bool
	}{{"ann", ann, true}, {"zed", zed, false}, {"admin", admin, true}} {
		home := doAs(t, app, c.ck, "GET", "/", nil).Body.String()
		for _, l := range tools {
			if got := strings.Contains(home, l); got != c.want {
				t.Errorf("%s front page has %s = %v, want %v", c.who, l, got, c.want)
			}
		}
	}
	shown, err := app.store.Ride(fixtureSlug)
	if err != nil {
		t.Fatal(err)
	}
	if home := doAs(t, app, bob, "GET", "/", nil).Body.String(); strings.Contains(home, `<span class="mast-title">`+shown.Name+`<`) {
		t.Errorf("bob's front page is the shown ride, not his own")
	}
}

// A driver with no assignment list (written before assignment) keeps the active
// ride; boot pins that list; a later switch of the active ride leaves them on
// the ride they were pinned to (it used to refuse them: the site switch now
// moves only what a visitor sees).
func TestLegacyUserKeepsTheActiveRideAndIsPinned(t *testing.T) {
	app := activeTripApp(t)
	old := asUser(t, app, "old", roleEditor)
	if u, _ := app.auth.users.get("old"); u.Rides != nil {
		t.Fatalf("a fresh user has a list: %v", u.Rides)
	}
	if w := doAs(t, app, old, "GET", "/driver/lodging", nil); w.Code != http.StatusOK {
		t.Fatalf("legacy user on the active ride: %d, want 200", w.Code)
	}
	n, err := app.auth.users.migrateLegacyRides(app.activeSlug())
	if err != nil || n != 1 {
		t.Fatalf("migrate = %d, %v; want 1 user pinned", n, err)
	}
	if u, _ := app.auth.users.get("old"); len(u.Rides) != 1 || u.Rides[0] != fixtureSlug {
		t.Fatalf("pinned to %v, want [%s]", u.Rides, fixtureSlug)
	}
	if n, _ := app.auth.users.migrateLegacyRides(app.activeSlug()); n != 0 {
		t.Errorf("second migrate pinned %d, want 0", n)
	}
	postForm(t, app, "/driver/ride/active", url.Values{"slug": {app.rideSlug}})
	if w := doAs(t, app, old, "GET", "/driver/lodging", nil); w.Code != http.StatusOK {
		t.Errorf("after the active ride moved, the pinned user: %d, want 200", w.Code)
	}
	req := httptest.NewRequest("GET", "/driver", nil)
	req.AddCookie(old)
	if got := app.myRide(req); got != fixtureSlug {
		t.Errorf("after the active ride moved, the pinned user works on %s, want %s", got, fixtureSlug)
	}
}

// Assignments survive a restart: the file carries the list, an empty list stays empty.
func TestRideAssignmentsPersist(t *testing.T) {
	dir := t.TempDir()
	s := newUserStore(filepath.Join(dir, usersFile))
	if err := s.create("ann", "h", roleEditor); err != nil {
		t.Fatal(err)
	}
	if err := s.create("zed", "h", roleEditor); err != nil {
		t.Fatal(err)
	}
	if err := s.setRides("ann", []string{"b", "a", "a"}); err != nil {
		t.Fatal(err)
	}
	if err := s.setRides("zed", nil); err != nil {
		t.Fatal(err)
	}
	s2 := newUserStore(filepath.Join(dir, usersFile))
	if err := s2.load(); err != nil {
		t.Fatal(err)
	}
	a, _ := s2.get("ann")
	z, _ := s2.get("zed")
	if strings.Join(a.Rides, ",") != "a,b" {
		t.Errorf("ann rides = %v, want [a b]", a.Rides)
	}
	if z.Rides == nil || len(z.Rides) != 0 {
		t.Errorf("zed rides = %#v, want an empty non-nil list", z.Rides)
	}
	if !a.mayRide("a", "x") || a.mayRide("x", "x") || !(User{Role: roleAdmin}).mayRide("anything", "x") {
		t.Error("mayRide: assigned yes, unassigned no, admin always")
	}
	_ = os.Remove(filepath.Join(dir, usersFile))
}

// /driver/users: an admin assigns rides; an editor cannot; unknown rides are refused.
func TestAdminAssignsRidesOnTheUsersPage(t *testing.T) {
	app, ann, bob, admin := ridesApp(t)
	page := doAs(t, app, admin, "GET", "/driver/users", nil).Body.String()
	if !strings.Contains(page, fixtureSlug) || !strings.Contains(page, app.rideSlug) {
		t.Errorf("users page does not list the rides")
	}
	set := func(c *http.Cookie, rides ...string) *httpResult {
		w := doAs(t, app, c, "POST", "/driver/users/bob/rides", url.Values{"ride": rides})
		return &httpResult{w.Code}
	}
	if r := set(ann, fixtureSlug); r.code != http.StatusForbidden {
		t.Errorf("an editor assigning rides: %d, want 403", r.code)
	}
	if r := set(admin, "no-such-ride"); r.code != http.StatusBadRequest {
		t.Errorf("assigning an unknown ride: %d, want 400", r.code)
	}
	if r := set(admin, fixtureSlug, app.rideSlug); r.code != http.StatusFound {
		t.Fatalf("assign: %d, want 302", r.code)
	}
	if w := doAs(t, app, bob, "GET", "/driver/lodging", nil); w.Code != http.StatusOK {
		t.Errorf("bob after being assigned the active ride: %d, want 200", w.Code)
	}
	if r := set(admin); r.code != http.StatusFound {
		t.Fatalf("unassign all: %d", r.code)
	}
	if w := doAs(t, app, bob, "GET", "/driver/lodging", nil); w.Code != http.StatusForbidden {
		t.Errorf("bob after being unassigned: %d, want 403", w.Code)
	}
}

type httpResult struct{ code int }

// FreeLance Destined has no ride: a driver on no ride still signs in, switches
// to it and gets its HUD, with none of the ride's data.
func TestFreeLanceStaysAvailableToADriverOnNoRide(t *testing.T) {
	app, _, _, _ := ridesApp(t)
	app.auth.users.create("nora", "h", roleEditor)
	app.auth.users.setRides("nora", nil)
	nora := asUser(t, app, "nora", roleEditor)
	if w := doAs(t, app, nora, "GET", "/driver/hud.json", nil); w.Code != http.StatusForbidden {
		t.Errorf("trip HUD for a driver on no ride: %d, want 403", w.Code)
	}
	if w := doAs(t, app, nora, "GET", "/driver", nil); w.Code != http.StatusOK {
		t.Fatalf("driver home for a driver on no ride: %d, want 200", w.Code)
	} else if strings.Contains(w.Body.String(), fixtureSlug) || strings.Contains(w.Body.String(), `href="/driver/lodging"`) {
		t.Error("the home screen shows a ride the driver is not on")
	}
	if w := doAs(t, app, nora, "POST", "/driver/freelance/mode", url.Values{"mode": {"destined"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("freelance mode: %d, want 303", w.Code)
	}
	if w := doAs(t, app, nora, "GET", "/driver/hud.json", nil); w.Code != http.StatusOK {
		t.Errorf("destined HUD for a driver on no ride: %d, want 200", w.Code)
	} else if strings.Contains(w.Body.String(), `"leg_slug":"`+"l") && strings.Contains(w.Body.String(), `"day_total":`) && !strings.Contains(w.Body.String(), `"day_total":0`) {
		t.Error("destined HUD carries the ride's data")
	}
}
