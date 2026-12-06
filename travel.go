package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Travel by more than the car: a leg says how it is travelled, and a trip
// carries its bookings, the events whose time is fixed by someone else (a
// flight, a hotel's check-in, an airport transfer, an excursion, a rental).
// See docs/TRIPS.md, "Flights and bookings".

// A leg's travel kind. Empty is a drive, the only kind the site knew before,
// so every stored leg and every document without the key reads as one.
const (
	travelDrive    = ""
	travelFlight   = "flight"
	travelTransfer = "transfer"
	travelBoat     = "boat"
)

func validTravel(s string) bool {
	switch s {
	case travelDrive, "drive", travelFlight, travelTransfer, travelBoat:
		return true
	}
	return false
}

// normTravel folds the spelled-out "drive" into the empty default.
func normTravel(s string) string {
	if s == "drive" {
		return travelDrive
	}
	return s
}

// isFlight: a leg in the air. Nothing on the ground (traffic, road weather, a
// Navigate link, a driving pace) applies to it.
func (l Leg) isFlight() bool { return l.Travel == travelFlight }

// arcPoints is how many points a flight's great-circle arc is drawn with.
const arcPoints = 48

// greatCircle returns the arc from a to b ([lng, lat] each) as n+1 points,
// a first and b last. Two points that coincide return the pair unchanged.
func greatCircle(a, b [2]float64, n int) [][2]float64 {
	rad := math.Pi / 180
	lat1, lng1 := a[1]*rad, a[0]*rad
	lat2, lng2 := b[1]*rad, b[0]*rad
	d := 2 * math.Asin(math.Sqrt(math.Pow(math.Sin((lat2-lat1)/2), 2)+
		math.Cos(lat1)*math.Cos(lat2)*math.Pow(math.Sin((lng2-lng1)/2), 2)))
	if d == 0 || n < 1 {
		return [][2]float64{a, b}
	}
	out := make([][2]float64, 0, n+1)
	for i := 0; i <= n; i++ {
		f := float64(i) / float64(n)
		A := math.Sin((1-f)*d) / math.Sin(d)
		B := math.Sin(f*d) / math.Sin(d)
		x := A*math.Cos(lat1)*math.Cos(lng1) + B*math.Cos(lat2)*math.Cos(lng2)
		y := A*math.Cos(lat1)*math.Sin(lng1) + B*math.Cos(lat2)*math.Sin(lng2)
		z := A*math.Sin(lat1) + B*math.Sin(lat2)
		lat := math.Atan2(z, math.Sqrt(x*x+y*y)) / rad
		lng := math.Atan2(y, x) / rad
		out = append(out, [2]float64{math.Round(lng*1e5) / 1e5, math.Round(lat*1e5) / 1e5})
	}
	out[0], out[n] = a, b
	return out
}

// flightLine turns a flight leg's coordinates into its drawn arc. A document
// gives a flight as its two airports; a line already longer than that is the
// author's own drawing and is kept. Returns the coordinates and the
// great-circle miles between the ends.
func flightLine(raw json.RawMessage) (json.RawMessage, float64, error) {
	var pts [][2]float64
	if err := json.Unmarshal(raw, &pts); err != nil || len(pts) < 2 {
		return nil, 0, fmt.Errorf("a flight leg needs at least its two airports as [lng, lat]")
	}
	a, b := pts[0], pts[len(pts)-1]
	miles := round1(haversineKm(a[1], a[0], b[1], b[0]) * 0.621371)
	if len(pts) > 2 {
		return raw, miles, nil
	}
	out, err := json.Marshal(greatCircle(a, b, arcPoints))
	return out, miles, err
}

// Booking kinds. A lodging and a rental span time: they are shown twice, at
// the start (check in, pick up) and at the end (check out, return).
var bookingKinds = map[string]string{
	"flight": "Flight", "transfer": "Transfer", "lodging": "Hotel", "excursion": "Excursion",
	"rental": "Rental", "dining": "Dining", "rail": "Rail", "other": "Booking",
}

const (
	bookingPlanned = "planned"
	bookingBooked  = "booked"
)

// docBooking is one booking as a trip document gives it. Times are local
// RFC 3339 (with the offset in force there), and tz names the zone; a time
// whose offset is not the zone's at that instant is refused, because that is
// exactly the mistake a confirmation email's "Z" on a local time makes.
type docBooking struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Start  string `json:"start"`
	TZ     string `json:"tz"`
	End    string `json:"end"`
	EndTZ  string `json:"end_tz"`
	Where  string `json:"where"`
	Status string `json:"status"`
	Leg    int    `json:"leg"`
}

// Booking is a parsed booking: instants in UTC, each with its own zone.
type Booking struct {
	ID, Kind, Title, Where, Status string
	Start, End                     time.Time
	TZ, EndTZ                      string
	Leg                            int
}

func (b Booking) spans() bool { return b.Kind == "lodging" || b.Kind == "rental" }

// parseBookings reads a trip document's "bookings". None is the normal case:
// a road trip has no bookings. A malformed one refuses the whole document.
func parseBookings(raw []byte) ([]Booking, error) {
	var doc struct {
		Bookings []docBooking `json:"bookings"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []Booking
	for i, d := range doc.Bookings {
		name := d.ID
		if name == "" {
			return nil, fmt.Errorf("booking %d has no id", i+1)
		}
		if !validSlug(d.ID) {
			return nil, fmt.Errorf("booking id %q must be lowercase letters, digits and single dashes", d.ID)
		}
		if seen[d.ID] {
			return nil, fmt.Errorf("booking %q appears twice", d.ID)
		}
		seen[d.ID] = true
		if _, ok := bookingKinds[d.Kind]; !ok {
			return nil, fmt.Errorf("booking %q: kind %q is not one of flight, transfer, lodging, excursion, rental, dining, rail, other", name, d.Kind)
		}
		if strings.TrimSpace(d.Title) == "" {
			return nil, fmt.Errorf("booking %q has no title", name)
		}
		status := d.Status
		if status == "" {
			status = bookingPlanned
		}
		if status != bookingPlanned && status != bookingBooked {
			return nil, fmt.Errorf("booking %q: status %q is not planned or booked", name, d.Status)
		}
		start, err := zonedTime(name, "start", d.Start, d.TZ)
		if err != nil {
			return nil, err
		}
		b := Booking{ID: d.ID, Kind: d.Kind, Title: strings.TrimSpace(d.Title), Where: strings.TrimSpace(d.Where),
			Status: status, Start: start, End: start, TZ: d.TZ, EndTZ: d.TZ, Leg: d.Leg}
		if d.End != "" {
			endTZ := d.EndTZ
			if endTZ == "" {
				endTZ = d.TZ
			}
			end, err := zonedTime(name, "end", d.End, endTZ)
			if err != nil {
				return nil, err
			}
			if end.Before(start) {
				return nil, fmt.Errorf("booking %q ends before it starts", name)
			}
			b.End, b.EndTZ = end, endTZ
		}
		out = append(out, b)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

// zonedTime parses a booking time and holds it to its zone.
func zonedTime(id, field, s, tz string) (time.Time, error) {
	if tz == "" {
		return time.Time{}, fmt.Errorf("booking %q: %s has no tz (per event, never per trip)", id, field)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.Time{}, fmt.Errorf("booking %q: tz %q is not an IANA zone", id, tz)
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("booking %q: %s %q is not a time like 2026-12-06T06:05:00-06:00", id, field, s)
	}
	_, want := t.In(loc).Zone()
	if _, got := t.Zone(); got != want {
		return time.Time{}, fmt.Errorf("booking %q: %s %q is not local time in %s (the offset there is %s)",
			id, field, s, tz, t.In(loc).Format("-07:00"))
	}
	return t.UTC(), nil
}

// rideBookings reads the bookings of a ride from its trip document on the
// volume. A ride with no document (the embedded one) has none.
func (a *App) rideBookings(slug string) ([]Booking, error) {
	raw, err := readTrip(a.dataDir, slug)
	if err != nil || raw == nil {
		return nil, nil
	}
	return parseBookings(raw)
}

func (a *App) todayNow() time.Time {
	if a.clockFn != nil {
		return a.clockFn()
	}
	return time.Now()
}

// todayRow is one line of the Today page: a booking, or one end of a booking
// that spans time.
type todayRow struct {
	ID, Kind, KindLabel, Title, Where, Status string
	Verb                                      string // "Check in", "Return", "" for a plain event
	At                                        time.Time
	Until                                     time.Time // zero when the row is a moment
	Clock, UntilClock                         string
	State                                     string // past, now, next, later
	Detail, Notes                             string // from the private overlay
}

type todayDay struct {
	Date  string // YYYY-MM-DD, local to its first row
	Label string // "Sun Dec 6"
	Stay  string // the lodging the night is spent in, for a day with no rows of its own
	Rows  []todayRow
	Today bool
}

// clockIn prints an instant as a wall clock in its own zone: "6:05 AM CST".
func clockIn(t time.Time, tz string) string {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	return t.In(loc).Format("3:04 PM MST")
}

func dateIn(t time.Time, tz string) string {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	return t.In(loc).Format(dateLayout)
}

// untilText is how long until t, said the way a person says it.
func untilText(now, t time.Time) string {
	d := t.Sub(now)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return "in " + strconv.Itoa(int(d.Minutes())) + " min"
	case d < 24*time.Hour:
		h := int(d.Hours())
		m := int(d.Minutes()) - h*60
		if m == 0 {
			return "in " + strconv.Itoa(h) + " h"
		}
		return "in " + strconv.Itoa(h) + " h " + strconv.Itoa(m) + " min"
	}
	days := int(math.Round(d.Hours() / 24))
	if days == 1 {
		return "tomorrow"
	}
	return "in " + strconv.Itoa(days) + " days"
}

// todayPlan lays bookings out by day, from the ride's first day to its last,
// and says which row is next. The days between are listed too: a stay day
// with nothing booked still says where the night is spent.
func todayPlan(bs []Booking, ride *Ride, now time.Time, priv map[string]privateBooking) ([]todayDay, *todayRow) {
	var rows []todayRow
	add := func(b Booking, verb string, at, until time.Time, tz, untilTZ string) {
		r := todayRow{ID: b.ID, Kind: b.Kind, KindLabel: bookingKinds[b.Kind], Title: b.Title, Where: b.Where,
			Status: b.Status, Verb: verb, At: at, Clock: clockIn(at, tz)}
		if !until.IsZero() && until.After(at) {
			r.Until, r.UntilClock = until, clockIn(until, untilTZ)
		}
		if p, ok := priv[b.ID]; ok {
			r.Detail, r.Notes = p.Detail, p.Notes
		}
		rows = append(rows, r)
	}
	for _, b := range bs {
		if b.spans() && b.End.After(b.Start) {
			in, out := "Check in", "Check out"
			if b.Kind == "rental" {
				in, out = "Pick up", "Return"
			}
			add(b, in, b.Start, time.Time{}, b.TZ, "")
			add(b, out, b.End, time.Time{}, b.EndTZ, "")
			continue
		}
		add(b, "", b.Start, b.End, b.TZ, b.EndTZ)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].At.Before(rows[j].At) })
	var next *todayRow
	for i := range rows {
		r := &rows[i]
		end := r.At
		if !r.Until.IsZero() {
			end = r.Until
		}
		switch {
		case now.After(end):
			r.State = "past"
		case !now.Before(r.At):
			r.State = "now"
		case next == nil:
			r.State = "next"
			next = r
		default:
			r.State = "later"
		}
	}
	tzOf := func(r todayRow) string {
		for _, b := range bs {
			if b.ID == r.ID {
				if r.Verb == "Check out" || r.Verb == "Return" {
					return b.EndTZ
				}
				return b.TZ
			}
		}
		return "UTC"
	}
	byDate := map[string][]todayRow{}
	for _, r := range rows {
		d := dateIn(r.At, tzOf(r))
		byDate[d] = append(byDate[d], r)
	}
	first, last := "", ""
	if ride != nil {
		first, last = ride.StartDate, ride.EndDate
	}
	for d := range byDate {
		if first == "" || d < first {
			first = d
		}
		if d > last {
			last = d
		}
	}
	var days []todayDay
	if first == "" {
		return days, next
	}
	todayTZ := "UTC"
	if len(bs) > 0 {
		todayTZ = bs[len(bs)-1].TZ
		for _, b := range bs {
			if !now.Before(b.Start) {
				todayTZ = b.EndTZ
			}
		}
	}
	nowDate := dateIn(now, todayTZ)
	start, err1 := time.Parse(dateLayout, first)
	end, err2 := time.Parse(dateLayout, last)
	if err1 != nil || err2 != nil {
		return days, next
	}
	for t := start; !t.After(end); t = t.AddDate(0, 0, 1) {
		d := t.Format(dateLayout)
		day := todayDay{Date: d, Label: t.Format("Mon Jan 2"), Rows: byDate[d], Today: d == nowDate}
		if len(day.Rows) == 0 {
			for _, b := range bs {
				if b.Kind == "lodging" && dateIn(b.Start, b.TZ) <= d && d < dateIn(b.End, b.EndTZ) {
					day.Stay = b.Title
				}
			}
		}
		days = append(days, day)
	}
	return days, next
}

// todayPage is GET /driver/today: the active ride's bookings by day, the
// next one first with how long until it. Signed in and on the ride: the
// bookings say where the traveller will be and when.
func (a *App) todayPage(w http.ResponseWriter, r *http.Request) {
	rv, err := a.loadMyRide(r)
	if err != nil {
		http.Error(w, "database error", 500)
		return
	}
	bs, err := a.rideBookings(rv.Ride.Slug)
	if err != nil {
		http.Error(w, "the trip document's bookings do not parse: "+err.Error(), 500)
		return
	}
	var priv map[string]privateBooking
	if pd, err := loadPrivate(a.dataDir); err == nil {
		priv = pd.forRide(rv.Ride.Slug, a.rideSlug).Bookings
	}
	now := a.todayNow()
	days, next := todayPlan(bs, rv.Ride, now, priv)
	var nextIn string
	if next != nil {
		nextIn = untilText(now, next.At)
	}
	a.render(w, r, "today.html", map[string]any{
		"Title": "Today", "Ride": rv.Ride, "Days": days, "Next": next, "NextIn": nextIn,
		"Empty": len(bs) == 0,
	})
}

// travellerDay is what the Traveller screen leads with: today's bookings and
// the next one, with how long until it. The private overlay's detail stays on
// the Today page.
type travellerDay struct {
	Day    *todayDay
	Next   *todayRow
	NextIn string
}

// travellerToday is the lead of the Traveller screen for ride slug, nil for a
// trip whose /driver is not the Traveller screen.
func (a *App) travellerToday(slug string, now time.Time) *travellerDay {
	rv, err := a.loadRideSlug(slug)
	if err != nil || rv.Ride == nil || !travellerScreen(rv.Ride.Mode) {
		return nil
	}
	out := &travellerDay{}
	bs, err := a.rideBookings(rv.Ride.Slug)
	if err != nil {
		return out
	}
	days, next := todayPlan(bs, rv.Ride, now, nil)
	for i := range days {
		if days[i].Today {
			out.Day = &days[i]
		}
	}
	if next != nil {
		out.Next, out.NextIn = next, untilText(now, next.At)
	}
	return out
}
