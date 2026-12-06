package main

import (
	"strings"
	"testing"
)

// A new op is a new tool with no change to mcp.go: the list is read off the
// registry, each op's arguments become its input schema, and only a write op
// takes confirm and says to show the plan first.
func TestMCPToolsFollowTheOpRegistry(t *testing.T) {
	ops := []*changeOp{
		{Name: "note.post", Doc: "An invented op.", Writes: true, Args: []opArg{argTrip,
			{Name: "text", Type: "string", Required: true, Doc: "the words"}}},
		{Name: "trip.read", Doc: "Reads.", Args: []opArg{argTrip}},
	}
	tools := mcpTools(ops)
	byName := map[string]map[string]any{}
	for _, tl := range tools {
		byName[tl["name"].(string)] = tl
	}
	if len(byName) != 3 || byName["roadtrip_note_post"] == nil || byName["roadtrip_trip_read"] == nil || byName[mcpAuditTool] == nil {
		t.Fatalf("tools are %v", byName)
	}
	note := byName["roadtrip_note_post"]
	schema := note["inputSchema"].(map[string]any)
	props := schema["properties"].(map[string]any)
	if props["text"] == nil || props["trip"] == nil || props["confirm"] == nil {
		t.Fatalf("note.post's schema is %v", schema)
	}
	if req := schema["required"].([]string); strings.Join(req, ",") != "text" {
		t.Fatalf("note.post requires %v", req)
	}
	if d := note["description"].(string); !strings.Contains(d, "show it to the person") {
		t.Fatalf("note.post's description is %q", d)
	}
	read := byName["roadtrip_trip_read"]["inputSchema"].(map[string]any)["properties"].(map[string]any)
	if read["confirm"] != nil {
		t.Fatal("a read tool offers confirm")
	}
}

// The allowed range is Anthropic's 160.79.104.0/21 and nothing else; an
// absent or unparsable address is outside it.
func TestMCPAddressAllowed(t *testing.T) {
	for v, want := range map[string]bool{
		"160.79.104.0": true, "160.79.111.255": true, " 160.79.104.10 ": true, "::ffff:160.79.105.1": true,
		"160.79.112.0": false, "160.79.103.255": false, "203.0.113.5": false, "": false, "nonsense": false, "::1": false,
	} {
		if got := mcpAddressAllowed(v); got != want {
			t.Errorf("mcpAddressAllowed(%q) = %v, want %v", v, got, want)
		}
	}
}

// A read or change token admits /mcp; an unscoped or backup token does not.
func TestMCPPathAdmitsOnlyReadAndChange(t *testing.T) {
	for scope, want := range map[string]bool{"": false, tokenScopeBackup: false, tokenScopeRead: true, tokenScopeChange: true} {
		if got := (ClientToken{Scope: scope}).admits("/mcp"); got != want {
			t.Errorf("scope %q admits /mcp = %v, want %v", scope, got, want)
		}
	}
}
