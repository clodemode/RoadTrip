package main

import (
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
