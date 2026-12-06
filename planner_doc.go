package main

// The planner ops that write the trip document (spec-roadtrip-trip-planner-
// duet-creates-a-private-planning-trip-and-adds-priced-ideas-for-flights-
// hotels-tours-and-day-trips-that-move-from-idea-to-shortlisted-to-booked):
// trip.create, stop.upsert and stop.remove. Each builds the new document in
// its plan, holds it to checkTrip and the plan guard (Store.PlanConflictsFor),
// and its apply writes it the way POST /driver/trip does: staged, applied
// through applyTrip (so Store.planConflicts guards it again), then renamed
// into place.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// writeTripDoc stages raw as trip slug's document, applies it, and puts the
// file in place; a refused or failed apply leaves the old file as it was.
func (a *App) writeTripDoc(slug string, raw []byte) error {
	commit, discard, err := stageTrip(a.dataDir, slug, raw)
	if err != nil {
		return err
	}
	if _, _, _, err := applyTrip(a.store, raw, slug); err != nil {
		discard()
		return err
	}
	if err := commit(); err != nil {
		discard()
		return err
	}
	return nil
}

// --- trip.create -------------------------------------------------------------------

type tripCreateArgs struct {
	Trip           string   `json:"trip"`
	Title          string   `json:"title"`
	Mode           string   `json:"mode"`
	StartDate      string   `json:"start_date"`
	EndDate        string   `json:"end_date"`
	Origin         string   `json:"origin"`
	OriginLat      *float64 `json:"origin_lat"`
	OriginLng      *float64 `json:"origin_lng"`
	OriginTZ       string   `json:"origin_tz"`
	Destination    string   `json:"destination"`
	DestinationLat *float64 `json:"destination_lat"`
	DestinationLng *float64 `json:"destination_lng"`
	DestinationTZ  string   `json:"destination_tz"`
}

func (a tripCreateArgs) tripSlug() string { return a.Trip }

// plannerStop is one stop of a planner-drawn trip: a city or area, never an
// address. Date is the day it is on; PlannedArrive is local RFC 3339.
type plannerStop struct {
	Name, Label, Kind, TZ, Date, PlannedArrive, Precision string
	Lat, Lng                                              float64
}

// Stop kinds stop.upsert takes, and the label each puts on the stop.
var stopKinds = map[string]string{"visit": "", "overnight": "Overnight", "airport": "Airport", "station": "Station", "port": "Port", "other": ""}

func cityPoint(field string, lat, lng *float64) (float64, float64, error) {
	if lat == nil || lng == nil {
		return 0, 0, badArgs("%s_lat and %s_lng are required: the city's centre", field, field)
	}
	if math.Abs(*lat) > 90 || math.Abs(*lng) > 180 {
		return 0, 0, badArgs("%s_lat is -90 to 90 and %s_lng -180 to 180", field, field)
	}
	return *lat, *lng, nil
}

func init() {
	registerOp(&changeOp{
		Name: "trip.create",
		Doc: "Create a trip in planning: always private, seen only by the people assigned to it, assigned to the person " +
			"the caller acts for, and never made the trip the site shows. Its first day goes from origin to destination; " +
			"add stops with stop.upsert and ideas with idea.add.",
		Args: []opArg{
			{Name: "trip", Type: "string", Required: true, Doc: "the new trip's slug: lowercase letters, digits and single dashes, e.g. coast-2031-05"},
			{Name: "title", Type: "string", Required: true, Doc: "the trip's title"},
			{Name: "mode", Type: "string", Required: true, Doc: "FLY (an Island Trip: planes, trains, beaches) or CAR (a Road Trip)"},
			{Name: "start_date", Type: "string", Required: true, Doc: "the first day, YYYY-MM-DD, after today"},
			{Name: "end_date", Type: "string", Required: true, Doc: "the last day, YYYY-MM-DD"},
			{Name: "origin", Type: "string", Required: true, Doc: "where it starts: " + placeDoc},
			{Name: "origin_lat", Type: "number", Required: true, Doc: "the origin city's centre, latitude"},
			{Name: "origin_lng", Type: "number", Required: true, Doc: "the origin city's centre, longitude"},
			{Name: "origin_tz", Type: "string", Required: true, Doc: "the origin's IANA zone, e.g. America/Chicago"},
			{Name: "destination", Type: "string", Required: true, Doc: "where the first day ends: " + placeDoc},
			{Name: "destination_lat", Type: "number", Required: true, Doc: "the destination city's centre, latitude"},
			{Name: "destination_lng", Type: "number", Required: true, Doc: "the destination city's centre, longitude"},
			{Name: "destination_tz", Type: "string", Required: true, Doc: "the destination's IANA zone, e.g. Europe/Rome"},
		},
		Writes:   true,
		Tripless: true,
		parse: func(raw []byte) (any, error) {
			var v tripCreateArgs
			return v, decodeStrict(raw, &v)
		},
		plan:  planTripCreate,
		apply: applyTripCreate,
	})
	registerOp(&changeOp{
		Name: "stop.upsert",
		Doc: "Add a planned stop to an unfinished planner trip, or change one by its number. Refused whole when it " +
			"would reach an arrived stop, a post or a photo, or move a stop that has a private address.",
		Args: []opArg{argTrip,
			{Name: "stop", Type: "integer", Doc: "the stop's number as trip.read lists it, to change it; blank adds a stop"},
			{Name: "name", Type: "string", Doc: "the stop: " + placeDoc},
			{Name: "lat", Type: "number", Doc: "the place's centre, latitude (required for a new stop)"},
			{Name: "lng", Type: "number", Doc: "the place's centre, longitude (required for a new stop)"},
			{Name: "tz", Type: "string", Doc: "the stop's IANA zone (required for a new stop)"},
			{Name: "date", Type: "string", Doc: "the day the stop is on, YYYY-MM-DD, within the trip (required for a new stop)"},
			{Name: "planned_arrive", Type: "string", Doc: "the planned arrival, local 2006-01-02T15:04 in tz, or RFC 3339"},
			{Name: "kind", Type: "string", Doc: "visit, overnight, airport, station, port or other"},
			{Name: "travel", Type: "string", Doc: "how the day of this stop is travelled: drive, flight, transfer or boat"}},
		Writes:      true,
		TouchesFile: true,
		parse: func(raw []byte) (any, error) {
			var v stopUpsertArgs
			return v, decodeStrict(raw, &v)
		},
		plan:  planStopUpsert,
		apply: applyTripDocOp,
	})
	registerOp(&changeOp{
		Name: "stop.remove",
		Doc: "Remove a planned stop from an unfinished planner trip by its number. Refused whole when it would reach an " +
			"arrived stop, a post or a photo, or move a stop that has a private address.",
		Args:        []opArg{argTrip, {Name: "stop", Type: "integer", Required: true, Doc: "the stop's number as trip.read lists it"}},
		Writes:      true,
		TouchesFile: true,
		parse: func(raw []byte) (any, error) {
			var v stopRemoveArgs
			return v, decodeStrict(raw, &v)
		},
		plan:  planStopRemove,
		apply: applyTripDocOp,
	})
}

// tripCreated is what trip.create will make.
type tripCreated struct {
	Slug, Title, Kind, Mode, StartDate, EndDate, Visibility, Owner, Origin, Destination string
}

func planTripCreate(a *App, c *changeCall) (*changePlan, error) {
	args := c.Args.(tripCreateArgs)
	slug := strings.TrimSpace(args.Trip)
	if !validSlug(slug) {
		return nil, badArgs("trip is the new slug: lowercase letters, digits and single dashes")
	}
	title := strings.TrimSpace(args.Title)
	if title == "" || len(title) > 80 {
		return nil, badArgs("title is required, up to 80 characters")
	}
	mode := strings.ToUpper(strings.TrimSpace(args.Mode))
	if mode != "FLY" && mode != "CAR" {
		return nil, badArgs("mode is FLY or CAR")
	}
	if err := validDate("start_date", args.StartDate); err != nil {
		return nil, err
	}
	if err := validDate("end_date", args.EndDate); err != nil {
		return nil, err
	}
	if args.EndDate < args.StartDate {
		return nil, badArgs("end_date is before start_date")
	}
	origin, dest := strings.TrimSpace(args.Origin), strings.TrimSpace(args.Destination)
	if origin == "" || dest == "" || len(origin) > 80 || len(dest) > 80 {
		return nil, badArgs("origin and destination are city names, up to 80 characters")
	}
	if err := validZone("origin_tz", args.OriginTZ); err != nil {
		return nil, err
	}
	if err := validZone("destination_tz", args.DestinationTZ); err != nil {
		return nil, err
	}
	olat, olng, err := cityPoint("origin", args.OriginLat, args.OriginLng)
	if err != nil {
		return nil, err
	}
	dlat, dlng, err := cityPoint("destination", args.DestinationLat, args.DestinationLng)
	if err != nil {
		return nil, err
	}
	refusals := []string{}
	_, inStore := a.store.Ride(slug)
	exists := inStore == nil || a.hasTripFile(slug) || embeddedRideSlugs()[slug]
	if exists {
		refusals = append(refusals, "trip "+slug+" already exists: choose another slug")
	}
	today := a.changeNow().In(loadLoc(args.OriginTZ)).Format(dateLayout)
	if args.StartDate <= today {
		refusals = append(refusals, "start_date "+args.StartDate+" is not after today: a trip in planning starts later")
	}
	owner := c.Caller.Owner
	if u, ok := a.auth.users.get(owner); !ok || u.Disabled {
		refusals = append(refusals, "the caller acts for no active person, so the trip would have no one assigned to it")
	}
	stops := []plannerStop{
		{Name: origin, TZ: args.OriginTZ, Date: args.StartDate, Lat: olat, Lng: olng, Precision: precisionApprox},
		{Name: dest, TZ: args.DestinationTZ, Date: args.StartDate, Lat: dlat, Lng: dlng, Precision: precisionApprox},
	}
	head := map[string]json.RawMessage{}
	ride, _ := json.Marshal(map[string]any{"slug": slug, "name": title, "start_date": args.StartDate,
		"end_date": args.EndDate, "mode": mode, "visibility": visibilityPrivate})
	head["ride"] = ride
	firstTravel := travelDrive
	if mode == "FLY" {
		firstTravel = travelFlight
	}
	doc, err := plannerDoc(head, stops, map[string]string{args.StartDate: firstTravel}, mode)
	if err != nil {
		return nil, err
	}
	if _, err := checkTrip(doc); err != nil {
		return nil, badArgs("the trip would not be a plan: %v", err)
	}
	made := tripCreated{Slug: slug, Title: title, Kind: tripKind(mode), Mode: mode, StartDate: args.StartDate,
		EndDate: args.EndDate, Visibility: visibilityPrivate, Owner: owner, Origin: origin, Destination: dest}
	return &changePlan{Summary: fmt.Sprintf("Create %s, an %s in planning, %s to %s, private, assigned to %s",
		title, made.Kind, args.StartDate, args.EndDate, owner),
		Before: nil, After: made, Refusals: refusals, fingerprint: fmt.Sprintf("exists=%v owner=%s", exists, owner),
		doc: doc, data: made}, nil
}

func applyTripCreate(a *App, c *changeCall, p *changePlan) error {
	made := p.data.(tripCreated)
	if err := a.writeTripDoc(made.Slug, p.doc); err != nil {
		return err
	}
	if err := a.store.setRideVisibility(made.Slug, visibilityPrivate); err != nil {
		return err
	}
	if err := a.store.SetMeta(rideOwnerKey(made.Slug), made.Owner); err != nil {
		return err
	}
	u, ok := a.auth.users.get(made.Owner)
	if !ok {
		return errors.New("the owner is no longer a user")
	}
	return a.auth.users.setRides(made.Owner, append(append([]string{}, u.Rides...), made.Slug))
}

// --- the planner's document ----------------------------------------------------------

// plannerDoc writes a planner-drawn trip document: head's top-level keys (the
// ride block, the bookings) kept, one leg per day that has stops, each drawn
// straight from the day before's last stop through the day's stops, and every
// stop a checkpoint numbered in order. The document says "planner": true, so
// the stop ops know they may redraw it.
func plannerDoc(head map[string]json.RawMessage, stops []plannerStop, travel map[string]string, mode string) ([]byte, error) {
	var ride struct {
		StartDate string `json:"start_date"`
	}
	_ = json.Unmarshal(head["ride"], &ride)
	start, err := time.Parse(dateLayout, ride.StartDate)
	if err != nil {
		return nil, badArgs("the trip has no start date")
	}
	var dates []string
	byDate := map[string][]plannerStop{}
	for _, s := range stops {
		if _, ok := byDate[s.Date]; !ok {
			dates = append(dates, s.Date)
		}
		byDate[s.Date] = append(byDate[s.Date], s)
	}
	sort.Strings(dates)
	var features []any
	order := 0
	var prev *plannerStop
	for i, d := range dates {
		day, _ := time.Parse(dateLayout, d)
		dayN := int(day.Sub(start).Hours()/24) + 1
		ds := byDate[d]
		var line [][]float64
		names := []string{}
		if prev != nil {
			line = append(line, []float64{prev.Lng, prev.Lat})
			names = append(names, prev.Name)
		}
		for _, s := range ds {
			line = append(line, []float64{s.Lng, s.Lat})
			names = append(names, s.Name)
		}
		if len(line) == 1 {
			line = append(line, line[0])
		}
		tr, ok := travel[d]
		if !ok {
			tr = travelDrive
			if mode == "FLY" {
				tr = travelTransfer
			}
		}
		features = append(features, map[string]any{"type": "Feature",
			"geometry": map[string]any{"type": "LineString", "coordinates": line},
			"properties": map[string]any{"leg": i + 1, "day": dayN, "date": d, "slug": "day-" + d,
				"name": names[0] + " to " + names[len(names)-1], "travel": firstOf(tr, "drive")}})
		for j, s := range ds {
			order++
			p := map[string]any{"kind": "checkpoint", "order": order, "leg": i + 1, "name": s.Name, "tz": s.TZ,
				"date": s.Date, "precision": firstOf(s.Precision, precisionApprox), "is_terminal": j == len(ds)-1}
			if s.Label != "" {
				p["label"] = s.Label
			}
			if s.Kind != "" {
				p["stop_kind"] = s.Kind
			}
			if s.PlannedArrive != "" {
				p["planned_arrive"] = s.PlannedArrive
			}
			features = append(features, map[string]any{"type": "Feature",
				"geometry": map[string]any{"type": "Point", "coordinates": []float64{s.Lng, s.Lat}}, "properties": p})
		}
		last := ds[len(ds)-1]
		prev = &last
	}
	out := map[string]any{}
	for k, v := range head {
		out[k] = v
	}
	out["type"] = "FeatureCollection"
	out["planner"] = true
	out["features"] = features
	return json.MarshalIndent(out, "", " ")
}

// plannerParts reads a planner-drawn document back: its head, its stops in
// order, and each day's travel. ok is false for a document the planner did
// not draw: its lines are someone's routing, and the stop ops leave it alone.
func plannerParts(raw []byte) (map[string]json.RawMessage, []plannerStop, map[string]string, bool) {
	var head map[string]json.RawMessage
	if json.Unmarshal(raw, &head) != nil {
		return nil, nil, nil, false
	}
	var planner bool
	if json.Unmarshal(head["planner"], &planner) != nil || !planner {
		return nil, nil, nil, false
	}
	var doc struct {
		Features []struct {
			Geometry struct {
				Type        string          `json:"type"`
				Coordinates json.RawMessage `json:"coordinates"`
			} `json:"geometry"`
			Properties map[string]any `json:"properties"`
		} `json:"features"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return nil, nil, nil, false
	}
	travel := map[string]string{}
	type ordered struct {
		ord int
		s   plannerStop
	}
	var list []ordered
	for _, f := range doc.Features {
		p := f.Properties
		switch f.Geometry.Type {
		case "LineString":
			travel[pstr(p, "date")] = normTravel(pstr(p, "travel"))
		case "Point":
			if pstr(p, "kind") != "checkpoint" {
				continue
			}
			var xy []float64
			if json.Unmarshal(f.Geometry.Coordinates, &xy) != nil || len(xy) < 2 {
				continue
			}
			list = append(list, ordered{int(pnum(p, "order")), plannerStop{Name: pstr(p, "name"), Label: pstr(p, "label"),
				Kind: pstr(p, "stop_kind"), TZ: pstr(p, "tz"), Date: pstr(p, "date"), PlannedArrive: pstr(p, "planned_arrive"),
				Precision: pstr(p, "precision"), Lat: xy[1], Lng: xy[0]}})
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].ord < list[j].ord })
	stops := make([]plannerStop, len(list))
	for i, o := range list {
		stops[i] = o.s
	}
	delete(head, "features")
	return head, stops, travel, true
}

// placeStop puts s among stops by its date, and on that date before the first
// stop planned to arrive after it; a stop with no time goes last on its day.
func placeStop(stops []plannerStop, s plannerStop) []plannerStop {
	at := len(stops)
	for i, o := range stops {
		if o.Date > s.Date {
			at = i
			break
		}
		if o.Date == s.Date && s.PlannedArrive != "" && o.PlannedArrive != "" {
			ot, err1 := time.Parse(time.RFC3339, o.PlannedArrive)
			st, err2 := time.Parse(time.RFC3339, s.PlannedArrive)
			if err1 == nil && err2 == nil && ot.After(st) {
				at = i
				break
			}
		}
	}
	out := append([]plannerStop{}, stops[:at]...)
	out = append(out, s)
	return append(out, stops[at:]...)
}

// --- stop.upsert and stop.remove ---------------------------------------------------

type stopUpsertArgs struct {
	Trip          string   `json:"trip"`
	Stop          int      `json:"stop,omitempty"`
	Name          *string  `json:"name,omitempty"`
	Lat           *float64 `json:"lat,omitempty"`
	Lng           *float64 `json:"lng,omitempty"`
	TZ            *string  `json:"tz,omitempty"`
	Date          *string  `json:"date,omitempty"`
	PlannedArrive *string  `json:"planned_arrive,omitempty"`
	Kind          *string  `json:"kind,omitempty"`
	Travel        *string  `json:"travel,omitempty"`
}

func (a stopUpsertArgs) tripSlug() string { return a.Trip }

type stopRemoveArgs struct {
	Trip string `json:"trip"`
	Stop int    `json:"stop"`
}

func (a stopRemoveArgs) tripSlug() string { return a.Trip }

// stopDocPlan reads trip c.Ride's planner document for a stop op, or answers
// the refusal that it cannot be changed this way.
func (a *App) stopDocPlan(c *changeCall) (*changeTrip, *changePlan, map[string]json.RawMessage, []plannerStop, map[string]string, error) {
	t, err := a.changeTripOf(c.Ride)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	p := &changePlan{Refusals: finishedRefusal(t), fingerprint: a.plannerFingerprint(t)}
	raw, err := readTrip(a.dataDir, c.Ride)
	head, stops, travel, ok := plannerParts(raw)
	if err != nil || !ok {
		p.Summary = "Change the stops of " + t.rv.Ride.Name
		p.Refusals = append(p.Refusals, "trip "+c.Ride+" carries a routed plan, not one the planner drew: its stops change when you push the document")
		return t, p, nil, nil, nil, nil
	}
	return t, p, head, stops, travel, nil
}

func stopNames(stops []plannerStop) []string {
	out := make([]string, len(stops))
	for i, s := range stops {
		out[i] = s.Name
	}
	return out
}

// finishStopPlan builds the new document, holds it to checkTrip, the private
// overlay (a stop with a private address keeps its number) and the plan guard,
// and fills the plan.
func (a *App) finishStopPlan(c *changeCall, p *changePlan, head map[string]json.RawMessage, before, after []plannerStop, travel map[string]string) (*changePlan, error) {
	p.Before, p.After = map[string]any{"stops": stopNames(before)}, map[string]any{"stops": stopNames(after)}
	if p.Refusals == nil {
		p.Refusals = []string{}
	}
	if len(after) == 0 {
		p.Refusals = append(p.Refusals, "a trip keeps at least one stop")
		return p, nil
	}
	var ride struct {
		Mode string `json:"mode"`
	}
	_ = json.Unmarshal(head["ride"], &ride)
	doc, err := plannerDoc(head, after, travel, ride.Mode)
	if err != nil {
		return nil, err
	}
	if _, err := checkTrip(doc); err != nil {
		p.Refusals = append(p.Refusals, "the trip would not be a plan: "+err.Error())
		return p, nil
	}
	if pd, err := loadPrivate(a.dataDir); err == nil {
		for key := range pd.forRide(c.Ride, a.rideSlug).Checkpoints {
			n, err := strconv.Atoi(key)
			if err != nil || n < 1 || n > len(before) {
				continue
			}
			if n > len(after) || after[n-1].Name != before[n-1].Name {
				p.Refusals = append(p.Refusals, fmt.Sprintf("stop %d (%s) has a private address, and this change would put another stop at %d", n, before[n-1].Name, n))
			}
		}
	}
	sd, err := parseSeedBytes(doc, c.Ride, a.store.StoredSelection(c.Ride))
	if err != nil {
		return nil, err
	}
	conflicts, err := a.store.PlanConflictsFor(sd)
	if err != nil {
		return nil, err
	}
	p.Refusals = append(p.Refusals, conflicts...)
	p.doc = doc
	return p, nil
}

func planStopUpsert(a *App, c *changeCall) (*changePlan, error) {
	args := c.Args.(stopUpsertArgs)
	t, p, head, stops, travel, err := a.stopDocPlan(c)
	if err != nil || head == nil {
		return p, err
	}
	var s plannerStop
	rest := stops
	if args.Stop != 0 {
		if args.Stop < 1 || args.Stop > len(stops) {
			return nil, notThere("trip %q has no stop %d: it has %d", c.Ride, args.Stop, len(stops))
		}
		s = stops[args.Stop-1]
		rest = append(append([]plannerStop{}, stops[:args.Stop-1]...), stops[args.Stop:]...)
	} else if args.Name == nil || args.Lat == nil || args.Lng == nil || args.TZ == nil || args.Date == nil {
		return nil, badArgs("a new stop needs name, lat, lng, tz and date")
	}
	if args.Name != nil {
		s.Name = strings.TrimSpace(*args.Name)
	}
	if s.Name == "" || len(s.Name) > 80 {
		return nil, badArgs("name is a city or area, up to 80 characters")
	}
	if args.Lat != nil || args.Lng != nil {
		lat, lng, err := cityPoint("stop", args.Lat, args.Lng)
		if err != nil {
			return nil, badArgs("lat and lng are both given, the place's centre")
		}
		s.Lat, s.Lng = lat, lng
	}
	if args.TZ != nil {
		s.TZ = strings.TrimSpace(*args.TZ)
	}
	if err := validZone("tz", s.TZ); err != nil {
		return nil, err
	}
	if args.Date != nil {
		s.Date = strings.TrimSpace(*args.Date)
	}
	if err := validDate("date", s.Date); err != nil {
		return nil, err
	}
	r := t.rv.Ride
	if s.Date < r.StartDate || (r.EndDate != "" && s.Date > r.EndDate) {
		p.Refusals = append(p.Refusals, "date "+s.Date+" is outside the trip, "+r.StartDate+" to "+r.EndDate)
	}
	if args.PlannedArrive != nil {
		s.PlannedArrive = ""
		if v := strings.TrimSpace(*args.PlannedArrive); v != "" {
			at, err := parseWhen("planned_arrive", v, s.TZ)
			if err != nil {
				return nil, err
			}
			s.PlannedArrive = at.In(loadLoc(s.TZ)).Format(time.RFC3339)
		}
	}
	if args.Kind != nil {
		k := strings.TrimSpace(*args.Kind)
		label, ok := stopKinds[k]
		if !ok {
			return nil, badArgs("kind is visit, overnight, airport, station, port or other")
		}
		s.Kind, s.Label = k, label
	}
	if s.Precision == "" {
		s.Precision = precisionApprox
	}
	if args.Travel != nil {
		tr := strings.TrimSpace(*args.Travel)
		if !validTravel(tr) {
			return nil, badArgs("travel is drive, flight, transfer or boat")
		}
		travel[s.Date] = normTravel(tr)
	}
	var after []plannerStop
	if args.Stop != 0 && stops[args.Stop-1].Date == s.Date && args.PlannedArrive == nil {
		after = append(append(append([]plannerStop{}, stops[:args.Stop-1]...), s), stops[args.Stop:]...)
	} else {
		after = placeStop(rest, s)
	}
	verb := "Add the stop "
	if args.Stop != 0 {
		verb = fmt.Sprintf("Change stop %d to ", args.Stop)
	}
	p.Summary = verb + s.Name + " on " + s.Date
	return a.finishStopPlan(c, p, head, stops, after, travel)
}

func planStopRemove(a *App, c *changeCall) (*changePlan, error) {
	args := c.Args.(stopRemoveArgs)
	_, p, head, stops, travel, err := a.stopDocPlan(c)
	if err != nil || head == nil {
		return p, err
	}
	if args.Stop < 1 || args.Stop > len(stops) {
		return nil, notThere("trip %q has no stop %d: it has %d", c.Ride, args.Stop, len(stops))
	}
	after := append(append([]plannerStop{}, stops[:args.Stop-1]...), stops[args.Stop:]...)
	p.Summary = fmt.Sprintf("Remove stop %d, %s", args.Stop, stops[args.Stop-1].Name)
	return a.finishStopPlan(c, p, head, stops, after, travel)
}

// applyTripDocOp writes the document a stop op's plan built.
func applyTripDocOp(a *App, c *changeCall, p *changePlan) error {
	if p.doc == nil {
		return errors.New("the plan built no document")
	}
	return a.writeTripDoc(c.Ride, p.doc)
}
