package main

// The change API's ops (spec-roadtrip-change-api-every-trip-change-is-a-named-
// op-planned-then-applied-by-its-hash-from-the-web-page-or-duet-through-
// roadtrips-own-mcp-endpoint). An op has a name, typed JSON arguments, a plan
// that reads and never writes, and, when it writes, an apply. The routes are
// in change_handlers.go.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// opArg is one argument an op takes, as GET /driver/change/v1/ops lists it.
// A private argument is named in the audit and never shown.
type opArg struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	Doc      string `json:"doc"`
	Private  bool   `json:"private,omitempty"`
}

// changeOp is one named op. plan reads the trip and returns what apply would
// do; apply writes it. An op with no apply (Writes false) is a read.
type changeOp struct {
	Name   string
	Doc    string
	Args   []opArg
	Writes bool
	// TouchesFile says the apply rewrites the trip document, so its snapshot
	// copies the file into $DATA_DIR/change/<id>/ first.
	TouchesFile bool
	// Tripless says the op lands on no existing trip: trip.list reads every
	// trip the caller may ride, trip.create makes one. Its trip argument, if
	// any, is not resolved to a trip the caller works on.
	Tripless bool
	// parse decodes the arguments into the op's own type; unknown fields are
	// refused.
	parse func(raw []byte) (any, error)
	plan  func(a *App, c *changeCall) (*changePlan, error)
	apply func(a *App, c *changeCall, p *changePlan) error
}

// changeCall is one plan or apply: who asks, on which trip, with what.
type changeCall struct {
	Caller changeCaller
	Ride   string
	Args   any    // the op's typed arguments
	Canon  []byte // the arguments re-encoded from their type: the hash input
}

// changePlan is what a plan answers. Fingerprint covers every row the plan
// read; Touches are the checkpoint ids an apply writes, whose rows the
// snapshot keeps.
type changePlan struct {
	Summary     string   `json:"summary"`
	Before      any      `json:"before"`
	After       any      `json:"after"`
	Refusals    []string `json:"refusals"`
	fingerprint string
	touches     []int64
	// at is the instant a stamp op settled on, kept so the apply writes
	// exactly what the plan showed.
	at time.Time
	// doc is the trip document a document op's apply writes, built by the
	// plan; data is what any other planner op's apply writes (planner.go).
	doc  []byte
	data any
	// ideas are the idea rows an apply touches, whose rows the snapshot keeps.
	ideas []int64
}

// opError is an op's refusal of the request itself: bad arguments (400), a
// trip or stop that is not there (404).
type opError struct {
	Status int
	Msg    string
}

func (e *opError) Error() string { return e.Msg }

func badArgs(format string, a ...any) error {
	return &opError{Status: http.StatusBadRequest, Msg: fmt.Sprintf(format, a...)}
}

func notThere(format string, a ...any) error {
	return &opError{Status: http.StatusNotFound, Msg: fmt.Sprintf(format, a...)}
}

// planHash binds an apply to the plan the caller saw: sha256 of the op, its
// arguments and the fingerprint of every row the plan read.
func planHash(op string, canon []byte, fingerprint string) string {
	h := sha256.New()
	h.Write([]byte(op))
	h.Write([]byte{0})
	h.Write(canon)
	h.Write([]byte{0})
	h.Write([]byte(fingerprint))
	return hex.EncodeToString(h.Sum(nil))
}

// decodeStrict decodes raw into v and refuses a field v does not have.
func decodeStrict(raw []byte, v any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return badArgs("args: %v", err)
	}
	return nil
}

// --- the arguments -------------------------------------------------------------

// Every op's first argument is the trip, by slug. Empty is the trip the
// caller works on (a bound token's trip, a person's own, else the ride the
// site shows).
type tripReadArgs struct {
	Trip string `json:"trip"`
}

type tripDepartArgs struct {
	Trip string `json:"trip"`
	At   string `json:"at,omitempty"`
	TZ   string `json:"tz,omitempty"`
}

type stopArriveArgs struct {
	Trip  string `json:"trip"`
	Stop  int    `json:"stop"`
	At    string `json:"at,omitempty"`
	TZ    string `json:"tz,omitempty"`
	Clear bool   `json:"clear,omitempty"`
}

var (
	argTrip = opArg{Name: "trip", Type: "string", Doc: "the trip's slug; blank is the trip the caller works on"}
	argAt   = opArg{Name: "at", Type: "string", Doc: "RFC 3339 with an offset, or local 2006-01-02T15:04 read in tz; blank is now"}
	argTZ   = opArg{Name: "tz", Type: "string", Doc: "the IANA zone a local at is read in; blank is the stop's own zone"}
)

// changeOps is the registry, by name.
var changeOps = map[string]*changeOp{}

func registerOp(op *changeOp) { changeOps[op.Name] = op }

// changeOpList is every op, by name.
func changeOpList() []*changeOp {
	out := make([]*changeOp, 0, len(changeOps))
	for _, op := range changeOps {
		out = append(out, op)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func init() {
	registerOp(&changeOp{
		Name: "trip.read",
		Doc:  "One trip: its kind, state, days, stops, bookings and what has happened. Writes nothing.",
		Args: []opArg{argTrip},
		parse: func(raw []byte) (any, error) {
			var v tripReadArgs
			return v, decodeStrict(raw, &v)
		},
		plan: planTripRead,
	})
	registerOp(&changeOp{
		Name:   "trip.depart",
		Doc:    "Traveling now: the departure from the start, stamped at a time or now.",
		Args:   []opArg{argTrip, argAt, argTZ},
		Writes: true,
		parse: func(raw []byte) (any, error) {
			var v tripDepartArgs
			return v, decodeStrict(raw, &v)
		},
		plan:  planTripDepart,
		apply: applyStamp,
	})
	registerOp(&changeOp{
		Name: "stop.arrive",
		Doc:  "Stamp, re-stamp or clear a stop's arrival. stop is its number as trip.read lists it.",
		Args: []opArg{argTrip,
			{Name: "stop", Type: "integer", Required: true, Doc: "the stop's number, 1 for the start, as trip.read lists it"},
			argAt, argTZ,
			{Name: "clear", Type: "boolean", Doc: "true removes the arrival; at must then be blank"}},
		Writes: true,
		parse: func(raw []byte) (any, error) {
			var v stopArriveArgs
			return v, decodeStrict(raw, &v)
		},
		plan:  planStopArrive,
		apply: applyStamp,
	})
}

// tripOfArgs reads the trip argument of any op's arguments.
func tripOfArgs(v any) string {
	switch t := v.(type) {
	case tripReadArgs:
		return t.Trip
	case tripDepartArgs:
		return t.Trip
	case stopArriveArgs:
		return t.Trip
	case interface{ tripSlug() string }:
		return t.tripSlug()
	}
	return ""
}

// --- reading a trip --------------------------------------------------------------

// tripStop is one stop as trip.read shows it: the store's published point
// (a private place is its cell), never the private overlay.
type tripStop struct {
	N             int     `json:"n"`
	Name          string  `json:"name"`
	Label         string  `json:"label,omitempty"`
	TZ            string  `json:"tz"`
	Lat           float64 `json:"lat"`
	Lng           float64 `json:"lng"`
	Private       bool    `json:"private,omitempty"`
	IsTerminal    bool    `json:"is_terminal,omitempty"`
	PlannedArrive string  `json:"planned_arrive,omitempty"`
	PlannedDepart string  `json:"planned_depart,omitempty"`
	ArrivedAt     string  `json:"arrived_at,omitempty"`
	SkippedAt     string  `json:"skipped_at,omitempty"`
	SkipReason    string  `json:"skip_reason,omitempty"`
}

type tripDay struct {
	Leg      int        `json:"leg"`
	Name     string     `json:"name"`
	Date     string     `json:"date,omitempty"`
	Travel   string     `json:"travel"`
	EstMiles float64    `json:"est_miles"`
	EstHours float64    `json:"est_hours"`
	Stops    []tripStop `json:"stops"`
}

type tripBooking struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Where  string `json:"where,omitempty"`
	Status string `json:"status,omitempty"`
	Start  string `json:"start,omitempty"`
	TZ     string `json:"tz,omitempty"`
	End    string `json:"end,omitempty"`
	EndTZ  string `json:"end_tz,omitempty"`
	Leg    int    `json:"leg,omitempty"`
}

type tripRead struct {
	Slug      string        `json:"slug"`
	Name      string        `json:"name"`
	Kind      string        `json:"kind"`
	Mode      string        `json:"mode"`
	StartDate string        `json:"start_date"`
	EndDate   string        `json:"end_date,omitempty"`
	State     string        `json:"state"`
	Shown     bool          `json:"shown"`
	Opened    bool          `json:"opened"`
	Departed  string        `json:"departed,omitempty"`
	Arrived   int           `json:"arrived"`
	Posts     int           `json:"posts"`
	Days      []tripDay     `json:"days"`
	Bookings  []tripBooking `json:"bookings"`
	// The planner (planner.go): the trip's visibility, its ideas by day, what
	// they cost, and its notes.
	Visibility string     `json:"visibility"`
	Ideas      []ideaDay  `json:"ideas"`
	Cost       tripCost   `json:"cost"`
	Notes      []tripNote `json:"notes"`
}

// changeTrip is the trip a stamp op reads: the ride view, and its stops in
// order with the number trip.read gives each.
type changeTrip struct {
	rv    *rideView
	stops []Checkpoint
}

func (a *App) changeTripOf(slug string) (*changeTrip, error) {
	rv, err := a.loadRideSlug(slug)
	if err != nil {
		return nil, notThere("no trip %q", slug)
	}
	return &changeTrip{rv: rv, stops: rideCheckpoints(rv.Legs)}, nil
}

// fingerprint is a hash of every row a stamp op reads: the ride, each stop's
// identity and stamps, and whether the trip was opened.
func (a *App) changeFingerprint(t *changeTrip) string {
	h := sha256.New()
	r := t.rv.Ride
	fmt.Fprintf(h, "ride\x00%s\x00%s\x00%s\x00%s\x00%s\n", r.Slug, r.Name, r.Mode, r.StartDate, r.EndDate)
	for _, c := range t.stops {
		fmt.Fprintf(h, "cp\x00%d\x00%d\x00%d\x00%s\x00%s\x00%s\x00%s\x00%s\n",
			c.ID, c.LegID, c.Ord, c.Name, c.TZ, c.ArrivedAt, c.SkippedAt, c.SkipReason)
	}
	opened, _ := a.store.Meta(metaOpenedKey(r.Slug))
	fmt.Fprintf(h, "opened\x00%s\n", opened)
	return hex.EncodeToString(h.Sum(nil))
}

func planTripRead(a *App, c *changeCall) (*changePlan, error) {
	t, err := a.changeTripOf(c.Ride)
	if err != nil {
		return nil, err
	}
	r := t.rv.Ride
	out := tripRead{Slug: r.Slug, Name: r.Name, Kind: tripKind(r.Mode), Mode: r.Mode, StartDate: r.StartDate, EndDate: r.EndDate,
		State: a.tripState(r.Slug, ""), Shown: r.Slug == a.activeSlug(), Opened: a.tripOpened(r.Slug),
		Days: []tripDay{}, Bookings: []tripBooking{}}
	if st := tripStart(t.rv.Legs); st != nil {
		out.Departed = st.ArrivedAt
	}
	n := 0
	for _, l := range t.rv.Legs {
		d := tripDay{Leg: l.Ord, Name: l.Name, Date: l.Date, Travel: travelWord(l.Travel), EstMiles: l.EstMiles, EstHours: l.EstHours, Stops: []tripStop{}}
		for _, cp := range l.Checkpoints {
			n++
			if cp.ArrivedAt != "" {
				out.Arrived++
			}
			d.Stops = append(d.Stops, tripStop{N: n, Name: cp.Name, Label: cp.Label, TZ: cp.TZ, Lat: cp.Lat, Lng: cp.Lng,
				Private: cp.Precision == precisionFuzzed, IsTerminal: cp.IsTerminal, PlannedArrive: cp.PlannedArrive,
				PlannedDepart: cp.PlannedDepart, ArrivedAt: cp.ArrivedAt, SkippedAt: cp.SkippedAt, SkipReason: cp.SkipReason})
		}
		out.Days = append(out.Days, d)
	}
	if posts, err := a.store.Posts(r.Slug, 0); err == nil {
		out.Posts = len(posts)
	}
	bs, _ := a.rideBookings(r.Slug)
	for _, b := range bs {
		tb := tripBooking{ID: b.ID, Kind: b.Kind, Title: b.Title, Where: b.Where, Status: b.Status, TZ: b.TZ, EndTZ: b.EndTZ, Leg: b.Leg}
		if !b.Start.IsZero() {
			tb.Start = b.Start.In(loadLoc(b.TZ)).Format(time.RFC3339)
		}
		if !b.End.IsZero() {
			tb.End = b.End.In(loadLoc(firstOf(b.EndTZ, b.TZ))).Format(time.RFC3339)
		}
		out.Bookings = append(out.Bookings, tb)
	}
	out.Visibility = a.rideVisibility(r.Slug)
	if err := a.readPlanner(r.Slug, &out); err != nil {
		return nil, err
	}
	return &changePlan{Summary: fmt.Sprintf("%s, %s: %s, %d stops, %d arrived", r.Name, out.Kind, out.State, n, out.Arrived),
		Before: out, After: out, Refusals: []string{}, fingerprint: a.changeFingerprint(t)}, nil
}

// travelWord is a leg's travel as trip.read says it: drive, flight, transfer
// or boat.
func travelWord(t string) string {
	if t == "" {
		return "drive"
	}
	return t
}

// --- stamping ----------------------------------------------------------------

// stampAt reads an op's at and tz: RFC 3339 with an offset, a local time read
// in tz (default the stop's own zone), or blank for now. A stamp in the future
// is refused, as the browser's is: nobody has arrived where they have not yet
// been.
func stampAt(at, tz, stopTZ string, now time.Time) (time.Time, string, error) {
	zone := firstOf(strings.TrimSpace(tz), stopTZ)
	if strings.TrimSpace(tz) != "" {
		if _, err := time.LoadLocation(tz); err != nil {
			return time.Time{}, "", badArgs("tz %q is not an IANA zone", tz)
		}
	}
	at = strings.TrimSpace(at)
	if at == "" {
		return now, zone, nil
	}
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		t, err = time.ParseInLocation("2006-01-02T15:04", at, loadLoc(zone))
		if err != nil {
			return time.Time{}, "", badArgs("at must be RFC 3339 with an offset, or local 2006-01-02T15:04 with tz")
		}
	}
	if t.IsZero() {
		return time.Time{}, "", badArgs("at is the zero time")
	}
	if t.After(now.Add(2 * time.Minute)) {
		return time.Time{}, "", badArgs("at is in the future")
	}
	return t, zone, nil
}

// stopShown is a stop's stamps for a plan's before and after.
type stopShown struct {
	N         int    `json:"n"`
	Name      string `json:"name"`
	TZ        string `json:"tz"`
	ArrivedAt string `json:"arrived_at"`
	Local     string `json:"local,omitempty"`
}

func shownStop(n int, c Checkpoint) stopShown {
	s := stopShown{N: n, Name: c.Name, TZ: c.TZ, ArrivedAt: c.ArrivedAt}
	if c.ArrivedAt != "" {
		if t, err := time.Parse(time.RFC3339, c.ArrivedAt); err == nil {
			s.Local = t.In(loadLoc(c.TZ)).Format("2006-01-02 15:04 MST")
		}
	}
	return s
}

func (a *App) changeNow() time.Time {
	if a.clockFn != nil {
		return a.clockFn()
	}
	return time.Now()
}

func planTripDepart(a *App, c *changeCall) (*changePlan, error) {
	args := c.Args.(tripDepartArgs)
	t, err := a.changeTripOf(c.Ride)
	if err != nil {
		return nil, err
	}
	st := tripStart(t.rv.Legs)
	if st == nil {
		return nil, notThere("trip %q has no start", c.Ride)
	}
	at, zone, err := stampAt(args.At, args.TZ, st.TZ, a.changeNow())
	if err != nil {
		return nil, err
	}
	before := shownStop(1, *st)
	after := *st
	after.ArrivedAt = utcString(at)
	p := &changePlan{Before: before, After: shownStop(1, after), Refusals: []string{},
		fingerprint: a.changeFingerprint(t), touches: []int64{st.ID}, at: at}
	p.Summary = departWordsFor().Now + ": depart " + st.Name + " at " + at.In(loadLoc(zone)).Format("15:04 MST")
	if st.ArrivedAt != "" {
		p.Refusals = append(p.Refusals, st.Name+" is already departed, at "+before.Local+": re-stamp it with stop.arrive")
	}
	return p, nil
}

func planStopArrive(a *App, c *changeCall) (*changePlan, error) {
	args := c.Args.(stopArriveArgs)
	t, err := a.changeTripOf(c.Ride)
	if err != nil {
		return nil, err
	}
	if args.Stop < 1 || args.Stop > len(t.stops) {
		return nil, notThere("trip %q has no stop %d: it has %d", c.Ride, args.Stop, len(t.stops))
	}
	cp := t.stops[args.Stop-1]
	before := shownStop(args.Stop, cp)
	after := cp
	p := &changePlan{Before: before, Refusals: []string{}, fingerprint: a.changeFingerprint(t), touches: []int64{cp.ID}}
	if args.Clear {
		if strings.TrimSpace(args.At) != "" {
			return nil, badArgs("at and clear contradict each other: one stamps a time, the other removes it")
		}
		after.ArrivedAt = ""
		p.Summary = "Clear the arrival at " + cp.Name
		if cp.ArrivedAt == "" && cp.SkippedAt == "" {
			p.Refusals = append(p.Refusals, cp.Name+" is not arrived: there is nothing to clear")
		}
	} else {
		at, zone, err := stampAt(args.At, args.TZ, cp.TZ, a.changeNow())
		if err != nil {
			return nil, err
		}
		p.at = at
		after.ArrivedAt = utcString(at)
		verb := "Arrive at "
		if cp.ArrivedAt != "" {
			verb = "Re-stamp the arrival at "
		}
		p.Summary = verb + cp.Name + " at " + at.In(loadLoc(zone)).Format("15:04 MST")
	}
	p.After = shownStop(args.Stop, after)
	return p, nil
}

// applyStamp writes a stamp op's plan: the one checkpoint it touches, through
// the one arrival path (arriveCheckpoint), or cleared. trip.depart also opens
// the trip, as the Traveling now button does.
func applyStamp(a *App, c *changeCall, p *changePlan) error {
	if len(p.touches) != 1 {
		return errors.New("a stamp touches one stop")
	}
	cp, err := a.store.Checkpoint(p.touches[0])
	if err != nil {
		return err
	}
	if args, ok := c.Args.(stopArriveArgs); ok && args.Clear {
		return a.store.SetArrived(cp.ID, time.Time{}, nil)
	}
	if _, ok := c.Args.(tripDepartArgs); ok {
		if err := a.openTrip(c.Ride, p.at); err != nil {
			return err
		}
	}
	return a.arriveCheckpoint(cp, p.at, nil)
}
