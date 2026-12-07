package main

// Per-ride visibility (Kris, 2026-12-01): "We will be stingy with what we show
// the public, perhaps not even where I am going. This is a private itinerary."
//
// SITE_VISIBILITY (handlers.go, visibility) still opens or closes the whole
// site. A ride's own visibility is a second, finer gate under it:
//
//   - A ride is public unless it is marked private. The mark is data in the
//     meta table, ride_visibility:<slug>, beside the active-ride key, so it is
//     read per request and changes without a deploy.
//   - A trip document may say "visibility": "public" or "private" in its ride
//     block; applyTrip stores it, on a push and on boot alike. A document that
//     says nothing leaves the stored mark as it is, so a re-push can never open
//     a private ride by accident. Any other value refuses the push whole.
//   - The trip-keeper sets it by hand with POST /driver/ride/{slug}/visibility.
//   - A private ride is seen only by a signed-in user who may ride it (an
//     admin, and the push token, ride every ride). Everyone else is told
//     nothing of it: not its name, dates, plan, map, photos, music or card.
//   - While the ride the site shows is private, a visitor's pages are drawn
//     from shownSlug: the most recent public ride that started before it, or
//     none, and then a plain page. The driver pages keep the active ride.

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
)

const (
	visibilityPublic  = "public"
	visibilityPrivate = "private"
)

func rideVisibilityKey(slug string) string { return "ride_visibility:" + slug }

// ridePrivate reports whether ride slug is marked private.
func (a *App) ridePrivate(slug string) bool {
	v, ok := a.store.Meta(rideVisibilityKey(slug))
	return ok && v == visibilityPrivate
}

// rideVisibility is the stored mark as a word, public by default.
func (a *App) rideVisibility(slug string) string {
	if a.ridePrivate(slug) {
		return visibilityPrivate
	}
	return visibilityPublic
}

// mayView says whether this request may be told anything of ride slug.
func (a *App) mayView(r *http.Request, slug string) bool {
	if !a.ridePrivate(slug) {
		return true
	}
	return a.auth.IsAuthed(r) && a.auth.mayRide(r, slug, a.activeSlug())
}

// shownSlug is the ride the pages are drawn from for this request when the
// address names none: a signed-in person's own ride (myRide), else the ride
// the site shows, when the request may see it; else the most recent public
// ride; else "" (a plain page).
func (a *App) shownSlug(r *http.Request) string {
	home := a.homeSlug(r)
	if a.mayView(r, home) {
		return home
	}
	return a.lastPublicSlug(home)
}

// visitorSlug is shownSlug for a request that carries no session: what a
// crawler, a card fetcher or a stranger is shown.
func (a *App) visitorSlug() string {
	active := a.activeSlug()
	if !a.ridePrivate(active) {
		return active
	}
	return a.lastPublicSlug(active)
}

// lastPublicSlug is the public ride that started most recently before the
// active one. A ride that starts later is a next trip, which a visitor is
// never told about (ridepick.go), so it is never the stand-in.
func (a *App) lastPublicSlug(active string) string {
	rides, err := a.store.Rides()
	if err != nil {
		return ""
	}
	start := ""
	for _, c := range rides {
		if c.Slug == active {
			start = c.StartDate
		}
	}
	best := ""
	for _, c := range rides { // ordered by start date, then slug
		if c.Slug == active || a.ridePrivate(c.Slug) {
			continue
		}
		if start != "" && c.StartDate > start {
			continue
		}
		best = c.Slug
	}
	return best
}

// docVisibility reads "visibility" from a trip document's ride block: "" when
// it says nothing, else public or private. Any other value is an error.
func docVisibility(raw []byte) (string, error) {
	var head struct {
		Ride struct {
			Visibility *string `json:"visibility"`
		} `json:"ride"`
	}
	if err := json.Unmarshal(raw, &head); err != nil || head.Ride.Visibility == nil {
		return "", nil // a document that does not parse is refused elsewhere
	}
	switch v := strings.TrimSpace(*head.Ride.Visibility); v {
	case visibilityPublic, visibilityPrivate:
		return v, nil
	default:
		return "", fmt.Errorf("ride.visibility %q must be %q or %q", v, visibilityPublic, visibilityPrivate)
	}
}

// setRideVisibility stores the mark. Public is stored too, as a deliberate
// opening, rather than deleted.
func (s *Store) setRideVisibility(slug, v string) error {
	return s.SetMeta(rideVisibilityKey(slug), v)
}

// rideVisibilitySet is POST /driver/ride/{slug}/visibility, the trip-keeper's
// switch: form or JSON field visibility=public|private.
func (a *App) rideVisibilitySet(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !validSlug(slug) {
		http.Error(w, "not a ride slug", http.StatusBadRequest)
		return
	}
	if _, err := a.store.Ride(slug); err != nil {
		http.Error(w, "no such ride", http.StatusNotFound)
		return
	}
	v := r.PostFormValue("visibility")
	if v == "" && strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var body struct {
			Visibility string `json:"visibility"`
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
		_ = json.Unmarshal(b, &body)
		v = body.Visibility
	}
	v = strings.TrimSpace(v)
	if v != visibilityPublic && v != visibilityPrivate {
		http.Error(w, "visibility must be public or private", http.StatusBadRequest)
		return
	}
	if err := a.store.setRideVisibility(slug, v); err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	log.Printf("ride %s is now %s", slug, v)
	// The trip switch's form names the page it came from; only the two pages
	// that carry the switch are accepted, so the field is never a redirect to
	// anywhere else. Without it the answer stays JSON, as curl expects.
	if back := r.PostFormValue("back"); back == "/plan" || back == "/driver" {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "slug": slug, "visibility": v})
}

// mediaGate closes a private ride's photo files to anyone who may not see
// that ride. A file is a private ride's when a post of that ride carries it
// and no post of a ride the request may see does. A file no post carries is
// left as it was.
func (a *App) mediaGate(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(r.URL.Path, "/media/")
		slugs, err := a.store.RidesOfMedia(rel)
		if err != nil {
			http.Error(w, "database error", http.StatusInternalServerError)
			return
		}
		if len(slugs) > 0 {
			open, private := false, false
			for _, s := range slugs {
				if a.ridePrivate(s) {
					private = true
				}
				if a.mayView(r, s) {
					open = true
				}
			}
			if !open {
				http.NotFound(w, r)
				return
			}
			if private {
				// No shared cache may keep a private ride's photo.
				w.Header().Set("Cache-Control", "private, no-store")
				h.ServeHTTP(&noCacheOverride{ResponseWriter: w}, r)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

// noCacheOverride keeps "private, no-store" on the answer whatever the file
// server's wrapper sets after it.
type noCacheOverride struct{ http.ResponseWriter }

func (n *noCacheOverride) WriteHeader(code int) {
	n.Header().Set("Cache-Control", "private, no-store")
	n.ResponseWriter.WriteHeader(code)
}
func (n *noCacheOverride) Write(b []byte) (int, error) {
	n.Header().Set("Cache-Control", "private, no-store")
	return n.ResponseWriter.Write(b)
}
func (n *noCacheOverride) Unwrap() http.ResponseWriter { return n.ResponseWriter }

// RidesOfMedia lists the rides whose posts carry the photo file rel, as the
// original or the thumbnail.
func (s *Store) RidesOfMedia(rel string) ([]string, error) {
	rows, err := s.db.Query(`SELECT DISTINCT l.ride_slug FROM photos ph
	  JOIN posts p ON p.photo_id = ph.id JOIN legs l ON l.id = p.leg_id
	  WHERE ph.path = ? OR ph.thumb_path = ?`, rel, rel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// plainPage is what a visitor is shown at / when no ride may be shown: no
// name, no date, no map.
func plainPage(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex"><title>Roadtrip</title>
<link rel="stylesheet" href="/static/css/app.css"></head>
<body><main class="plain"><h1>Roadtrip</h1><p>Nothing to show here just now.</p></main></body></html>
`)
}
