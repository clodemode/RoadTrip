package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// flyTrip is a synthetic flying trip: invented airports and an invented
// resort, two flights and a transfer out, the same back, and bookings.
const flyTrip = `{
  "type": "FeatureCollection", "synthetic": true,
  "ride": {"slug": "fly-test", "name": "Ember Field to Saltreed Bay", "start_date": "2026-12-06", "mode": "FLY"},
  "avg_mph": 40, "long_day_hours": 14,
  "features": [
    {"type": "Feature", "properties": {"leg": 1, "day": 1, "name": "Ember to Larkspur", "travel": "flight", "est_hours": 2.5},
     "geometry": {"type": "LineString", "coordinates": [[-97.0, 30.0], [-81.0, 35.0]]}},
    {"type": "Feature", "properties": {"leg": 2, "day": 1, "name": "Larkspur to Saltreed", "travel": "flight", "est_hours": 3.5},
     "geometry": {"type": "LineString", "coordinates": [[-81.0, 35.0], [-70.5, 19.75]]}},
    {"type": "Feature", "properties": {"leg": 3, "day": 4, "name": "Saltreed to Ember", "travel": "flight", "est_hours": 5},
     "geometry": {"type": "LineString", "coordinates": [[-70.5, 19.75], [-97.0, 30.0]]}},
    {"type": "Feature", "properties": {"kind": "checkpoint", "order": 1, "leg": 1, "name": "Ember Field", "label": "Start", "tz": "America/Chicago", "nav": "point"},
     "geometry": {"type": "Point", "coordinates": [-97.0, 30.0]}},
    {"type": "Feature", "properties": {"kind": "checkpoint", "order": 2, "leg": 1, "name": "Larkspur Junction", "label": "Connection", "tz": "America/New_York", "nav": "point"},
     "geometry": {"type": "Point", "coordinates": [-81.0, 35.0]}},
    {"type": "Feature", "properties": {"kind": "checkpoint", "order": 3, "leg": 2, "name": "Saltreed Bay", "label": "Stay", "tz": "America/Santo_Domingo", "nav": "point", "is_terminal": true},
     "geometry": {"type": "Point", "coordinates": [-70.5, 19.75]}},
    {"type": "Feature", "properties": {"kind": "checkpoint", "order": 4, "leg": 3, "name": "Ember Field", "label": "Finish", "tz": "America/Chicago", "nav": "point", "is_terminal": true},
     "geometry": {"type": "Point", "coordinates": [-97.0, 30.0]}}
  ],
  "bookings": [
    {"id": "out-1", "kind": "flight", "title": "Flight 11 Ember to Larkspur", "start": "2026-12-06T06:05:00-06:00", "tz": "America/Chicago",
     "end": "2026-12-06T09:48:00-05:00", "end_tz": "America/New_York", "status": "booked", "leg": 1},
    {"id": "out-2", "kind": "flight", "title": "Flight 12 Larkspur to Saltreed", "start": "2026-12-06T11:14:00-05:00", "tz": "America/New_York",
     "end": "2026-12-06T15:32:00-04:00", "end_tz": "America/Santo_Domingo", "status": "booked", "leg": 2},
    {"id": "inn", "kind": "lodging", "title": "Saltreed Inn", "start": "2026-12-06T15:00:00-04:00", "tz": "America/Santo_Domingo",
     "end": "2026-12-09T12:00:00-04:00", "status": "booked"},
    {"id": "board", "kind": "rental", "title": "Kite and board", "start": "2026-12-07T10:00:00-04:00", "tz": "America/Santo_Domingo",
     "end": "2026-12-07T16:00:00-04:00"}
  ]
}`

func TestGreatCircleKeepsItsEnds(t *testing.T) {
	a, b := [2]float64{-97.0, 30.0}, [2]float64{-81.0, 35.0}
	arc := greatCircle(a, b, arcPoints)
	if len(arc) != arcPoints+1 || arc[0] != a || arc[arcPoints] != b {
		t.Fatalf("arc has %d points, ends %v %v", len(arc), arc[0], arc[len(arc)-1])
	}
	// A great circle between two northern points bows north of the straight line.
	if mid := arc[arcPoints/2]; mid[1] <= 32.5 {
		t.Errorf("the arc's middle is at latitude %.2f, not north of the chord", mid[1])
	}
}

func TestFlightLegIsAnArcWithItsOwnHours(t *testing.T) {
	sd, err := parseSeedBytes([]byte(flyTrip), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	l := sd.Legs[0]
	if l.Travel != travelFlight {
		t.Fatalf("leg 1 travel %q, want flight", l.Travel)
	}
	var line struct{ Coordinates [][2]float64 }
	if err := json.Unmarshal([]byte(l.Line), &line); err != nil || len(line.Coordinates) != arcPoints+1 {
		t.Fatalf("leg 1 line has %d points (%v), want the arc", len(line.Coordinates), err)
	}
	if l.EstHours != 2.5 {
		t.Errorf("leg 1 hours %.1f: a flight's hours are the document's, never miles over avg_mph", l.EstHours)
	}
	if l.EstMiles < 900 || l.EstMiles > 1100 {
		t.Errorf("leg 1 miles %.1f, want the great-circle distance (about 990)", l.EstMiles)
	}
}

func TestTravelKindIsChecked(t *testing.T) {
	bad := strings.Replace(flyTrip, `"travel": "flight", "est_hours": 2.5`, `"travel": "rocket"`, 1)
	if _, err := parseSeedBytes([]byte(bad), "", nil); err == nil || !strings.Contains(err.Error(), "rocket") {
		t.Fatalf("an unknown travel kind was taken: %v", err)
	}
}

func TestBookingTimeMustBeLocalToItsZone(t *testing.T) {
	// The confirmation email's mistake: a local time written with a "Z".
	bad := strings.Replace(flyTrip, `"2026-12-06T06:05:00-06:00"`, `"2026-12-06T06:05:00Z"`, 1)
	if _, err := checkTrip([]byte(bad)); err == nil || !strings.Contains(err.Error(), "not local time in America/Chicago") {
		t.Fatalf("a UTC time filed as Chicago time was taken: %v", err)
	}
	if _, err := checkTrip([]byte(flyTrip)); err != nil {
		t.Fatalf("the synthetic flying trip is refused: %v", err)
	}
}

func TestBookingNamingAMissingLegIsRefused(t *testing.T) {
	bad := strings.Replace(flyTrip, `"status": "booked", "leg": 2}`, `"status": "booked", "leg": 9}`, 1)
	if _, err := checkTrip([]byte(bad)); err == nil || !strings.Contains(err.Error(), "leg 9") {
		t.Fatalf("a booking on a leg the trip lacks was taken: %v", err)
	}
}

func TestTodayPlanSaysWhatIsNextAndWhereTheNightIs(t *testing.T) {
	bs, err := parseBookings([]byte(flyTrip))
	if err != nil {
		t.Fatal(err)
	}
	ride := &Ride{StartDate: "2026-12-06", EndDate: "2026-12-09"}
	now := time.Date(2026, 12, 6, 15, 30, 0, 0, time.UTC) // 10:30 in Larkspur: out-1 has landed, out-2 boards at 11:14
	days, next := todayPlan(bs, ride, now, map[string]privateBooking{"out-2": {Detail: "seat 10F"}})
	if next == nil || next.ID != "out-2" {
		t.Fatalf("next is %+v, want out-2", next)
	}
	if next.Detail != "seat 10F" || next.Clock != "11:14 AM EST" || next.UntilClock != "3:32 PM AST" {
		t.Errorf("next reads %q %q to %q", next.Detail, next.Clock, next.UntilClock)
	}
	if got := untilText(now, next.At); got != "in 44 min" {
		t.Errorf("until %q", got)
	}
	if len(days) != 4 {
		t.Fatalf("%d days, want Dec 6 to 9", len(days))
	}
	if days[1].Rows[0].Verb != "Pick up" || days[1].Rows[1].Verb != "Return" {
		t.Errorf("a rental is not shown at both ends: %+v", days[1].Rows)
	}
	if len(days[2].Rows) != 0 || days[2].Stay != "Saltreed Inn" {
		t.Errorf("Dec 8 has no booking and should say where the night is: %+v", days[2])
	}
	if days[3].Rows[0].Verb != "Check out" {
		t.Errorf("Dec 9 does not check out: %+v", days[3].Rows)
	}
}

func TestTodayPageShowsTheBookingsToTheTripKeeper(t *testing.T) {
	app := tokenApp(t, testToken)
	if w := pushTrip(t, app, []byte(flyTrip), "?activate=1"); w.Code != http.StatusOK {
		t.Fatalf("push: status %d: %s", w.Code, w.Body.String())
	}
	app.clockFn = func() time.Time { return time.Date(2026, 12, 6, 15, 30, 0, 0, time.UTC) }
	w := send(t, app, "GET", "/driver/today", testToken, "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /driver/today: status %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, want := range []string{"Next in 44 min", "Flight 12 Larkspur to Saltreed", "At Saltreed Inn. Nothing booked.", "not booked yet"} {
		if !strings.Contains(body, want) {
			t.Errorf("the Today page lacks %q", want)
		}
	}
	if w := send(t, app, "GET", "/driver/today", "", "", nil); w.Code == http.StatusOK {
		t.Errorf("a visitor was shown the bookings")
	}
}

func TestPrivateBookingsSurviveACheckpointPush(t *testing.T) {
	var pd privateData
	if err := pd.setBookings("fly-test", "first", map[string]privateBooking{"out-1": {Detail: "conf X"}}); err != nil {
		t.Fatal(err)
	}
	pd.setRide("fly-test", "first", map[string]privateCheckpoint{"3": {Address: "1 Invented Way"}})
	if got := pd.forRide("fly-test", "first").Bookings["out-1"].Detail; got != "conf X" {
		t.Fatalf("a checkpoint push dropped the booking detail: %q", got)
	}
	if err := pd.setBookings("first", "first", map[string]privateBooking{"a": {}}); err == nil {
		t.Errorf("the first ride took booking detail into the top-level block")
	}
	pd.dropRide("fly-test", "first")
	if _, ok := pd.Rides["fly-test"]; ok {
		t.Errorf("dropRide left the ride's block")
	}
}

func TestPlanDaysTimeAFlightByItsSchedule(t *testing.T) {
	doc, err := publishPlan([]byte(flyTrip))
	if err != nil {
		t.Fatal(err)
	}
	sum := doc.summarize(doc.choices(), "")
	if len(sum.Days) == 0 || sum.Days[0].Hours != 6 {
		t.Fatalf("day 1 reads %+v hours: two flights of 2.5 and 3.5 hours are 6, never miles over avg_mph", sum.Days)
	}
}
