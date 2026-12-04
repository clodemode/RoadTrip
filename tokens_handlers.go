package main

import (
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The client tokens page, /driver/tokens: an admin session only (requireAdmin
// refuses a driver, the fixed push token and every client token). It lists
// each token by label and never shows or accepts a secret: a client forges its
// own secret and an admin pastes only its sha256 here.

type tokenRow struct {
	Label, Ride, Scope, Created, Expires, LastUsed, State string
}

func (a *App) tokensView(w http.ResponseWriter, r *http.Request, status int, extra map[string]any) {
	now := a.auth.tokens.now()
	stamp := func(t time.Time) string { return t.UTC().Format("2006-01-02 15:04 UTC") }
	var rows []tokenRow
	for _, t := range a.auth.tokens.list() {
		row := tokenRow{Label: t.Label, Ride: t.Ride, Scope: "every keeper route", Created: stamp(t.CreatedAt) + " by " + t.CreatedBy,
			Expires: stamp(t.ExpiresAt), LastUsed: "never", State: t.State(now)}
		if t.Scope != "" {
			row.Scope = t.Scope
		}
		if t.LastUsedAt != nil {
			row.LastUsed = stamp(*t.LastUsedAt)
		}
		rows = append(rows, row)
	}
	var rides []RideCensus
	if rs, err := a.store.Rides(); err == nil {
		rides = rs
	}
	data := map[string]any{"Title": "Client tokens", "Tokens": rows, "Rides": rides,
		"DefaultDays": tokenDefaultDays, "MaxDays": tokenMaxDays}
	for k, v := range extra {
		data[k] = v
	}
	w.WriteHeader(status)
	a.render(w, r, "tokens.html", data)
}

func (a *App) tokensPage(w http.ResponseWriter, r *http.Request) {
	a.tokensView(w, r, http.StatusOK, nil)
}

// tokensRegister is POST /driver/tokens: label, hash (sha256 of the client's
// secret, 64 lowercase hex), an optional ride that must exist, and days until
// it expires (default 30, at most 90). A bad registration is a 400 and stores
// nothing.
func (a *App) tokensRegister(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	refuse := func(msg string) { a.tokensView(w, r, http.StatusBadRequest, map[string]any{"Error": msg}) }
	label := strings.TrimSpace(r.PostFormValue("label"))
	hash := strings.TrimSpace(r.PostFormValue("hash"))
	ride := strings.TrimSpace(r.PostFormValue("ride"))
	scope := strings.TrimSpace(r.PostFormValue("scope"))
	days := tokenDefaultDays
	if v := strings.TrimSpace(r.PostFormValue("days")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			refuse("Days must be a whole number.")
			return
		}
		days = n
	}
	if scope == tokenScopeBackup && ride != "" {
		refuse("A backup token cannot be bound to a trip.")
		return
	}
	if ride != "" {
		if _, err := a.store.Ride(ride); err != nil {
			refuse("No ride " + ride + " in the database.")
			return
		}
	}
	u, _ := a.auth.sessionUser(r)
	if err := a.auth.tokens.register(label, hash, ride, scope, u.Name, days); err != nil {
		refuse(err.Error())
		return
	}
	bound := "unbound"
	if ride != "" {
		bound = "bound to " + ride
	}
	if scope != "" {
		bound += ", scope " + scope
	}
	log.Printf("client token registered: %s (%s, %d days) by %s", label, bound, days, u.Name)
	http.Redirect(w, r, "/driver/tokens", http.StatusFound)
}

// tokensRevoke is POST /driver/tokens/{label}/revoke. Revoking is final: the
// label and the hash are never registered again.
func (a *App) tokensRevoke(w http.ResponseWriter, r *http.Request) {
	label := r.PathValue("label")
	if err := a.auth.tokens.revoke(label); err != nil {
		if err == errNoToken {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "could not revoke", http.StatusInternalServerError)
		return
	}
	u, _ := a.auth.sessionUser(r)
	log.Printf("client token revoked: %s by %s", label, u.Name)
	http.Redirect(w, r, "/driver/tokens", http.StatusFound)
}
