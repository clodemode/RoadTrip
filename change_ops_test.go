package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A read or change token opens the change API and nothing else; an unscoped
// or backup token never opens it.
func TestTokenScopesAndTheChangeAPI(t *testing.T) {
	cases := []struct {
		scope, path string
		want        bool
	}{
		{"", "/driver/rides.json", true},
		{"", changeAPIPrefix + "/ops", false},
		{tokenScopeBackup, changeAPIPrefix + "/ops", false},
		{tokenScopeRead, changeAPIPrefix + "/ops", true},
		{tokenScopeRead, changeAPIPrefix + "/audit/3", true},
		{tokenScopeRead, "/driver/rides.json", false},
		{tokenScopeChange, changeAPIPrefix + "/ops/trip.depart/apply", true},
		{tokenScopeChange, "/driver/ride/depart", false},
		{tokenScopeChange, "/driver/change/v10/ops", false},
		{tokenScopeChange, changeAPIPrefix + "/../../tokens", false},
	}
	for _, c := range cases {
		if got := (ClientToken{Scope: c.scope}).admits(c.path); got != c.want {
			t.Errorf("scope %q on %s: admits=%v, want %v", c.scope, c.path, got, c.want)
		}
	}
	for _, s := range []string{"", "backup", "read", "change"} {
		if !validTokenScope(s) {
			t.Errorf("scope %q refused", s)
		}
	}
	if validTokenScope("admin") {
		t.Error("an unknown scope is accepted")
	}
}

// The hash binds the op, the arguments and the rows read: change any one and
// it changes.
func TestPlanHashBindsOpArgsAndRows(t *testing.T) {
	base := planHash("trip.depart", []byte(`{"trip":"a"}`), "f1")
	if base != planHash("trip.depart", []byte(`{"trip":"a"}`), "f1") {
		t.Fatal("the same plan hashes differently")
	}
	for _, other := range []string{
		planHash("stop.arrive", []byte(`{"trip":"a"}`), "f1"),
		planHash("trip.depart", []byte(`{"trip":"b"}`), "f1"),
		planHash("trip.depart", []byte(`{"trip":"a"}`), "f2"),
	} {
		if other == base {
			t.Error("a different plan has the same hash")
		}
	}
}

// A private argument is named in the audit and never shown.
func TestAuditArgsNamePrivateArgumentsOnly(t *testing.T) {
	op := &changeOp{Name: "x", Args: []opArg{{Name: "trip"}, {Name: "address", Private: true}}}
	got := auditArgs(op, []byte(`{"trip":"loop","address":"12 Invented Lane"}`))
	if strings.Contains(got, "Invented") || !strings.Contains(got, `"address":"(private)"`) || !strings.Contains(got, `"trip":"loop"`) {
		t.Errorf("audit args %s", got)
	}
}

// An op that rewrites the trip document has the document copied into
// $DATA_DIR/change/<id>/ before it writes.
func TestSnapshotCopiesTheTripFileForAnOpThatTouchesIt(t *testing.T) {
	app := activeTripApp(t)
	slug := app.activeSlug()
	raw, err := readTrip(app.dataDir, slug)
	if err != nil || raw == nil {
		t.Fatalf("no trip file for %s: %v", slug, err)
	}
	op := &changeOp{Name: "trip.document", TouchesFile: true}
	id, err := app.changeSnapshot(op, &changeCall{Ride: slug}, "h", nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := app.store.changeSnapshotGet(id)
	if err != nil || snap.TripFile == "" {
		t.Fatalf("snapshot %d names no trip file: %v %+v", id, err, snap)
	}
	got, err := os.ReadFile(filepath.Join(app.dataDir, snap.TripFile))
	if err != nil || string(got) != string(raw) {
		t.Errorf("the copy differs from the trip file: %v", err)
	}
}

// Every op in the registry names its arguments, and only a read has no apply.
func TestEveryOpIsWholeInTheRegistry(t *testing.T) {
	for _, op := range changeOpList() {
		if op.parse == nil || op.plan == nil || len(op.Args) == 0 || op.Doc == "" {
			t.Errorf("op %s is not whole", op.Name)
		}
		if op.Writes != (op.apply != nil) {
			t.Errorf("op %s: writes=%v but apply set=%v", op.Name, op.Writes, op.apply != nil)
		}
	}
}
