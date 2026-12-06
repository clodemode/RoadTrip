package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// --- which ride the site shows -----------------------------------------------

// activeSlug resolves the ride per request: the meta key the trip-keeper set,
// when it names a ride that is really in the database, else RIDE_SLUG. Per
// request and not at boot, because under suspend this process can run for
// months and the switch to a new trip has to land without a deploy.
func (a *App) activeSlug() string {
	if v, ok := a.store.Meta(metaActiveRide); ok && v != "" {
		if _, err := a.store.Ride(v); err == nil {
			return v
		}
	}
	return a.rideSlug
}

// wantsHTML tells a form submitted by a page from a machine's POST. A browser
// form is answered with a redirect back to the page, which says what happened
// in place; curl is answered with a status and a JSON body.
func wantsHTML(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		log.Printf("ERROR json encode: %v", err)
	}
}

// --- the planner ----------------------------------------------------------------

// planState is everything one planner request works from.
type planState struct {
	Ride    *Ride
	Doc     *planDoc
	HasFile bool       // the ride has a trip file, so there is something to choose and to save
	Saved   *Selection // the stored selection, nil when none was ever saved
	Raw     []byte     // the trip document, when HasFile
}

// loadPlanSlug reads a named ride's plan: from its trip file when it has one,
// else from the store.
func (a *App) loadPlanSlug(slug string) (*planState, error) {
	ride, err := a.store.Ride(slug)
	if err != nil {
		return nil, err
	}
	st := &planState{Ride: ride}
	raw, err := readTrip(a.dataDir, slug)
	switch {
	case err == nil:
		doc, err := publishPlan(raw)
		if err != nil {
			return nil, fmt.Errorf("trip file: %w", err)
		}
		// The page names the ride by what the database holds, like every other
		// page; the file's own name line is not a second source for it.
		doc.Ride, doc.Name = ride.Slug, ride.Name
		st.Doc, st.HasFile, st.Raw = doc, true, raw
		st.Saved = a.store.StoredSelection(slug)
	case errors.Is(err, os.ErrNotExist):
		legs, err := a.store.Legs(slug)
		if err != nil {
			return nil, err
		}
		st.Doc = planFromStore(ride, legs)
	default:
		return nil, err
	}
	return st, nil
}

// savedChoices and savedStart are the plan the site is actually on: the
// stored selection over the document's defaults.
func (st *planState) savedChoices() map[string]string {
	if st.Saved == nil {
		return st.Doc.choices()
	}
	return st.Doc.choices(st.Saved.Choices)
}

func (st *planState) savedStart() string {
	if st.Saved != nil && st.Saved.StartDate != "" {
		return st.Saved.StartDate
	}
	return st.Doc.StartDate
}

const optParam = "opt-"

// What /plan may say about a save. A browser's save is answered with a
// redirect back to the page, and the redirect carries a CODE, never words:
// /plan is a public page and a query string is something anyone can write,
// so free text in ?error= would let a stranger put a sentence of their
// choosing on this site with a link. Every sentence the page can print is in
// these two tables, and a code that is in neither prints nothing.
//
// curl is not answered with a code: it gets the status and the full reason
// in the JSON body, which only the caller reads.
const (
	planErrUnreadable = "unreadable"
	planErrNoFile     = "no-file"
	planErrChoice     = "choice"
	planErrStart      = "start"
	planErrDocument   = "document"
	planErrConflict   = "conflict"
	planErrFailed     = "failed"

	planOKSaved = "saved"
)

var planRefusals = map[string]string{
	planErrUnreadable: "the plan could not be read",
	planErrNoFile:     "this ride has no trip file, so it has nothing to choose",
	planErrChoice:     "one of those choices is not one this trip offers",
	planErrStart:      "the departure day is not a date",
	planErrDocument:   "the trip file does not pass its checks under that selection",
	planErrConflict: "that plan would move a checkpoint that is already arrived, " +
		"or a leg or checkpoint that holds posts",
	planErrFailed: "the plan could not be saved",
}

var planNotices = map[string]string{
	planOKSaved: "Saved.",
}

// planAskError is a selection that cannot be read, with the code the page
// prints for it.
type planAskError struct{ code, msg string }

func (e *planAskError) Error() string { return e.msg }

// requested reads a selection off a query string or a form: opt-<option> for
// each group, start for the day the ride begins. strict makes an unknown
// option, an unknown choice or an unreadable date an error; a page view is
// lenient and simply ignores what it does not recognise.
func (st *planState) requested(v url.Values, strict bool) (map[string]string, string, error) {
	over := map[string]string{}
	for key, vals := range v {
		if !strings.HasPrefix(key, optParam) || len(vals) == 0 {
			continue
		}
		opt, choice := strings.TrimPrefix(key, optParam), vals[0]
		if !st.Doc.hasChoice(opt, choice) {
			if strict {
				return nil, "", &planAskError{planErrChoice, fmt.Sprintf("option %q has no choice %q", opt, choice)}
			}
			continue
		}
		over[opt] = choice
	}
	start := st.savedStart()
	if s := strings.TrimSpace(v.Get("start")); s != "" && st.HasFile {
		if _, err := time.Parse(dateLayout, s); err != nil {
			if strict {
				return nil, "", &planAskError{planErrStart, fmt.Sprintf("start %q is not a date (YYYY-MM-DD)", s)}
			}
		} else {
			start = s
		}
	}
	return st.Doc.choices(st.savedChoices(), over), start, nil
}

// planOptView is one option group as the page's form draws it.
type planOptView struct {
	ID, Title string
	// InForce is false for an option tied to a choice that is not selected:
	// the page carries it hidden, so a switch in the browser can bring it back.
	InForce bool
	Choices []planChoiceView
	// Settled is an option whose every choice but the selected one would
	// change a day already driven: the page shows the selection as one line
	// and draws no radios. Picked is that selected choice.
	Settled bool
	Picked  *planChoiceView
}

type planChoiceView struct {
	ID, Label, Detail string
	Checked           bool
	// Note is the choice's own road, in numbers: "614.2 mi" or, when the
	// choice spans more than one day, "392.9 + 113.6 mi".
	Note string
	// Locked is the plan guard's reason this choice would be refused for what
	// has been driven (routeGuard), "" when it is open.
	Locked string
}

// optViews draws the options. guard, when given, is the plan guard run
// read-only on a selection (routeGuard): a choice it refuses is Locked with its
// reason, and an option in force whose every other choice is Locked is
// Settled.
func (st *planState) optViews(choices map[string]string, guard func(map[string]string) string) []planOptView {
	var out []planOptView
	force := st.Doc.inForce(choices)
	for _, o := range st.Doc.Options {
		ov := planOptView{ID: o.ID, Title: o.Title, InForce: force[o.ID]}
		others, locked := 0, 0
		for _, c := range o.Choices {
			// The road this choice puts on the plan, the other options as they are.
			with := map[string]string{}
			for k, v := range choices {
				with[k] = v
			}
			with[o.ID] = c.ID
			withForce := st.Doc.inForce(with)
			var parts []string
			for _, l := range st.Doc.Legs {
				if l.When[o.ID] == c.ID && st.Doc.in(l.When, with, withForce) {
					parts = append(parts, fmtMiles(l.Miles))
				}
			}
			note := ""
			if len(parts) > 0 {
				note = strings.Join(parts, " + ") + " mi"
			}
			cv := planChoiceView{ID: c.ID, Label: c.Label, Detail: c.Detail,
				Checked: choices[o.ID] == c.ID, Note: note}
			if !cv.Checked && ov.InForce && guard != nil {
				others++
				if cv.Locked = guard(with); cv.Locked != "" {
					locked++
				}
			}
			ov.Choices = append(ov.Choices, cv)
		}
		if others > 0 && locked == others {
			for i := range ov.Choices {
				if ov.Choices[i].Checked {
					ov.Settled, ov.Picked = true, &ov.Choices[i]
				}
			}
		}
		out = append(out, ov)
	}
	return out
}

// planResultAnchor is where the page says what a save did: the line under
// the Save button, so the answer is where the thumb already is.
const planResultAnchor = "#plan-result"

// fmtMiles writes a mileage to one decimal, always: 400.4, 600.0.
func fmtMiles(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }

func (a *App) planPage(w http.ResponseWriter, r *http.Request) {
	shown := a.shownSlug(r)
	if shown == "" {
		http.NotFound(w, r)
		return
	}
	st, err := a.loadPlanSlug(shown)
	if err != nil {
		log.Printf("ERROR plan: %v", err)
		http.Error(w, "the plan could not be read", http.StatusInternalServerError)
		return
	}
	choices, start, _ := st.requested(r.URL.Query(), false)
	st.Doc.Waypoints = a.planWaypoints(r, st.Ride.Slug)
	sum := st.Doc.summarize(choices, start)
	// What has been driven settles a choice: the guard planSave runs, read-only,
	// on each choice the page offers. A selection the document cannot be built
	// for is left to the save to refuse; only the guard's own reasons lock.
	var guard func(map[string]string) string
	if st.HasFile {
		guard = func(with map[string]string) string {
			why, err := a.routeGuard(st, start, with)
			if err != nil {
				return ""
			}
			return why
		}
	}
	page := map[string]any{
		"doc": st.Doc, "choices": choices, "start": start,
		"saved": map[string]any{"choices": st.savedChoices(), "start": st.savedStart()},
	}
	pageLeg := ""
	if legs, err := a.store.Legs(st.Ride.Slug); err == nil && len(legs) > 0 {
		pageLeg = legs[0].Slug
	}
	var marks []TrackMark
	if a.isDriver(r) {
		marks, _ = a.store.TrackMarks(a.userOf(r))
	}
	planDesc := "The plan for " + st.Ride.Name + "."
	if f := figuresPhrase(int(math.Round(sum.TotalMiles)), sum.DayCount, sum.StartDate, sum.EndDate); f != "" {
		planDesc = "The plan for " + st.Ride.Name + ": " + f + "."
	}
	a.render(w, r, "plan.html", map[string]any{
		"Description": cutWords(planDesc, 160), "Title": "Plan", "Marks": marks, "Ride": st.Ride, "Sum": sum, "Opts": st.optViews(choices, guard),
		"Start": start, "HasFile": st.HasFile, "Plan": page, "PageLeg": pageLeg,
		// The planner's ideas and notes, signed-in riders only (planner.go).
		"Planner": a.planIdeas(r, st.Ride.Slug),
		// Codes in, fixed sentences out; an unknown code is the empty string.
		"Error": planRefusals[r.URL.Query().Get("error")], "Notice": planNotices[r.URL.Query().Get("ok")],
	})
}

// planWaypoints is the ride's routing points as the store holds them, for
// this viewer: anyone but the trip-keeper is shown none at or beside a private
// place (routingShown). An unreadable ride gives none.
func (a *App) planWaypoints(r *http.Request, slug string) []planWaypoint {
	out := []planWaypoint{}
	legs, err := a.store.Legs(slug)
	if err != nil {
		return out
	}
	show := routingShown(legs, a.isDriver(r) && slug == a.myRide(r))
	for _, l := range legs {
		for _, rp := range l.RoutingPoints {
			if show(rp) {
				out = append(out, planWaypoint{Name: rp.Name, Leg: l.Ord, LegSlug: l.Slug, After: rp.AfterOrd, Lat: rp.Lat, Lng: rp.Lng})
			}
		}
	}
	return out
}

// planJSON is the planner's arithmetic as data: the days and totals for the
// saved plan, or for whatever selection the query asks about. It answers the
// question "what would that choice cost" without changing anything.
func (a *App) planJSON(w http.ResponseWriter, r *http.Request) {
	shown := a.shownSlug(r)
	if shown == "" {
		http.NotFound(w, r)
		return
	}
	st, err := a.loadPlanSlug(shown)
	if err != nil {
		log.Printf("ERROR plan: %v", err)
		http.Error(w, "the plan could not be read", http.StatusInternalServerError)
		return
	}
	choices, start, err := st.requested(r.URL.Query(), true)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	st.Doc.Waypoints = a.planWaypoints(r, st.Ride.Slug)
	writeJSON(w, http.StatusOK, map[string]any{
		"plan":       st.Doc.summarize(choices, start),
		"round_trip": st.Ride.RoundTrip,
		"topology":   st.Ride.Topology(),
		"options":    st.Doc.Options,
		"saved":      map[string]any{"selection": st.savedChoices(), "start_date": st.savedStart()},
	})
}

// planSave stores a selection and re-plans the ride under it, at once. It is
// the only way a choice or the start date changes for everyone, and it is
// refused whole when the new plan would reach an arrived checkpoint or a leg
// or checkpoint that holds posts (Store.planConflicts): the road already
// driven is not the plan's to move.
func (a *App) planSave(w http.ResponseWriter, r *http.Request) {
	html := wantsHTML(r)
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "could not read the form", http.StatusBadRequest)
		return
	}
	// The proposal card's Save also names the question it answers. The
	// outcome is a record, never a gate: nothing here changes the save.
	chesterID, _ := strconv.ParseInt(r.PostForm.Get("chester_id"), 10, 64)
	record := func(outcome, reason string) {
		if chesterID <= 0 {
			return
		}
		if err := a.store.SetChesterProposalOutcome(chesterID, outcome, reason); err != nil && !errors.Is(err, sql.ErrNoRows) {
			log.Printf("chester: proposal outcome not recorded for row %d", chesterID)
		}
	}
	// A browser goes back to the page, to the line beside the button it
	// pressed, with a code; curl gets the status and the reason in full.
	refuse := func(status int, code, msg string) {
		record("refused", msg)
		if html {
			q := url.Values{"error": {code}}
			for k, v := range r.PostForm {
				if (strings.HasPrefix(k, optParam) || k == "start") && len(v) > 0 {
					q.Set(k, v[0])
				}
			}
			http.Redirect(w, r, "/plan?"+q.Encode()+planResultAnchor, http.StatusSeeOther)
			return
		}
		writeJSON(w, status, map[string]any{"status": "refused", "error": msg})
	}
	st, err := a.loadPlanSlug(a.myRide(r))
	if err != nil {
		log.Printf("ERROR plan: %v", err)
		refuse(http.StatusInternalServerError, planErrUnreadable, planRefusals[planErrUnreadable])
		return
	}
	if !st.HasFile {
		refuse(http.StatusConflict, planErrNoFile, planRefusals[planErrNoFile])
		return
	}
	choices, start, err := st.requested(r.PostForm, true)
	if err != nil {
		code := planErrChoice
		var ask *planAskError
		if errors.As(err, &ask) {
			code = ask.code
		}
		refuse(http.StatusBadRequest, code, err.Error())
		return
	}
	sel := &Selection{StartDate: start, Choices: choices}
	sd, err := parseSeedBytes(st.Raw, st.Ride.Slug, sel)
	if err == nil {
		err = checkPlan(sd)
	}
	if err != nil {
		refuse(http.StatusBadRequest, planErrDocument, err.Error())
		return
	}
	_, n, err := a.store.ApplyPlan(sd)
	var conflict *PlanConflictError
	switch {
	case errors.As(err, &conflict):
		log.Printf("plan: selection refused, %d conflict(s)", len(conflict.Reasons))
		refuse(http.StatusConflict, planErrConflict, conflict.Error())
		return
	case err != nil:
		log.Printf("ERROR plan save: %v", err)
		refuse(http.StatusInternalServerError, planErrFailed, "could not save the plan")
		return
	}
	// Counts, never a place or a date.
	log.Printf("plan: selection saved for the active ride: %s", n)
	record("saved", "")
	if html {
		http.Redirect(w, r, "/plan?ok="+planOKSaved+planResultAnchor, http.StatusSeeOther)
		return
	}
	doc, err := publishPlan(st.Raw)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "selection": sd.Selection})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "selection": sd.Selection,
		"plan": doc.summarize(sd.Selection.Choices, sd.Selection.StartDate)})
}

// --- trips on the volume ----------------------------------------------------------

// tripPush is how a trip reaches the site: one whole trip document, parsed
// completely before anything is written, then written atomically to
// $DATA_DIR/trips/<slug>.geojson and applied to the database in the same
// request — a suspended machine never re-runs boot, so "it loads next boot"
// would mean "it loads next deploy".
//
// It is behind requireAuth like /driver/private: the session or the push
// token. ?activate=1 also makes the pushed trip the ride the site shows.
//
// A re-push of a trip already under way is held to the same guard a saved
// selection is: it is refused whole if it would reach an arrived checkpoint
// or anything that holds posts.
func (a *App) tripPush(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxTripBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "could not read the body (limit "+strconv.Itoa(maxTripBytes>>20)+" MB)", http.StatusBadRequest)
		return
	}
	// Who owns the ride, and every "place" stop resolved through that
	// owner's profile, BEFORE the document is checked or written: the exact
	// point of a saved place never reaches the trip file (profile.go).
	var head struct {
		Ride struct {
			Slug string `json:"slug"`
		} `json:"ride"`
	}
	_ = json.Unmarshal(raw, &head)
	owner, err := a.pushOwner(r, raw, head.Ride.Slug)
	if err != nil {
		http.Error(w, "not a trip document: "+err.Error(), http.StatusBadRequest)
		return
	}
	raw, err = resolvePlaces(raw, owner, func(key string) (savedPlace, bool) { return a.profiles().place(owner, key) })
	if err != nil {
		// The key and the owner's name, never a place.
		log.Printf("trip push: refused, a stop names a saved place its owner has not saved")
		http.Error(w, "not a trip document: "+err.Error(), http.StatusBadRequest)
		return
	}
	slug, err := checkTrip(raw)
	if err != nil {
		http.Error(w, "not a trip document: "+err.Error(), http.StatusBadRequest)
		return
	}
	if embeddedRideSlugs()[slug] {
		http.Error(w, "ride "+strconv.Quote(slug)+" ships with the site and cannot be replaced by a push",
			http.StatusConflict)
		return
	}
	commit, discard, err := stageTrip(a.dataDir, slug, raw)
	if err != nil {
		log.Printf("trip push: staging failed: %v", err)
		http.Error(w, "could not write the trip file", http.StatusInternalServerError)
		return
	}
	created, n, sd, err := applyTrip(a.store, raw, slug)
	var conflict *PlanConflictError
	switch {
	case errors.As(err, &conflict):
		discard()
		log.Printf("trip push: refused, %d conflict(s)", len(conflict.Reasons))
		writeJSON(w, http.StatusConflict, map[string]any{"status": "refused", "error": conflict.Error()})
		return
	case err != nil:
		discard()
		log.Printf("trip push: apply failed: %v", err)
		http.Error(w, "could not apply the trip: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := commit(); err != nil {
		// The database already holds the new plan; the old file (or none) is
		// still on the volume and the next boot would re-apply it. Say so —
		// the pusher is watching, and pushing again is the whole repair.
		discard()
		log.Printf("trip push: the plan was applied but the file could not be placed: %v", err)
		http.Error(w, "the plan was applied but the trip file could not be written; push again",
			http.StatusInternalServerError)
		return
	}
	if owner != "" {
		if err := a.store.SetMeta(rideOwnerKey(slug), owner); err != nil {
			log.Printf("trip push: could not record the ride's owner: %v", err)
		}
	}
	if pl, jerr := json.Marshal(navPlaceNames(raw)); jerr == nil {
		if err := a.store.SetMeta(navPlaceKey(slug), string(pl)); err != nil {
			log.Printf("trip push: could not record the place stops: %v", err)
		}
	}
	// The stops with no address, by name. The plan is stored either way (the
	// overlay may arrive second); going live is what is refused.
	needs, nerr := a.rideNavMissing(slug)
	if nerr != nil {
		log.Printf("trip push: could not read the stops back: %v", nerr)
		http.Error(w, "the trip was stored but its stops could not be read back", http.StatusInternalServerError)
		return
	}
	activated := false
	if r.URL.Query().Get("activate") != "" {
		if len(needs) > 0 {
			log.Printf("trip push: %s stored, not made active: %d stop(s) have no address", slug, len(needs))
			body := activationRefusal(slug, needs)
			body["stored"] = true
			writeJSON(w, http.StatusConflict, body)
			return
		}
		if err := a.store.SetMeta(metaActiveRide, slug); err != nil {
			log.Printf("trip push: could not activate: %v", err)
			http.Error(w, "the trip was stored but could not be made active", http.StatusInternalServerError)
			return
		}
		activated = true
	}
	// The slug and counts, never a place or a date.
	if created {
		log.Printf("trip push: %s created (%d legs, %d checkpoints)", slug, len(sd.Legs), len(sd.Checkpoints))
	} else {
		log.Printf("trip push: %s refreshed: %s", slug, n)
	}
	body := map[string]any{
		"status": "ok", "ride": slug, "created": created,
		"legs": len(sd.Legs), "checkpoints": len(sd.Checkpoints), "options": len(sd.Options),
		"selection": sd.Selection, "active": a.activeSlug() == slug, "activated": activated,
		// Who owns the ride: a username, never a place.
		"owner": owner,
		// Every stop the driver cannot yet navigate to, by name (navstop.go).
		"needs_address": needs,
		// The start date the ride is on now, whichever source it came from.
		"start_date": sd.Selection.StartDate,
	}
	if sd.startOverridden() {
		// The saved selection's start date wins over a re-pushed document's, like
		// its choices do. The push still succeeds, so it has to say so: the
		// pusher who edited ride.start_date would otherwise believe it landed.
		body["document_start_date"] = sd.DocStartDate
		body["start_date_not_applied"] = startNotApplied
		log.Printf("trip push: %s: the document's start date was not applied, the saved selection's stays in force", slug)
	}
	writeJSON(w, http.StatusOK, body)
}

// rideActivate sets which ride the site shows: slug=<ride> for a ride that is
// in the database, or clear=1 to fall back to RIDE_SLUG. Nothing about the
// ride that stops being shown is touched; it stays in the database whole.
func (a *App) rideActivate(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	if r.PostFormValue("clear") != "" {
		if err := a.store.DeleteMeta(metaActiveRide); err != nil {
			http.Error(w, "could not clear the active ride", http.StatusInternalServerError)
			return
		}
		log.Printf("active ride: cleared, the site shows RIDE_SLUG")
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "active": a.activeSlug(), "source": "RIDE_SLUG"})
		return
	}
	slug := strings.TrimSpace(r.PostFormValue("slug"))
	if !validSlug(slug) {
		http.Error(w, "slug is not a ride slug", http.StatusBadRequest)
		return
	}
	if _, err := a.store.Ride(slug); err != nil {
		http.Error(w, "no ride "+strconv.Quote(slug)+" in the database", http.StatusNotFound)
		return
	}
	// A trip with a stop the driver cannot navigate to does not go live (Kris,
	// 2026-11-18). A ride the image carries is the past and is let through: the
	// check applies at push and at activation, never to history.
	if !embeddedRideSlugs()[slug] {
		needs, err := a.rideNavMissing(slug)
		if err != nil {
			http.Error(w, "could not read the ride's stops", http.StatusInternalServerError)
			return
		}
		if len(needs) > 0 {
			log.Printf("active ride: %s refused, %d stop(s) have no address", slug, len(needs))
			if wantsHTML(r) {
				http.Error(w, noAddressNote(needs), http.StatusConflict)
				return
			}
			writeJSON(w, http.StatusConflict, activationRefusal(slug, needs))
			return
		}
	}
	if err := a.store.SetMeta(metaActiveRide, slug); err != nil {
		http.Error(w, "could not set the active ride", http.StatusInternalServerError)
		return
	}
	log.Printf("active ride: %s", slug)
	if wantsHTML(r) {
		http.Redirect(w, r, backTo(r, "/driver"), http.StatusSeeOther)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "active": slug, "source": "meta"})
}

// rideDelete removes a ride nothing has happened on: its rows, its trip file
// on the volume and its block in the private overlay. It refuses the ride the
// site is showing, a ride that ships with the site, and any ride with an
// arrived checkpoint, a post or a photo. Keeper only.
func (a *App) rideDelete(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !validSlug(slug) {
		http.Error(w, "slug is not a ride slug", http.StatusBadRequest)
		return
	}
	if _, err := a.store.Ride(slug); err != nil {
		http.Error(w, "no ride "+strconv.Quote(slug)+" in the database", http.StatusNotFound)
		return
	}
	switch {
	case a.activeSlug() == slug:
		http.Error(w, "ride "+strconv.Quote(slug)+" is the ride the site is showing; make another ride active first", http.StatusConflict)
		return
	case embeddedRideSlugs()[slug]:
		http.Error(w, "ride "+strconv.Quote(slug)+" ships with the site and cannot be deleted", http.StatusConflict)
		return
	}
	if err := a.store.DeleteRide(slug); err != nil {
		if errors.Is(err, errRideHasHistory) {
			http.Error(w, "ride "+strconv.Quote(slug)+" has an arrived checkpoint or a post on it and cannot be deleted", http.StatusConflict)
			return
		}
		log.Printf("ride delete: %s: %v", slug, err)
		http.Error(w, "could not delete the ride", http.StatusInternalServerError)
		return
	}
	// The rows are gone; now the volume. A trip file left behind would be
	// loaded again at the next boot, so a failure here is said out loud.
	if err := os.Remove(tripPath(a.dataDir, slug)); err != nil && !os.IsNotExist(err) {
		log.Printf("ride delete: %s: the trip file could not be removed: %v", slug, err)
		http.Error(w, "the ride was deleted but its trip file could not be removed from the volume", http.StatusInternalServerError)
		return
	}
	if pd, err := loadPrivate(a.dataDir); err == nil {
		if _, ok := pd.Rides[slug]; ok || (slug == a.rideSlug && len(pd.Checkpoints) > 0) {
			pd.dropRide(slug, a.rideSlug)
			if err := savePrivate(a.dataDir, pd); err != nil {
				log.Printf("ride delete: %s: the private overlay could not be rewritten: %v", slug, err)
				http.Error(w, "the ride was deleted but its private block could not be removed", http.StatusInternalServerError)
				return
			}
		}
	}
	log.Printf("ride delete: %s", slug)
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted", "ride": slug})
}

// ridesJSON is the census of rides: every ride in the database with its row
// counts, and which one the site is showing. It is how "the earlier ride is
// still there" is checked after the active ride moves.
func (a *App) ridesJSON(w http.ResponseWriter, r *http.Request) {
	rides, err := a.store.Rides()
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	type row struct {
		RideCensus
		Active     bool   `json:"active"`
		TripFile   bool   `json:"trip_file"`
		Visibility string `json:"visibility"`
		// VisitorPosition is what a visitor is told of the car's position:
		// live, coarse or delay:<hours> (visitor_position.go).
		VisitorPosition string `json:"visitor_position"`
	}
	active := a.activeSlug()
	out := []row{}
	for _, c := range rides {
		hasFile := false
		if validSlug(c.Slug) {
			_, err := os.Stat(tripPath(a.dataDir, c.Slug))
			hasFile = err == nil
		}
		out = append(out, row{RideCensus: c, Active: c.Slug == active, TripFile: hasFile, Visibility: a.rideVisibility(c.Slug),
			VisitorPosition: a.visitorPosition(c.Slug).String()})
	}
	writeJSON(w, http.StatusOK, map[string]any{"active": active, "fallback": a.rideSlug, "rides": out})
}

// routingAdd is the trip-keeper adding a routing point on the road: a place to
// drive through, on a leg ahead, that the Navigate link goes to before the next
// stop. It writes one routing_points row through Store.AddRoutingPoint, which
// holds the same rules as the trip document and refuses a leg already driven.
// It is not a plan change and goes round no part of the plan guard: it cannot
// touch a stop, a post or a leg.
func (a *App) routingAdd(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	after, err := strconv.Atoi(strings.TrimSpace(r.PostFormValue("after")))
	lat, e1 := strconv.ParseFloat(strings.TrimSpace(r.PostFormValue("lat")), 64)
	lng, e2 := strconv.ParseFloat(strings.TrimSpace(r.PostFormValue("lng")), 64)
	if err != nil || e1 != nil || e2 != nil {
		http.Error(w, "after, lat and lng are numbers", http.StatusBadRequest)
		return
	}
	mine := a.myRide(r)
	rp, err := a.store.AddRoutingPoint(mine, strings.TrimSpace(r.PostFormValue("leg")), after,
		r.PostFormValue("name"), lat, lng)
	switch {
	case errors.Is(err, ErrRoutingRefused):
		writeJSON(w, http.StatusConflict, map[string]any{"status": "refused", "error": err.Error()})
		return
	case err != nil:
		log.Printf("routing point: %v", err)
		http.Error(w, "could not add the routing point", http.StatusInternalServerError)
		return
	}
	// The count, never the place.
	log.Printf("routing point: added to %s (after stop %d)", mine, rp.AfterOrd)
	if wantsHTML(r) {
		// Back to the page the form was on: the Ride page's Add a stop, or the driver screen.
		http.Redirect(w, r, backTo(r, "/driver"), http.StatusSeeOther)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "id": rp.ID, "after": rp.AfterOrd, "name": rp.Name})
}

// routingRemove takes back a routing point added on the road by mistake, while
// it is still ahead (Store.RemoveRoutingPoint). 409 when it is refused.
func (a *App) routingRemove(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "no such routing point", http.StatusBadRequest)
		return
	}
	mine := a.myRide(r)
	err = a.store.RemoveRoutingPoint(mine, id)
	switch {
	case errors.Is(err, ErrRoutingRefused):
		writeJSON(w, http.StatusConflict, map[string]any{"status": "refused", "error": err.Error()})
		return
	case err != nil:
		log.Printf("routing point remove: %v", err)
		http.Error(w, "could not remove the routing point", http.StatusInternalServerError)
		return
	}
	// The count, never the place.
	log.Printf("routing point: removed one from %s", mine)
	if wantsHTML(r) {
		http.Redirect(w, r, backTo(r, "/driver"), http.StatusSeeOther)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "id": id})
}
