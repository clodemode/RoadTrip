package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Private overlay — the EagleLakeRocks dedications pattern.
//
// A checkpoint's street address (a home, a rented cabin) never enters the
// repository or the seed. It lives in $DATA_DIR/private.json on the volume,
// keyed by RIDE and then by checkpoint ord within that ride:
//
//	{"checkpoints": {"3": {"address": "…", "notes": "…"}},
//	 "rides": {"<slug>": {"checkpoints": {"2": {"address": "…"}}}}}
//
// The top-level "checkpoints" block is the shape the file had when the site
// held one ride, and it still means exactly that: it belongs to the FIRST
// ride (RIDE_SLUG) and to no other. Every later ride has its own block under
// "rides". An ord says nothing without its ride, so nothing here hands out an
// entry without being told which ride is asking (forRide).
//
// It is read on each admin request (the file is tiny) and rendered ONLY on
// admin pages — the post form's checkpoint select and the lodging screen.
// Never on /, /legs, /photos or /route.geojson. A missing file is the normal
// state for anyone who clones and runs this, not an error.

const privateFile = "private.json"

type privateCheckpoint struct {
	Address string `json:"address"`
	Notes   string `json:"notes"`
	// For is the name of the stop the entry was filed for. A route choice can
	// put another stop under the same number, so an entry that names its stop
	// is shown only against a stop of that name (onPlan). Empty means the
	// number alone decides, as it always did.
	For string `json:"for,omitempty"`
}

// privateRide is one ride's entries, keyed by checkpoint ord, and its
// bookings' private detail (a confirmation code, a seat), keyed by booking id.
type privateRide struct {
	Checkpoints map[string]privateCheckpoint `json:"checkpoints"`
	Bookings    map[string]privateBooking    `json:"bookings,omitempty"`
}

// privateBooking is what a booking carries that only the trip-keeper sees:
// the confirmation, the seat, a phone number, where to meet the driver.
type privateBooking struct {
	Detail string `json:"detail"`
	Notes  string `json:"notes,omitempty"`
}

type privateData struct {
	// Checkpoints is the first ride's block (see above).
	Checkpoints map[string]privateCheckpoint `json:"checkpoints"`
	// Rides holds every other ride's block, by slug.
	Rides map[string]privateRide `json:"rides,omitempty"`
	// Bookings is only ever read from a pushed one-ride block (privatePushRide);
	// a booking's detail is stored under its ride in Rides, never up here.
	Bookings map[string]privateBooking `json:"bookings,omitempty"`
}

// loadPrivate returns the overlay, or an empty one when the file is absent.
func loadPrivate(dataDir string) (privateData, error) {
	var pd privateData
	raw, err := os.ReadFile(filepath.Join(dataDir, privateFile))
	if os.IsNotExist(err) {
		return pd, nil
	}
	if err != nil {
		return pd, err
	}
	if err := json.Unmarshal(raw, &pd); err != nil {
		return privateData{}, err
	}
	return pd, nil
}

// forRide returns the entries of ONE ride, and it is the only way to read an
// entry. firstRide is RIDE_SLUG: the ride the top-level block belongs to. A
// ride with no block of its own gets nothing — never another ride's.
func (pd privateData) forRide(slug, firstRide string) privateRide {
	if r, ok := pd.Rides[slug]; ok {
		return r
	}
	if slug == firstRide {
		return privateRide{Checkpoints: pd.Checkpoints}
	}
	return privateRide{}
}

// setRide replaces one ride's checkpoint entries and touches no other ride,
// and none of this ride's bookings. The first ride's block stays where it has
// always been, at the top level, so a site with one ride keeps writing the
// file it always wrote.
func (pd *privateData) setRide(slug, firstRide string, cps map[string]privateCheckpoint) {
	if slug == firstRide {
		pd.Checkpoints = cps
		if pr, ok := pd.Rides[slug]; !ok || len(pr.Bookings) == 0 {
			delete(pd.Rides, slug)
		}
		return
	}
	keep := pd.Rides[slug].Bookings
	if len(cps) == 0 && len(keep) == 0 {
		delete(pd.Rides, slug)
		return
	}
	if pd.Rides == nil {
		pd.Rides = map[string]privateRide{}
	}
	pd.Rides[slug] = privateRide{Checkpoints: cps, Bookings: keep}
}

// setBookings replaces one ride's booking detail. The first ride (RIDE_SLUG)
// takes none: its block is the top-level one, which predates bookings, and
// filing one under rides would hide its checkpoints from forRide.
func (pd *privateData) setBookings(slug, firstRide string, bs map[string]privateBooking) error {
	if slug == firstRide {
		if len(bs) == 0 {
			return nil
		}
		return fmt.Errorf("the first ride (%s) carries no booking detail", firstRide)
	}
	pr := pd.Rides[slug]
	pr.Bookings = bs
	if len(pr.Checkpoints) == 0 && len(bs) == 0 {
		delete(pd.Rides, slug)
		return nil
	}
	if pd.Rides == nil {
		pd.Rides = map[string]privateRide{}
	}
	pd.Rides[slug] = pr
	return nil
}

// dropRide removes everything the overlay holds for one ride.
func (pd *privateData) dropRide(slug, firstRide string) {
	if slug == firstRide {
		pd.Checkpoints = nil
	}
	delete(pd.Rides, slug)
}

// entries counts every entry in the overlay, across every ride.
func (pd privateData) entries() int {
	n := len(pd.Checkpoints)
	for _, r := range pd.Rides {
		n += len(r.Checkpoints) + len(r.Bookings)
	}
	return n
}

// addressByOrd flattens one ride's block to ord → address for the templates.
func (pr privateRide) addressByOrd() map[int]string {
	out := map[int]string{}
	for k, v := range pr.Checkpoints {
		if ord, err := strconv.Atoi(k); err == nil && v.Address != "" {
			out[ord] = v.Address
		}
	}
	return out
}

// byOrd flattens one ride's block to ord → the whole entry, for the one
// screen that EDITS it. addressByOrd stays what the post form uses: it
// deliberately exposes the address alone, because that is all that screen has
// business rendering.
func (pr privateRide) byOrd() map[int]privateCheckpoint {
	out := map[int]privateCheckpoint{}
	for k, v := range pr.Checkpoints {
		if ord, err := strconv.Atoi(k); err == nil {
			out[ord] = v
		}
	}
	return out
}

// savePrivate writes the overlay atomically — a temp file alongside it, then a
// rename. The overlay is re-read on EVERY admin request, so a half-written
// file would break the very pages that exist to show it; a rename within the
// directory is the one write a concurrent reader cannot catch mid-way. Mode
// 0600: this is the file the addresses live in.
func savePrivate(dataDir string, pd privateData) error {
	if pd.Checkpoints == nil {
		pd.Checkpoints = map[string]privateCheckpoint{}
	}
	raw, err := json.MarshalIndent(pd, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')

	tmp, err := os.CreateTemp(dataDir, ".private-*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	// A no-op once the rename has happened; what it is really for is every
	// failure path below.
	defer os.Remove(name)

	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	// fsync before the rename: the volume survives a machine restart, and a
	// renamed-but-unflushed file would come back empty.
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, 0o600); err != nil {
		return err
	}
	return os.Rename(name, filepath.Join(dataDir, privateFile))
}

// onPlan is the entries that belong to THIS plan's stops. An entry with no
// For belongs to whatever stop holds its number; an entry with a For belongs
// only to a stop of that name (case aside), and is out of sight, though not
// out of the file, while another stop holds its number. A route choice can do
// that: a visit on the way takes number 7 and the finish becomes 8.
func (pr privateRide) onPlan(legs []Leg) privateRide {
	names := map[string]string{}
	for _, l := range legs {
		for _, c := range l.Checkpoints {
			names[strconv.Itoa(c.Ord)] = c.Name
		}
	}
	out := privateRide{Checkpoints: map[string]privateCheckpoint{}, Bookings: pr.Bookings}
	for k, v := range pr.Checkpoints {
		if v.For == "" || strings.EqualFold(strings.TrimSpace(v.For), names[k]) {
			out.Checkpoints[k] = v
		}
	}
	return out
}
