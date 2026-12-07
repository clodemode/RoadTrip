package main

import (
	"fmt"
	"image"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
)

// lastSeamsWorld carries the scenarios of
// features/the_last_privacy_seams_close.feature.
type lastSeamsWorld struct {
	t       *testing.T
	app     *App
	code    int
	seen    []string
	photo   *Photo
	saveErr error
	pos     string
}

func (w *lastSeamsWorld) checkpoint(name string) (*Checkpoint, error) {
	legs, err := w.app.store.Legs(w.app.activeSlug())
	if err != nil {
		return nil, err
	}
	for _, c := range rideCheckpoints(legs) {
		if c.Name == name {
			c := c
			return &c, nil
		}
	}
	return nil, fmt.Errorf("no stop %q on the ride", name)
}

// door is the raw fixture point of a private stop: the store holds only its
// cell, so the door is read from the fixture itself.
var lastSeamsDoors = map[string]LatLng{"Alder": {Lat: 40.1234, Lng: -100.4321}}

func (w *lastSeamsWorld) stamp(name string, at LatLng) error {
	cp, err := w.checkpoint(name)
	if err != nil {
		return err
	}
	rec := arrive(w.t, w.app, cp.ID, url.Values{
		"lat": {strconv.FormatFloat(at.Lat, 'f', -1, 64)},
		"lng": {strconv.FormatFloat(at.Lng, 'f', -1, 64)},
	})
	if rec.Code != 303 {
		return fmt.Errorf("arrive answered %d: %s", rec.Code, rec.Body.String())
	}
	return nil
}

// raw reads the stored point straight from the column, past scanCheckpoint's
// snap: what is on the volume, not what is rendered.
func (w *lastSeamsWorld) raw(name string) (LatLng, error) {
	cp, err := w.checkpoint(name)
	if err != nil {
		return LatLng{}, err
	}
	var p LatLng
	err = w.app.store.db.QueryRow(`SELECT lat,lng FROM checkpoints WHERE id=?`, cp.ID).Scan(&p.Lat, &p.Lng)
	return p, err
}

// watchingReader lists the media folder on its first read, while the upload
// is still arriving.
type watchingReader struct {
	w      *lastSeamsWorld
	body   *strings.Reader
	looked bool
}

func (r *watchingReader) Read(p []byte) (int, error) {
	if !r.looked {
		r.looked = true
		if ents, err := os.ReadDir(r.w.app.mediaDir); err == nil {
			for _, e := range ents {
				r.w.seen = append(r.w.seen, e.Name())
			}
		}
	}
	return r.body.Read(p)
}

func initLastPrivacySeamsScenarios(t *testing.T, sc *godog.ScenarioContext) {
	w := &lastSeamsWorld{t: t}
	sc.Step(`^the fixture trip is the ride the site shows$`, func() error {
		w.app = activeTripApp(t)
		return nil
	})
	sc.Step(`^the public stop "([^"]*)" is stamped arrived with the phone at the private stop "([^"]*)"'s door$`,
		func(stop, private string) error { return w.stamp(stop, lastSeamsDoors[private]) })
	sc.Step(`^the public stop "([^"]*)" is stamped arrived with the phone at ([-0-9.]+), ([-0-9.]+)$`,
		func(stop, lat, lng string) error {
			la, _ := strconv.ParseFloat(lat, 64)
			ln, _ := strconv.ParseFloat(lng, 64)
			return w.stamp(stop, LatLng{Lat: la, Lng: ln})
		})
	sc.Step(`^the stored point for "([^"]*)" is the cell of "([^"]*)"$`, func(stop, private string) error {
		got, err := w.raw(stop)
		if err != nil {
			return err
		}
		door := lastSeamsDoors[private]
		if got.Lat != snap(door.Lat) || got.Lng != snap(door.Lng) {
			return fmt.Errorf("stored %v, %v; want the cell %v, %v", got.Lat, got.Lng, snap(door.Lat), snap(door.Lng))
		}
		return nil
	})
	sc.Step(`^the door of "([^"]*)" is not on the volume for "([^"]*)"$`, func(private, stop string) error {
		got, err := w.raw(stop)
		if err != nil {
			return err
		}
		door := lastSeamsDoors[private]
		if got.Lat == door.Lat || got.Lng == door.Lng {
			return fmt.Errorf("the door %v, %v was written to the volume", door.Lat, door.Lng)
		}
		return nil
	})
	sc.Step(`^the stored point for "([^"]*)" is ([-0-9.]+), ([-0-9.]+)$`, func(stop, lat, lng string) error {
		got, err := w.raw(stop)
		if err != nil {
			return err
		}
		if fmt.Sprint(got.Lat) != lat || fmt.Sprint(got.Lng) != lng {
			return fmt.Errorf("stored %v, %v; want %s, %s", got.Lat, got.Lng, lat, lng)
		}
		return nil
	})
	sc.Step(`^a photo is uploaded and the media folder is looked at while its bytes arrive$`, func() error {
		if err := os.MkdirAll(w.app.mediaDir, 0o755); err != nil {
			return err
		}
		img := image.NewRGBA(image.Rect(0, 0, 64, 48))
		body := string(jpegBytes(t, img, 80))
		w.photo, w.saveErr = w.app.savePhoto(&watchingReader{w: w, body: strings.NewReader(body)}, time.UTC)
		return nil
	})
	sc.Step(`^the media folder held no file while the bytes arrived$`, func() error {
		if len(w.seen) != 0 {
			return fmt.Errorf("the media folder held %v while the upload arrived", w.seen)
		}
		return nil
	})
	sc.Step(`^the photo is saved$`, func() error {
		if w.saveErr != nil || w.photo == nil {
			return fmt.Errorf("save: %v", w.saveErr)
		}
		return nil
	})
	sc.Step(`^Chester's context is built with the phone at the private stop "([^"]*)"'s door$`, func(private string) error {
		door := lastSeamsDoors[private]
		now := time.Date(2030, 5, 1, 12, 0, 0, 0, loadLoc("America/Chicago"))
		cx, err := w.app.chesterContext(now, &door.Lat, &door.Lng)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(cx.Volatile, "\n") {
			if strings.HasPrefix(line, "POSITION: ") {
				w.pos = line
			}
		}
		if w.pos == "" {
			return fmt.Errorf("no POSITION line:\n%s", cx.Volatile)
		}
		return nil
	})
	sc.Step(`^the position line says the point is good to about one kilometre$`, func() error {
		if !strings.Contains(w.pos, "only good to about one kilometre") {
			return fmt.Errorf("position line: %q", w.pos)
		}
		return nil
	})
	sc.Step(`^the position line does not say five kilometres$`, func() error {
		if strings.Contains(w.pos, "five kilometres") {
			return fmt.Errorf("position line: %q", w.pos)
		}
		return nil
	})
}
