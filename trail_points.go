package main

import (
	"database/sql"
	"net/http"
	"time"
)

// Trail points. A Chester ask and a track play each say where the car is, and
// until 2026-11-14 neither left a mark: the been-here line read only posts.
// A trail point is one row (ride, leg, time, tz, point, source), written when
// the phone sent a position with an ask or a play start. It is not a post: it
// has no title, no photo, no pin on the map, and nothing lists it.
//
// The point stored is the PUBLISHED one. dropTrailPoint runs the phone's point
// through publishPosition (the store's fuzz seam) before the row is written, so
// a private place's point is its snapped cell and every other point is rounded
// to three decimals. No raw coordinate is stored, logged or rendered.

const (
	trailSourceChester = "chester"
	trailSourcePlay    = "play"
	// trailSourcePin is a Drop Pin tap (drop_pin.go): the one trail point that
	// is drawn on the map, as a dot.
	trailSourcePin = "pin"
	// trailSourceHUD is the driver screen's own fix (hud.go): private, read only
	// to drop passed routing points, never part of the public trail.
	trailSourceHUD = "hud"
)

// TrailPoint is one stored point of the car's trail.
type TrailPoint struct {
	ID         int64
	RideSlug   string
	LegID      int64
	OccurredAt string // RFC3339 UTC
	TZ         string
	Lat, Lng   float64
	Source     string
}

// AddTrailPoint stores a point that is ALREADY published. Callers go through
// dropTrailPoint, which is the only one that publishes it.
func (s *Store) AddTrailPoint(t TrailPoint) error {
	_, err := s.db.Exec(`INSERT INTO trail_points(ride_slug, leg_id, occurred_at, tz, lat, lng, source) VALUES(?,?,?,?,?,?,?)`,
		t.RideSlug, t.LegID, t.OccurredAt, t.TZ, t.Lat, t.Lng, t.Source)
	return err
}

// TrailPoints is a ride's trail points, oldest first.
func (s *Store) TrailPoints(rideSlug string) ([]TrailPoint, error) {
	rows, err := s.db.Query(`SELECT id, ride_slug, leg_id, occurred_at, tz, lat, lng, source FROM trail_points
	  WHERE ride_slug=? ORDER BY occurred_at, id`, rideSlug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TrailPoint
	for rows.Next() {
		var t TrailPoint
		if err := rows.Scan(&t.ID, &t.RideSlug, &t.LegID, &t.OccurredAt, &t.TZ, &t.Lat, &t.Lng, &t.Source); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// dropTrailPoint records where the car is, from a phone position that came with
// an ask or a play start. The point goes through publishPosition first. A ride
// that cannot be read or a write that fails drops nothing and is no error to
// the caller: a trail point is a courtesy to the map, never a reason to fail an
// ask or a play. Nothing is logged: a point must not reach a log line.
// It answers whether a point was stored, for the one caller that tells the
// phone (Drop Pin). slug is the ride the position was sent for: the sender's
// own (myRide), never one an address names.
func (a *App) dropTrailPoint(slug string, lat, lng float64, source string, now time.Time) bool {
	rv, err := a.loadRideSlug(slug)
	if err != nil || len(rv.Legs) == 0 || rideFinished(rv.Legs) {
		return false
	}
	leg := defaultLeg(rv.Legs, dayOf(rv.Ride, rv.Legs, now))
	if leg == nil {
		return false
	}
	// A position away from the start is the departure (departure.go). The raw
	// point is read for the distance only and goes nowhere.
	a.maybeDepart(rv.Ride.Slug, lat, lng, now, source)
	pub, _ := publishPosition(lat, lng, rideCheckpoints(rv.Legs))
	return a.store.AddTrailPoint(TrailPoint{RideSlug: rv.Ride.Slug, LegID: leg.ID, OccurredAt: utcString(now),
		TZ: defaultTZ(rv.Legs, leg), Lat: pub.Lat, Lng: pub.Lng, Source: source}) == nil
}

// The driver screen's throttle: a new point only once this long has passed
// AND the car is this far from the last one, so a parked or crawling car, or a
// phone polling every few seconds, adds next to nothing.
const (
	hudTrailEvery = 2 * time.Minute
	hudTrailKm    = 1.0
)

// dropHUDTrailPoint keeps the driver screen's own fix as a private trail point
// (trailSourceHUD), throttled by hudTrailEvery and hudTrailKm against the last
// one. Read only by withDriverTrail, to drop passed routing points.
// Spec: todo-roadtrip-ride-page-passed-routing-point-reads-only-held-positions-so-a-drive-with-no-ask-play-or-post-never-drops-it.
func (a *App) dropHUDTrailPoint(slug string, lat, lng float64, now time.Time) bool {
	if last, err := a.store.LastTrailPoint(slug, trailSourceHUD); err != nil {
		return false
	} else if last != nil {
		at, ok := parseUTC(last.OccurredAt)
		if ok && now.Sub(at) < hudTrailEvery {
			return false
		}
		if haversineKm(lat, lng, last.Lat, last.Lng) < hudTrailKm {
			return false
		}
	}
	return a.dropTrailPoint(slug, lat, lng, trailSourceHUD, now)
}

// DeletePin removes one dropped pin of one ride. It answers false, and
// removes nothing, for a point that is not a pin of that ride.
func (s *Store) DeletePin(rideSlug string, id int64) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM trail_points WHERE id=? AND ride_slug=? AND source=?`, id, rideSlug, trailSourcePin)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// LastTrailPoint is a ride's newest trail point from one source, nil for none.
func (s *Store) LastTrailPoint(rideSlug, source string) (*TrailPoint, error) {
	var t TrailPoint
	err := s.db.QueryRow(`SELECT id, ride_slug, leg_id, occurred_at, tz, lat, lng, source FROM trail_points
	  WHERE ride_slug=? AND source=? ORDER BY occurred_at DESC, id DESC LIMIT 1`, rideSlug, source).
		Scan(&t.ID, &t.RideSlug, &t.LegID, &t.OccurredAt, &t.TZ, &t.Lat, &t.Lng, &t.Source)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// withTrail is the posts a track is drawn from, plus the PUBLIC trail points as
// bare pinned posts: a leg, a time and a published point, nothing else. They
// are for driven() alone; the map's pins and every list still read the real
// posts. The driver screen's own points are not among them (withDriverTrail).
func (a *App) withTrail(rideSlug string, posts []Post) []Post {
	return a.trailPosts(rideSlug, posts, false, visitorPos{Mode: visitorPosLive}, time.Now())
}

// visitorTrail is withTrail as this request may see it: live for anyone signed
// in, and for a visitor through the ride's visitor position setting
// (visitor_position.go), so a delayed or coarsened ride draws its public
// driven line from delayed or coarsened points.
func (a *App) visitorTrail(r *http.Request, rideSlug string, posts []Post) []Post {
	return a.trailPosts(rideSlug, posts, false, a.visitorPosFor(r, rideSlug), time.Now())
}

// withDriverTrail is withTrail plus the driver screen's private points: for
// the trip-keeper's passed routing points only, never for a visitor's page.
func (a *App) withDriverTrail(rideSlug string, posts []Post) []Post {
	return a.trailPosts(rideSlug, posts, true, visitorPos{Mode: visitorPosLive}, time.Now())
}

func (a *App) trailPosts(rideSlug string, posts []Post, private bool, vp visitorPos, now time.Time) []Post {
	pts, err := a.store.TrailPoints(rideSlug)
	if err != nil || len(pts) == 0 {
		return posts
	}
	out := append([]Post(nil), posts...)
	for _, t := range pts {
		if t.Source == trailSourceHUD && !private {
			continue
		}
		la, ln, ok := vp.point(t.Lat, t.Lng, t.OccurredAt, now)
		if !ok {
			continue
		}
		out = append(out, Post{LegID: t.LegID, OccurredAt: t.OccurredAt, TZ: t.TZ, PinLat: &la, PinLng: &ln, PinSource: "trail_" + t.Source})
	}
	return out
}
