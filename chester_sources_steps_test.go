package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/cucumber/godog"
)

// Steps for features/chester_names_its_sources_and_models.feature. The
// Messages API is the apiStub of chester_test.go; nothing reaches Anthropic.

type sourcesWorld struct {
	t       *testing.T
	env     map[string]string
	results []any
	script  []http.HandlerFunc
	stub    *apiStub
	app     *App
	page    string
}

func initChesterSourcesScenarios(t *testing.T, sc *godog.ScenarioContext) {
	w := &sourcesWorld{t: t}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*w = sourcesWorld{t: t, env: map[string]string{}}
		return ctx, nil
	})
	sc.Step(`^the web search returns "([^"]*)" at "([^"]*)"$`, func(title, addr string) error {
		w.results = append(w.results, map[string]any{"type": "web_search_result", "url": addr,
			"title": title, "encrypted_content": "c3R1Yg==", "page_age": nil})
		return nil
	})
	sc.Step(`^the model then answers "([^"]*)"$`, w.answers)
	sc.Step(`^Chester's quick model is "([^"]*)"$`, func(m string) error { w.env["CHESTER_MODEL_QUICK"] = m; return nil })
	sc.Step(`^Chester's backup model is "([^"]*)"$`, func(m string) error { w.env["CHESTER_MODEL_BACKUP"] = m; return nil })
	sc.Step(`^the API answers with 503 before the answer begins$`, func() error {
		w.script = append(w.script, func(rw http.ResponseWriter, r *http.Request) {
			rw.Header().Set("x-should-retry", "false")
			apiError(http.StatusServiceUnavailable, "overloaded_error", "unavailable")(rw, r)
		})
		return nil
	})
	sc.Step(`^the driver asks Chester "([^"]*)"$`, w.ask)
	sc.Step(`^the row keeps (\d+) sources?, "([^"]*)" at "([^"]*)"$`, w.rowKeeps)
	sc.Step(`^the log page links "([^"]*)" under the answer$`, w.logLinks)
	sc.Step(`^the log page does not show "([^"]*)"$`, w.logLacks)
	sc.Step(`^the log export lists the source "([^"]*)"$`, w.exportLists)
	sc.Step(`^request (\d+) (carries|does not carry) the default fallback$`, w.fallback)
	sc.Step(`^the driver opens the Chester page$`, func() error {
		w.stub = newAPIStub(w.t)
		w.app = activeTripApp(w.t)
		w.app.chester = newChester(chesterEnv(w.t, w.stub, w.env))
		w.page = send(w.t, w.app, "GET", "/chester", testToken, "", nil).Body.String()
		return nil
	})
	sc.Step(`^the footer says "([^"]*)"$`, func(s string) error {
		i := strings.Index(w.page, `class="ch-foot"`)
		if i < 0 || !strings.Contains(w.page[i:], s) {
			return fmt.Errorf("the Chester page footer does not say %q", s)
		}
		return nil
	})
}

// answers is one whole turn: the web search the scenario set up, if any, then
// the words, on whichever model the request named.
func (w *sourcesWorld) answers(text string) error {
	results := w.results
	w.script = append(w.script, func(rw http.ResponseWriter, r *http.Request) {
		model := stubModel
		if req := w.stub.requests(); len(req) > 0 {
			var body struct{ Model string }
			_ = json.Unmarshal(req[len(req)-1].Body, &body)
			model = firstOf(body.Model, stubModel)
		}
		parts := []any{evStart(model, 150, 0, 0)}
		idx, searches := 0, 0
		if len(results) > 0 {
			parts = append(parts, evBlock(0, map[string]any{"type": "server_tool_use", "id": "srvtoolu_1", "name": "web_search", "input": map[string]any{}},
				map[string]any{"type": "input_json_delta", "partial_json": `{"query": "fuel"}`}))
			parts = append(parts, evBlock(1, map[string]any{"type": "web_search_tool_result", "tool_use_id": "srvtoolu_1", "content": results}))
			idx, searches = 2, 1
		}
		parts = append(parts, evText(idx, text), evEnd("end_turn", 10, searches, nil))
		stream(events(parts...)...)(rw, r)
	})
	return nil
}

func (w *sourcesWorld) ask(q string) error {
	w.stub = newAPIStub(w.t, w.script...)
	w.app = activeTripApp(w.t)
	w.app.chester = newChester(chesterEnv(w.t, w.stub, w.env))
	if rec := askForm(w.t, w.app, url.Values{"q": {q}}); rec.Code != http.StatusOK {
		return fmt.Errorf("ask: %d %s", rec.Code, rec.Body.String())
	}
	return nil
}

func (w *sourcesWorld) row() (ChesterQuery, error) {
	rows, err := w.app.store.ChesterQueries(0)
	if err != nil || len(rows) != 1 {
		return ChesterQuery{}, fmt.Errorf("want one row, got %d (%v)", len(rows), err)
	}
	return rows[0], nil
}

func (w *sourcesWorld) rowKeeps(n int, title, addr string) error {
	r, err := w.row()
	if err != nil {
		return err
	}
	if len(r.Sources) != n || r.Sources[0].Title != title || r.Sources[0].URL != addr {
		return fmt.Errorf("the row keeps %+v, want %d source(s), %q at %q", r.Sources, n, title, addr)
	}
	return nil
}

func (w *sourcesWorld) logPage() string {
	return send(w.t, w.app, "GET", "/driver/chester/log", testToken, "", nil).Body.String()
}

func (w *sourcesWorld) logLinks(addr string) error {
	page := w.logPage()
	ans := strings.Index(page, "ch-answer-log")
	link := strings.Index(page, `href="`+addr+`"`)
	if ans < 0 || link < ans {
		return fmt.Errorf("the log page does not link %q under the answer", addr)
	}
	return nil
}

func (w *sourcesWorld) logLacks(s string) error {
	if strings.Contains(w.logPage(), s) {
		return fmt.Errorf("the log page shows %q", s)
	}
	return nil
}

func (w *sourcesWorld) exportLists(addr string) error {
	var export struct {
		Queries []struct {
			Sources []chesterSource `json:"sources"`
		} `json:"queries"`
	}
	body := send(w.t, w.app, "GET", "/driver/chester/log.json", testToken, "", nil).Body.Bytes()
	if err := json.Unmarshal(body, &export); err != nil || len(export.Queries) != 1 {
		return fmt.Errorf("log.json: %v: %s", err, body)
	}
	for _, s := range export.Queries[0].Sources {
		if s.URL == addr {
			return nil
		}
	}
	return fmt.Errorf("the export lists sources %+v, not %q", export.Queries[0].Sources, addr)
}

func (w *sourcesWorld) fallback(n int, verb string) error {
	reqs := w.stub.requests()
	if n < 1 || n > len(reqs) {
		return fmt.Errorf("there is no request %d of %d", n, len(reqs))
	}
	var body struct {
		Fallbacks json.RawMessage `json:"fallbacks"`
	}
	_ = json.Unmarshal(reqs[n-1].Body, &body)
	sent := len(body.Fallbacks) > 0 && string(body.Fallbacks) != "null"
	beta := strings.Contains(reqs[n-1].Header.Get("anthropic-beta"), "server-side-fallback")
	if want := verb == "carries"; sent != want || beta != want {
		return fmt.Errorf("request %d: fallbacks sent %v, beta %v, want %v", n, sent, beta, want)
	}
	return nil
}
