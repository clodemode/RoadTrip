package main

// The trip planner's ideas, notes and trip list (spec-roadtrip-trip-planner-
// duet-creates-a-private-planning-trip-and-adds-priced-ideas-for-flights-
// hotels-tours-and-day-trips-that-move-from-idea-to-shortlisted-to-booked).
// Every write is a change op (change_ops.go): planned, then applied by its
// hash, snapshotted and audited. trip.create and the stop ops, which rewrite
// the trip document, are in planner_doc.go.

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Idea kinds, in the order a day lists them, with the word a page shows.
var ideaKindOrder = []string{"flight", "rail", "transfer", "rental", "lodging", "tour", "day_trip", "dining", "other"}

var ideaKinds = map[string]string{
	"flight": "Flight", "rail": "Rail", "transfer": "Transfer", "rental": "Rental", "lodging": "Hotel",
	"tour": "Tour", "day_trip": "Day trip", "dining": "Dining", "other": "Other",
}

// ideaBookingKind is the booking kind (travel.go) a booked idea becomes.
var ideaBookingKind = map[string]string{
	"flight": "flight", "rail": "rail", "transfer": "transfer", "rental": "rental", "lodging": "lodging",
	"tour": "excursion", "day_trip": "excursion", "dining": "dining", "other": "other",
}

// Idea statuses. Only idea.book sets booked.
const (
	ideaIdea        = "idea"
	ideaShortlisted = "shortlisted"
	ideaBooked      = "booked"
	ideaDropped     = "dropped"
)

const (
	basisTotal     = "total"
	basisPerPerson = "per_person"
)

var (
	currencyRE = regexp.MustCompile(`^[A-Z]{3}$`)
	iataRE     = regexp.MustCompile(`^[A-Z]{3}$`)
	codeRE     = regexp.MustCompile(`^[A-Z0-9]{2,8}$`)
)

// ideaRow is one idea as the store holds it. Times are UTC, each with its zone.
type ideaRow struct {
	ID        int64  `json:"id"`
	Ride      string `json:"trip"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Place     string `json:"place"`
	Date      string `json:"date"`
	EndDate   string `json:"end_date"`
	TZ        string `json:"tz"`
	StartAt   string `json:"start_at"`
	EndAt     string `json:"end_at"`
	EndTZ     string `json:"end_tz"`
	From      string `json:"from"`
	To        string `json:"to"`
	Amount    *int64 `json:"amount_minor"`
	Currency  string `json:"currency"`
	Basis     string `json:"price_basis"`
	People    int    `json:"people"`
	Link      string `json:"link"`
	Provider  string `json:"provider"`
	Notes     string `json:"notes"`
	Status    string `json:"status"`
	BookingID string `json:"booking_id"`
	CreatedBy string `json:"created_by"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

const ideaCols = `id,ride_slug,kind,title,place,date,end_date,tz,start_at,end_at,end_tz,from_code,to_code,amount_minor,
  currency,price_basis,people,link,provider,notes,status,booking_id,created_by,created_at,updated_at`

func scanIdea(sc interface{ Scan(...any) error }) (ideaRow, error) {
	var r ideaRow
	var amt sql.NullInt64
	err := sc.Scan(&r.ID, &r.Ride, &r.Kind, &r.Title, &r.Place, &r.Date, &r.EndDate, &r.TZ, &r.StartAt, &r.EndAt, &r.EndTZ,
		&r.From, &r.To, &amt, &r.Currency, &r.Basis, &r.People, &r.Link, &r.Provider, &r.Notes, &r.Status, &r.BookingID,
		&r.CreatedBy, &r.CreatedAt, &r.UpdatedAt)
	if amt.Valid {
		v := amt.Int64
		r.Amount = &v
	}
	return r, err
}

func (s *Store) ideasOf(slug string) ([]ideaRow, error) {
	rows, err := s.db.Query(`SELECT `+ideaCols+` FROM trip_ideas WHERE ride_slug=? ORDER BY date, id`, slug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ideaRow
	for rows.Next() {
		r, err := scanIdea(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) idea(id int64) (ideaRow, error) {
	return scanIdea(s.db.QueryRow(`SELECT `+ideaCols+` FROM trip_ideas WHERE id=?`, id))
}

func (s *Store) ideaInsert(r ideaRow) (int64, error) {
	now := utcString(time.Now())
	res, err := s.db.Exec(`INSERT INTO trip_ideas (ride_slug,kind,title,place,date,end_date,tz,start_at,end_at,end_tz,from_code,
	  to_code,amount_minor,currency,price_basis,people,link,provider,notes,status,booking_id,created_by,created_at,updated_at)
	  VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.Ride, r.Kind, r.Title, r.Place, r.Date, r.EndDate, r.TZ, r.StartAt, r.EndAt, r.EndTZ, r.From, r.To, r.Amount,
		r.Currency, r.Basis, r.People, r.Link, r.Provider, r.Notes, r.Status, r.BookingID, r.CreatedBy, now, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) ideaSave(r ideaRow) error {
	_, err := s.db.Exec(`UPDATE trip_ideas SET kind=?,title=?,place=?,date=?,end_date=?,tz=?,start_at=?,end_at=?,end_tz=?,
	  from_code=?,to_code=?,amount_minor=?,currency=?,price_basis=?,people=?,link=?,provider=?,notes=?,status=?,booking_id=?,
	  updated_at=? WHERE id=?`,
		r.Kind, r.Title, r.Place, r.Date, r.EndDate, r.TZ, r.StartAt, r.EndAt, r.EndTZ, r.From, r.To, r.Amount, r.Currency,
		r.Basis, r.People, r.Link, r.Provider, r.Notes, r.Status, r.BookingID, utcString(time.Now()), r.ID)
	return err
}

func (s *Store) ideaDelete(id int64) error {
	_, err := s.db.Exec(`DELETE FROM trip_ideas WHERE id=? AND status<>?`, id, ideaBooked)
	return err
}

// tripNote is one note on a trip: text only, never a photo.
type tripNote struct {
	ID   int64  `json:"id"`
	At   string `json:"at"`
	By   string `json:"by"`
	Text string `json:"text"`
}

func (s *Store) notesOf(slug string) ([]tripNote, error) {
	rows, err := s.db.Query(`SELECT id,at,by,text FROM trip_notes WHERE ride_slug=? ORDER BY id`, slug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []tripNote{}
	for rows.Next() {
		var n tripNote
		if err := rows.Scan(&n.ID, &n.At, &n.By, &n.Text); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// --- money ---------------------------------------------------------------------

// minorDigits is how many minor-unit digits a currency has: 2 unless named.
func minorDigits(cur string) int {
	switch cur {
	case "JPY", "KRW", "ISK", "CLP", "VND", "PYG", "UGX", "XAF", "XOF":
		return 0
	case "BHD", "KWD", "OMR", "JOD", "TND", "LYD", "IQD":
		return 3
	}
	return 2
}

// fmtMoney writes integer minor units as "412.50 EUR". No float is involved.
func fmtMoney(minor int64, cur string) string {
	neg := minor < 0
	if neg {
		minor = -minor
	}
	d := minorDigits(cur)
	s := strconv.FormatInt(minor, 10)
	if d > 0 {
		for len(s) <= d {
			s = "0" + s
		}
		s = s[:len(s)-d] + "." + s[len(s)-d:]
	}
	if neg {
		s = "-" + s
	}
	return s + " " + cur
}

// cost is what an idea costs in all: the price, times the people when it is
// per person. ok is false when it has no price.
func (r ideaRow) cost() (int64, bool) {
	if r.Amount == nil || r.Currency == "" {
		return 0, false
	}
	if r.Basis == basisPerPerson {
		return *r.Amount * int64(r.People), true
	}
	return *r.Amount, true
}

func (r ideaRow) priceShown() string {
	if r.Amount == nil || r.Currency == "" {
		return ""
	}
	s := fmtMoney(*r.Amount, r.Currency)
	if r.Basis == basisPerPerson {
		s += " per person"
		if r.People > 1 {
			s += ", " + strconv.Itoa(r.People) + " people"
		}
	}
	return s
}

// --- reading ---------------------------------------------------------------------

// ideaView is one idea as trip.read and the plan page show it.
type ideaView struct {
	ID          int64  `json:"id"`
	Kind        string `json:"kind"`
	KindLabel   string `json:"kind_label"`
	Title       string `json:"title"`
	Place       string `json:"place,omitempty"`
	Date        string `json:"date"`
	EndDate     string `json:"end_date,omitempty"`
	TZ          string `json:"tz"`
	Start       string `json:"start,omitempty"`
	End         string `json:"end,omitempty"`
	EndTZ       string `json:"end_tz,omitempty"`
	From        string `json:"from,omitempty"`
	To          string `json:"to,omitempty"`
	AmountMinor *int64 `json:"amount_minor,omitempty"`
	Currency    string `json:"currency,omitempty"`
	Basis       string `json:"price_basis,omitempty"`
	People      int    `json:"people,omitempty"`
	PriceShown  string `json:"price_shown,omitempty"`
	Link        string `json:"link,omitempty"`
	Provider    string `json:"provider,omitempty"`
	Notes       string `json:"notes,omitempty"`
	Status      string `json:"status"`
	Booking     string `json:"booking"`
}

func (r ideaRow) view() ideaView {
	v := ideaView{ID: r.ID, Kind: r.Kind, KindLabel: ideaKinds[r.Kind], Title: r.Title, Place: r.Place, Date: r.Date,
		EndDate: r.EndDate, TZ: r.TZ, From: r.From, To: r.To, AmountMinor: r.Amount, Currency: r.Currency,
		PriceShown: r.priceShown(), Link: r.Link, Provider: r.Provider, Notes: r.Notes, Status: r.Status, Booking: r.BookingID}
	if r.Amount != nil {
		v.Basis, v.People = r.Basis, r.People
	}
	if t, ok := parseUTC(r.StartAt); ok {
		v.Start = t.In(loadLoc(r.TZ)).Format(time.RFC3339)
	}
	if t, ok := parseUTC(r.EndAt); ok {
		v.EndTZ = firstOf(r.EndTZ, r.TZ)
		v.End = t.In(loadLoc(v.EndTZ)).Format(time.RFC3339)
	}
	return v
}

// ideaDay is one day's ideas, by kind.
type ideaDay struct {
	Date  string     `json:"date"`
	Label string     `json:"label"`
	Ideas []ideaView `json:"ideas"`
}

// tripCost is what a trip costs now (booked) and what it would cost (booked
// plus shortlisted), per currency, in minor units and as text.
type tripCost struct {
	Booked               map[string]int64 `json:"booked"`
	BookedShown          []string         `json:"booked_shown"`
	WithShortlisted      map[string]int64 `json:"with_shortlisted"`
	WithShortlistedShown []string         `json:"with_shortlisted_shown"`
}

func shownTotals(m map[string]int64) []string {
	curs := make([]string, 0, len(m))
	for c := range m {
		curs = append(curs, c)
	}
	sort.Strings(curs)
	out := []string{}
	for _, c := range curs {
		out = append(out, fmtMoney(m[c], c))
	}
	return out
}

// plannerView is a trip's ideas by day, its cost and its notes.
func (a *App) plannerView(slug string) ([]ideaDay, tripCost, []tripNote, error) {
	cost := tripCost{Booked: map[string]int64{}, WithShortlisted: map[string]int64{}}
	rows, err := a.store.ideasOf(slug)
	if err != nil {
		return nil, cost, nil, err
	}
	rank := map[string]int{}
	for i, k := range ideaKindOrder {
		rank[k] = i
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Date != rows[j].Date {
			return rows[i].Date < rows[j].Date
		}
		if rank[rows[i].Kind] != rank[rows[j].Kind] {
			return rank[rows[i].Kind] < rank[rows[j].Kind]
		}
		return rows[i].StartAt < rows[j].StartAt
	})
	days := []ideaDay{}
	for _, r := range rows {
		if len(days) == 0 || days[len(days)-1].Date != r.Date {
			label := r.Date
			if t, err := time.Parse(dateLayout, r.Date); err == nil {
				label = t.Format("Mon Jan 2")
			}
			days = append(days, ideaDay{Date: r.Date, Label: label, Ideas: []ideaView{}})
		}
		days[len(days)-1].Ideas = append(days[len(days)-1].Ideas, r.view())
		if c, ok := r.cost(); ok {
			switch r.Status {
			case ideaBooked:
				cost.Booked[r.Currency] += c
				cost.WithShortlisted[r.Currency] += c
			case ideaShortlisted:
				cost.WithShortlisted[r.Currency] += c
			}
		}
	}
	cost.BookedShown, cost.WithShortlistedShown = shownTotals(cost.Booked), shownTotals(cost.WithShortlisted)
	notes, err := a.store.notesOf(slug)
	return days, cost, notes, err
}

// readPlanner fills trip.read's planner part.
func (a *App) readPlanner(slug string, out *tripRead) error {
	days, cost, notes, err := a.plannerView(slug)
	if err != nil {
		return err
	}
	out.Ideas, out.Cost, out.Notes = days, cost, notes
	return nil
}

// plannerFingerprint is a hash of every row a planner op reads: the trip's
// stops and stamps, its document, its ideas and its notes.
func (a *App) plannerFingerprint(t *changeTrip) string {
	h := sha256.New()
	h.Write([]byte(a.changeFingerprint(t)))
	raw, _ := readTrip(a.dataDir, t.rv.Ride.Slug)
	sum := sha256.Sum256(raw)
	h.Write(sum[:])
	rows, _ := a.store.ideasOf(t.rv.Ride.Slug)
	b, _ := json.Marshal(rows)
	h.Write(b)
	notes, _ := a.store.notesOf(t.rv.Ride.Slug)
	fmt.Fprintf(h, "notes\x00%d", len(notes))
	return hex.EncodeToString(h.Sum(nil))
}

// finishedRefusal is the refusal every planner write gives a finished trip.
func finishedRefusal(t *changeTrip) []string {
	if rideFinished(t.rv.Legs) {
		return []string{"trip " + t.rv.Ride.Slug + " is finished: it is a record now, and the planner changes only an unfinished trip"}
	}
	return []string{}
}

// --- the arguments -------------------------------------------------------------

// ideaFields are an idea's fields as idea.add and idea.update take them; nil
// is not given.
type ideaFields struct {
	Kind        *string `json:"kind,omitempty"`
	Title       *string `json:"title,omitempty"`
	Place       *string `json:"place,omitempty"`
	Date        *string `json:"date,omitempty"`
	EndDate     *string `json:"end_date,omitempty"`
	TZ          *string `json:"tz,omitempty"`
	Start       *string `json:"start,omitempty"`
	End         *string `json:"end,omitempty"`
	EndTZ       *string `json:"end_tz,omitempty"`
	From        *string `json:"from,omitempty"`
	To          *string `json:"to,omitempty"`
	AmountMinor *int64  `json:"amount_minor,omitempty"`
	Currency    *string `json:"currency,omitempty"`
	Basis       *string `json:"price_basis,omitempty"`
	People      *int    `json:"people,omitempty"`
	Link        *string `json:"link,omitempty"`
	Provider    *string `json:"provider,omitempty"`
	Notes       *string `json:"notes,omitempty"`
}

type ideaAddArgs struct {
	Trip string `json:"trip"`
	ideaFields
}

func (a ideaAddArgs) tripSlug() string { return a.Trip }

type ideaUpdateArgs struct {
	Trip   string  `json:"trip"`
	Idea   int64   `json:"idea"`
	Status *string `json:"status,omitempty"`
	ideaFields
}

func (a ideaUpdateArgs) tripSlug() string { return a.Trip }

type ideaRefArgs struct {
	Trip string `json:"trip"`
	Idea int64  `json:"idea"`
}

func (a ideaRefArgs) tripSlug() string { return a.Trip }

type notePostArgs struct {
	Trip string `json:"trip"`
	Text string `json:"text"`
}

func (a notePostArgs) tripSlug() string { return a.Trip }

type tripListArgs struct {
	State string `json:"state,omitempty"`
}

// The words a tool says about a place, the same everywhere.
const placeDoc = "a city or area, never a street address: addresses stay in the private overlay"

var ideaFieldArgs = []opArg{
	{Name: "kind", Type: "string", Doc: "flight, lodging, tour, day_trip, rail, transfer, rental, dining or other"},
	{Name: "title", Type: "string", Doc: "a short name: the hotel, the flight, the tour"},
	{Name: "place", Type: "string", Doc: "where it is: " + placeDoc},
	{Name: "date", Type: "string", Doc: "the day it is on, YYYY-MM-DD; for lodging the check-in day. Blank is start's day"},
	{Name: "end_date", Type: "string", Doc: "the last day, YYYY-MM-DD; for lodging the check-out day (required for lodging)"},
	{Name: "tz", Type: "string", Doc: "the IANA zone the date and start are in, e.g. Europe/Rome"},
	{Name: "start", Type: "string", Doc: "local 2006-01-02T15:04 in tz, or RFC 3339; a flight's departure (required for a flight)"},
	{Name: "end", Type: "string", Doc: "local 2006-01-02T15:04 in end_tz (or tz), or RFC 3339; a flight's arrival"},
	{Name: "end_tz", Type: "string", Doc: "the IANA zone end is in, when it is not tz (a flight's arrival airport)"},
	{Name: "from", Type: "string", Doc: "a flight's departure airport, three-letter IATA code; for rail a station code"},
	{Name: "to", Type: "string", Doc: "a flight's arrival airport, three-letter IATA code; for rail a station code"},
	{Name: "amount_minor", Type: "integer", Doc: "the price in whole minor units of currency: 41250 is 412.50 EUR, 12000 is 12000 JPY"},
	{Name: "currency", Type: "string", Doc: "the ISO 4217 code of the price, e.g. EUR, USD, GBP"},
	{Name: "price_basis", Type: "string", Doc: "total (default) or per_person"},
	{Name: "people", Type: "integer", Doc: "how many people a per_person price is for (default 1)"},
	{Name: "link", Type: "string", Doc: "an https link to the offer"},
	{Name: "provider", Type: "string", Doc: "who sells it: the airline, the hotel group, the tour company"},
	{Name: "notes", Type: "string", Doc: "a short note, no address"},
}

var argIdea = opArg{Name: "idea", Type: "integer", Required: true, Doc: "the idea's id, as trip.read lists it"}

func init() {
	registerOp(&changeOp{
		Name:     "trip.list",
		Doc:      "The trips the caller may ride: slug, title, kind, state (planning, active, finished), dates, visibility. Writes nothing.",
		Args:     []opArg{{Name: "state", Type: "string", Doc: "only trips in this state: planning, active or finished; blank is all"}},
		Tripless: true,
		parse: func(raw []byte) (any, error) {
			var v tripListArgs
			return v, decodeStrict(raw, &v)
		},
		plan: planTripList,
	})
	registerOp(&changeOp{
		Name: "idea.add",
		Doc: "Add a priced idea to an unfinished trip: a flight, hotel, tour, day trip, train, transfer, rental, meal or " +
			"other. It starts as status idea; several ideas may compete for one night or one day.",
		Args:   append([]opArg{argTrip}, ideaFieldArgs...),
		Writes: true,
		parse: func(raw []byte) (any, error) {
			var v ideaAddArgs
			return v, decodeStrict(raw, &v)
		},
		plan:  planIdeaAdd,
		apply: applyIdea,
	})
	registerOp(&changeOp{
		Name: "idea.update",
		Doc:  "Change an idea's fields, or its status to idea, shortlisted or dropped. A booked idea is changed through its booking.",
		Args: append([]opArg{argTrip, argIdea,
			{Name: "status", Type: "string", Doc: "idea, shortlisted or dropped; booked is set only by idea.book"}}, ideaFieldArgs...),
		Writes: true,
		parse: func(raw []byte) (any, error) {
			var v ideaUpdateArgs
			return v, decodeStrict(raw, &v)
		},
		plan:  planIdeaUpdate,
		apply: applyIdea,
	})
	registerOp(&changeOp{
		Name: "idea.book",
		Doc: "Book an idea: it joins the trip's plan as a booking (a tour or day trip as an excursion, rail as rail) and " +
			"its status becomes booked. A dropped idea is never booked.",
		Args:        []opArg{argTrip, argIdea},
		Writes:      true,
		TouchesFile: true,
		parse: func(raw []byte) (any, error) {
			var v ideaRefArgs
			return v, decodeStrict(raw, &v)
		},
		plan:  planIdeaBook,
		apply: applyIdeaBook,
	})
	registerOp(&changeOp{
		Name:   "idea.remove",
		Doc:    "Delete an idea that was never booked.",
		Args:   []opArg{argTrip, argIdea},
		Writes: true,
		parse: func(raw []byte) (any, error) {
			var v ideaRefArgs
			return v, decodeStrict(raw, &v)
		},
		plan: planIdeaRemove,
		apply: func(a *App, c *changeCall, p *changePlan) error {
			return a.store.ideaDelete(c.Args.(ideaRefArgs).Idea)
		},
	})
	registerOp(&changeOp{
		Name: "note.post",
		Doc:  "Keep a text note on an unfinished trip (no photo). It is shown only on the trip's own signed-in pages.",
		Args: []opArg{argTrip,
			{Name: "text", Type: "string", Required: true, Doc: "the note, up to 2000 characters; no street address"}},
		Writes: true,
		parse: func(raw []byte) (any, error) {
			var v notePostArgs
			return v, decodeStrict(raw, &v)
		},
		plan: planNotePost,
		apply: func(a *App, c *changeCall, p *changePlan) error {
			n := p.data.(tripNote)
			_, err := a.store.db.Exec(`INSERT INTO trip_notes (ride_slug,at,by,text) VALUES (?,?,?,?)`,
				c.Ride, utcString(time.Now()), n.By, n.Text)
			return err
		},
	})
}

// --- trip.list ---------------------------------------------------------------------

// callerMayRide is whether caller c may ride trip slug: a bound token its one
// trip; an unbound token what its registering admin may ride; a person what
// they are assigned to.
func (a *App) callerMayRide(c changeCaller, slug string) bool {
	active := a.activeSlug()
	switch c.Kind {
	case callerToken:
		if c.Ride != "" {
			return c.Ride == slug
		}
		u, ok := a.auth.users.get(c.Owner)
		return ok && !u.Disabled && u.mayRide(slug, active)
	case callerUser:
		return c.user.mayRide(slug, active)
	}
	return false
}

type tripListed struct {
	Slug       string `json:"slug"`
	Title      string `json:"title"`
	Kind       string `json:"kind"`
	Mode       string `json:"mode"`
	State      string `json:"state"`
	StartDate  string `json:"start_date"`
	EndDate    string `json:"end_date,omitempty"`
	Visibility string `json:"visibility"`
	Shown      bool   `json:"shown"`
}

func planTripList(a *App, c *changeCall) (*changePlan, error) {
	want := strings.TrimSpace(c.Args.(tripListArgs).State)
	switch want {
	case "", tripPlanning, tripActive, tripFinished:
	default:
		return nil, badArgs("state is planning, active or finished")
	}
	rides, err := a.store.Rides()
	if err != nil {
		return nil, err
	}
	active := a.activeSlug()
	out := []tripListed{}
	for _, rc := range rides {
		if rc.Slug != active && !a.hasTripFile(rc.Slug) {
			continue // the embedded history is not a trip anyone plans
		}
		if !a.callerMayRide(c.Caller, rc.Slug) {
			continue
		}
		r, err := a.store.Ride(rc.Slug)
		if err != nil {
			continue
		}
		st := a.tripState(rc.Slug, "")
		if want != "" && st != want {
			continue
		}
		out = append(out, tripListed{Slug: r.Slug, Title: r.Name, Kind: tripKind(r.Mode), Mode: r.Mode, State: st,
			StartDate: r.StartDate, EndDate: r.EndDate, Visibility: a.rideVisibility(r.Slug), Shown: r.Slug == active})
	}
	body := map[string]any{"trips": out}
	return &changePlan{Summary: fmt.Sprintf("%d trip(s)", len(out)), Before: body, After: body, Refusals: []string{}}, nil
}

// --- ideas -------------------------------------------------------------------------

// parseWhen reads a local time in zone tz ("2006-01-02T15:04") or RFC 3339.
func parseWhen(field, s, tz string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	t, err := time.ParseInLocation("2006-01-02T15:04", s, loadLoc(tz))
	if err != nil {
		return time.Time{}, badArgs("%s must be local 2006-01-02T15:04 or RFC 3339 with an offset", field)
	}
	return t, nil
}

func validZone(field, tz string) error {
	if tz == "" {
		return badArgs("%s is required: an IANA zone (per event, never per trip)", field)
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return badArgs("%s %q is not an IANA zone", field, tz)
	}
	return nil
}

func validDate(field, s string) error {
	if _, err := time.Parse(dateLayout, s); err != nil {
		return badArgs("%s must be YYYY-MM-DD", field)
	}
	return nil
}

// httpsLink is a link an idea may carry: https, with a host, short.
func httpsLink(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" || len(s) > 500 {
		return badArgs("link must be an https URL")
	}
	return nil
}

// setIdeaFields writes the given fields onto r and checks the whole idea.
func setIdeaFields(r *ideaRow, f ideaFields) error {
	str := func(dst *string, p *string, upper bool) {
		if p != nil {
			v := strings.TrimSpace(*p)
			if upper {
				v = strings.ToUpper(v)
			}
			*dst = v
		}
	}
	str(&r.Kind, f.Kind, false)
	str(&r.Title, f.Title, false)
	str(&r.Place, f.Place, false)
	str(&r.Date, f.Date, false)
	str(&r.EndDate, f.EndDate, false)
	str(&r.TZ, f.TZ, false)
	str(&r.EndTZ, f.EndTZ, false)
	str(&r.From, f.From, true)
	str(&r.To, f.To, true)
	str(&r.Currency, f.Currency, true)
	str(&r.Basis, f.Basis, false)
	str(&r.Link, f.Link, false)
	str(&r.Provider, f.Provider, false)
	str(&r.Notes, f.Notes, false)
	if f.AmountMinor != nil {
		v := *f.AmountMinor
		r.Amount = &v
	}
	if f.People != nil {
		r.People = *f.People
	}
	if _, ok := ideaKinds[r.Kind]; !ok {
		return badArgs("kind is one of flight, lodging, tour, day_trip, rail, transfer, rental, dining, other")
	}
	if r.Title == "" || len(r.Title) > 120 {
		return badArgs("title is required, up to 120 characters")
	}
	if len(r.Place) > 80 || len(r.Provider) > 80 || len(r.Notes) > 500 {
		return badArgs("place and provider are up to 80 characters, notes up to 500")
	}
	if err := validZone("tz", r.TZ); err != nil {
		return err
	}
	if r.EndTZ != "" {
		if err := validZone("end_tz", r.EndTZ); err != nil {
			return err
		}
	}
	if f.Start != nil {
		r.StartAt = ""
		if s := strings.TrimSpace(*f.Start); s != "" {
			t, err := parseWhen("start", s, r.TZ)
			if err != nil {
				return err
			}
			r.StartAt = utcString(t)
		}
	}
	if f.End != nil {
		r.EndAt = ""
		if s := strings.TrimSpace(*f.End); s != "" {
			t, err := parseWhen("end", s, firstOf(r.EndTZ, r.TZ))
			if err != nil {
				return err
			}
			r.EndAt = utcString(t)
		}
	}
	start, hasStart := parseUTC(r.StartAt)
	if r.Date == "" && hasStart {
		r.Date = start.In(loadLoc(r.TZ)).Format(dateLayout)
	}
	if r.Date == "" {
		return badArgs("date is required (YYYY-MM-DD), or a start to read it from")
	}
	if err := validDate("date", r.Date); err != nil {
		return err
	}
	if r.EndDate != "" {
		if err := validDate("end_date", r.EndDate); err != nil {
			return err
		}
		if r.EndDate < r.Date {
			return badArgs("end_date is before date")
		}
	}
	if end, ok := parseUTC(r.EndAt); ok && hasStart && end.Before(start) {
		return badArgs("end is before start")
	}
	switch r.Kind {
	case "flight":
		if !iataRE.MatchString(r.From) || !iataRE.MatchString(r.To) {
			return badArgs("a flight names its airports: from and to are three-letter IATA codes")
		}
		if !hasStart {
			return badArgs("a flight has a start: its departure, local in tz")
		}
	case "lodging":
		if r.EndDate == "" || r.EndDate <= r.Date {
			return badArgs("lodging has an end_date, the check-out day, after date")
		}
	}
	for _, code := range []string{r.From, r.To} {
		if code != "" && !codeRE.MatchString(code) {
			return badArgs("from and to are codes of 2 to 8 letters or digits")
		}
	}
	if r.Basis == "" {
		r.Basis = basisTotal
	}
	if r.Basis != basisTotal && r.Basis != basisPerPerson {
		return badArgs("price_basis is total or per_person")
	}
	if r.People == 0 {
		r.People = 1
	}
	if r.People < 1 || r.People > 50 {
		return badArgs("people is 1 to 50")
	}
	if r.Amount != nil || r.Currency != "" {
		if r.Amount == nil || *r.Amount < 0 {
			return badArgs("amount_minor is a whole number of minor units, 0 or more")
		}
		if !currencyRE.MatchString(r.Currency) {
			return badArgs("currency is an ISO 4217 code, e.g. EUR")
		}
	}
	if r.Link != "" {
		if err := httpsLink(r.Link); err != nil {
			return err
		}
	}
	return nil
}

// ideaSummary is how a plan says an idea: "Hotel idea for 2031-05-10 to
// 2031-05-13 in Port Anselm: Harbour Inn, 600.00 EUR".
func ideaSummary(r ideaRow) string {
	s := ideaKinds[r.Kind] + " idea for " + r.Date
	if r.EndDate != "" && r.EndDate != r.Date {
		s += " to " + r.EndDate
	}
	if r.From != "" && r.To != "" {
		s += ", " + r.From + " to " + r.To
	}
	if r.Place != "" {
		s += " in " + r.Place
	}
	s += ": " + r.Title
	if p := r.priceShown(); p != "" {
		s += ", " + p
	}
	return s
}

func planIdeaAdd(a *App, c *changeCall) (*changePlan, error) {
	t, err := a.changeTripOf(c.Ride)
	if err != nil {
		return nil, err
	}
	row := ideaRow{Ride: c.Ride, Status: ideaIdea, CreatedBy: c.Caller.Name}
	if err := setIdeaFields(&row, c.Args.(ideaAddArgs).ideaFields); err != nil {
		return nil, err
	}
	return &changePlan{Summary: "Add a " + strings.ToLower(ideaSummary(row)[:1]) + ideaSummary(row)[1:],
		Before: nil, After: row.view(), Refusals: finishedRefusal(t), fingerprint: a.plannerFingerprint(t), data: row}, nil
}

// tripIdea is idea id of the call's trip, or a 404.
func (a *App) tripIdea(c *changeCall, id int64) (ideaRow, error) {
	row, err := a.store.idea(id)
	if err != nil || row.Ride != c.Ride {
		return ideaRow{}, notThere("trip %q has no idea %d", c.Ride, id)
	}
	return row, nil
}

func planIdeaUpdate(a *App, c *changeCall) (*changePlan, error) {
	args := c.Args.(ideaUpdateArgs)
	t, err := a.changeTripOf(c.Ride)
	if err != nil {
		return nil, err
	}
	row, err := a.tripIdea(c, args.Idea)
	if err != nil {
		return nil, err
	}
	before := row.view()
	refusals := finishedRefusal(t)
	if row.Status == ideaBooked {
		refusals = append(refusals, "idea "+strconv.FormatInt(row.ID, 10)+" is booked: it is booking "+row.BookingID+" on the plan now")
	}
	if args.Status != nil {
		switch s := strings.TrimSpace(*args.Status); s {
		case ideaIdea, ideaShortlisted, ideaDropped:
			row.Status = s
		case ideaBooked:
			return nil, badArgs("status booked is set only by idea.book")
		default:
			return nil, badArgs("status is idea, shortlisted or dropped")
		}
	}
	if err := setIdeaFields(&row, args.ideaFields); err != nil {
		return nil, err
	}
	sum := "Update " + strings.ToLower(ideaSummary(row)[:1]) + ideaSummary(row)[1:]
	if row.Status != before.Status {
		sum += " (" + before.Status + " to " + row.Status + ")"
	}
	return &changePlan{Summary: sum, Before: before, After: row.view(), Refusals: refusals,
		fingerprint: a.plannerFingerprint(t), data: row, ideas: []int64{row.ID}}, nil
}

// applyIdea writes idea.add's new row or idea.update's changed one.
func applyIdea(a *App, c *changeCall, p *changePlan) error {
	row := p.data.(ideaRow)
	if row.ID == 0 {
		_, err := a.store.ideaInsert(row)
		return err
	}
	return a.store.ideaSave(row)
}

func planIdeaRemove(a *App, c *changeCall) (*changePlan, error) {
	args := c.Args.(ideaRefArgs)
	t, err := a.changeTripOf(c.Ride)
	if err != nil {
		return nil, err
	}
	row, err := a.tripIdea(c, args.Idea)
	if err != nil {
		return nil, err
	}
	refusals := finishedRefusal(t)
	if row.Status == ideaBooked {
		refusals = append(refusals, "idea "+strconv.FormatInt(row.ID, 10)+" is booked: it is booking "+row.BookingID+" on the plan, and stays")
	}
	return &changePlan{Summary: "Remove the " + strings.ToLower(ideaSummary(row)[:1]) + ideaSummary(row)[1:],
		Before: row.view(), After: nil, Refusals: refusals, fingerprint: a.plannerFingerprint(t), ideas: []int64{row.ID}}, nil
}

// ideaBookingID is the booking a booked idea becomes: it names the idea.
func ideaBookingID(id int64) string { return "idea-" + strconv.FormatInt(id, 10) }

// bookingOfIdea is the booking an idea becomes, as a trip document gives one.
// A time the idea does not give is the day's usual one: check-in 15:00 and
// check-out 11:00 for lodging, 09:00 for a tour or a day trip, else 12:00.
func bookingOfIdea(r ideaRow) (docBooking, error) {
	loc := loadLoc(r.TZ)
	at := func(date string, hour int, l *time.Location) (time.Time, error) {
		d, err := time.ParseInLocation(dateLayout, date, l)
		if err != nil {
			return time.Time{}, err
		}
		return time.Date(d.Year(), d.Month(), d.Day(), hour, 0, 0, 0, l), nil
	}
	hour := 12
	switch r.Kind {
	case "lodging":
		hour = 15
	case "tour", "day_trip":
		hour = 9
	}
	start, ok := parseUTC(r.StartAt)
	if !ok {
		var err error
		if start, err = at(r.Date, hour, loc); err != nil {
			return docBooking{}, err
		}
	}
	endTZ := firstOf(r.EndTZ, r.TZ)
	end, ok := parseUTC(r.EndAt)
	switch {
	case ok:
	case r.Kind == "lodging":
		end, _ = at(r.EndDate, 11, loadLoc(endTZ))
	case r.EndDate != "" && r.EndDate != r.Date:
		end, _ = at(r.EndDate, 18, loadLoc(endTZ))
	}
	b := docBooking{ID: ideaBookingID(r.ID), Kind: ideaBookingKind[r.Kind], Title: r.Title, Where: r.Place,
		Status: bookingBooked, Start: start.In(loc).Format(time.RFC3339), TZ: r.TZ}
	if !end.IsZero() {
		b.End, b.EndTZ = end.In(loadLoc(endTZ)).Format(time.RFC3339), endTZ
	}
	return b, nil
}

func planIdeaBook(a *App, c *changeCall) (*changePlan, error) {
	args := c.Args.(ideaRefArgs)
	t, err := a.changeTripOf(c.Ride)
	if err != nil {
		return nil, err
	}
	row, err := a.tripIdea(c, args.Idea)
	if err != nil {
		return nil, err
	}
	id := strconv.FormatInt(row.ID, 10)
	p := &changePlan{Summary: "Book the " + strings.ToLower(ideaSummary(row)[:1]) + ideaSummary(row)[1:],
		Before: row.view(), Refusals: finishedRefusal(t), fingerprint: a.plannerFingerprint(t), ideas: []int64{row.ID}}
	switch row.Status {
	case ideaDropped:
		p.Refusals = append(p.Refusals, "idea "+id+" is dropped: a dropped idea is never booked; set it to idea or shortlisted first")
	case ideaBooked:
		p.Refusals = append(p.Refusals, "idea "+id+" is already booked, as "+row.BookingID)
	}
	raw, err := readTrip(a.dataDir, c.Ride)
	if err != nil || raw == nil {
		p.Refusals = append(p.Refusals, "trip "+c.Ride+" has no trip document to hold a booking")
		return p, nil
	}
	b, err := bookingOfIdea(row)
	if err != nil {
		return nil, badArgs("the idea's date does not read: %v", err)
	}
	doc, err := withBooking(raw, b)
	if err != nil {
		return nil, err
	}
	if _, err := checkTrip(doc); err != nil {
		p.Refusals = append(p.Refusals, "the booking does not fit the trip: "+err.Error())
	}
	booked := row
	booked.Status, booked.BookingID = ideaBooked, b.ID
	p.After = map[string]any{"idea": booked.view(), "booking": b}
	p.doc, p.data = doc, booked
	return p, nil
}

// withBooking is the trip document with one booking added. A booking of the
// same id already there is a refusal the check names.
func withBooking(raw []byte, b docBooking) ([]byte, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("the trip document does not parse: %w", err)
	}
	var list []json.RawMessage
	if r, ok := doc["bookings"]; ok {
		if err := json.Unmarshal(r, &list); err != nil {
			return nil, fmt.Errorf("the trip document's bookings do not parse: %w", err)
		}
	}
	one, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	list = append(list, one)
	if doc["bookings"], err = json.Marshal(list); err != nil {
		return nil, err
	}
	return json.MarshalIndent(doc, "", " ")
}

func applyIdeaBook(a *App, c *changeCall, p *changePlan) error {
	if err := a.writeTripDoc(c.Ride, p.doc); err != nil {
		return err
	}
	return a.store.ideaSave(p.data.(ideaRow))
}

// --- notes ----------------------------------------------------------------------

func planNotePost(a *App, c *changeCall) (*changePlan, error) {
	t, err := a.changeTripOf(c.Ride)
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(c.Args.(notePostArgs).Text)
	if text == "" || len(text) > 2000 {
		return nil, badArgs("text is required, up to 2000 characters")
	}
	n := tripNote{By: c.Caller.Name, Text: text}
	return &changePlan{Summary: "Note on " + t.rv.Ride.Name + ": " + cutWords(text, 80), Before: nil, After: n,
		Refusals: finishedRefusal(t), fingerprint: a.plannerFingerprint(t), data: n}, nil
}

// --- the plan page ------------------------------------------------------------------

// planIdeas is the plan page's planner section, for a signed-in person who
// may ride trip slug while it is unfinished; nil for anyone else.
func (a *App) planIdeas(r *http.Request, slug string) map[string]any {
	if a.auth.pushAuthed(r) {
		return nil
	}
	u, ok := a.auth.sessionUser(r)
	if !ok || !u.mayRide(slug, a.activeSlug()) || a.slugFinished(slug) {
		return nil
	}
	days, cost, notes, err := a.plannerView(slug)
	if err != nil || (len(days) == 0 && len(notes) == 0) {
		return nil
	}
	return map[string]any{"Days": days, "Cost": cost, "Notes": notes}
}
