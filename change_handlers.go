package main

// The change API's routes (spec-roadtrip-change-api-every-trip-change-is-a-
// named-op-planned-then-applied-by-its-hash-from-the-web-page-or-duet-through-
// roadtrips-own-mcp-endpoint), under /driver/change/v1:
//
//	GET  /ops                the ops, their arguments, whether each writes
//	POST /ops/{op}/plan      {"args": {...}} -> plan_hash, summary, before, after, refusals
//	POST /ops/{op}/apply     {"args": {...}, "plan_hash": "..."} -> the change, a snapshot, an audit row
//	GET  /audit              every plan and apply the caller may see, newest first
//	GET  /audit/{id}         one row, with its snapshot's before and after
//
// A caller is a client token with scope read or change (tokens.go), or a
// signed-in person. The fixed push token and an unscoped token name no client
// and are refused. The ops are in change_ops.go.

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const changeAPIPrefix = "/driver/change/v1"

// maxChangeBytes caps a plan or apply body: a few arguments, never a document.
const maxChangeBytes = 64 << 10

// changeAuditLimit is how many rows GET /audit answers.
const changeAuditLimit = 200

const (
	callerToken = "token"
	callerUser  = "user"
)

// changeCaller is who sends a plan or an apply: a client token by its label,
// or a signed-in person by their username.
type changeCaller struct {
	Kind  string
	Name  string
	Scope string // read or change; a person is change
	Ride  string // a token's bound trip, "" when unbound
	// Owner is the person the caller acts for: a token's registering admin,
	// or the signed-in person. trip.create assigns a new trip to them, and
	// trip.list lists what they may ride.
	Owner string
	user  User
}

// tokenCaller is the caller a client token names.
func tokenCaller(t ClientToken) changeCaller {
	return changeCaller{Kind: callerToken, Name: t.Label, Scope: t.Scope, Ride: t.Ride, Owner: t.CreatedBy}
}

func (a *App) changeRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+changeAPIPrefix+"/ops", a.requireAuth(a.changeOpsList))
	mux.Handle("POST "+changeAPIPrefix+"/ops/{op}/plan", a.requireAuth(a.changePlanRoute))
	mux.Handle("POST "+changeAPIPrefix+"/ops/{op}/apply", a.requireAuth(a.changeApplyRoute))
	mux.Handle("GET "+changeAPIPrefix+"/audit", a.requireAuth(a.changeAuditList))
	mux.Handle("GET "+changeAPIPrefix+"/audit/{id}", a.requireAuth(a.changeAuditOne))
}

func changeRefuse(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

// changeCallerOf names the caller, or answers the refusal and says false.
func (a *App) changeCallerOf(w http.ResponseWriter, r *http.Request) (changeCaller, bool) {
	if _, ok := bearerValue(r); ok {
		if t, ok := a.auth.clientToken(r); ok && (t.Scope == tokenScopeRead || t.Scope == tokenScopeChange) {
			return tokenCaller(t), true
		}
		log.Printf("refused: %s %s, the change API takes a client token with scope read or change", r.Method, r.URL.Path)
		changeRefuse(w, http.StatusForbidden, "the change API takes a client token with scope read or change, or a signed-in session")
		return changeCaller{}, false
	}
	if u, ok := a.auth.sessionUser(r); ok {
		return changeCaller{Kind: callerUser, Name: u.Name, Scope: tokenScopeChange, Owner: u.Name, user: u}, true
	}
	changeRefuse(w, http.StatusUnauthorized, "authentication required")
	return changeCaller{}, false
}

// mayView is whether the caller may see ride slug's trip and its audit rows.
func (a *App) changeMayView(c changeCaller, slug string) bool {
	switch c.Kind {
	case callerToken:
		return c.Ride == "" || c.Ride == slug
	case callerUser:
		return c.user.mayRide(slug, a.activeSlug())
	}
	return false
}

func (a *App) changeOpsList(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.changeCallerOf(w, r); !ok {
		return
	}
	type opView struct {
		Name   string  `json:"name"`
		Doc    string  `json:"doc"`
		Args   []opArg `json:"args"`
		Writes bool    `json:"writes"`
	}
	var out []opView
	for _, op := range changeOpList() {
		out = append(out, opView{Name: op.Name, Doc: op.Doc, Args: op.Args, Writes: op.Writes})
	}
	writeJSON(w, http.StatusOK, map[string]any{"ops": out})
}

// changeBody is a plan's or an apply's body.
type changeBody struct {
	Args     json.RawMessage `json:"args"`
	PlanHash string          `json:"plan_hash"`
}

// changeOutcome is what a plan or an apply answers, whoever asked: an HTTP
// status and its JSON body. The routes write it; /mcp (mcp.go) turns it into a
// tool result. One write path, two doors.
type changeOutcome struct {
	Status int
	Body   map[string]any
}

func changeRefusal(status int, msg string) *changeOutcome {
	return &changeOutcome{Status: status, Body: map[string]any{"error": msg}}
}

// changeRequest reads the op, the caller and the body of a route, and builds
// the call. It answers any refusal itself.
func (a *App) changeRequest(w http.ResponseWriter, r *http.Request, apply bool) (*changeOp, *changeCall, string, bool) {
	c, ok := a.changeCallerOf(w, r)
	if !ok {
		return nil, nil, "", false
	}
	op := changeOps[r.PathValue("op")]
	if op == nil {
		changeRefuse(w, http.StatusNotFound, "no op "+strconv.Quote(r.PathValue("op"))+": GET "+changeAPIPrefix+"/ops lists them")
		return nil, nil, "", false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxChangeBytes))
	if err != nil {
		changeRefuse(w, http.StatusBadRequest, "could not read the body")
		return nil, nil, "", false
	}
	var body changeBody
	if len(bytes.TrimSpace(raw)) > 0 {
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if err := d.Decode(&body); err != nil {
			changeRefuse(w, http.StatusBadRequest, "the body is {\"args\": {...}, \"plan_hash\": \"...\"}: "+err.Error())
			return nil, nil, "", false
		}
	}
	mine := func() string { return a.myRide(r) }
	call, refused := a.changeResolve(c, op, body.Args, apply, mine, r.Method+" "+r.URL.Path)
	if refused != nil {
		writeJSON(w, refused.Status, refused.Body)
		return nil, nil, "", false
	}
	return op, call, strings.TrimSpace(body.PlanHash), true
}

// changeResolve checks caller c may run op (planned, or applied when apply),
// parses its arguments, settles the trip it lands on and checks the caller may
// reach it. mine is a signed-in person's own trip. where names the request in
// a refusal's log line. A refusal is answered, never a call.
func (a *App) changeResolve(c changeCaller, op *changeOp, rawArgs json.RawMessage, apply bool, mine func() string, where string) (*changeCall, *changeOutcome) {
	if apply && !op.Writes {
		return nil, changeRefusal(http.StatusBadRequest, op.Name+" writes nothing: plan it, there is nothing to apply")
	}
	if op.Writes && c.Scope != tokenScopeChange {
		log.Printf("refused: %s, client %s has scope %s", where, c.Name, c.Scope)
		return nil, changeRefusal(http.StatusForbidden, "a "+c.Scope+" token plans and applies no op that writes")
	}
	args, err := op.parse(rawArgs)
	if err != nil {
		return nil, changeFailure(err)
	}
	slug := strings.TrimSpace(tripOfArgs(args))
	if op.Tripless {
		if c.Kind == callerToken && c.Ride != "" && op.Writes {
			log.Printf("refused: %s, client %s is bound to one trip", where, c.Name)
			return nil, changeRefusal(http.StatusForbidden, "this token is bound to trip "+c.Ride)
		}
		canon, _ := json.Marshal(args)
		return &changeCall{Caller: c, Ride: slug, Args: args, Canon: canon}, nil
	}
	switch {
	case c.Kind == callerToken && c.Ride != "" && slug != "" && slug != c.Ride:
		log.Printf("refused: %s, client %s is bound to another trip", where, c.Name)
		return nil, changeRefusal(http.StatusForbidden, "this token is bound to trip "+c.Ride)
	case slug == "" && c.Kind == callerToken && c.Ride != "":
		slug = c.Ride
	case slug == "" && c.Kind == callerUser && mine != nil:
		slug = mine()
	case slug == "":
		slug = a.activeSlug()
	}
	if c.Kind == callerUser && !a.changeMayView(c, slug) {
		log.Printf("refused: %s, %s is not assigned to that ride", where, c.Name)
		return nil, changeRefusal(http.StatusForbidden, "not your ride: an admin has not assigned you to it")
	}
	if !validSlug(slug) {
		return nil, changeRefusal(http.StatusBadRequest, "trip is not a trip slug")
	}
	if _, err := a.store.Ride(slug); err != nil {
		return nil, changeRefusal(http.StatusNotFound, "no trip "+strconv.Quote(slug))
	}
	canon, _ := json.Marshal(args)
	return &changeCall{Caller: c, Ride: slug, Args: args, Canon: canon}, nil
}

// changeFailure answers an op's error: its own status, or a 500.
func changeFailure(err error) *changeOutcome {
	var oe *opError
	if errors.As(err, &oe) {
		return changeRefusal(oe.Status, oe.Msg)
	}
	log.Printf("change api: %v", err)
	return changeRefusal(http.StatusInternalServerError, "the op failed")
}

// changeFail writes an op's error to a route.
func changeFail(w http.ResponseWriter, err error) {
	o := changeFailure(err)
	writeJSON(w, o.Status, o.Body)
}

func (a *App) changePlanRoute(w http.ResponseWriter, r *http.Request) {
	op, call, _, ok := a.changeRequest(w, r, false)
	if !ok {
		return
	}
	o := a.changePlan(op, call)
	writeJSON(w, o.Status, o.Body)
}

// changePlan plans op for call and keeps its audit row. It writes nothing else.
func (a *App) changePlan(op *changeOp, call *changeCall) changeOutcome {
	p, err := op.plan(a, call)
	if err != nil {
		return *changeFailure(err)
	}
	hash := planHash(op.Name, call.Canon, p.fingerprint)
	outcome := "planned"
	if len(p.Refusals) > 0 {
		outcome = "planned, refused: " + strings.Join(p.Refusals, "; ")
	}
	id, _ := a.store.changeAuditAdd(changeAuditRow{Caller: call.Caller.Name, CallerKind: call.Caller.Kind, Op: op.Name,
		Phase: "plan", Ride: call.Ride, Args: auditArgs(op, call.Canon), PlanHash: hash, Outcome: outcome, Summary: p.Summary})
	return changeOutcome{Status: http.StatusOK, Body: map[string]any{"op": op.Name, "trip": call.Ride, "writes": op.Writes,
		"plan_hash": hash, "summary": p.Summary, "before": p.Before, "after": p.After, "refusals": p.Refusals, "audit_id": id}}
}

func (a *App) changeApplyRoute(w http.ResponseWriter, r *http.Request) {
	op, call, given, ok := a.changeRequest(w, r, true)
	if !ok {
		return
	}
	o := a.changeApply(op, call, given)
	writeJSON(w, o.Status, o.Body)
}

// changeApply applies op for call when given is the hash of a plan made now:
// it plans again, refuses a stale or refused plan, keeps a snapshot, writes,
// and keeps the audit row. Applies run one at a time.
func (a *App) changeApply(op *changeOp, call *changeCall, given string) changeOutcome {
	if given == "" {
		return *changeRefusal(http.StatusBadRequest, "plan_hash is required: plan the op first and apply it with the hash the plan answered")
	}
	a.changeMu.Lock()
	defer a.changeMu.Unlock()
	p, err := op.plan(a, call)
	if err != nil {
		return *changeFailure(err)
	}
	hash := planHash(op.Name, call.Canon, p.fingerprint)
	row := changeAuditRow{Caller: call.Caller.Name, CallerKind: call.Caller.Kind, Op: op.Name, Phase: "apply", Ride: call.Ride,
		Args: auditArgs(op, call.Canon), PlanHash: given, Summary: p.Summary}
	if hash != given {
		row.Outcome = "stale"
		_, _ = a.store.changeAuditAdd(row)
		return *changeRefusal(http.StatusConflict, "stale: plan again. The trip changed since that plan, or the arguments differ from it")
	}
	if len(p.Refusals) > 0 {
		row.Outcome = "refused: " + strings.Join(p.Refusals, "; ")
		_, _ = a.store.changeAuditAdd(row)
		return changeOutcome{Status: http.StatusConflict, Body: map[string]any{"error": "refused: the plan says why", "refusals": p.Refusals}}
	}
	snap, err := a.changeSnapshot(op, call, hash, p.touches, p.ideas...)
	if err != nil {
		log.Printf("change api: snapshot of %s on %s: %v", op.Name, call.Ride, err)
		return *changeRefusal(http.StatusInternalServerError, "could not keep a snapshot, so nothing was written")
	}
	row.SnapshotID = &snap
	if err := op.apply(a, call, p); err != nil {
		row.Outcome = "failed"
		_, _ = a.store.changeAuditAdd(row)
		log.Printf("change api: apply %s on %s: %v", op.Name, call.Ride, err)
		return *changeRefusal(http.StatusInternalServerError, "the apply failed; snapshot "+strconv.FormatInt(snap, 10)+" holds what was there")
	}
	after, _ := a.changeRows(call.Ride, p.touches, p.ideas...)
	_ = a.store.changeSnapshotAfter(snap, after)
	row.Outcome = "applied"
	id, _ := a.store.changeAuditAdd(row)
	log.Printf("change api: %s applied %s on %s (audit %d, snapshot %d)", call.Caller.Name, op.Name, call.Ride, id, snap)
	return changeOutcome{Status: http.StatusOK, Body: map[string]any{"status": "applied", "op": op.Name, "trip": call.Ride,
		"summary": p.Summary, "after": p.After, "audit_id": id, "snapshot_id": snap}}
}

// auditArgs is the arguments as the audit keeps them: a private argument is
// named and never shown.
func auditArgs(op *changeOp, canon []byte) string {
	var m map[string]any
	if json.Unmarshal(canon, &m) != nil {
		return "{}"
	}
	for _, a := range op.Args {
		if _, ok := m[a.Name]; ok && a.Private {
			m[a.Name] = "(private)"
		}
	}
	raw, _ := json.Marshal(m)
	return string(raw)
}

// --- the snapshot ----------------------------------------------------------------

// changeRowsView is what a snapshot keeps: the stops an apply touches, as the
// store holds them, and whether the trip was opened.
type changeRowsView struct {
	Stops  []Checkpoint `json:"stops"`
	Opened string       `json:"opened"`
	// Ideas are the planner's idea rows an apply touches (planner.go).
	Ideas []ideaRow `json:"ideas,omitempty"`
}

func (a *App) changeRows(slug string, ids []int64, ideas ...int64) (changeRowsView, error) {
	v := changeRowsView{Stops: []Checkpoint{}}
	for _, id := range ideas {
		if row, err := a.store.idea(id); err == nil {
			v.Ideas = append(v.Ideas, row)
		}
	}
	for _, id := range ids {
		cp, err := a.store.Checkpoint(id)
		if err != nil {
			return v, err
		}
		v.Stops = append(v.Stops, *cp)
	}
	v.Opened, _ = a.store.Meta(metaOpenedKey(slug))
	return v, nil
}

// changeSnapshot keeps the rows an apply touches before it writes, and the
// trip document under $DATA_DIR/change/<id>/ when the op rewrites it.
func (a *App) changeSnapshot(op *changeOp, call *changeCall, hash string, touches []int64, ideas ...int64) (int64, error) {
	before, err := a.changeRows(call.Ride, touches, ideas...)
	if err != nil {
		return 0, err
	}
	id, err := a.store.changeSnapshotAdd(call.Ride, op.Name, hash, before)
	if err != nil {
		return 0, err
	}
	if op.TouchesFile {
		raw, err := readTrip(a.dataDir, call.Ride)
		if err != nil {
			return 0, err
		}
		if raw != nil {
			dir := filepath.Join(a.dataDir, "change", strconv.FormatInt(id, 10))
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return 0, err
			}
			p := filepath.Join(dir, call.Ride+".geojson")
			if err := os.WriteFile(p, raw, 0o600); err != nil {
				return 0, err
			}
			if _, err := a.store.db.Exec(`UPDATE change_snapshots SET trip_file=? WHERE id=?`,
				filepath.Join("change", strconv.FormatInt(id, 10), call.Ride+".geojson"), id); err != nil {
				return 0, err
			}
		}
	}
	return id, nil
}

// --- the store ---------------------------------------------------------------

type changeAuditRow struct {
	ID         int64  `json:"id"`
	At         string `json:"at"`
	Caller     string `json:"caller"`
	CallerKind string `json:"caller_kind"`
	Op         string `json:"op"`
	Phase      string `json:"phase"`
	Ride       string `json:"trip"`
	Args       string `json:"-"`
	PlanHash   string `json:"plan_hash"`
	Outcome    string `json:"outcome"`
	Summary    string `json:"summary"`
	SnapshotID *int64 `json:"snapshot_id,omitempty"`
	// ArgsJSON is Args for the answer, as JSON rather than a string.
	ArgsJSON json.RawMessage `json:"args"`
}

func (s *Store) changeAuditAdd(row changeAuditRow) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO change_audit (at,caller,caller_kind,op,phase,ride_slug,args,plan_hash,outcome,summary,snapshot_id)
	  VALUES (?,?,?,?,?,?,?,?,?,?,?)`, utcString(time.Now()), row.Caller, row.CallerKind, row.Op, row.Phase, row.Ride,
		firstOf(row.Args, "{}"), row.PlanHash, row.Outcome, row.Summary, row.SnapshotID)
	if err != nil {
		log.Printf("change api: audit row not written: %v", err)
		return 0, err
	}
	return res.LastInsertId()
}

const changeAuditCols = `id,at,caller,caller_kind,op,phase,ride_slug,args,plan_hash,outcome,summary,snapshot_id`

func scanChangeAudit(sc interface{ Scan(...any) error }) (changeAuditRow, error) {
	var r changeAuditRow
	var snap sql.NullInt64
	err := sc.Scan(&r.ID, &r.At, &r.Caller, &r.CallerKind, &r.Op, &r.Phase, &r.Ride, &r.Args, &r.PlanHash, &r.Outcome, &r.Summary, &snap)
	if snap.Valid {
		v := snap.Int64
		r.SnapshotID = &v
	}
	r.ArgsJSON = json.RawMessage(firstOf(r.Args, "{}"))
	return r, err
}

// changeAudit is every audit row, newest first.
func (s *Store) changeAudit() ([]changeAuditRow, error) {
	rows, err := s.db.Query(`SELECT ` + changeAuditCols + ` FROM change_audit ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []changeAuditRow
	for rows.Next() {
		r, err := scanChangeAudit(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) changeAuditRow(id int64) (changeAuditRow, error) {
	return scanChangeAudit(s.db.QueryRow(`SELECT `+changeAuditCols+` FROM change_audit WHERE id=?`, id))
}

func (s *Store) changeSnapshotAdd(ride, op, hash string, before changeRowsView) (int64, error) {
	raw, err := json.Marshal(before)
	if err != nil {
		return 0, err
	}
	res, err := s.db.Exec(`INSERT INTO change_snapshots (at,ride_slug,op,plan_hash,before) VALUES (?,?,?,?,?)`,
		utcString(time.Now()), ride, op, hash, string(raw))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) changeSnapshotAfter(id int64, after changeRowsView) error {
	raw, err := json.Marshal(after)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE change_snapshots SET after=? WHERE id=?`, string(raw), id)
	return err
}

// changeSnapshotView is one snapshot as GET /audit/{id} answers it.
type changeSnapshotView struct {
	ID       int64           `json:"id"`
	At       string          `json:"at"`
	Before   json.RawMessage `json:"before"`
	After    json.RawMessage `json:"after,omitempty"`
	TripFile string          `json:"trip_file,omitempty"`
}

func (s *Store) changeSnapshotGet(id int64) (changeSnapshotView, error) {
	var v changeSnapshotView
	var before, after string
	err := s.db.QueryRow(`SELECT id,at,before,after,trip_file FROM change_snapshots WHERE id=?`, id).
		Scan(&v.ID, &v.At, &before, &after, &v.TripFile)
	v.Before = json.RawMessage(firstOf(before, "null"))
	if after != "" {
		v.After = json.RawMessage(after)
	}
	return v, err
}

// --- the audit routes ----------------------------------------------------------

func (a *App) changeAuditList(w http.ResponseWriter, r *http.Request) {
	c, ok := a.changeCallerOf(w, r)
	if !ok {
		return
	}
	o := a.changeAuditFor(c, "")
	writeJSON(w, o.Status, o.Body)
}

// changeAuditFor is every audit row caller c may see, newest first, on trip
// when trip is not "".
func (a *App) changeAuditFor(c changeCaller, trip string) changeOutcome {
	rows, err := a.store.changeAudit()
	if err != nil {
		return *changeRefusal(http.StatusInternalServerError, "could not read the audit")
	}
	out := []changeAuditRow{}
	for _, row := range rows {
		if a.changeMayView(c, row.Ride) && (trip == "" || row.Ride == trip) {
			out = append(out, row)
		}
		if len(out) == changeAuditLimit {
			break
		}
	}
	return changeOutcome{Status: http.StatusOK, Body: map[string]any{"audit": out}}
}

func (a *App) changeAuditOne(w http.ResponseWriter, r *http.Request) {
	c, ok := a.changeCallerOf(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		changeRefuse(w, http.StatusNotFound, "no such audit row")
		return
	}
	o := a.changeAuditRowFor(c, id)
	writeJSON(w, o.Status, o.Body)
}

// changeAuditRowFor is audit row id with its snapshot, when caller c may see it.
func (a *App) changeAuditRowFor(c changeCaller, id int64) changeOutcome {
	row, err := a.store.changeAuditRow(id)
	if err != nil || !a.changeMayView(c, row.Ride) {
		return *changeRefusal(http.StatusNotFound, "no such audit row")
	}
	out := map[string]any{"audit": row}
	if row.SnapshotID != nil {
		if snap, err := a.store.changeSnapshotGet(*row.SnapshotID); err == nil {
			out["snapshot"] = snap
		} else {
			out["snapshot_error"] = fmt.Sprintf("snapshot %d could not be read", *row.SnapshotID)
		}
	}
	return changeOutcome{Status: http.StatusOK, Body: out}
}
