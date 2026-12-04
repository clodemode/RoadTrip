package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Every secret here is invented at run time; nothing real is in this file.

func TestTokenStoreWritesAtomicallyAndPrivately(t *testing.T) {
	dir := t.TempDir()
	s := newTokenStore("")
	if err := s.load(dir); err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("ab", 32)
	if err := s.register("laptop-a", tokenHash(secret), "", "", "kris", 30); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, tokensFile))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("tokens.json: %v %v", fi, err)
	}
	if _, err := os.Stat(filepath.Join(dir, tokensFile+".tmp")); !os.IsNotExist(err) {
		t.Fatalf("the temporary file was left behind: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, tokensFile))
	if strings.Contains(string(raw), secret) {
		t.Fatal("tokens.json holds the secret")
	}
}

func TestTokenStoreRereadsAChangedFile(t *testing.T) {
	dir := t.TempDir()
	a, b := newTokenStore(""), newTokenStore("")
	if err := a.load(dir); err != nil {
		t.Fatal(err)
	}
	if err := b.load(dir); err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("cd", 32)
	if err := a.register("laptop-a", tokenHash(secret), "", "", "kris", 30); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.match(secret, "/driver"); !ok {
		t.Fatal("the second store did not pick up the token the first registered")
	}
	if err := a.revoke("laptop-a"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if _, ok := b.match(secret, "/driver"); ok {
		t.Fatal("the second store still accepts a token the first revoked")
	}
}

func TestTokenUseIsStampedAtMostOnceAMinute(t *testing.T) {
	s := newTokenStore("")
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return at }
	secret := strings.Repeat("ef", 32)
	if err := s.register("laptop-a", tokenHash(secret), "", "", "kris", 30); err != nil {
		t.Fatal(err)
	}
	s.match(secret, "/driver")
	first := *s.list()[0].LastUsedAt
	at = at.Add(30 * time.Second)
	s.match(secret, "/driver")
	if got := *s.list()[0].LastUsedAt; !got.Equal(first) {
		t.Fatalf("a use 30 s later was stamped: %v", got)
	}
	at = at.Add(31 * time.Second)
	s.match(secret, "/driver")
	if got := *s.list()[0].LastUsedAt; !got.Equal(at) {
		t.Fatalf("a use a minute later was not stamped: %v", got)
	}
}

func TestRevokedLabelAndHashAreNeverTakenAgain(t *testing.T) {
	s := newTokenStore("")
	h := tokenHash(strings.Repeat("01", 32))
	if err := s.register("laptop-a", h, "", "", "kris", 30); err != nil {
		t.Fatal(err)
	}
	if err := s.revoke("laptop-a"); err != nil {
		t.Fatal(err)
	}
	if err := s.register("laptop-b", h, "", "", "kris", 30); err == nil {
		t.Fatal("a revoked hash was registered again")
	}
	if err := s.register("laptop-a", tokenHash(strings.Repeat("02", 32)), "", "", "kris", 30); err == nil {
		t.Fatal("a revoked label was registered again")
	}
	if err := s.revoke("nobody"); err != errNoToken {
		t.Fatalf("revoking nothing: %v", err)
	}
}

// A client token works with PUSH_TOKEN unset, and the request log names its
// label; an unknown bearer is noted as refused and named by neither value nor
// hash.
func TestClientTokenWithoutPushTokenAndTheLogLine(t *testing.T) {
	app := tokenApp(t, "")
	secret := strings.Repeat("9a", 32)
	if err := app.auth.tokens.register("laptop-a", tokenHash(secret), "", "", "kris", 30); err != nil {
		t.Fatal(err)
	}
	buf := captureLog(t)
	if w := bearer(t, app, "GET", "/driver/rides.json", secret); w.Code != http.StatusOK {
		t.Fatalf("a client token with PUSH_TOKEN unset answered %d", w.Code)
	}
	if !strings.Contains(buf.String(), "GET /driver/rides.json 200") || !strings.Contains(buf.String(), "client=laptop-a") {
		t.Fatalf("the log line is %q", buf.String())
	}
	buf.Reset()
	other := strings.Repeat("7b", 32)
	if w := bearer(t, app, "GET", "/driver/rides.json", other); w.Code != http.StatusFound {
		t.Fatalf("an unknown token answered %d", w.Code)
	}
	out := buf.String()
	if !strings.Contains(out, "token=refused") || strings.Contains(out, other) || strings.Contains(out, tokenHash(other)) {
		t.Fatalf("the refusal line is %q", out)
	}
}

// A client token is never an admin, whatever route asks.
func TestClientTokenIsNeverAnAdmin(t *testing.T) {
	app := tokenApp(t, testToken)
	secret := strings.Repeat("5c", 32)
	if err := app.auth.tokens.register("laptop-a", tokenHash(secret), "", "", "kris", 30); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	if !app.auth.pushAuthed(req) || app.auth.IsAdmin(req) {
		t.Fatalf("pushAuthed %v, IsAdmin %v", app.auth.pushAuthed(req), app.auth.IsAdmin(req))
	}
}
