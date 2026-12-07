package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/cucumber/godog"
)

// Steps for features/a_flagged_post_says_so_to_the_trip_keeper.feature.
type flaggedPostWorld struct {
	app    *App
	cookie *http.Cookie
	post   Post
	page   string
}

func initFlaggedPostScenarios(t *testing.T, sc *godog.ScenarioContext) {
	w := &flaggedPostWorld{}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*w = flaggedPostWorld{}
		return ctx, nil
	})
	sc.Step(`^the embedded seed trip with a note flagged "([^"]*)"$`, func(flag string) error {
		w.app = testApp(t)
		w.cookie = asUser(t, w.app, "kris", roleAdmin)
		if rec := postNote(t, w.app, w.cookie, "", "/driver/post", "Flagged note"); rec.Code >= 400 {
			return fmt.Errorf("post answered %d: %s", rec.Code, firstLine(rec.Body.String()))
		}
		ps, err := w.app.store.Posts(w.app.rideSlug, 0)
		if err != nil {
			return err
		}
		for _, p := range ps {
			if p.Title == "Flagged note" {
				if err := w.app.store.AddPostFlag(p.ID, flag); err != nil {
					return err
				}
				w.post = p
				return nil
			}
		}
		return fmt.Errorf("the note was not saved")
	})
	open := func(c *http.Cookie) error {
		rec := doAs(t, w.app, c, "GET", "/legs/"+w.post.LegSlug, nil)
		if rec.Code != http.StatusOK {
			return fmt.Errorf("leg page answered %d", rec.Code)
		}
		w.page = rec.Body.String()
		return nil
	}
	sc.Step(`^the trip-keeper opens the note's leg page$`, func() error { return open(w.cookie) })
	sc.Step(`^a visitor opens the note's leg page$`, func() error { return open(nil) })
	card := func() (string, error) {
		i := strings.Index(w.page, fmt.Sprintf(`id="post-%d"`, w.post.ID))
		if i < 0 {
			return "", fmt.Errorf("the note's card is not on the page")
		}
		end := strings.Index(w.page[i:], "</article>")
		if end < 0 {
			end = len(w.page) - i
		}
		return w.page[i : i+end], nil
	}
	sc.Step(`^the note is on the page$`, func() error { _, err := card(); return err })
	sc.Step(`^the note's card says "([^"]*)"$`, func(line string) error {
		c, err := card()
		if err != nil {
			return err
		}
		if !strings.Contains(strings.ReplaceAll(c, "&rsquo;", "'"), line) && !strings.Contains(strings.ReplaceAll(c, "&#39;", "'"), line) {
			return fmt.Errorf("the card does not say %q", line)
		}
		return nil
	})
	sc.Step(`^the note's card does not say "([^"]*)"$`, func(line string) error {
		c, err := card()
		if err != nil {
			return err
		}
		if strings.Contains(strings.ReplaceAll(c, "&#39;", "'"), line) {
			return fmt.Errorf("a visitor's card says %q", line)
		}
		return nil
	})
}
