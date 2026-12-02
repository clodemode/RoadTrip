package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

// Steps for features/photo_views_and_posts_are_recorded.feature. The record is
// the MELT file sink in a throwaway folder, read back through the signed-in
// GET /driver/melt.json.

type recWorld struct {
	t    *testing.T
	app  *App
	kris *http.Cookie
	post *Post
	last map[string]any
}

func initRecordedScenarios(t *testing.T, sc *godog.ScenarioContext) {
	w := &recWorld{t: t}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*w = recWorld{t: t}
		return ctx, nil
	})
	sc.Step(`^the record is kept in a file, the trip is active and the trip-keeper is signed in$`, func() error {
		w.app = activeTripApp(t)
		w.app.melt = newMeltSinks("", "test", filepath.Join(t.TempDir(), "melt", "roadtrip.jsonl"))
		w.kris = asUser(t, w.app, "kris", roleAdmin)
		return nil
	})
	sc.Step(`^a photo post on the ride the site shows$`, w.photoPost)
	sc.Step(`^a visitor opens its photo page$`, func() error {
		doAs(t, w.app, nil, "GET", fmt.Sprintf("/photo/%d", w.post.ID), nil)
		return nil
	})
	sc.Step(`^a visitor opens the photo page of a post that does not exist$`, func() error {
		doAs(t, w.app, nil, "GET", "/photo/987654", nil)
		return nil
	})
	sc.Step(`^the record holds a "photo_view" with signed_in (true|false) and status (\d+)$`, func(in string, status int) error {
		r, err := w.one("photo_view")
		if err != nil {
			return err
		}
		if fmt.Sprint(r["signed_in"]) != in || fmt.Sprint(r["status"]) != strconv.Itoa(status) {
			return fmt.Errorf("the record is %v", r)
		}
		return nil
	})
	sc.Step(`^the trip-keeper sends a post with the title "([^"]*)" and no photo$`, w.send)
	sc.Step(`^the record holds a "post_refused" with reason "([^"]*)" and a time in milliseconds$`, func(reason string) error {
		r, err := w.one("post_refused")
		if err != nil {
			return err
		}
		if r["reason"] != reason {
			return fmt.Errorf("the reason is %v, want %q: %v", r["reason"], reason, r)
		}
		if _, ok := r["ms"].(float64); !ok {
			return fmt.Errorf("no ms: %v", r)
		}
		return nil
	})
	sc.Step(`^the record holds a "post_created" with its size in bytes and a time in milliseconds$`, func() error {
		r, err := w.one("post_created")
		if err != nil {
			return err
		}
		if b, ok := r["bytes"].(float64); !ok || b <= 0 {
			return fmt.Errorf("no size: %v", r)
		}
		if _, ok := r["ms"].(float64); !ok {
			return fmt.Errorf("no ms: %v", r)
		}
		return nil
	})
	sc.Step(`^that record holds no title, body or position$`, func() error {
		for _, k := range []string{"title", "body", "lat", "lng", "caption"} {
			if _, ok := w.last[k]; ok {
				return fmt.Errorf("the record kept %s: %v", k, w.last)
			}
		}
		if strings.Contains(fmt.Sprint(w.last), "a note from the road") {
			return fmt.Errorf("the record carries the title: %v", w.last)
		}
		return nil
	})
}

func (w *recWorld) photoPost() error {
	sha := fmt.Sprintf("%016x%048x", 0xbeef1, 0)
	ph := &Photo{Path: "2026/11/" + sha[:16] + ".jpg", ThumbPath: "2026/11/" + sha[:16] + "_t.jpg",
		TZ: "America/Chicago", Width: 800, Height: 600, SHA256: sha}
	if err := w.app.store.CreatePhoto(ph); err != nil {
		return err
	}
	legs := mustLegs(w.t, w.app, w.app.activeSlug())
	p := &Post{LegID: legs[0].ID, Kind: "photo", Title: "a view", TZ: "America/Chicago",
		OccurredAt: utcString(time.Now().Add(-time.Hour)), PhotoID: ph.ID, PinSource: pinNone}
	if err := w.app.store.CreatePost(p); err != nil {
		return err
	}
	w.post = p
	return nil
}

func (w *recWorld) send(title string) error {
	legs := mustLegs(w.t, w.app, w.app.activeSlug())
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("leg_id", strconv.FormatInt(legs[0].ID, 10))
	_ = mw.WriteField("kind", "note")
	_ = mw.WriteField("title", title)
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/driver/post", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(w.kris)
	rec := httptest.NewRecorder()
	w.app.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		return fmt.Errorf("the post answered %d: %s", rec.Code, firstLine(rec.Body.String()))
	}
	return nil
}

// one waits briefly for the background writer, then returns the newest record.
func (w *recWorld) one(event string) (map[string]any, error) {
	for i := 0; i < 100; i++ {
		rec := doAs(w.t, w.app, w.kris, "GET", "/driver/melt.json?stream=all&n=200&event="+url.QueryEscape(event), nil)
		var doc struct {
			Records []map[string]any `json:"records"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &doc)
		if len(doc.Records) > 0 {
			w.last = doc.Records[len(doc.Records)-1]
			return w.last, nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return nil, fmt.Errorf("no %s record reached the file", event)
}
