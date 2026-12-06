package main

// Client tokens (spec-roadtrip-client-tokens-each-client-forges-its-own-token-
// an-admin-registers-its-hash-and-the-server-accepts-many-tokens-each-named-
// scoped-and-revocable). A client forges its own secret and gives the server
// only sha256(secret); an admin registers that hash on /driver/tokens. The
// store is $DATA_DIR/tokens.json beside users.json. The server never holds,
// logs or renders a secret.

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const tokensFile = "tokens.json"

const (
	tokenDefaultDays = 30
	tokenMaxDays     = 90
	// tokenUseEvery is how often a token's last use is written: at most once
	// a minute per token, so a busy client does not rewrite the file per call.
	tokenUseEvery = time.Minute
)

// A client token's scope. backup opens the backup routes and nothing else.
// read and change open the change API (change_handlers.go) and /mcp (mcp.go)
// and nothing else:
// read plans the ops that write nothing (trip.read) and reads the audit,
// change also plans and applies every op. No scope is every route the push
// token opens, and never the change API or /mcp, which name their caller.
const (
	tokenScopeBackup = "backup"
	tokenScopeRead   = "read"
	tokenScopeChange = "change"
)

// validTokenScope is the set register accepts: none, or one named above.
func validTokenScope(s string) bool {
	switch s {
	case "", tokenScopeBackup, tokenScopeRead, tokenScopeChange:
		return true
	}
	return false
}

var (
	tokenHashRE  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	tokenLabelRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,47}$`)
)

// ClientToken is one registered client. Hash is sha256 of the secret as 64
// lowercase hex characters; the secret itself is never here.
type ClientToken struct {
	Label      string     `json:"label"`
	Hash       string     `json:"hash"`
	Ride       string     `json:"ride,omitempty"`
	Scope      string     `json:"scope,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	CreatedBy  string     `json:"created_by"`
	ExpiresAt  time.Time  `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// State is active, revoked or expired at now.
func (t ClientToken) State(now time.Time) string {
	switch {
	case t.RevokedAt != nil:
		return "revoked"
	case !now.Before(t.ExpiresAt):
		return "expired"
	}
	return "active"
}

// isBackupPath reports whether p is one of the backup routes.
func isBackupPath(p string) bool { return strings.HasPrefix(path.Clean("/"+p), "/driver/backup/") }

// isChangePath reports whether p is one of the change API's routes.
func isChangePath(p string) bool {
	return strings.HasPrefix(path.Clean("/"+p)+"/", changeAPIPrefix+"/")
}

// admits reports whether the token may be used on a request for reqPath. An
// unscoped token is every route the push token opens except the change API
// and /mcp; a read or change token is the change API and /mcp (mcp.go) and
// nothing else.
func (t ClientToken) admits(reqPath string) bool {
	switch t.Scope {
	case "":
		return !isChangePath(reqPath) && !isMCPPath(reqPath)
	case tokenScopeBackup:
		return isBackupPath(reqPath)
	case tokenScopeRead, tokenScopeChange:
		return isChangePath(reqPath) || isMCPPath(reqPath)
	}
	return false
}

// tokenHash is the hash a client registers for secret.
func tokenHash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// tokenStore has the same discipline as userStore: an atomic write, and a
// re-read when another process changed the file.
type tokenStore struct {
	mu     sync.RWMutex
	path   string // "" = memory only (tests)
	tokens []ClientToken
	now    func() time.Time

	seenMod  time.Time
	seenSize int64
	seenOK   bool
	warned   bool
}

func newTokenStore(path string) *tokenStore {
	return &tokenStore{path: path, now: time.Now}
}

func (s *tokenStore) loadLocked() error {
	fi, statErr := os.Stat(s.path)
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	if statErr == nil {
		s.seenMod, s.seenSize, s.seenOK = fi.ModTime(), fi.Size(), true
	}
	var doc struct {
		Tokens []ClientToken `json:"tokens"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("%s: %w", s.path, err)
	}
	s.tokens = doc.Tokens
	s.warned = false
	return nil
}

func (s *tokenStore) changedLocked() bool {
	if s.path == "" {
		return false
	}
	fi, err := os.Stat(s.path)
	if err != nil {
		return false
	}
	return !s.seenOK || !fi.ModTime().Equal(s.seenMod) || fi.Size() != s.seenSize
}

// refresh re-reads tokens.json when something else changed it. A bad file
// keeps the last good set and is logged once.
func (s *tokenStore) refresh() {
	s.mu.RLock()
	changed := s.changedLocked()
	s.mu.RUnlock()
	if !changed {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.changedLocked() {
		return
	}
	if err := s.loadLocked(); err != nil {
		if !s.warned {
			log.Printf("tokens: keeping the last good set, cannot reload: %v", err)
			s.warned = true
		}
		if fi, e := os.Stat(s.path); e == nil {
			s.seenMod, s.seenSize, s.seenOK = fi.ModTime(), fi.Size(), true
		}
	}
}

func (s *tokenStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	list := append([]ClientToken(nil), s.tokens...)
	sort.Slice(list, func(i, j int) bool { return list[i].Label < list[j].Label })
	raw, err := json.MarshalIndent(map[string]any{"tokens": list}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return err
	}
	if fi, err := os.Stat(s.path); err == nil {
		s.seenMod, s.seenSize, s.seenOK = fi.ModTime(), fi.Size(), true
	}
	return nil
}

// load opens the file at dir; no file is no tokens.
func (s *tokenStore) load(dir string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.path = filepath.Join(dir, tokensFile)
	if err := s.loadLocked(); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// list is every token, by label.
func (s *tokenStore) list() []ClientToken {
	s.refresh()
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := append([]ClientToken(nil), s.tokens...)
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

// register adds a token. The label and the hash are each unique for good: a
// revoked token's label or hash is never taken again, so revoking is final.
func (s *tokenStore) register(label, hash, ride, scope, by string, days int) error {
	switch {
	case !validTokenScope(scope):
		return errors.New("scope: none, backup, read or change")
	case scope == tokenScopeBackup && ride != "":
		return errors.New("a backup token cannot be bound to a trip")
	case !tokenLabelRE.MatchString(label):
		return errors.New("label: 1 to 48 of a-z, 0-9, dot, dash or underscore, starting with a letter or digit")
	case !tokenHashRE.MatchString(hash):
		return errors.New("hash: exactly 64 lowercase hex characters, the sha256 of the client's secret")
	case days < 1 || days > tokenMaxDays:
		return fmt.Errorf("days: 1 to %d", tokenMaxDays)
	}
	s.refresh() // never save over an outside change
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tokens {
		if t.Label == label {
			return errors.New("that label is taken")
		}
		if t.Hash == hash {
			return errors.New("that hash is already registered")
		}
	}
	now := s.now().UTC()
	s.tokens = append(s.tokens, ClientToken{Label: label, Hash: hash, Ride: ride, Scope: scope, CreatedAt: now, CreatedBy: by,
		ExpiresAt: now.Add(time.Duration(days) * 24 * time.Hour)})
	return s.saveLocked()
}

var errNoToken = errors.New("no such token")

// revoke stamps revoked_at; revoking a revoked token changes nothing.
func (s *tokenStore) revoke(label string) error {
	s.refresh()
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, t := range s.tokens {
		if t.Label != label {
			continue
		}
		if t.RevokedAt != nil {
			return nil
		}
		now := s.now().UTC()
		s.tokens[i].RevokedAt = &now
		return s.saveLocked()
	}
	return errNoToken
}

// match returns the active token whose hash is sha256(secret) and whose scope
// admits reqPath, and stamps its use at most once a minute.
func (s *tokenStore) match(secret, reqPath string) (ClientToken, bool) {
	s.refresh()
	h := []byte(tokenHash(secret))
	now := s.now()
	s.mu.RLock()
	idx := -1
	for i, t := range s.tokens {
		if subtle.ConstantTimeCompare(h, []byte(t.Hash)) == 1 {
			idx = i
		}
	}
	if idx < 0 || s.tokens[idx].State(now) != "active" || !s.tokens[idx].admits(reqPath) {
		s.mu.RUnlock()
		return ClientToken{}, false
	}
	t := s.tokens[idx]
	stale := t.LastUsedAt == nil || now.Sub(*t.LastUsedAt) >= tokenUseEvery
	s.mu.RUnlock()
	if stale {
		s.mu.Lock()
		for i := range s.tokens {
			if s.tokens[i].Label == t.Label {
				u := now.UTC()
				s.tokens[i].LastUsedAt = &u
				t.LastUsedAt = &u
				if err := s.saveLocked(); err != nil {
					log.Printf("tokens: could not record a use of %s: %v", t.Label, err)
				}
			}
		}
		s.mu.Unlock()
	}
	return t, true
}

// requestNote is what the request log line says about who sent a request:
// the client's label, or that a bearer token was refused. Never a token and
// never its hash.
type requestNote struct {
	mu      sync.Mutex
	client  string
	refused bool
}

type requestNoteKey struct{}

func withRequestNote(r *http.Request) (*http.Request, *requestNote) {
	n := &requestNote{}
	return r.WithContext(context.WithValue(r.Context(), requestNoteKey{}, n)), n
}

func noteOf(r *http.Request) *requestNote {
	n, _ := r.Context().Value(requestNoteKey{}).(*requestNote)
	return n
}

// suffix is what the request log line adds: "" when there is nothing to say.
func (n *requestNote) suffix() string {
	if n == nil {
		return ""
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	switch {
	case n.client != "":
		return " client=" + n.client
	case n.refused:
		return " token=refused"
	}
	return ""
}

// bearerValue is the value of `Authorization: Bearer <value>`, if any.
func bearerValue(r *http.Request) (string, bool) {
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	if len(h) <= len(prefix) || !strings.EqualFold(h[:len(prefix)], prefix) {
		return "", false
	}
	got := strings.TrimSpace(h[len(prefix):])
	return got, got != ""
}

// clientToken is the registered, active client token this request carries,
// when its scope admits the request's path. A backup token anywhere else is
// the same as a token nobody registered.
func (a *Auth) clientToken(r *http.Request) (ClientToken, bool) {
	got, ok := bearerValue(r)
	if !ok {
		return ClientToken{}, false
	}
	t, ok := a.tokens.match(got, r.URL.Path)
	if ok {
		if n := noteOf(r); n != nil {
			n.mu.Lock()
			n.client = t.Label
			n.mu.Unlock()
		}
	}
	return t, ok
}

// LoadTokens opens $DATA_DIR/tokens.json. No file is no client tokens.
func (a *Auth) LoadTokens(dataDir string) error { return a.tokens.load(dataDir) }
