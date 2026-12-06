package main

// What a signed-out visitor is told about where the car is and when a private
// place was left. Ruled 2026-12-06 (todo-roadtrip-audit-2026-11-16-kris-rules-
// whether-the-public-site-may-show-the-cars-live-position-to-100-m-and-the-
// time-home-was-left), options (c) and (b):
//
//   - (c), always: a visitor never sees a clock time at a fuzzed checkpoint
//     (the home start, a host's stop). The row still says Left or Arrived;
//     the time is the trip-keeper's alone (hideClock).
//   - (b), per ride and off by default: the live position a visitor reads
//     (a play's point on /tracks.json and the Ride page, the trail points of
//     the public driven line, a dropped pin) can be delayed by N hours or
//     coarsened to two decimals, about a kilometre. "Live from the road" is
//     the product, so a ride says nothing and stays live until its keeper
//     turns this on with POST /driver/ride/{slug}/visitor-position.
//
// A signed-in person (a session or the push token) is never filtered.

import (
	"encoding/json"
	"io"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	visitorPosLive   = "live"
	visitorPosCoarse = "coarse"
	visitorPosDelay  = "delay"
	// visitorDelayMaxHours bounds the delay: three days is longer than any
	// one leg, and a bigger number is more likely a typo than a wish.
	visitorDelayMaxHours = 72
)

// visitorPos is one ride's setting. Hours is read only with Mode delay.
type visitorPos struct {
	Mode  string `json:"mode"`
	Hours int    `json:"hours,omitempty"`
}

func visitorPosKey(slug string) string { return "ride_visitor_position:" + slug }

// String is the stored form: live, coarse or delay:<hours>.
func (vp visitorPos) String() string {
	if vp.Mode == visitorPosDelay {
		return visitorPosDelay + ":" + strconv.Itoa(vp.Hours)
	}
	if vp.Mode == visitorPosCoarse {
		return visitorPosCoarse
	}
	return visitorPosLive
}

// parseVisitorPos reads the stored form. Anything it cannot read is live: the
// default, and the product.
func parseVisitorPos(s string) visitorPos {
	s = strings.TrimSpace(s)
	if s == visitorPosCoarse {
		return visitorPos{Mode: visitorPosCoarse}
	}
	if h, ok := strings.CutPrefix(s, visitorPosDelay+":"); ok {
		if n, err := strconv.Atoi(h); err == nil && n >= 1 && n <= visitorDelayMaxHours {
			return visitorPos{Mode: visitorPosDelay, Hours: n}
		}
	}
	return visitorPos{Mode: visitorPosLive}
}

// visitorPosition is ride slug's stored setting, live when none is stored.
func (a *App) visitorPosition(slug string) visitorPos {
	v, _ := a.store.Meta(visitorPosKey(slug))
	return parseVisitorPos(v)
}

// visitorPosFor is the setting that applies to this request: live for anyone
// signed in, the ride's own setting for a visitor.
func (a *App) visitorPosFor(r *http.Request, slug string) visitorPos {
	if r != nil && a.auth.IsAuthed(r) {
		return visitorPos{Mode: visitorPosLive}
	}
	return a.visitorPosition(slug)
}

// point is a stored, already published point as this setting shows it at now.
// ok is false when the point is not shown at all (delayed, or a time that
// cannot be read under a delay).
func (vp visitorPos) point(lat, lng float64, at string, now time.Time) (float64, float64, bool) {
	switch vp.Mode {
	case visitorPosCoarse:
		return math.Round(lat*100) / 100, math.Round(lng*100) / 100, true
	case visitorPosDelay:
		t, ok := parseUTC(at)
		if !ok || now.Sub(t) < time.Duration(vp.Hours)*time.Hour {
			return 0, 0, false
		}
	}
	return lat, lng, true
}

// plays applies the setting to plays' points: a play keeps its music and its
// time, and loses or coarsens only its point.
func (vp visitorPos) plays(ps []Play, now time.Time) []Play {
	if vp.Mode == visitorPosLive || vp.Mode == "" {
		return ps
	}
	out := make([]Play, len(ps))
	for i, p := range ps {
		out[i] = vp.play(p, now)
	}
	return out
}

func (vp visitorPos) play(p Play, now time.Time) Play {
	if p.Lat == nil || p.Lng == nil {
		return p
	}
	la, ln, ok := vp.point(*p.Lat, *p.Lng, p.StartedAt, now)
	if !ok {
		p.Lat, p.Lng = nil, nil
		return p
	}
	p.Lat, p.Lng = &la, &ln
	return p
}

// hideClock says whether a checkpoint's clock time is kept from this viewer:
// a visitor at a fuzzed checkpoint (ruling (c)).
func hideClock(c Checkpoint, authed bool) bool {
	return !authed && c.Precision == precisionFuzzed
}

// hideMapClocks blanks the arrival text of every fuzzed checkpoint in a map
// payload a visitor is sent.
func hideMapClocks(m mapJS, authed bool) mapJS {
	if authed {
		return m
	}
	for i := range m.Checkpoints {
		if m.Checkpoints[i].Precision == precisionFuzzed {
			m.Checkpoints[i].Arrived = ""
		}
	}
	return m
}

// rideVisitorPositionSet is POST /driver/ride/{slug}/visitor-position, the
// trip-keeper's switch: form or JSON fields mode=live|coarse|delay and, for
// delay, hours=1..72.
func (a *App) rideVisitorPositionSet(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !validSlug(slug) {
		http.Error(w, "not a ride slug", http.StatusBadRequest)
		return
	}
	if _, err := a.store.Ride(slug); err != nil {
		http.Error(w, "no such ride", http.StatusNotFound)
		return
	}
	mode, hours := r.PostFormValue("mode"), r.PostFormValue("hours")
	if mode == "" && strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var body struct {
			Mode  string `json:"mode"`
			Hours int    `json:"hours"`
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
		_ = json.Unmarshal(b, &body)
		mode, hours = body.Mode, strconv.Itoa(body.Hours)
	}
	vp := visitorPos{Mode: strings.TrimSpace(mode)}
	switch vp.Mode {
	case visitorPosLive, visitorPosCoarse:
	case visitorPosDelay:
		n, err := strconv.Atoi(strings.TrimSpace(hours))
		if err != nil || n < 1 || n > visitorDelayMaxHours {
			http.Error(w, "hours must be a whole number from 1 to 72", http.StatusBadRequest)
			return
		}
		vp.Hours = n
	default:
		http.Error(w, "mode must be live, coarse or delay", http.StatusBadRequest)
		return
	}
	if err := a.store.SetMeta(visitorPosKey(slug), vp.String()); err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	log.Printf("ride %s visitor position is now %s", slug, vp)
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "slug": slug, "visitor_position": vp})
}
