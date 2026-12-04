package main

// My ride: several trips run at once, and each signed-in person works on
// their own (spec-roadtrip-concurrent-travellers-each-signed-in-person-works-
// on-their-own-trip-and-the-ride-the-site-shows-is-only-what-a-visitor-sees).
//
// activeSlug is the ride the site shows: what a visitor and the push token
// see and write. myRide is the ride a signed-in person works on. Every driver
// route reads myRide; nothing in an address names it. The choice is data per
// person in meta (user_ride:<name>) and is set only by POST /driver/ride/mine.

import (
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

func metaUserRideKey(name string) string { return "user_ride:" + name }

// myRide is the ride this request works on:
//  1. the ride the signed-in person chose, if it is still in the database and
//     they may ride it;
//  2. else, for a driver (not an admin): the ride the site shows when they are
//     on it, otherwise the first ride they are assigned to that is active,
//     otherwise the first ride they are assigned to that exists;
//  3. else the ride the site shows.
//
// A visitor, the push token and an unbound client token get the ride the
// site shows; a client token bound to a trip gets that trip while it exists.
func (a *App) myRide(r *http.Request) string {
	active := a.activeSlug()
	if a.auth.pushAuthed(r) {
		if t, ok := a.auth.clientToken(r); ok && t.Ride != "" {
			if _, err := a.store.Ride(t.Ride); err == nil {
				return t.Ride
			}
		}
		return active
	}
	u, ok := a.auth.sessionUser(r)
	if !ok {
		return active
	}
	if v, ok := a.store.Meta(metaUserRideKey(u.Name)); ok && v != "" && u.mayRide(v, active) {
		if _, err := a.store.Ride(v); err == nil {
			return v
		}
	}
	if u.Role == roleAdmin || u.mayRide(active, active) {
		return active
	}
	first, today := "", ""
	for _, s := range u.Rides {
		if _, err := a.store.Ride(s); err != nil {
			continue
		}
		if first == "" {
			first = s
		}
		if today == "" {
			today = time.Now().In(loadLoc(a.rideZone(s))).Format("2006-01-02")
		}
		if a.tripState(s, today) == tripActive {
			return s
		}
	}
	if first != "" {
		return first
	}
	return active
}

// homeSlug is the ride a page is drawn from when the address names none: a
// signed-in person's own ride, a bound client token's trip, else the ride the
// site shows.
func (a *App) homeSlug(r *http.Request) string {
	if _, ok := a.auth.sessionUser(r); ok && !a.auth.pushAuthed(r) {
		return a.myRide(r)
	}
	if t, ok := a.auth.clientToken(r); ok && t.Ride != "" {
		return a.myRide(r)
	}
	return a.activeSlug()
}

// loadMyRide is loadRide for the ride this request works on.
func (a *App) loadMyRide(r *http.Request) (*rideView, error) { return a.loadRideSlug(a.myRide(r)) }

// slugFinished is rideFinished for a named ride.
func (a *App) slugFinished(slug string) bool {
	rv, err := a.loadRideSlug(slug)
	return err == nil && rideFinished(rv.Legs)
}

// Trip states. A trip's state is its own, never read against the ride the
// site shows: several trips may be active at once.
const (
	tripFinished = "finished"
	tripPlanning = "planning"
	tripActive   = "active"
)

// tripState is finished (the rideFinished rule), planning (not started, not
// opened, and its start date after today), or active. today is a
// YYYY-MM-DD date; "" reads today in the ride's own zone.
func (a *App) tripState(slug, today string) string {
	rv, err := a.loadRideSlug(slug)
	if err != nil {
		return ""
	}
	if rideFinished(rv.Legs) {
		return tripFinished
	}
	if today == "" {
		today = time.Now().In(loadLoc(a.rideZone(slug))).Format("2006-01-02")
	}
	if !driveStarted(rv.Legs) && !a.tripOpened(slug) && rv.Ride.StartDate > today {
		return tripPlanning
	}
	return tripActive
}

// myTrip is one line of the driver screen's "My trips".
type myTrip struct {
	Slug, Name, StartDate, State string
	Mine                         bool // the trip this person works on now
	Shown                        bool // the trip the site shows
}

// myTrips lists the trips this signed-in person may ride (an admin: every
// trip on the volume and the ride the site shows), oldest first, each with
// its state. A private trip they may not ride is never in it. nil for the
// push token and a visitor.
func (a *App) myTrips(r *http.Request) []myTrip {
	if a.auth.pushAuthed(r) {
		return nil
	}
	u, ok := a.auth.sessionUser(r)
	if !ok {
		return nil
	}
	rides, err := a.store.Rides()
	if err != nil {
		return nil
	}
	active, mine := a.activeSlug(), a.myRide(r)
	var out []myTrip
	for _, c := range rides { // ordered by start date, then slug
		if !u.mayRide(c.Slug, active) {
			continue
		}
		if u.Role == roleAdmin && c.Slug != active && c.Slug != mine && !a.hasTripFile(c.Slug) {
			continue // the embedded history stays out of an admin's list, as in the switch
		}
		out = append(out, myTrip{Slug: c.Slug, Name: c.Name, StartDate: c.StartDate,
			State: a.tripState(c.Slug, ""), Mine: c.Slug == mine, Shown: c.Slug == active})
	}
	return out
}

// rideMine is POST /driver/ride/mine: ride=<slug> sets the trip this signed-in
// person works on. 403, and nothing changes, when they may not ride it (or
// may not be told it exists); the push token is not a person and has no
// choice to set. A browser is sent back to /driver, curl gets JSON.
func (a *App) rideMine(w http.ResponseWriter, r *http.Request) {
	u, ok := a.auth.sessionUser(r)
	if !ok || a.auth.pushAuthed(r) {
		http.Error(w, "the push token has no trip of its own: sign in", http.StatusForbidden)
		return
	}
	slug := strings.TrimSpace(r.PostFormValue("ride"))
	if !validSlug(slug) {
		http.Error(w, "ride is not a ride slug", http.StatusBadRequest)
		return
	}
	if !u.mayRide(slug, a.activeSlug()) {
		log.Printf("refused: %s chose a ride they are not assigned to", u.Name)
		http.Error(w, "not your ride: an admin has not assigned you to it", http.StatusForbidden)
		return
	}
	if _, err := a.store.Ride(slug); err != nil {
		http.Error(w, "no such ride", http.StatusNotFound)
		return
	}
	if err := a.store.SetMeta(metaUserRideKey(u.Name), slug); err != nil {
		http.Error(w, "could not save your trip", http.StatusInternalServerError)
		return
	}
	log.Printf("my ride: %s works on %s", u.Name, slug)
	if wantsHTML(r) {
		http.Redirect(w, r, "/driver", http.StatusSeeOther)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "ride": slug, "user": u.Name})
}

// rideOfLeg is the ride a leg belongs to, "" when there is no such leg. A
// write that already holds a row (a checkpoint, a post) reads its ride from
// the row, never from the request.
func (s *Store) rideOfLeg(id int64) string {
	var slug string
	if err := s.db.QueryRow(`SELECT ride_slug FROM legs WHERE id=?`, id).Scan(&slug); err != nil {
		return ""
	}
	return slug
}

// hasTripFile reports whether ride slug was pushed to the volume.
func (a *App) hasTripFile(slug string) bool {
	if !validSlug(slug) {
		return false
	}
	_, err := os.Stat(tripPath(a.dataDir, slug))
	return err == nil
}
