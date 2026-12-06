package main

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Drop Pin (Kris, 2026-11-18): one button in the header of every page, for
// anyone signed in, that stores where the phone is as a dot on the map. Ruled
// the same morning: a dot only, never a post. It is a trail point with source
// "pin" (trail_points.go), so it goes through publishPosition like every
// other point, and it never checks in at a stop or skips one.

// pinJS is one dropped pin on the map: a published point and its hour.
type pinJS struct {
	Lat  float64 `json:"lat"`
	Lng  float64 `json:"lng"`
	When string  `json:"when"`
}

// dropPin is POST /driver/pin: lat and lng from the phone.
func (a *App) dropPin(w http.ResponseWriter, r *http.Request) {
	lat, errLat := strconv.ParseFloat(strings.TrimSpace(r.PostFormValue("lat")), 64)
	lng, errLng := strconv.ParseFloat(strings.TrimSpace(r.PostFormValue("lng")), 64)
	if errLat != nil || errLng != nil || math.IsNaN(lat) || math.IsNaN(lng) ||
		lat < -90 || lat > 90 || lng < -180 || lng > 180 || (lat == 0 && lng == 0) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"status": "refused", "error": "no position from the phone"})
		return
	}
	if !a.dropTrailPoint(a.myRide(r), lat, lng, trailSourcePin, time.Now()) {
		writeJSON(w, http.StatusConflict, map[string]any{"status": "refused", "error": "no trip is under way to pin it on"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "dropped"})
}

// pinDelete is POST /driver/pin/{id}/delete: a pin dropped by mistake comes
// off the sender's own trip (myRide). A pin on any other trip answers exactly
// as no such pin does. Row: todo-roadtrip-a-dropped-pin-trail-point-has-no-delete-route.
func (a *App) pinDelete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	gone, err := a.store.DeletePin(a.myRide(r), id)
	if err != nil {
		http.Error(w, "could not delete the pin", http.StatusInternalServerError)
		return
	}
	if !gone {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, backTo(r, "/driver"), http.StatusSeeOther)
}

// pinRow is one dropped pin as the driver screen lists it, to delete it.
type pinRow struct {
	ID   int64
	When string
}

// myPins is a ride's dropped pins for the driver screen, newest first. A
// store error lists none.
func (a *App) myPins(rideSlug string) []pinRow {
	tps, err := a.store.TrailPoints(rideSlug)
	if err != nil {
		return nil
	}
	var out []pinRow
	for i := len(tps) - 1; i >= 0; i-- {
		if tp := tps[i]; tp.Source == trailSourcePin {
			out = append(out, pinRow{ID: tp.ID, When: localFmt(tp.OccurredAt, tp.TZ, fmtClock)})
		}
	}
	return out
}

// mapPins is a ride's dropped pins for the map, those on legs when legs is
// given (a leg page), oldest first. A store error draws no pins. vp is the
// viewer's visitor position setting: a delayed pin is not drawn yet, a
// coarsened one is drawn at two decimals.
func (a *App) mapPins(rideSlug string, legs []Leg, vp visitorPos) []pinJS {
	now := time.Now()
	tps, err := a.store.TrailPoints(rideSlug)
	if err != nil {
		return []pinJS{}
	}
	on := map[int64]bool{}
	for _, l := range legs {
		on[l.ID] = true
	}
	out := []pinJS{}
	for _, tp := range tps {
		if tp.Source != trailSourcePin || (len(on) > 0 && !on[tp.LegID]) {
			continue
		}
		la, ln, ok := vp.point(tp.Lat, tp.Lng, tp.OccurredAt, now)
		if !ok {
			continue
		}
		out = append(out, pinJS{Lat: la, Lng: ln, When: localFmt(tp.OccurredAt, tp.TZ, fmtClock)})
	}
	return out
}
