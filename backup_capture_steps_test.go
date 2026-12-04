package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

// backupWorld is backup_capture.feature's own state. It shares the audit
// world for the app, the cookies and the last answer, and the token world for
// the registered clients' secrets and the captured log.
type backupWorld struct {
	captures []backupManifest // every capture taken, oldest first
	fp, fp2  string           // the fingerprint as read, and as read again
	copies   map[string]int   // capture id -> copies seen in tmp when it was taken
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func initBackupCaptureScenarios(t *testing.T, sc *godog.ScenarioContext, w *auditWorld, tw *tokenWorld) {
	bw := &backupWorld{}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*bw = backupWorld{copies: map[string]int{}}
		return ctx, nil
	})

	// as is one caller of the backup routes: the fixed push token, a client
	// by its label, kris's session, or a named stranger.
	as := func(who string) func(method, target string) *httptest.ResponseRecorder {
		return func(method, target string) *httptest.ResponseRecorder {
			switch who {
			case "the fixed push token":
				return send(t, w.app, method, target, testToken, "", nil)
			case "kris", "ann":
				return doAs(t, w.app, w.users[who], method, target, nil)
			case "a visitor":
				return send(t, w.app, method, target, "", "", nil)
			case "an unknown token":
				return send(t, w.app, method, target, forgeSecret(t), "", nil)
			case "a revoked backup token", "an expired backup token":
				return send(t, w.app, method, target, tw.secrets["stale"], "", nil)
			}
			return send(t, w.app, method, target, tw.secrets[who], "", nil)
		}
	}
	readManifest := func(rec *httptest.ResponseRecorder) (backupManifest, error) {
		var m backupManifest
		if rec.Code != http.StatusOK {
			return m, fmt.Errorf("the capture answered %d: %s", rec.Code, firstLine(rec.Body.String()))
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			return m, fmt.Errorf("the capture is not a manifest: %v", err)
		}
		if m.Capture == "" || len(m.Files) == 0 {
			return m, fmt.Errorf("the manifest names no capture or no file: %s", firstLine(rec.Body.String()))
		}
		return m, nil
	}
	last := func() backupManifest { return bw.captures[len(bw.captures)-1] }
	// copiesOf is every file a capture holds in tmp beside its database copy,
	// by name, each checked to hold the bytes its name is the sha256 of.
	copiesOf := func(id string) (map[string]bool, error) {
		out := map[string]bool{}
		dir := filepath.Join(w.app.dataDir, "tmp", "backup-"+id)
		ents, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		for _, e := range ents {
			if e.Name() == backupDBName {
				continue
			}
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				return nil, err
			}
			if sha256Hex(b) != e.Name() {
				return nil, fmt.Errorf("the copy %s holds bytes of another hash", e.Name())
			}
			out[e.Name()] = true
		}
		return out, nil
	}
	takeCapture := func(who string) error {
		w.rec = as(who)("POST", "/driver/backup/capture")
		m, err := readManifest(w.rec)
		if err != nil {
			return err
		}
		bw.captures = append(bw.captures, m)
		c, err := copiesOf(m.Capture)
		if err != nil {
			return err
		}
		bw.copies[m.Capture] = len(c)
		return nil
	}
	isPhoto := func(rel string) bool {
		return strings.HasPrefix(rel, "media/") || strings.HasPrefix(rel, "photo-holding/")
	}
	listed := func(rel string) (backupFile, error) {
		for _, f := range last().Files {
			if f.Path == rel {
				return f, nil
			}
		}
		return backupFile{}, fmt.Errorf("the manifest does not list %s", rel)
	}
	copiesGone := func(m backupManifest) error {
		if bw.copies[m.Capture] == 0 {
			return fmt.Errorf("capture %s held no copies when it was taken, so this proves nothing", m.Capture)
		}
		left, err := filepath.Glob(filepath.Join(w.app.dataDir, "tmp", "*"+m.Capture+"*"))
		if err != nil {
			return err
		}
		if len(left) > 0 {
			return fmt.Errorf("capture %s still holds %v", m.Capture, left)
		}
		return nil
	}
	blobURL := func(id, sha string) string { return "/driver/backup/capture/" + id + "/blob/" + sha }
	releaseURL := func(id string) string { return "/driver/backup/capture/" + id + "/release" }
	readFingerprint := func(who string) (string, error) {
		rec := as(who)("GET", "/driver/backup/fingerprint")
		if rec.Code != http.StatusOK {
			return "", fmt.Errorf("the fingerprint answered %d: %s", rec.Code, firstLine(rec.Body.String()))
		}
		var fp struct {
			Fingerprint string                     `json:"fingerprint"`
			At          string                     `json:"at"`
			DB          struct{ Tables, Rows int } `json:"db"`
			Files       struct {
				Count int   `json:"count"`
				Bytes int64 `json:"bytes"`
			} `json:"files"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &fp); err != nil {
			return "", err
		}
		if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(fp.Fingerprint) || fp.DB.Tables == 0 || fp.DB.Rows == 0 || fp.Files.Count == 0 {
			return "", fmt.Errorf("the fingerprint is not whole: %s", rec.Body.String())
		}
		if _, err := time.Parse(time.RFC3339, fp.At); err != nil {
			return "", fmt.Errorf("the fingerprint's time is not RFC3339: %q", fp.At)
		}
		return fp.Fingerprint, nil
	}
	// wholeBackup is what the backup client does: fingerprint, capture, every
	// blob checked against its hash, release.
	wholeBackup := func(who string) error {
		do := as(who)
		if _, err := readFingerprint(who); err != nil {
			return fmt.Errorf("%s: %w", who, err)
		}
		m, err := readManifest(do("POST", "/driver/backup/capture"))
		if err != nil {
			return fmt.Errorf("%s: %w", who, err)
		}
		bw.captures = append(bw.captures, m)
		for _, f := range m.Files {
			rec := do("GET", blobURL(m.Capture, f.SHA256))
			if rec.Code != http.StatusOK || sha256Hex(rec.Body.Bytes()) != f.SHA256 {
				return fmt.Errorf("%s fetching %s answered %d with bytes of another hash", who, f.Path, rec.Code)
			}
		}
		rec := do("POST", releaseURL(m.Capture))
		if rec.Code != http.StatusOK {
			return fmt.Errorf("%s releasing answered %d: %s", who, rec.Code, firstLine(rec.Body.String()))
		}
		return nil
	}
	registerBackup := func(label, ride string) *httptest.ResponseRecorder {
		tw.secrets[label] = forgeSecret(t)
		form := url.Values{"label": {label}, "hash": {tokenHash(tw.secrets[label])}, "scope": {"backup"}}
		if ride != "" {
			form.Set("ride", ride)
		}
		return doAs(t, w.app, w.users["kris"], "POST", "/driver/tokens", form)
	}
	writeFile := func(rel string, body []byte) error {
		p := filepath.Join(w.app.dataDir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		return os.WriteFile(p, body, 0o644)
	}
	liveDB := func() string {
		var seq int
		var name, file string
		if err := w.app.store.db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &file); err != nil {
			t.Fatal(err)
		}
		return file
	}
	tableCounts := func(db *sql.DB) (map[string]int64, error) {
		rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
		if err != nil {
			return nil, err
		}
		var names []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				rows.Close()
				return nil, err
			}
			names = append(names, n)
		}
		rows.Close()
		out := map[string]int64{}
		for _, n := range names {
			var c int64
			if err := db.QueryRow(`SELECT count(*) FROM "` + n + `"`).Scan(&c); err != nil {
				return nil, err
			}
			out[n] = c
		}
		return out, nil
	}

	sc.Step(`^the data directory holds invented media, a trip file and the side files$`, func() error {
		for rel, body := range map[string]string{
			"media/ab/abcdef-invented.jpg": "invented photo bytes",
			"media/cd/cdef01-invented.jpg": "another invented photo",
			"trips/sample-loop.geojson":    `{"type":"FeatureCollection","synthetic":true,"features":[]}`,
			"private.json":                 `{"note":"invented"}`,
			"melt/roadtrip.jsonl":          `{"event":"invented"}` + "\n",
			"photo-holding/7/held.jpg":     "an invented held photo",
			"tmp/upload-scratch":           "scratch",
			"lost+found/orphan":            "orphan",
		} {
			if err := writeFile(rel, []byte(body)); err != nil {
				return err
			}
		}
		// the users kept in a file, as on the volume, written by the store
		w.app.auth.users.path = filepath.Join(w.app.dataDir, usersFile)
		if err := w.app.auth.users.setRides("ann", []string{w.app.activeSlug()}); err != nil {
			return err
		}
		// a write, so the live database has a -wal beside it
		return w.app.store.SetMeta("backup-test", "invented")
	})
	sc.Step(`^the fixed push token takes a capture$`, func() error { return takeCapture("the fixed push token") })
	sc.Step(`^the fixed push token has taken a capture$`, func() error { return takeCapture("the fixed push token") })
	sc.Step(`^the fixed push token has taken (\d+) captures$`, func(n int) error {
		for i := 0; i < n; i++ {
			if err := takeCapture("the fixed push token"); err != nil {
				return err
			}
		}
		return nil
	})
	sc.Step(`^the manifest lists every regular file of the data directory but tmp, lost\+found and the live database$`, func() error {
		live := filepath.Base(liveDB())
		var want []string
		err := filepath.WalkDir(w.app.dataDir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(w.app.dataDir, p)
			if d.IsDir() {
				if rel == "tmp" || rel == "lost+found" {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || rel == live || rel == live+"-wal" || rel == live+"-shm" {
				return nil
			}
			want = append(want, filepath.ToSlash(rel))
			return nil
		})
		if err != nil {
			return err
		}
		want = append(want, "roadtrip.sqlite3")
		sort.Strings(want)
		var got []string
		for _, f := range last().Files {
			got = append(got, f.Path)
		}
		sort.Strings(got)
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			return fmt.Errorf("the manifest lists\n%s\nthe data directory holds\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		return nil
	})
	sc.Step(`^every file the manifest lists is served with the bytes whose sha256 it lists$`, func() error {
		m := last()
		for _, f := range m.Files {
			rec := as("the fixed push token")("GET", blobURL(m.Capture, f.SHA256))
			if rec.Code != http.StatusOK {
				return fmt.Errorf("%s answered %d", f.Path, rec.Code)
			}
			if got := sha256Hex(rec.Body.Bytes()); got != f.SHA256 || int64(rec.Body.Len()) != f.Bytes {
				return fmt.Errorf("%s served %d bytes of hash %s, listed %d of %s", f.Path, rec.Body.Len(), got, f.Bytes, f.SHA256)
			}
			if rec.Header().Get("Content-Length") != fmt.Sprint(f.Bytes) {
				return fmt.Errorf("%s has Content-Length %q", f.Path, rec.Header().Get("Content-Length"))
			}
			if f.Path == "roadtrip.sqlite3" {
				continue
			}
			disk, err := os.ReadFile(filepath.Join(w.app.dataDir, filepath.FromSlash(f.Path)))
			if err != nil || sha256Hex(disk) != f.SHA256 {
				return fmt.Errorf("%s on disk is not the hash listed (%v)", f.Path, err)
			}
		}
		return nil
	})
	sc.Step(`^the manifest's database is "([^"]*)" and its integrity_check is "([^"]*)"$`, func(path, ic string) error {
		db := last().DB
		if db.Path != path || db.IntegrityCheck != ic || db.Bytes == 0 || len(db.Tables) == 0 {
			return fmt.Errorf("the manifest's database is %+v", db)
		}
		for _, f := range last().Files {
			if f.Path == path && f.SHA256 == db.SHA256 && f.Bytes == db.Bytes {
				return nil
			}
		}
		return fmt.Errorf("the files do not list %s with the database's hash", path)
	})
	sc.Step(`^the database copy served opens, passes integrity_check and has the live database's table counts$`, func() error {
		m := last()
		rec := as("the fixed push token")("GET", blobURL(m.Capture, m.DB.SHA256))
		if rec.Code != http.StatusOK {
			return fmt.Errorf("the database copy answered %d", rec.Code)
		}
		p := filepath.Join(t.TempDir(), "copy.sqlite3")
		if err := os.WriteFile(p, rec.Body.Bytes(), 0o600); err != nil {
			return err
		}
		db, err := sql.Open("sqlite", p)
		if err != nil {
			return err
		}
		defer db.Close()
		var ic string
		if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&ic); err != nil || ic != "ok" {
			return fmt.Errorf("integrity_check of the copy: %q %v", ic, err)
		}
		got, err := tableCounts(db)
		if err != nil {
			return err
		}
		want, err := tableCounts(w.app.store.db)
		if err != nil {
			return err
		}
		if len(want) == 0 || fmt.Sprint(got) != fmt.Sprint(want) || fmt.Sprint(m.DB.Tables) != fmt.Sprint(want) {
			return fmt.Errorf("table counts: copy %v, manifest %v, live %v", got, m.DB.Tables, want)
		}
		return nil
	})
	sc.Step(`^the manifest lists no -wal or -shm file and nothing under tmp or lost\+found$`, func() error {
		if _, err := os.Stat(liveDB() + "-wal"); err != nil {
			return fmt.Errorf("the live database has no -wal to leave out, so this proves nothing: %v", err)
		}
		for _, f := range last().Files {
			if strings.HasSuffix(f.Path, "-wal") || strings.HasSuffix(f.Path, "-shm") ||
				strings.HasPrefix(f.Path, "tmp/") || strings.HasPrefix(f.Path, "lost+found/") {
				return fmt.Errorf("the manifest lists %s", f.Path)
			}
		}
		return nil
	})
	sc.Step(`^the fixed push token reads the fingerprint$`, func() (err error) {
		bw.fp, err = readFingerprint("the fixed push token")
		return err
	})
	sc.Step(`^the fixed push token reads the fingerprint again$`, func() (err error) {
		bw.fp2, err = readFingerprint("the fixed push token")
		return err
	})
	sc.Step(`^the capture's fingerprint is the fingerprint read$`, func() error {
		if last().Fingerprint != bw.fp {
			return fmt.Errorf("the capture's fingerprint %s, the route's %s", last().Fingerprint, bw.fp)
		}
		return nil
	})
	sc.Step(`^the site writes a MELT record$`, func() error {
		f, err := os.OpenFile(filepath.Join(w.app.dataDir, "melt", "roadtrip.jsonl"), os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = f.WriteString(`{"event":"another invented one"}` + "\n")
		return err
	})
	sc.Step(`^the fingerprint is unchanged$`, func() error {
		if bw.fp != bw.fp2 {
			return fmt.Errorf("the fingerprint moved: %s then %s", bw.fp, bw.fp2)
		}
		for _, tk := range w.app.auth.tokens.list() {
			if tk.LastUsedAt == nil {
				return fmt.Errorf("%s was never stamped as used, so the request proved nothing", tk.Label)
			}
		}
		return nil
	})
	sc.Step(`^the fingerprint has changed$`, func() error {
		if bw.fp == bw.fp2 {
			return fmt.Errorf("the fingerprint did not move: %s", bw.fp)
		}
		return nil
	})
	sc.Step(`^the fixed push token drops a pin$`, func() error {
		rec := send(t, w.app, "POST", "/driver/pin", testToken, "application/x-www-form-urlencoded",
			[]byte(url.Values{"lat": {"35.2"}, "lng": {"-101.0"}}.Encode()))
		if rec.Code != http.StatusOK {
			return fmt.Errorf("the pin answered %d: %s", rec.Code, firstLine(rec.Body.String()))
		}
		return nil
	})
	sc.Step(`^a stored row is changed in place, none added$`, func() error {
		res, err := w.app.store.db.Exec(`UPDATE meta SET value = 'changed in place' WHERE key = 'backup-test'`)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fmt.Errorf("updated %d rows", n)
		}
		return nil
	})
	sc.Step(`^a new photo file lands in media$`, func() error {
		return writeFile("media/ef/ef0123-invented.jpg", []byte("a new invented photo"))
	})
	sc.Step(`^kris has registered backup client "([^"]*)"$`, func(label string) error {
		if r := registerBackup(label, ""); r.Code != http.StatusFound {
			return fmt.Errorf("registering %s answered %d: %s", label, r.Code, firstLine(r.Body.String()))
		}
		return nil
	})
	sc.Step(`^kris registers backup client "([^"]*)" bound to the ride the site shows$`, func(label string) {
		w.rec = registerBackup(label, w.app.activeSlug())
	})
	sc.Step(`^there is no token "([^"]*)"$`, func(label string) error {
		for _, tk := range w.app.auth.tokens.list() {
			if tk.Label == label {
				return fmt.Errorf("%s was registered", label)
			}
		}
		return nil
	})
	sc.Step(`^"([^"]*)" reads the fingerprint, takes a capture, fetches every blob and releases it$`, wholeBackup)
	sc.Step(`^kris reads the fingerprint, takes a capture, fetches every blob and releases it$`, func() error { return wholeBackup("kris") })
	sc.Step(`^"([^"]*)" sending "([^"]*)" to "([^"]*)" is the same answer as no token$`, func(label, method, target string) error {
		got := send(t, w.app, method, target, tw.secrets[label], "", nil)
		none := send(t, w.app, method, target, "", "", nil)
		if got.Code != none.Code || got.Header().Get("Location") != none.Header().Get("Location") || got.Body.String() != none.Body.String() {
			return fmt.Errorf("%s on %s %s answered %d %q, no token %d %q", label, method, target,
				got.Code, firstLine(got.Body.String()), none.Code, firstLine(none.Body.String()))
		}
		return nil
	})
	var who, method string
	resolve := func(address string) string {
		m := last()
		switch address {
		case "BLOB":
			return blobURL(m.Capture, m.DB.SHA256)
		case "RELEASE":
			return releaseURL(m.Capture)
		}
		return address
	}
	sc.Step(`^(a visitor|ann|a revoked backup token|an expired backup token|an unknown token) sends "([^"]*)" to the backup route "([^"]*)"$`, func(wh, meth, address string) error {
		who, method = wh, meth
		switch wh {
		case "a revoked backup token", "an expired backup token":
			days := ""
			if wh == "an expired backup token" {
				days = "1"
			}
			tw.secrets["stale"] = forgeSecret(t)
			form := url.Values{"label": {"stale"}, "hash": {tokenHash(tw.secrets["stale"])}, "scope": {"backup"}}
			if days != "" {
				form.Set("days", days)
			}
			if r := doAs(t, w.app, w.users["kris"], "POST", "/driver/tokens", form); r.Code != http.StatusFound {
				return fmt.Errorf("registering the stale token answered %d: %s", r.Code, firstLine(r.Body.String()))
			}
			if wh == "a revoked backup token" {
				if r := doAs(t, w.app, w.users["kris"], "POST", "/driver/tokens/stale/revoke", nil); r.Code != http.StatusFound {
					return fmt.Errorf("revoking answered %d", r.Code)
				}
			} else {
				w.app.auth.tokens.now = func() time.Time { return time.Now().Add(48 * time.Hour) }
			}
		}
		w.rec = as(wh)(meth, resolve(address))
		return nil
	})
	sc.Step(`^that is the answer (?:a visitor|ann|a revoked backup token|an expired backup token|an unknown token) gets on a keeper route$`, func() error {
		ref := "/driver/rides.json"
		if method == "POST" {
			ref = "/driver/private"
		}
		k := as(who)(method, ref)
		loc := func(r *httptest.ResponseRecorder) string {
			l := r.Header().Get("Location")
			if i := strings.Index(l, "?"); i >= 0 {
				l = l[:i]
			}
			return l
		}
		if k.Code != w.rec.Code || loc(k) != loc(w.rec) {
			return fmt.Errorf("%s: the backup route answered %d %q, %s %s answered %d %q", who, w.rec.Code, loc(w.rec), method, ref, k.Code, loc(k))
		}
		return nil
	})
	sc.Step(`^the fixed push token fetches a blob that capture does not hold$`, func() {
		w.rec = as("the fixed push token")("GET", blobURL(last().Capture, sha256Hex([]byte("held by nobody"))))
	})
	sc.Step(`^the fixed push token fetches a blob from a capture nobody took$`, func() {
		w.rec = as("the fixed push token")("GET", blobURL("20260101T000000Z-000000", last().DB.SHA256))
	})
	sc.Step(`^the fixed push token releases that capture$`, func() {
		w.rec = as("the fixed push token")("POST", releaseURL(last().Capture))
	})
	sc.Step(`^the site answers 200 and says it is released$`, func() error {
		var got map[string]string
		if w.rec.Code != http.StatusOK || json.Unmarshal(w.rec.Body.Bytes(), &got) != nil || len(got) != 1 || got["status"] != "released" {
			return fmt.Errorf("release answered %d %s", w.rec.Code, w.rec.Body.String())
		}
		return nil
	})
	dbCopies := func() ([]string, error) {
		return filepath.Glob(filepath.Join(w.app.dataDir, "tmp", "backup-*"))
	}
	sc.Step(`^that capture's database copy is gone$`, func() error {
		left, err := dbCopies()
		if err != nil {
			return err
		}
		for _, p := range left {
			if strings.Contains(p, last().Capture) {
				return fmt.Errorf("%s is still there", p)
			}
		}
		return nil
	})
	notFound := func(rec *httptest.ResponseRecorder, what string) error {
		if rec.Code != http.StatusNotFound {
			return fmt.Errorf("%s answered %d, not 404", what, rec.Code)
		}
		return nil
	}
	sc.Step(`^fetching any blob of that capture answers 404$`, func() error {
		for _, f := range last().Files {
			if err := notFound(as("the fixed push token")("GET", blobURL(last().Capture, f.SHA256)), f.Path); err != nil {
				return err
			}
		}
		return nil
	})
	sc.Step(`^releasing that capture again answers 404$`, func() error {
		return notFound(as("the fixed push token")("POST", releaseURL(last().Capture)), "releasing")
	})
	sc.Step(`^(\d+) hours pass for the captures$`, func(n int) {
		w.app.backupKeeper().now = func() time.Time { return time.Now().Add(time.Duration(n) * time.Hour) }
	})
	sc.Step(`^the first capture answers 404$`, func() error {
		m := bw.captures[0]
		return notFound(as("the fixed push token")("GET", blobURL(m.Capture, m.DB.SHA256)), "the first capture")
	})
	sc.Step(`^the second and third captures still serve their database copies$`, func() error {
		for _, m := range bw.captures[1:] {
			rec := as("the fixed push token")("GET", blobURL(m.Capture, m.DB.SHA256))
			if rec.Code != http.StatusOK || sha256Hex(rec.Body.Bytes()) != m.DB.SHA256 {
				return fmt.Errorf("capture %s answered %d", m.Capture, rec.Code)
			}
		}
		return nil
	})
	sc.Step(`^only two database copies are left$`, func() error {
		left, err := dbCopies()
		if err != nil {
			return err
		}
		if len(left) != 2 {
			return fmt.Errorf("%d database copies are left: %v", len(left), left)
		}
		return nil
	})
	sc.Step(`^the capture holds its own copy of every file it lists outside media and photo-holding, and of nothing else$`, func() error {
		m := last()
		got, err := copiesOf(m.Capture)
		if err != nil {
			return err
		}
		want := map[string]bool{}
		for _, f := range m.Files {
			if f.Path != backupDBName && !isPhoto(f.Path) {
				want[f.SHA256] = true
			}
		}
		if len(want) < 4 || fmt.Sprint(got) != fmt.Sprint(want) {
			return fmt.Errorf("the capture holds copies %v, it lists side files %v", got, want)
		}
		return nil
	})
	sc.Step(`^"([^"]*)" has taken a capture$`, takeCapture)
	sc.Step(`^(\d+) minutes pass for the tokens$`, func(n int) {
		w.app.auth.tokens.now = func() time.Time { return time.Now().Add(time.Duration(n) * time.Minute) }
	})
	sc.Step(`^(the fixed push token|"[^"]*") fetches the blob of "([^"]*)" from that capture$`, func(who, rel string) error {
		f, err := listed(rel)
		if err != nil {
			return err
		}
		w.rec = as(strings.Trim(who, `"`))("GET", blobURL(last().Capture, f.SHA256))
		return nil
	})
	sc.Step(`^the bytes served are the ones the manifest lists for "([^"]*)"$`, func(rel string) error {
		f, err := listed(rel)
		if err != nil {
			return err
		}
		if got := sha256Hex(w.rec.Body.Bytes()); got != f.SHA256 || int64(w.rec.Body.Len()) != f.Bytes {
			return fmt.Errorf("%s served %d bytes of hash %s, listed %d of %s", rel, w.rec.Body.Len(), got, f.Bytes, f.SHA256)
		}
		return nil
	})
	sc.Step(`^"([^"]*)" on disk is no longer those bytes$`, func(rel string) error {
		f, err := listed(rel)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(filepath.Join(w.app.dataDir, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		if sha256Hex(b) == f.SHA256 {
			return fmt.Errorf("%s on disk still has the hash listed, so this proves nothing", rel)
		}
		return nil
	})
	sc.Step(`^"([^"]*)" is rewritten with one byte more$`, func(rel string) error {
		p := filepath.Join(w.app.dataDir, filepath.FromSlash(rel))
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return writeFile(rel, append(b, '\n'))
	})
	sc.Step(`^"([^"]*)" is removed$`, func(rel string) error {
		return os.Remove(filepath.Join(w.app.dataDir, filepath.FromSlash(rel)))
	})
	sc.Step(`^a side file of (\d+) MB lands at "([^"]*)"$`, func(mb int, rel string) error {
		return writeFile(rel, []byte(strings.Repeat("invented ", mb<<20/9+1)))
	})
	sc.Step(`^the manifest lists "([^"]*)"$`, func(rel string) error {
		_, err := listed(rel)
		return err
	})
	sc.Step(`^the capture holds no copy of "([^"]*)"$`, func(rel string) error {
		f, err := listed(rel)
		if err != nil {
			return err
		}
		got, err := copiesOf(last().Capture)
		if err != nil {
			return err
		}
		if len(got) == 0 {
			return fmt.Errorf("the capture holds no copies at all, so this proves nothing")
		}
		if got[f.SHA256] {
			return fmt.Errorf("the capture holds a copy of %s", rel)
		}
		return nil
	})
	sc.Step(`^that capture's copies are gone$`, func() error { return copiesGone(last()) })
	sc.Step(`^the first capture's copies are gone and the other two keep theirs$`, func() error {
		if err := copiesGone(bw.captures[0]); err != nil {
			return err
		}
		for _, m := range bw.captures[1:] {
			got, err := copiesOf(m.Capture)
			if err != nil {
				return err
			}
			if len(got) == 0 || len(got) != bw.copies[m.Capture] {
				return fmt.Errorf("capture %s holds %d copies, %d when it was taken", m.Capture, len(got), bw.copies[m.Capture])
			}
		}
		return nil
	})
	sc.Step(`^a tokens file from before scopes holds client "([^"]*)"$`, func(label string) error {
		tw.secrets[label] = forgeSecret(t)
		now := time.Now().UTC()
		doc := fmt.Sprintf(`{"tokens":[{"label":%q,"hash":%q,"created_at":%q,"created_by":"kris","expires_at":%q}]}`,
			label, tokenHash(tw.secrets[label]), now.Format(time.RFC3339), now.Add(24*time.Hour).Format(time.RFC3339))
		if err := os.WriteFile(filepath.Join(w.app.dataDir, "tokens.json"), []byte(doc), 0o600); err != nil {
			return err
		}
		return w.app.auth.LoadTokens(w.app.dataDir)
	})
	sc.Step(`^the tokens page shows "([^"]*)" with scope "([^"]*)"$`, func(label, scope string) error {
		r := doAs(t, w.app, w.users["kris"], "GET", "/driver/tokens", nil)
		row := regexp.MustCompile(`(?s)<tr data-label="` + regexp.QuoteMeta(label) + `">.*?</tr>`).FindString(r.Body.String())
		if row == "" {
			return fmt.Errorf("the tokens page (%d) has no row for %s", r.Code, label)
		}
		if !strings.Contains(row, `class="tok-scope">`+scope+`<`) {
			return fmt.Errorf("the row for %s does not show scope %q: %s", label, scope, row)
		}
		return nil
	})
	sc.Step(`^the log holds none of the manifest's file hashes$`, func() error {
		out := tw.logBuf.String()
		if !strings.Contains(out, "/driver/backup/capture") {
			return fmt.Errorf("the log holds no backup request at all, so this proves nothing:\n%s", out)
		}
		for _, m := range bw.captures {
			for _, f := range m.Files {
				if strings.Contains(out, f.SHA256) {
					return fmt.Errorf("the log holds the hash of %s", f.Path)
				}
			}
		}
		return nil
	})
}
