package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cucumber/godog"
)

// The addresses mcp_endpoint.feature calls from: one inside Anthropic's
// 160.79.104.0/21, one in a documentation range outside it.
const (
	mcpTestInside  = "160.79.104.10"
	mcpTestOutside = "203.0.113.5"
)

// mcpWorld is mcp_endpoint.feature's own state. It shares the audit world
// (the app, the last answer, "the site answers") and the token world (each
// client's forged secret).
type mcpWorld struct {
	answer map[string]any // the last JSON-RPC answer
	label  string         // the client of the last tool call
	tool   string
	args   map[string]any
	hash   string // the plan hash the last write tool answered
}

func initMCPEndpointScenarios(t *testing.T, sc *godog.ScenarioContext, w *auditWorld, tw *tokenWorld) {
	mw := &mcpWorld{}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*mw = mcpWorld{}
		return ctx, nil
	})

	// post sends one JSON-RPC message to /mcp with token (raw, "" for none)
	// from address ip ("" for no Fly-Client-IP header).
	post := func(token, ip string, msg map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(msg)
		req := httptest.NewRequest("POST", "/mcp", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if ip != "" {
			req.Header.Set("Fly-Client-IP", ip)
		}
		rec := httptest.NewRecorder()
		w.app.routes().ServeHTTP(rec, req)
		w.rec = rec
		mw.answer = nil
		_ = json.Unmarshal(rec.Body.Bytes(), &mw.answer)
		return rec
	}
	nextID := 0
	call := func(label, method string, params map[string]any) {
		nextID++
		msg := map[string]any{"jsonrpc": "2.0", "id": nextID, "method": method}
		if params != nil {
			msg["params"] = params
		}
		post(tw.secrets[label], mcpTestInside, msg)
	}
	result := func() (map[string]any, error) {
		if w.rec.Code != http.StatusOK {
			return nil, fmt.Errorf("/mcp answered %d: %s", w.rec.Code, firstLine(w.rec.Body.String()))
		}
		res, ok := mw.answer["result"].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("the MCP answer has no result: %s", firstLine(w.rec.Body.String()))
		}
		return res, nil
	}
	callTool := func(label, tool string, args map[string]any) {
		mw.label, mw.tool, mw.args = label, tool, args
		call(label, "tools/call", map[string]any{"name": tool, "arguments": args})
		if res, err := result(); err == nil {
			if st, ok := res["structuredContent"].(map[string]any); ok {
				if h, ok := st["plan_hash"].(string); ok && h != "" {
					mw.hash = h
				}
			}
		}
	}
	// toolOK is the structured content of a tool answer that is not an error.
	toolOK := func() (map[string]any, error) {
		res, err := result()
		if err != nil {
			return nil, err
		}
		if isErr, _ := res["isError"].(bool); isErr {
			return nil, fmt.Errorf("the tool answered an error: %v", res["content"])
		}
		sc, ok := res["structuredContent"].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("the tool answered no structured content: %v", res)
		}
		return sc, nil
	}
	toolText := func(res map[string]any) string {
		var b strings.Builder
		items, _ := res["content"].([]any)
		for _, it := range items {
			if m, ok := it.(map[string]any); ok {
				if s, ok := m["text"].(string); ok {
					b.WriteString(s)
				}
			}
		}
		return b.String()
	}
	tools := func() ([]map[string]any, error) {
		res, err := result()
		if err != nil {
			return nil, err
		}
		raw, _ := res["tools"].([]any)
		var out []map[string]any
		for _, r := range raw {
			if m, ok := r.(map[string]any); ok {
				out = append(out, m)
			}
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("tools/list answered no tools")
		}
		return out, nil
	}

	sc.Step(`^"([^"]*)" calls MCP method "([^"]*)" from an Anthropic address$`, func(label, method string) {
		var params map[string]any
		if method == "initialize" {
			params = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
				"clientInfo": map[string]any{"name": "invented-client", "version": "0"}}
		}
		call(label, method, params)
	})
	sc.Step(`^the MCP answer carries protocol version "([^"]*)" and server name "([^"]*)"$`, func(version, name string) error {
		res, err := result()
		if err != nil {
			return err
		}
		if got, _ := res["protocolVersion"].(string); got != version {
			return fmt.Errorf("the protocol version is %q, want %q", got, version)
		}
		info, _ := res["serverInfo"].(map[string]any)
		if got, _ := info["name"].(string); got != name {
			return fmt.Errorf("the server name is %q, want %q", got, name)
		}
		return nil
	})
	sc.Step(`^the MCP answer says the server has tools$`, func() error {
		res, err := result()
		if err != nil {
			return err
		}
		caps, _ := res["capabilities"].(map[string]any)
		if _, ok := caps["tools"].(map[string]any); !ok {
			return fmt.Errorf("the capabilities name no tools: %v", res["capabilities"])
		}
		return nil
	})
	sc.Step(`^"([^"]*)" sends MCP notification "([^"]*)" from an Anthropic address$`, func(label, method string) {
		post(tw.secrets[label], mcpTestInside, map[string]any{"jsonrpc": "2.0", "method": method})
	})
	sc.Step(`^the site answers 202 with no body$`, func() error {
		if w.rec.Code != http.StatusAccepted || w.rec.Body.Len() != 0 {
			return fmt.Errorf("answered %d with %d bytes: %s", w.rec.Code, w.rec.Body.Len(), firstLine(w.rec.Body.String()))
		}
		return nil
	})
	sc.Step(`^the tools include "([^"]*)", "([^"]*)", "([^"]*)" and "([^"]*)"$`, func(a, b, c, d string) error {
		list, err := tools()
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for _, tl := range list {
			n, _ := tl["name"].(string)
			have[n] = true
		}
		for _, want := range []string{a, b, c, d} {
			if !have[want] {
				return fmt.Errorf("the tools do not include %s", want)
			}
		}
		// One tool per op, and the audit: the list is read off the registry.
		if len(list) != len(changeOps)+1 {
			return fmt.Errorf("%d tools for %d ops and the audit", len(list), len(changeOps))
		}
		return nil
	})
	sc.Step(`^each tool has an object input schema naming the op's arguments$`, func() error {
		list, err := tools()
		if err != nil {
			return err
		}
		for _, tl := range list {
			name, _ := tl["name"].(string)
			schema, _ := tl["inputSchema"].(map[string]any)
			if typ, _ := schema["type"].(string); typ != "object" {
				return fmt.Errorf("tool %s has no object input schema: %v", name, tl["inputSchema"])
			}
			props, _ := schema["properties"].(map[string]any)
			want := []string{"trip"}
			if op := mcpOpOf(name); op != nil {
				want = nil
				for _, arg := range op.Args {
					want = append(want, arg.Name)
				}
			}
			for _, arg := range want {
				if _, ok := props[arg]; !ok {
					return fmt.Errorf("tool %s does not name the argument %s", name, arg)
				}
			}
			if d, _ := tl["description"].(string); strings.TrimSpace(d) == "" {
				return fmt.Errorf("tool %s has no description", name)
			}
		}
		return nil
	})
	sc.Step(`^each write tool takes "confirm" and says to show the plan before calling again with it$`, func() error {
		list, err := tools()
		if err != nil {
			return err
		}
		writes := 0
		for _, tl := range list {
			name, _ := tl["name"].(string)
			schema, _ := tl["inputSchema"].(map[string]any)
			props, _ := schema["properties"].(map[string]any)
			_, hasConfirm := props["confirm"]
			op := mcpOpOf(name)
			isWrite := op != nil && op.Writes
			if hasConfirm != isWrite {
				return fmt.Errorf("tool %s: confirm offered %v, writes %v", name, hasConfirm, isWrite)
			}
			if !isWrite {
				continue
			}
			writes++
			d, _ := tl["description"].(string)
			if !strings.Contains(d, "show it to the person") || !strings.Contains(d, "confirm=<plan_hash>") {
				return fmt.Errorf("tool %s does not say to show the plan first: %q", name, d)
			}
		}
		want := 0
		for _, op := range changeOps {
			if op.Writes {
				want++
			}
		}
		if writes != want || writes < 2 {
			return fmt.Errorf("%d write tools, want %d", writes, want)
		}
		return nil
	})

	departTool := func(label, tool, trip, at string) {
		callTool(label, tool, map[string]any{"trip": trip, "at": at})
	}
	sc.Step(`^"([^"]*)" calls tool "([^"]*)" on "([^"]*)" at "([^"]*)" from an Anthropic address$`, departTool)
	sc.Step(`^"([^"]*)" has called tool "([^"]*)" on "([^"]*)" at "([^"]*)" from an Anthropic address$`, func(label, tool, trip, at string) error {
		departTool(label, tool, trip, at)
		_, err := toolOK()
		if err == nil && mw.hash == "" {
			err = fmt.Errorf("the tool answered no plan hash")
		}
		return err
	})
	sc.Step(`^"([^"]*)" has called tool "roadtrip_stop_arrive" at airport B on "([^"]*)" at "([^"]*)" from an Anthropic address$`, func(label, trip, at string) error {
		n, err := changeStopNumber(trip, "airport B")
		if err != nil {
			return err
		}
		callTool(label, "roadtrip_stop_arrive", map[string]any{"trip": trip, "stop": n, "at": at})
		if _, err := toolOK(); err != nil {
			return err
		}
		if mw.hash == "" {
			return fmt.Errorf("the tool answered no plan hash")
		}
		return nil
	})
	sc.Step(`^"([^"]*)" calls tool "([^"]*)" on "([^"]*)" from an Anthropic address$`, func(label, tool, trip string) {
		callTool(label, tool, map[string]any{"trip": trip})
	})
	sc.Step(`^"([^"]*)" calls tool "([^"]*)" from an Anthropic address$`, func(label, tool string) {
		callTool(label, tool, map[string]any{})
	})
	sc.Step(`^"([^"]*)" calls it again with confirm set to that plan hash$`, func(label string) {
		args := map[string]any{"confirm": mw.hash}
		for k, v := range mw.args {
			args[k] = v
		}
		callTool(label, mw.tool, args)
	})
	sc.Step(`^the tool answers a plan hash and the summary "([^"]*)"$`, func(want string) error {
		out, err := toolOK()
		if err != nil {
			return err
		}
		if h, _ := out["plan_hash"].(string); h == "" {
			return fmt.Errorf("the tool answered no plan hash: %v", out)
		}
		if got, _ := out["summary"].(string); got != want {
			return fmt.Errorf("the summary is %q, want %q", got, want)
		}
		return nil
	})
	sc.Step(`^the tool answers that it was applied$`, func() error {
		out, err := toolOK()
		if err != nil {
			return err
		}
		if got, _ := out["status"].(string); got != "applied" {
			return fmt.Errorf("the tool answered status %q: %v", got, out)
		}
		return nil
	})
	sc.Step(`^the tool answers an error saying "([^"]*)"$`, func(says string) error {
		res, err := result()
		if err != nil {
			return err
		}
		if isErr, _ := res["isError"].(bool); !isErr {
			return fmt.Errorf("the tool answered no error: %v", res)
		}
		if text := toolText(res); !strings.Contains(text, says) {
			return fmt.Errorf("the error says %q, want it to say %q", text, says)
		}
		return nil
	})
	sc.Step(`^the tool answers stops P, Q and R$`, func() error {
		out, err := toolOK()
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(out["read"])
		var doc tripRead
		if err := json.Unmarshal(raw, &doc); err != nil {
			return err
		}
		var names []string
		for _, d := range doc.Days {
			for _, s := range d.Stops {
				names = append(names, s.Name)
			}
		}
		if strings.Join(names, ",") != "P,Q,R" {
			return fmt.Errorf("the stops are %v", names)
		}
		return nil
	})
	sc.Step(`^no private address is in the MCP answer$`, func() error {
		body := w.rec.Body.String()
		if strings.Contains(body, changePrivateAddress) || strings.Contains(body, "invented host note") {
			return fmt.Errorf("the MCP answer carries the private overlay")
		}
		return nil
	})
	sc.Step(`^the tool answers an audit row by "([^"]*)" for "([^"]*)"$`, func(caller, op string) error {
		out, err := toolOK()
		if err != nil {
			return err
		}
		rows, _ := out["audit"].([]any)
		for _, r := range rows {
			m, _ := r.(map[string]any)
			if m["caller"] == caller && m["op"] == op {
				return nil
			}
		}
		return fmt.Errorf("the audit holds no row by %s for %s: %v", caller, op, rows)
	})

	sc.Step(`^(a caller with no token|the fixed push token|"[^"]*") posts an MCP "([^"]*)" from (an Anthropic address|an address outside it|no address at all)$`, func(who, method, where string) {
		token := ""
		switch {
		case who == "the fixed push token":
			token = testToken
		case strings.HasPrefix(who, `"`):
			token = tw.secrets[strings.Trim(who, `"`)]
		}
		ip := ""
		switch where {
		case "an Anthropic address":
			ip = mcpTestInside
		case "an address outside it":
			ip = mcpTestOutside
		}
		buf := &bytes.Buffer{}
		old := log.Writer()
		log.SetOutput(buf)
		tw.logBuf, tw.oldLog = buf, func() { log.SetOutput(old) }
		post(token, ip, map[string]any{"jsonrpc": "2.0", "id": 1, "method": method})
	})
	sc.Step(`^the log says the MCP gate refused and names no token$`, func() error {
		out := tw.logBuf.String()
		if !strings.Contains(out, "refused") || !strings.Contains(out, "/mcp") {
			return fmt.Errorf("the log does not say /mcp refused:\n%s", out)
		}
		if strings.Contains(out, testToken) {
			return fmt.Errorf("the log names the push token")
		}
		for label, secret := range tw.secrets {
			if strings.Contains(out, secret) || strings.Contains(out, tokenHash(secret)) {
				return fmt.Errorf("the log names %s's token or its hash", label)
			}
		}
		return nil
	})
	sc.Step(`^the MCP answer is the JSON-RPC error (-?\d+)$`, func(code int) error {
		if w.rec.Code != http.StatusOK {
			return fmt.Errorf("/mcp answered %d: %s", w.rec.Code, firstLine(w.rec.Body.String()))
		}
		e, ok := mw.answer["error"].(map[string]any)
		if !ok {
			return fmt.Errorf("the MCP answer is no error: %s", firstLine(w.rec.Body.String()))
		}
		if got, _ := e["code"].(float64); int(got) != code {
			return fmt.Errorf("the error code is %v, want %d", e["code"], code)
		}
		return nil
	})
}
