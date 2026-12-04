package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

// tokenWorld is client_tokens.feature's own state. It shares the audit world
// (audit_security_steps_test.go) for the app, the cookies and the last answer,
// so "the site answers", "ann sends ... to ..." and the trail point and
// visitor steps of concurrent_travellers.feature are bound once, there.
type tokenWorld struct {
	secrets  map[string]string // label -> secret, forged here, never real
	snapshot string            // the tokens as last registered, for "unchanged"
	oldPush  string            // the fixed push token before it was unset
	logBuf   *bytes.Buffer
	oldLog   func()
}

func forgeSecret(t *testing.T) string {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// invTripDoc is an invented one-leg trip document starting on start.
func invTripDoc(name, start string) []byte {
	slug := strings.ReplaceAll(strings.ToLower(name), " ", "-")
	line := [][]float64{{-101.0, 35.0}, {-101.0, 35.5}}
	stop := func(ord int, nm string, c []float64) map[string]any {
		return map[string]any{"type": "Feature", "geometry": map[string]any{"type": "Point", "coordinates": c},
			"properties": map[string]any{"kind": "checkpoint", "nav": "point", "leg": 1, "order": ord, "name": nm, "precision": "approx",
				"is_terminal": true, "tz": "America/Chicago"}}
	}
	doc, _ := json.Marshal(map[string]any{"type": "FeatureCollection", "name": name, "avg_mph": 60,
		"ride": map[string]any{"slug": slug, "name": name, "start_date": start, "mode": "CAR"},
		"features": []any{
			map[string]any{"type": "Feature", "geometry": map[string]any{"type": "LineString", "coordinates": line},
				"properties": map[string]any{"leg": 1, "day": 1, "slug": "d1-" + slug, "name": name + " day one", "est_miles": 35.0, "mode": "CAR", "kind": "PLANNED"}},
			stop(1, name+" Start", line[0]), stop(2, name+" End", line[1])}})
	return doc
}

func initClientTokenScenarios(t *testing.T, sc *godog.ScenarioContext, w *auditWorld) *tokenWorld {
	tw := &tokenWorld{}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*tw = tokenWorld{secrets: map[string]string{}}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		if tw.oldLog != nil {
			tw.oldLog()
		}
		return ctx, nil
	})
	slugOf := func(name string) string { return strings.ReplaceAll(strings.ToLower(name), " ", "-") }

	// tokensNow is every token as registered: a refused request that carried
	// a client token still records its use, so last_used_at is left out.
	tokensNow := func() string {
		list := w.app.auth.tokens.list()
		for i := range list {
			list[i].LastUsedAt = nil
		}
		raw, _ := json.Marshal(list)
		return string(raw)
	}
	register := func(label, hash, ride, days string) *httptest.ResponseRecorder {
		form := url.Values{"label": {label}, "hash": {hash}}
		if ride != "" {
			form.Set("ride", ride)
		}
		if days != "" {
			form.Set("days", days)
		}
		return doAs(t, w.app, w.users["kris"], "POST", "/driver/tokens", form)
	}
	registerClient := func(label, ride, days string) error {
		tw.secrets[label] = forgeSecret(t)
		r := register(label, tokenHash(tw.secrets[label]), ride, days)
		if r.Code != http.StatusFound {
			return fmt.Errorf("registering %s answered %d: %s", label, r.Code, firstLine(r.Body.String()))
		}
		tw.snapshot = tokensNow()
		return nil
	}
	withToken := func(token, method, target string, form url.Values) *httptest.ResponseRecorder {
		var body []byte
		ctype := ""
		if form != nil {
			body, ctype = []byte(form.Encode()), "application/x-www-form-urlencoded"
		}
		if method == "POST" && target == "/driver/trip" && form == nil {
			body, ctype = invTripDoc("Spare Run", time.Now().UTC().AddDate(0, 0, 20).Format("2006-01-02")), "application/geo+json"
		}
		return send(t, w.app, method, target, token, ctype, body)
	}
	notRefused := func(rec *httptest.ResponseRecorder, who string) error {
		if rec.Code == http.StatusForbidden || rec.Code == http.StatusUnauthorized || rec.Code == http.StatusFound {
			return fmt.Errorf("%s was refused: %d %s", who, rec.Code, firstLine(rec.Body.String()))
		}
		return nil
	}
	// sameAsNone compares what token gets with what no token gets, on a read
	// and on a write of the trip-keeper's.
	sameAsNone := func(token, who string) error {
		for _, c := range []struct{ method, target string }{{"GET", "/driver/rides.json"}, {"POST", "/driver/private"}} {
			got := withToken(token, c.method, c.target, nil)
			none := withToken("", c.method, c.target, nil)
			if got.Code != none.Code || got.Header().Get("Location") != none.Header().Get("Location") || got.Body.String() != none.Body.String() {
				return fmt.Errorf("%s on %s %s answered %d %q, no token %d %q", who, c.method, c.target,
					got.Code, firstLine(got.Body.String()), none.Code, firstLine(none.Body.String()))
			}
		}
		return nil
	}
	startLog := func() {
		buf := &bytes.Buffer{}
		old := log.Writer()
		log.SetOutput(buf)
		tw.logBuf, tw.oldLog = buf, func() { log.SetOutput(old) }
	}

	sc.Step(`^a site with the fixed push token set, an admin kris and a driver ann$`, func() error {
		w.app = tokenApp(t, testToken)
		if err := w.app.auth.LoadTokens(w.app.dataDir); err != nil {
			return err
		}
		w.users["kris"] = asUser(t, w.app, "kris", roleAdmin)
		w.users["ann"] = asUser(t, w.app, "ann", roleEditor)
		startLog()
		return w.app.auth.users.setRides("ann", []string{w.app.activeSlug()})
	})
	sc.Step(`^kris registers client "([^"]*)" by its hash$`, func(label string) {
		tw.secrets[label] = forgeSecret(t)
		w.rec = register(label, tokenHash(tw.secrets[label]), "", "")
	})
	sc.Step(`^kris has registered client "([^"]*)"$`, func(label string) error { return registerClient(label, "", "") })
	sc.Step(`^kris has registered client "([^"]*)" for (\d+) days?$`, func(label, days string) error {
		return registerClient(label, "", days)
	})
	sc.Step(`^kris has registered client "([^"]*)" bound to "([^"]*)"$`, func(label, ride string) error {
		return registerClient(label, slugOf(ride), "")
	})
	sc.Step(`^"([^"]*)" sending "([^"]*)" to "([^"]*)" is not refused$`, func(label, method, target string) error {
		return notRefused(withToken(tw.secrets[label], method, target, nil), label)
	})
	sc.Step(`^the fixed push token sending "([^"]*)" to "([^"]*)" is not refused$`, func(method, target string) error {
		return notRefused(withToken(testToken, method, target, nil), "the fixed push token")
	})
	sc.Step(`^kris revokes client "([^"]*)"$`, func(label string) error {
		r := doAs(t, w.app, w.users["kris"], "POST", "/driver/tokens/"+label+"/revoke", nil)
		if r.Code != http.StatusFound {
			return fmt.Errorf("revoking %s answered %d: %s", label, r.Code, firstLine(r.Body.String()))
		}
		return nil
	})
	sc.Step(`^"([^"]*)" is the same answer as no token$`, func(label string) error {
		return sameAsNone(tw.secrets[label], label)
	})
	sc.Step(`^a wrong fixed push token is the same answer as no token$`, func() error {
		return sameAsNone(testToken+"x", "a wrong push token")
	})
	sc.Step(`^the old fixed push token is the same answer as no token$`, func() error {
		return sameAsNone(tw.oldPush, "the old push token")
	})
	sc.Step(`^(\d+) days pass$`, func(n int) {
		w.app.auth.tokens.now = func() time.Time { return time.Now().Add(time.Duration(n) * 24 * time.Hour) }
	})
	sc.Step(`^a client "([^"]*)" forged a token nobody registered$`, func(label string) {
		tw.secrets[label] = forgeSecret(t)
	})
	sc.Step(`^the log says a token was refused and names neither the token nor its hash$`, func() error {
		out := tw.logBuf.String()
		if !strings.Contains(out, "token=refused") {
			return fmt.Errorf("the log does not say a token was refused:\n%s", out)
		}
		for label, s := range tw.secrets {
			if strings.Contains(out, s) || strings.Contains(out, tokenHash(s)) {
				return fmt.Errorf("the log names %s's token or its hash", label)
			}
		}
		return nil
	})
	sc.Step(`^the tokens file holds each client's hash and neither secret$`, func() error {
		raw, err := os.ReadFile(filepath.Join(w.app.dataDir, "tokens.json"))
		if err != nil {
			return err
		}
		for label, s := range tw.secrets {
			if !bytes.Contains(raw, []byte(tokenHash(s))) {
				return fmt.Errorf("tokens.json does not hold %s's hash", label)
			}
			if bytes.Contains(raw, []byte(s)) {
				return fmt.Errorf("tokens.json holds %s's secret", label)
			}
		}
		return nil
	})
	sc.Step(`^the tokens page lists "([^"]*)" and "([^"]*)" and shows neither secret$`, func(a, b string) error {
		r := doAs(t, w.app, w.users["kris"], "GET", "/driver/tokens", nil)
		if r.Code != http.StatusOK {
			return fmt.Errorf("the tokens page answered %d", r.Code)
		}
		body := r.Body.String()
		for _, label := range []string{a, b} {
			if !strings.Contains(body, `data-label="`+label+`"`) {
				return fmt.Errorf("the tokens page does not list %s", label)
			}
			if strings.Contains(body, tw.secrets[label]) {
				return fmt.Errorf("the tokens page shows %s's secret", label)
			}
		}
		return nil
	})
	sc.Step(`^(the fixed push token|a registered client token) sends "([^"]*)" to "([^"]*)"$`, func(who, method, target string) {
		tok := testToken
		if who == "a registered client token" {
			tok = tw.secrets["laptop-a"]
		}
		form := url.Values{"label": {"sneaky"}, "hash": {tokenHash(forgeSecret(t))}}
		w.rec = withToken(tok, method, target, form)
	})
	sc.Step(`^"([^"]*)" sends "([^"]*)" to "([^"]*)"$`, func(label, method, target string) {
		w.rec = withToken(tw.secrets[label], method, target, nil)
	})
	sc.Step(`^the tokens are unchanged$`, func() error {
		if got := tokensNow(); got != tw.snapshot {
			return fmt.Errorf("the tokens changed:\n was %s\n now %s", tw.snapshot, got)
		}
		return nil
	})
	sc.Step(`^kris registers label "([^"]*)" with hash "([^"]*)" for "([^"]*)" days on ride "([^"]*)"$`, func(label, hash, days, ride string) {
		fresh := tokenHash(forgeSecret(t))
		switch hash {
		case "NOT-HEX":
			hash = strings.Repeat("z", 64)
		case "UPPERCASE":
			hash = strings.Repeat("AB", 32)
		case "SHORT":
			hash = fresh[:63]
		case "LAPTOP-A-HASH":
			hash = tokenHash(tw.secrets["laptop-a"])
		case "FRESH":
			hash = fresh
		}
		w.rec = register(label, hash, ride, days)
	})
	sc.Step(`^the site shows "([^"]*)" and also holds the trip "([^"]*)"$`, func(shown, other string) error {
		day := func(off int) string { return time.Now().UTC().AddDate(0, 0, off).Format("2006-01-02") }
		for _, d := range []struct {
			name string
			off  int
		}{{shown, -2}, {other, -1}} {
			r := send(t, w.app, "POST", "/driver/trip", testToken, "application/geo+json", invTripDoc(d.name, day(d.off)))
			if r.Code != http.StatusOK {
				return fmt.Errorf("push %s answered %d: %s", d.name, r.Code, firstLine(r.Body.String()))
			}
		}
		return w.app.store.SetMeta(metaActiveRide, slugOf(shown))
	})
	sc.Step(`^"([^"]*)" drops a pin at ([-0-9.]+), ([-0-9.]+)$`, func(label, lat, lng string) {
		w.rec = withToken(tw.secrets[label], "POST", "/driver/pin", url.Values{"lat": {lat}, "lng": {lng}})
	})
	sc.Step(`^the tokens page shows "([^"]*)" was last used$`, func(label string) error {
		r := doAs(t, w.app, w.users["kris"], "GET", "/driver/tokens", nil)
		row := regexp.MustCompile(`(?s)<tr data-label="` + regexp.QuoteMeta(label) + `">.*?</tr>`).FindString(r.Body.String())
		if row == "" {
			return fmt.Errorf("the tokens page (%d) has no row for %s", r.Code, label)
		}
		if !strings.Contains(row, `class="tok-used"`) || strings.Contains(row, `class="tok-used">never<`) {
			return fmt.Errorf("the row for %s does not show a last use: %s", label, row)
		}
		return nil
	})
	sc.Step(`^the log names client "([^"]*)" and never its token or its hash$`, func(label string) error {
		out := tw.logBuf.String()
		if !strings.Contains(out, "client="+label) {
			return fmt.Errorf("the log does not name client %s:\n%s", label, out)
		}
		if s := tw.secrets[label]; strings.Contains(out, s) || strings.Contains(out, tokenHash(s)) {
			return fmt.Errorf("the log names %s's token or its hash", label)
		}
		return nil
	})
	sc.Step(`^the fixed push token is unset$`, func() {
		tw.oldPush = string(w.app.auth.pushToken)
		w.app.auth.pushToken = nil
	})
	return tw
}
