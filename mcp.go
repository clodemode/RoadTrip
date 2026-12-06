package main

// POST /mcp: the change API as an MCP server, for Duet (spec-roadtrip-change-
// api-every-trip-change-is-a-named-op-planned-then-applied-by-its-hash-from-
// the-web-page-or-duet-through-roadtrips-own-mcp-endpoint, item 7).
//
// MCP over streamable HTTP, hand-written: one JSON-RPC 2.0 message per POST,
// answered as application/json, no session, no server-sent events. Methods:
// initialize, notifications/initialized (and any notification: 202, no body),
// ping, tools/list, tools/call. Anything else is -32601.
//
// Each change op is one tool, roadtrip_<op> with its dots as underscores, its
// input schema read off the op's arguments, plus roadtrip_change_audit. A
// write tool without confirm plans; with confirm=<plan_hash> it applies. Both
// go through changeResolve, changePlan and changeApply, the code the
// /driver/change/v1 routes run: there is one write path.
//
// The gate (mcpGate) is the cloud Clode MCP's: a client token with scope read
// or change in Authorization: Bearer, and Fly-Client-IP inside mcpAllowedCIDRs,
// else 403. No session, no push token, no other scope.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"sort"
	"strings"
)

// mcpAllowedCIDRs are the addresses a call to /mcp may come from: Anthropic's
// outbound range, the one the cloud Clode MCP admits. Fly's edge sets
// Fly-Client-IP to the caller's address, so a caller cannot choose it there.
var mcpAllowedCIDRs = []string{"160.79.104.0/21"}

// mcpAllowed is mcpAllowedCIDRs, parsed once.
var mcpAllowed = func() []netip.Prefix {
	out := make([]netip.Prefix, 0, len(mcpAllowedCIDRs))
	for _, c := range mcpAllowedCIDRs {
		out = append(out, netip.MustParsePrefix(c))
	}
	return out
}()

const mcpPath = "/mcp"

// mcpProtocolVersions are the MCP revisions this server speaks, newest first.
// An initialize asking for one of them is answered with it; any other is
// answered with the first.
var mcpProtocolVersions = []string{"2025-06-18", "2025-03-26"}

const mcpAuditTool = "roadtrip_change_audit"

// JSON-RPC 2.0 error codes.
const (
	rpcParseError     = -32700
	rpcInvalidRequest = -32600
	rpcMethodNotFound = -32601
	rpcInvalidParams  = -32602
)

func (a *App) mcpRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST "+mcpPath, a.mcpRoute)
}

// isMCPPath reports whether p is the MCP endpoint.
func isMCPPath(p string) bool { return strings.TrimSuffix(p, "/") == mcpPath }

// mcpAddressAllowed is whether a Fly-Client-IP value lies inside
// mcpAllowedCIDRs. Absent or unparsable is no.
func mcpAddressAllowed(v string) bool {
	ip, err := netip.ParseAddr(strings.TrimSpace(v))
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	for _, p := range mcpAllowed {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// mcpGate names the caller, or answers 403 and says false. The refusal is
// logged with its reason and never the token.
func (a *App) mcpGate(w http.ResponseWriter, r *http.Request) (changeCaller, bool) {
	refuse := func(why string) (changeCaller, bool) {
		log.Printf("refused: %s %s, %s", r.Method, r.URL.Path, why)
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return changeCaller{}, false
	}
	t, ok := a.auth.clientToken(r)
	if !ok || (t.Scope != tokenScopeRead && t.Scope != tokenScopeChange) {
		return refuse("the MCP endpoint takes a client token with scope read or change")
	}
	if !mcpAddressAllowed(r.Header.Get("Fly-Client-IP")) {
		return refuse("client " + t.Label + " called from outside the allowed addresses")
	}
	return changeCaller{Kind: callerToken, Name: t.Label, Scope: t.Scope, Ride: t.Ride}, true
}

// rpcMessage is one JSON-RPC request or notification. A notification has no id.
type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func rpcReply(w http.ResponseWriter, id json.RawMessage, result any, e *rpcError) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	out := map[string]any{"jsonrpc": "2.0", "id": id}
	if e != nil {
		out["error"] = e
	} else {
		out["result"] = result
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *App) mcpRoute(w http.ResponseWriter, r *http.Request) {
	caller, ok := a.mcpGate(w, r)
	if !ok {
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxChangeBytes))
	if err != nil {
		rpcReply(w, nil, nil, &rpcError{Code: rpcParseError, Message: "could not read the body"})
		return
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '[' {
		rpcReply(w, nil, nil, &rpcError{Code: rpcInvalidRequest, Message: "one message per POST: batches are not taken"})
		return
	}
	var msg rpcMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		rpcReply(w, nil, nil, &rpcError{Code: rpcParseError, Message: "the body is not JSON"})
		return
	}
	if msg.JSONRPC != "2.0" || msg.Method == "" {
		rpcReply(w, msg.ID, nil, &rpcError{Code: rpcInvalidRequest, Message: `a request is {"jsonrpc": "2.0", "id": ..., "method": ...}`})
		return
	}
	if len(msg.ID) == 0 || string(msg.ID) == "null" {
		// A notification (notifications/initialized, a cancel) is taken and
		// needs no answer.
		w.WriteHeader(http.StatusAccepted)
		return
	}
	switch msg.Method {
	case "initialize":
		rpcReply(w, msg.ID, mcpInitialize(msg.Params), nil)
	case "ping":
		rpcReply(w, msg.ID, map[string]any{}, nil)
	case "tools/list":
		rpcReply(w, msg.ID, map[string]any{"tools": mcpTools(changeOpList())}, nil)
	case "tools/call":
		res, e := a.mcpCall(caller, msg.Params)
		rpcReply(w, msg.ID, res, e)
	default:
		rpcReply(w, msg.ID, nil, &rpcError{Code: rpcMethodNotFound, Message: "method not found: " + msg.Method})
	}
}

func mcpInitialize(params json.RawMessage) map[string]any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	version := mcpProtocolVersions[0]
	for _, v := range mcpProtocolVersions {
		if v == p.ProtocolVersion {
			version = v
		}
	}
	info := map[string]any{"name": "roadtrip", "title": "RoadTrip", "version": firstOf(buildCommit, "dev")}
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      info,
		"instructions": "RoadTrip's trips: read one with roadtrip_trip_read. A write tool first answers a plan " +
			"and its plan_hash and changes nothing; show the plan to the person, and call the tool again with " +
			"confirm=<plan_hash> only when they agree. roadtrip_change_audit lists what was planned and applied.",
	}
}

// mcpToolName is the tool an op is: roadtrip_ and its name, dots as underscores.
func mcpToolName(op string) string { return "roadtrip_" + strings.ReplaceAll(op, ".", "_") }

// mcpWriteNote is said by every write tool.
const mcpWriteNote = " This tool writes. Called without confirm it changes nothing and answers a plan: a summary, " +
	"before and after, any refusals, and plan_hash: show it to the person, and call again with the same " +
	"arguments and confirm=<plan_hash> only when they agree. A confirm that no longer matches (the trip " +
	"changed) is refused as stale: plan again."

// mcpTools is the tool list for ops, each op's input schema read off its
// arguments, so a new op is a new tool with no change here; then the audit.
func mcpTools(ops []*changeOp) []map[string]any {
	var out []map[string]any
	for _, op := range ops {
		props := map[string]any{}
		required := []string{}
		for _, arg := range op.Args {
			props[arg.Name] = map[string]any{"type": arg.Type, "description": arg.Doc}
			if arg.Required {
				required = append(required, arg.Name)
			}
		}
		desc := op.Doc
		if op.Writes {
			props["confirm"] = map[string]any{"type": "string",
				"description": "the plan_hash of a plan the person has seen and agreed to; leave it out to plan"}
			desc += mcpWriteNote
		}
		sort.Strings(required)
		out = append(out, map[string]any{
			"name":        mcpToolName(op.Name),
			"title":       op.Name,
			"description": desc,
			"inputSchema": map[string]any{"type": "object", "properties": props, "required": required,
				"additionalProperties": false},
			"annotations": map[string]any{"readOnlyHint": !op.Writes, "destructiveHint": false, "openWorldHint": false},
		})
	}
	out = append(out, map[string]any{
		"name":  mcpAuditTool,
		"title": "change audit",
		"description": "Every plan and apply this client may see, newest first: when, by which client, the op, " +
			"its plan_hash and outcome. With id, that one row and its snapshot (what an apply touched, before and after).",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"trip": map[string]any{"type": "string", "description": "only this trip's rows; blank is every trip"},
			"id":   map[string]any{"type": "integer", "description": "one audit row by its id, with its snapshot"},
		}, "required": []string{}, "additionalProperties": false},
		"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
	})
	sort.Slice(out, func(i, j int) bool { return out[i]["name"].(string) < out[j]["name"].(string) })
	return out
}

// mcpOpOf is the op a tool name calls, or nil.
func mcpOpOf(tool string) *changeOp {
	for _, op := range changeOps {
		if mcpToolName(op.Name) == tool {
			return op
		}
	}
	return nil
}

// mcpToolResult is a tool's answer: the outcome's body as structured content
// and as text. An answer other than 200 is a tool error.
func mcpToolResult(o changeOutcome) map[string]any {
	body := o.Body
	text, _ := json.MarshalIndent(body, "", "  ")
	res := map[string]any{"structuredContent": body, "isError": o.Status != http.StatusOK}
	if o.Status != http.StatusOK {
		msg, _ := body["error"].(string)
		text = []byte(fmt.Sprintf("%d %s: %s\n%s", o.Status, http.StatusText(o.Status), msg, text))
	}
	res["content"] = []map[string]any{{"type": "text", "text": string(text)}}
	return res
}

// mcpCall runs tools/call: the audit, a read op, or a write op planned
// (no confirm) or applied (confirm). A JSON-RPC error is only for a call that
// names no tool or whose arguments are not an object; everything the op
// refuses is a tool error the model reads.
func (a *App) mcpCall(c changeCaller, params json.RawMessage) (map[string]any, *rpcError) {
	var p struct {
		Name      string                     `json:"name"`
		Arguments map[string]json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &rpcError{Code: rpcInvalidParams, Message: "params are {\"name\": ..., \"arguments\": {...}}"}
	}
	where := "POST " + mcpPath + " tools/call " + p.Name
	if p.Name == mcpAuditTool {
		var args struct {
			Trip string `json:"trip"`
			ID   int64  `json:"id"`
		}
		raw, _ := json.Marshal(p.Arguments)
		if err := decodeStrict(raw, &args); err != nil {
			return mcpToolResult(*changeFailure(err)), nil
		}
		if args.ID > 0 {
			return mcpToolResult(a.changeAuditRowFor(c, args.ID)), nil
		}
		return mcpToolResult(a.changeAuditFor(c, strings.TrimSpace(args.Trip))), nil
	}
	op := mcpOpOf(p.Name)
	if op == nil {
		return nil, &rpcError{Code: rpcInvalidParams, Message: "no tool " + p.Name + ": tools/list lists them"}
	}
	confirm := ""
	if v, ok := p.Arguments["confirm"]; ok {
		delete(p.Arguments, "confirm")
		if op.Writes {
			if err := json.Unmarshal(v, &confirm); err != nil {
				return mcpToolResult(*changeRefusal(http.StatusBadRequest, "confirm is the plan_hash, a string")), nil
			}
		}
		// A read op's confirm is left in place for parse to refuse as unknown.
		if !op.Writes {
			p.Arguments["confirm"] = v
		}
	}
	raw, _ := json.Marshal(p.Arguments)
	confirm = strings.TrimSpace(confirm)
	call, refused := a.changeResolve(c, op, raw, confirm != "", nil, where)
	if refused != nil {
		return mcpToolResult(*refused), nil
	}
	if confirm != "" {
		return mcpToolResult(a.changeApply(op, call, confirm)), nil
	}
	o := a.changePlan(op, call)
	if !op.Writes && o.Status == http.StatusOK {
		// A read answers what it read, once.
		o.Body = map[string]any{"op": op.Name, "trip": call.Ride, "summary": o.Body["summary"], "read": o.Body["before"],
			"audit_id": o.Body["audit_id"]}
	}
	return mcpToolResult(o), nil
}
