package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupScopeAdmitsOnlyTheBackupRoutes(t *testing.T) {
	backup := ClientToken{Scope: tokenScopeBackup}
	every := ClientToken{}
	odd := ClientToken{Scope: "admin"}
	for p, want := range map[string]bool{
		"/driver/backup/fingerprint":                true,
		"/driver/backup/capture":                    true,
		"/driver/backup/capture/x/blob/y":           true,
		"/driver/backup/capture/x/release":          true,
		"/driver/backup":                            false,
		"/driver/backupx/capture":                   false,
		"/driver/backup/../rides.json":              false,
		"/driver/backup/capture/../../tokens":       false,
		"/driver/rides.json":                        false,
		"/driver/trip":                              false,
		"/":                                         false,
		"driver/backup/fingerprint":                 true,
		"/driver/backup/capture/x/blob/../../../..": false,
	} {
		if got := backup.admits(p); got != want {
			t.Errorf("a backup token on %q: admitted %v, want %v", p, got, want)
		}
		if !every.admits(p) {
			t.Errorf("an unscoped token is refused on %q", p)
		}
		if odd.admits(p) {
			t.Errorf("a token of an unknown scope is admitted on %q", p)
		}
	}
}

func TestRegisterRefusesAnUnknownScopeAndABoundBackupToken(t *testing.T) {
	s := newTokenStore("")
	h := tokenHash(strings.Repeat("03", 32))
	if err := s.register("odd", h, "", "admin", "kris", 30); err == nil {
		t.Error("an unknown scope was registered")
	}
	if err := s.register("bound", h, "some-ride", tokenScopeBackup, "kris", 30); err == nil {
		t.Error("a backup token bound to a trip was registered")
	}
	if len(s.list()) != 0 {
		t.Fatalf("a refused registration stored %d tokens", len(s.list()))
	}
	if err := s.register("nightly", h, "", tokenScopeBackup, "kris", 30); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.match(strings.Repeat("03", 32), "/driver/rides.json"); ok {
		t.Error("a backup token matched outside the backup routes")
	}
	if tk := s.list()[0]; tk.LastUsedAt != nil {
		t.Error("a refused use was stamped as a use")
	}
	if _, ok := s.match(strings.Repeat("03", 32), "/driver/backup/fingerprint"); !ok {
		t.Error("a backup token did not match on a backup route")
	}
}

func TestLogPathLeavesOutABlobHash(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	got := logPath("/driver/backup/capture/20260101T000000Z-abcdef/blob/" + sum)
	if strings.Contains(got, sum) || !strings.HasPrefix(got, "/driver/backup/capture/20260101T000000Z-abcdef/blob/") {
		t.Errorf("logPath = %q", got)
	}
	for _, p := range []string{"/driver/rides.json", "/driver/backup/capture", "/photo/12"} {
		if logPath(p) != p {
			t.Errorf("logPath changed %q to %q", p, logPath(p))
		}
	}
}

func TestBackupLiveIsPhotoBytesOnly(t *testing.T) {
	for rel, want := range map[string]bool{
		"media/2026/09/abcdef.jpg":        true,
		"photo-holding/7/original.jpg":    true,
		"tokens.json":                     false,
		"users.json":                      false,
		"private.json":                    false,
		"trips/sample-loop.geojson":       false,
		"melt/roadtrip.jsonl":             false,
		"mediax/held.jpg":                 false,
		"photo-holdingx/7/original.jpg":   false,
		"notes/media/not-a-photo.bin":     false,
		"trips/photo-holding/not-a-photo": false,
		"media":                           false,
		"photo-holding":                   false,
		"melt/media/not-a-photo.jsonl":    false,
		"trips/media-invented.geojson":    false,
		"photo-holding.json":              false,
		"media.json":                      false,
		"media/":                          true,
		"photo-holding/":                  true,
		"tmp/media/whatever":              false,
		"lost+found/media/whatever":       false,
	} {
		if got := backupLive(rel); got != want {
			t.Errorf("backupLive(%q) = %v, want %v", rel, got, want)
		}
	}
}

func TestCopyFileAtAndPastItsLimit(t *testing.T) {
	src, dir := t.TempDir(), t.TempDir()
	p := filepath.Join(src, "side.json")
	body := []byte(`{"invented":true}`)
	if err := os.WriteFile(p, body, 0o644); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, backupBufSize)
	dst, sum, n, whole, err := copyFile(p, dir, int64(len(body)), buf)
	if err != nil || !whole || n != int64(len(body)) || sum != sha256Hex(body) || dst != filepath.Join(dir, sum) {
		t.Fatalf("at its limit: %q %q %d %v %v", dst, sum, n, whole, err)
	}
	if got, err := os.ReadFile(dst); err != nil || string(got) != string(body) {
		t.Fatalf("the copy holds %q (%v)", got, err)
	}
	if err := os.Remove(dst); err != nil {
		t.Fatal(err)
	}
	if _, _, _, whole, err := copyFile(p, dir, int64(len(body))-1, buf); err != nil || whole {
		t.Fatalf("past its limit: whole %v, err %v", whole, err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("a refused copy left %d file(s) behind", len(left))
	}
}
