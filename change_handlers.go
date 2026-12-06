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
	user  User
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
			return changeCaller{Kind: callerToken, Name: t.Label, Scope: t.Scope, Ride: t.Ride}, true
		}
		log.Printf("refused: %s %s, the change API takes a client token with scope read or change", r.Method, r.URL.Path)
		changeRefuse(w, http.StatusForbidden, "the change API takes a client token with scope read or change, or a signed-in session")
		return changeCaller{}, false
	}
	if u, ok := a.auth.sessionUser(r); ok {
		return changeCaller{Kind: callerUser, Name: u.Name, Scope: tokenScopeChange, user: u}, true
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

// changeRequest reads the op, the caller and the body, checks the caller may
// run the op on its trip, and builds the call. It answers any refusal itself.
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
	if apply && !op.Writes {
		changeRefuse(w, http.StatusBadRequest, op.Name+" writes nothing: plan it, there is nothing to apply")
		return nil, nil, "", false
	}
	if op.Writes && c.Scope != tokenScopeChange {
		log.Printf("refused: %s %s, client %s has scope %s", r.Method, r.URL.Path, c.Name, c.Scope)
		changeRefuse(w, http.StatusForbidden, "a "+c.Scope+" token plans and applies no op that writes")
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
	args, err := op.parse(body.Args)
	if err != nil {
		changeFail(w, err)
		return nil, nil, "", false
	}
	slug := strings.TrimSpace(tripOfArgs(args))
	switch {
	case c.Kind == callerToken && c.Ride != "" && slug != "" && slug != c.Ride:
		log.Printf("refused: %s %s, client %s is bound to another trip", r.Method, r.URL.Path, c.Name)
		changeRefuse(w, http.StatusForbidden, "this token is bound to trip "+c.Ride)
		return nil, nil, "", false
	case slug == "" && c.Kind == callerToken && c.Ride != "":
		slug = c.Ride
	case slug == "" && c.Kind == callerUser:
		slug = a.myRide(r)
	case slug == "":
		slug = a.activeSlug()
	}
	if c.Kind == callerUser && !a.changeMayView(c, slug) {
		log.Printf("refused: %s %s, %s is not assigned to that ride", r.Method, r.URL.Path, c.Name)
		changeRefuse(w, http.StatusForbidden, "not your ride: an admin has not assigned you to it")
		return nil, nil, "", false
	}
	if !validSlug(slug) {
		changeRefuse(w, http.StatusBadRequest, "trip is not a trip slug")
		return nil, nil, "", false
	}
	if _, err := a.store.Ride(slug); err != nil {
		changeRefuse(w, http.StatusNotFound, "no trip "+strconv.Quote(slug))
		return nil, nil, "", false
	}
	canon, _ := json.Marshal(args)
	return op, &changeCall{Caller: c, Ride: slug, Args: args, Canon: canon}, strings.TrimSpace(body.PlanHash), true
}

// changeFail answers an op's error: its own status, or a 500.
func changeFail(w http.ResponseWriter, err error) {
	var oe *opError
	if errors.As(err, &oe) {
		changeRefuse(w, oe.Status, oe.Msg)
		return
	}
	log.Printf("change api: %v", err)
	changeRefuse(w, http.StatusInternalServerError, "the op failed")
}

func (a *App) changePlanRoute(w http.ResponseWriter, r *http.Request) {
	op, call, _, ok := a.changeRequest(w, r, false)
	if !ok {
		return
	}
	p, err := op.plan(a, call)
	if err != nil {
		changeFail(w, err)
		return
	}
	hash := planHash(op.Name, call.Canon, p.fingerprint)
	outcome := "planned"
	if len(p.Refusals) > 0 {
		outcome = "planned, refused: " + strings.Join(p.Refusals, "; ")
	}
	id, _ := a.store.changeAuditAdd(changeAuditRow{Caller: call.Caller.Name, CallerKind: call.Caller.Kind, Op: op.Name,
		Phase: "plan", Ride: call.Ride, Args: auditArgs(op, call.Canon), PlanHash: hash, Outcome: outcome, Summary: p.Summary})
	writeJSON(w, http.StatusOK, map[string]any{"op": op.Name, "trip": call.Ride, "writes": op.Writes, "plan_hash": hash,
		"summary": p.Summary, "before": p.Before, "after": p.After, "refusals": p.Refusals, "audit_id": id})
}

func (a *App) changeApplyRoute(w http.ResponseWriter, r *http.Request) {
	a.changeMu.Lock()
	defer a.changeMu.Unlock()
	op, call, given, ok := a.changeRequest(w, r, true)
	if !ok {
		return
	}
	if given == "" {
		changeRefuse(w, http.StatusBadRequest, "plan_hash is required: plan the op first and apply it with the hash the plan answered")
		return
	}
	p, err := op.plan(a, call)
	if err != nil {
		changeFail(w, err)
		return
	}
	hash := planHash(op.Name, call.Canon, p.fingerprint)
	row := changeAuditRow{Caller: call.Caller.Name, CallerKind: call.Caller.Kind, Op: op.Name, Phase: "apply", Ride: call.Ride,
		Args: auditArgs(op, call.Canon), PlanHash: given, Summary: p.Summary}
	if hash != given {
		row.Outcome = "stale"
		_, _ = a.store.changeAuditAdd(row)
		changeRefuse(w, http.StatusConflict, "stale: plan again. The trip changed since that plan, or the arguments differ from it")
		return
	}
	if len(p.Refusals) > 0 {
		row.Outcome = "refused: " + strings.Join(p.Refusals, "; ")
		_, _ = a.store.changeAuditAdd(row)
		writeJSON(w, http.StatusConflict, map[string]any{"error": "refused: the plan says why", "refusals": p.Refusals})
		return
	}
	snap, err := a.changeSnapshot(op, call, hash, p.touches)
	if err != nil {
		log.Printf("change api: snapshot of %s on %s: %v", op.Name, call.Ride, err)
		changeRefuse(w, http.StatusInternalServerError, "could not keep a snapshot, so nothing was written")
		return
	}
	row.SnapshotID = &snap
	if err := op.apply(a, call, p); err != nil {
		row.Outcome = "failed"
		_, _ = a.store.changeAuditAdd(row)
		log.Printf("change api: apply %s on %s: %v", op.Name, call.Ride, err)
		changeRefuse(w, http.StatusInternalServerError, "the apply failed; snapshot "+strconv.FormatInt(snap, 10)+" holds what was there")
		return
	}
	after, _ := a.changeRows(call.Ride, p.touches)
	_ = a.store.changeSnapshotAfter(snap, after)
	row.Outcome = "applied"
	id, _ := a.store.changeAuditAdd(row)
	log.Printf("change api: %s applied %s on %s (audit %d, snapshot %d)", call.Caller.Name, op.Name, call.Ride, id, snap)
	writeJSON(w, http.StatusOK, map[string]any{"status": "applied", "op": op.Name, "trip": call.Ride, "summary": p.Summary,
		"after": p.After, "audit_id": id, "snapshot_id": snap})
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
}

func (a *App) changeRows(slug string, ids []int64) (changeRowsView, error) {
	v := changeRowsView{Stops: []Checkpoint{}}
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
func (a *App) changeSnapshot(op *changeOp, call *changeCall, hash string, touches []int64) (int64, error) {
	before, err := a.changeRows(call.Ride, touches)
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
	rows, err := a.store.changeAudit()
	if err != nil {
		changeRefuse(w, http.StatusInternalServerError, "could not read the audit")
		return
	}
	out := []changeAuditRow{}
	for _, row := range rows {
		if a.changeMayView(c, row.Ride) {
			out = append(out, row)
		}
		if len(out) == changeAuditLimit {
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit": out})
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
	row, err := a.store.changeAuditRow(id)
	if err != nil || !a.changeMayView(c, row.Ride) {
		changeRefuse(w, http.StatusNotFound, "no such audit row")
		return
	}
	out := map[string]any{"audit": row}
	if row.SnapshotID != nil {
		if snap, err := a.store.changeSnapshotGet(*row.SnapshotID); err == nil {
			out["snapshot"] = snap
		} else {
			out["snapshot_error"] = fmt.Sprintf("snapshot %d could not be read", *row.SnapshotID)
		}
	}
	writeJSON(w, http.StatusOK, out)
}
