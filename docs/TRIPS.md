# Trips

How a trip gets onto a RoadTrip instance, the trip document, route options, and what a saved plan change may and may not touch. Start with the [README](../README.md).

## Trips on the volume

The repository is public; a trip is not — where it starts and ends, and when.
So a new trip is **not** added to `seed/`. It is one GeoJSON document on the
volume, `$DATA_DIR/trips/<slug>.geojson`, and it gets there by push:

```bash
H="Authorization: Bearer $PUSH_TOKEN"; S=https://your-site.example   # your own origin

# the whole trip document; parsed completely before a byte is written
curl -s -H "$H" -H 'Content-Type: application/geo+json' --data-binary @trip.geojson $S/driver/trip

# make it the ride the site shows (or add ?activate=1 to the push)
curl -s -H "$H" -X POST -d slug=<slug> $S/driver/ride/active
curl -s -H "$H" -X POST -d clear=1 $S/driver/ride/active     # back to RIDE_SLUG

# every ride in the database, its row counts, and which one is showing
curl -s -H "$H" $S/driver/rides.json
```

A push is applied in the same request — the file is written atomically and the
ride is created or refreshed at once — because a suspended machine never
re-runs boot, and "it loads on the next boot" would mean "on the next deploy".
Boot does read `trips/*.geojson` too, after the embedded seeds and through the
same path, so a fresh machine or a restored volume comes up whole; a file that
will not load is logged and skipped, never fatal. The slug is `[a-z0-9-]` and
becomes the file name; a slug that belongs to an embedded ride is refused.

**A ride can be private.** The ride block may say `"visibility": "private"`
(or `"public"`; any other value refuses the push whole). It is stored with the
ride, in `meta` as `ride_visibility:<slug>`, on a push and on boot alike, and
a document that says nothing about visibility leaves the stored mark as it is,
so a re-push never opens a private ride. A ride is public unless marked.
`POST /driver/ride/<slug>/visibility` (`visibility=private|public`) sets it
by hand, and `/driver/rides.json` lists each ride's. A visitor is told nothing
of a private ride: not its name, dates, plan, map, photos (`/media/` included),
music, card or picker entry, whatever `?ride=` asks for. While the ride the
site shows is private, the public pages are drawn from the most recent public
ride that started before it, or `/` is a plain page when there is none. The
signed-in trip-keeper sees everything, and the driver pages keep working on the
private ride. `SITE_VISIBILITY` still closes the whole site above all of this.

**A leg line has to be where its leg is.** A pushed or volume-loaded document
is refused when a leg line's first or last point is more than **50 km** from
the checkpoint at that end of the leg (a leg ends at the last checkpoint filed
on it and starts where the leg before it ended; the first leg starts at its own
first checkpoint). A routed line ends at its checkpoint, so the margin is
generous on purpose: what it catches is a line written `[lat, lng]`, which at
longitudes inside ±90 passes the range check and draws on the wrong side of the
planet. The refusal names the leg and never a coordinate. A leg with no
checkpoint at either end is refused too, because nothing could place its line.
The same check runs on a saved selection. The embedded seed passes it (a test holds that), though boot does not run it
on an embedded seed.

**Every stop is navigable before a trip goes live** (Kris, 2026-11-18: "Must use
precise addresses for navigation."). A stop is a destination and needs a precise
address, which lives in the private overlay, never in the trip document. One
function, `navTarget`, says how a stop is navigated: by an **address** (an
overlay entry for it), by **point** (the document says `"nav": "point"` on the
checkpoint feature: a trailhead or a border crossing with no street address), or
**none**. Every Navigate link, the push's check and `/driver/ready` ask it, so
they cannot disagree. A stop with target none shows no Navigate links and says
"No address on file"; it is never linked by a guess. A routing point is a
swing-past point, never a stop, and is not held to the rule. The start, and a stop
already arrived at or passed, are not asked.

- `POST /driver/trip` stores the plan either way and answers `"needs_address"`:
  the names of the stops with target none (an empty list when none), so the
  overlay may arrive second. The Plan page and the driver screen say the same.
- `?activate=1` on a push, and `POST /driver/ride/active`, answer **409** with the
  same list while any stop has target none. An embedded ride is exempt, and the
  check never runs at boot, so no ride already on the volume is refused.
- `GET /driver/ready` lists each stop in order with where Navigate will go, the
  three links to open, and a **Checked** tick kept on the server (it clears when
  the stop's name, point or address changes). The check is the trip-keeper
  opening the link; no geocoder is called. A trip is not ready until each is
  ticked.

**The active ride** is a row in the `meta` table, read per request: the ride
the site shows. It is what a visitor sees and what the push token writes to.
Setting it moves the visitor's pages together. The ride that stops being shown
is not touched: it stays in the database whole. It moves nobody's chosen trip.

## My trip

Several trips run at once, and each signed-in person works on their own
(`my_ride.go`, `features/concurrent_travellers.feature`). **My trip** is, for a
signed-in person:

1. the trip they chose with `POST /driver/ride/mine` (`ride=<slug>`), kept per
   person in `meta` as `user_ride:<username>`, while it is still in the
   database and they may ride it;
2. else, for a driver: the ride the site shows when they are assigned to it,
   otherwise the first trip they are assigned to that is active, otherwise the
   first trip they are assigned to;
3. else the ride the site shows.

Every signed-in route works on my trip: the driver screen, `hud.json`, the post
form, check-ins, a dropped pin, a track play's trail point, lodging, Ready to
go, Today, the plan tools, the routing points, Chester and its preferences, the
ETA ledger, the photo page and `posts.json`. A post or checkpoint taken by its
number is found only on my trip. A page with no `?ride=` (the Ride page, the
Plan page) is drawn from my trip too; a visitor and the push token always get
the ride the site shows. Nothing in any address names the trip a write lands
on: a `?ride=` on a write is never read.

**Trip state** is a trip's own: *finished* (its last stop is reached),
*planning* (not started, not opened, and its start date after today, in its
own zone), else *active*. Several trips may be active at once. The driver
screen lists **My trips** with that word beside each and a button to work on
it. A driver is offered only the trips they are assigned to; an admin, every
trip on the volume. A private trip is never named to a signed-in driver who is
not assigned to it.

To keep a trip for another traveller, an admin chooses it as their trip, then
drops a pin where the traveller says they are and uses the plan tools. No
other route is needed.

**Looking at another trip** never moves the active ride. The Ride page (and a
leg page) carries a **Trip** picker, a plain `GET ?ride=<slug>`, grouped
Current, Next and Past by start date against the active ride. A visitor is
offered the current trip and the past ones; a next trip is where someone will
be and when, so it is offered only to a signed-in user who may ride it, and a
visitor who asks for one by slug is shown the current trip as if nothing was
asked. A page drawn from another trip says so, links back to the current one,
and carries none of the ride's tools. The trip-keeper's switch that *does*
move the active ride (what a visitor sees) is on the Plan and Driver pages. Both lists are the trips
on the volume plus the active ride (`ridepick.go`).

## Owner and Home

Every ride has an owner, a username, kept in `meta` as `ride_owner:<slug>`.
A trip document may name it in `ride.owner` (any user of the site); with none
the ride keeps the owner it has, else the signed-in pusher owns it, else the
first admin. Boot gives every ride with no owner the first admin, once. The
Ride page's cast line reads the owner's display name.

A checkpoint may say `"place": "home"` (or another key the owner saved) in
place of coordinates and a name:

```json
{"type": "Feature", "geometry": null,
 "properties": {"kind": "checkpoint", "place": "home", "order": 1, "leg": 1, "tz": "America/Chicago"}}
```

At push it is resolved through the OWNER's profile (`profile.go`): the name is
the place's label unless the feature gives one, the point is the place's
point snapped to the fuzz grid before the trip file is written (precision is
forced to `fuzzed`), and Navigate goes to the place's address. No private
overlay entry is needed for it, and one filed under its number is not used. A
push naming a place the owner has not saved (or saved with no point) is
refused, 400, naming the key. The point is taken at push: when the owner
moves Home, push the trip again to move its open stops (arrived stops never
move). The synthetic `testdata/home-loop-fixture.geojson` is the shape.

## Options

A trip document is the seed shape plus three optional top-level keys:

```json
"avg_mph": 60, "long_day_hours": 9.5,
"options": [{"id": "day2", "title": "Day 2 route", "default": "a",
             "choices": [{"id": "a", "label": "…", "detail": "…"}, {"id": "b", "label": "…"}]}]
```

A feature whose properties carry `"option"` and `"choice"` belongs to that
choice only; a feature without them is part of every plan. Two roads for one
day are two `LineString`s with the same `leg` and different choices. A choice
may add a day and a checkpoint — then the checkpoints after it are written once
per choice, with the `order` each has under that choice.

A fork can change more than one thing at once: where the first night is spent
changes the road of day 1 *and* which day-2 roads make sense. So a feature may
carry `"when": {"day1": "pawilds", "night1": "charleston"}` and belong to the
plans where every option named holds that choice (`option` + `choice` is the
one-pair spelling of the same thing). An option may carry a `"when"` too:
`{"id": "day2", "when": {"night1": "greensburg"}, …}` is **in force** only
while Night 1 is Greensburg, and otherwise it is off the plan page and every
feature that names it is off the plan. An option may only name options
declared before it. A push checks the document under every combination of
choices (at most 64), so no combination the page can offer is a plan that
fails its checks.

A leg may carry `"day": N` instead of a date. It is then dated from the ride's
start date, and **the start date is part of the stored selection** — so a
departure that slips a day is one saved field, not an edit to every leg. With
`avg_mph` set, a leg's hours are its miles at that speed, and a day over
`long_day_hours` is flagged.

**Once a ride exists, the saved start date wins over the document's.** The
first push of a trip takes `ride.start_date` from the document. After that the
start date in force is the saved selection's, exactly like the saved choices,
and a document pushed again with a different `ride.start_date` does **not**
move it: the start moves through `POST /driver/plan` (`start=YYYY-MM-DD`) and
nowhere else. The push still succeeds, and says so. Its answer always carries
`start_date`, the date in force, and when the document's differs it also
carries `document_start_date` and `start_date_not_applied`, a sentence saying
the document's start was not applied and where the start is moved. The boot
pass logs the same fact, without the dates.

The database holds one plan: the document under the stored selection. The
alternatives stay in the file. `/plan` shows them all; switching there is local
to the visitor's browser, and only the signed-in trip-keeper's **Save this
plan** (`POST /driver/plan`, fields `opt-<option>=<choice>` and `start=`) changes
the plan for everyone. `GET /plan.json?opt-<option>=<choice>` answers "what
would that cost" without saving anything.

**A saved change never reaches what the road has made real.** It is refused
whole — and says why — if the new plan would drop a leg that holds posts,
re-route one that holds posts and has been driven to its last stop (or onto a
road that misses a stop the car has already reached), or drop, renumber or
replace a checkpoint that is arrived or holds posts. So a fork settled on the
road — Night 1 moved from Greensburg to Charleston at the border — is taken
with the day's posts and arrivals kept, because the leg row is refreshed in
place; a different road for a day already driven is not. Moving the start date
is never refused: it moves dates and nothing else. A re-pushed document is held
to the same rule.

**What a page says about a save is a fixed sentence.** After **Save this
plan** the page comes back to the line under the button: `Saved.`, or
`Not saved:` and why. The redirect carries a short code (`/plan?ok=saved`,
`/plan?error=conflict`), never words, and each page
maps the codes it knows to its own sentences; a code it does not know prints
nothing. `/plan` is a public page, and free text in a query
string would let anyone put a sentence of their choosing on the site with a
link. curl is unaffected: it gets the status and the full reason as JSON.

**Every coordinate on `/plan` has been through the store's fuzz seam**, the
roads not taken included: a `precision: "fuzzed"` checkpoint is its 0.01° cell,
and no line is drawn within 1 km of one — the line runs to the cell point
instead. The same mask now covers the ride pages and `/route.geojson`, which
used to hand back the un-snapped vertex where a leg met a private checkpoint.

## Converting a planning tool's route

```bash
docker run --rm -v "$PWD/in:/in:ro" -v "$PWD/data:/data" roadtrip \
  -convert /in/route.json -slug <slug> -start <YYYY-MM-DD> \
  -zones '<stop>=<Area/City>,<stop>=<Area/City>'
```

`-convert` reads a route document (schema `roadtrip-route/0.1`: stops, option
groups, routed segments as `[lat, lng]`) and writes a trip file to
`$DATA_DIR/trips/<slug>.geojson` — the local data dir, which is gitignored —
ready to push. A stop's label is derived from what the stop is (start, night,
finish); the planning tool's free-text notes are not carried. **It refuses a
stop that has no IANA zone** (`"tz"` on the stop, or `-zones`): there is no
ride-wide zone to fall back on. `-name` overrides the ride name, `-out` the
destination.

A test (`guard_test.go`) fails if any file git knows about is a trip document
outside `seed/atx-sjc-2026-09.geojson` and the synthetic fixtures in
`testdata/`, or if `.gitignore` or `.dockerignore` loses its `data/` or
planning-handoff line. Keep your own trip documents out of your fork the same
way: they belong on the volume.


## Flights and bookings

A trip need not be driven. Set `ride.mode` to `"FLY"` and give each leg how it
is travelled with `"travel"`: `"drive"` (the default, and every leg before the
key existed), `"flight"`, `"transfer"` or `"boat"`.

- **A flight leg** is given as its two airports, `[[lng, lat], [lng, lat]]`, and
  is drawn as a great-circle arc. Its miles are the great-circle distance unless
  the leg says `est_miles`. Its hours are the leg's own `est_hours` (or
  `est_drive_hours`), from the schedule: `avg_mph` never applies to a flight.
- **An airport is a stop navigated by its point**: `"nav": "point"` on the
  checkpoint. A hotel is navigated by its address in the private overlay, like
  any stop.
- Several legs may share one `day` (fly, connect, transfer), and the days
  between the flights out and back need no leg at all.

**Bookings** are the events whose time someone else fixed: a flight, an
airport transfer, a hotel, an excursion, a rental, a dinner. A trip document
lists them under a top-level `"bookings"`:

```json
"bookings": [
  {"id": "out-1", "kind": "flight", "title": "Flight 11 Ember to Larkspur",
   "start": "2026-12-06T06:05:00-06:00", "tz": "America/Chicago",
   "end": "2026-12-06T09:48:00-05:00", "end_tz": "America/New_York",
   "status": "booked", "leg": 1},
  {"id": "inn", "kind": "lodging", "title": "Saltreed Inn",
   "start": "2026-12-06T15:00:00-04:00", "tz": "America/Santo_Domingo",
   "end": "2026-12-09T12:00:00-04:00", "status": "booked"}
]
```

- `kind` is `flight`, `transfer`, `lodging`, `excursion`, `rental`, `dining`,
  `rail` or `other`. A `lodging` is shown twice (check in, check out) and so is a
  `rental` (pick up, return).
- Every time is **local, with the offset in force there**, and names its zone
  (`tz`, and `end_tz` when the end is somewhere else). A time whose offset is
  not its zone's is refused: that is the mistake of copying a confirmation
  email's local time that is written with a `Z`.
- `status` is `planned` (the default) or `booked`. `leg`, when given, must be a
  leg of the trip.
- The push checks bookings with the rest of the document and refuses it whole
  on a bad one.

What only the trip-keeper should see (a confirmation code, a seat, a phone
number) goes in the private overlay beside the stops, keyed by booking id:

```json
{"checkpoints": {"3": {"address": "…"}},
 "bookings": {"out-1": {"detail": "confirmation ABC123, seat 13A", "notes": "…"}}}
```

`POST /driver/private/ride/<slug>` takes that block. A later push of
checkpoints alone keeps the bookings' detail.

**Today** (`GET /driver/today`, on the driver screen's tools) lists the active
ride's bookings day by day, from the trip's first day to its last, each time
in its own zone, with the next one on top and how long until it. A day with
nothing booked says which hotel the night is spent in. It is signed-in only:
bookings say where the traveller is and when.

**The Traveller screen.** On a flying trip (ride `mode` `FLY`, an Island Trip)
`/driver` is the Traveller screen (Kris, 2026-12-06): the masthead, the
breadcrumb and the title say Traveller, and it leads with today's bookings
(without the private detail, which stays on Today), then Post a photo and
Check in. It keeps the clocks-change strip, the ETA and the music card, which
an Island Trip titles Island Vibes. It drops Navigate, the maps-app choice, the
miles done and left, and the next stop's miles-ahead line. A road trip's driver screen is unchanged. On a stay
day either screen's centre reads Staying and the place, not "No stop ahead".
Proved by `features/traveller_screen_for_a_flying_trip.feature`.

## Trip planner

A trip can be planned on the site itself, through the change ops
(`planner.go`, `planner_doc.go`; see [Change API](OPERATIONS.md#change-api)),
from any client that holds a `change` token or is signed in: a Claude chat
with the account's connector, Claude Code, or `curl`. Every write is planned
first and applied by its plan hash, and audited.

1. **`trip.create`** makes the trip: always **private** and **in planning**
   (its start date must be after today), assigned to the person the caller
   acts for and recorded as theirs, and never made the ride the site shows. Its
   first day runs from the origin city to the destination city, each placed at
   the city's centre: a city or area, never a street address. The document it
   writes says `"planner": true`.
2. **`stop.upsert`** and **`stop.remove`** add, change and remove planned stops
   on a trip the planner drew. Each day that has stops is one leg, drawn
   straight from the day before's last stop through the day's stops; `travel`
   says how the day is travelled. A change is refused whole when it would
   reach an arrived stop, a post or a photo (the plan guard), or put another
   stop at the number of a stop that has a private address. A trip pushed as a
   routed document keeps its lines: its stops change by pushing the document.
3. **Ideas** are priced options beside the bookings. `idea.add` takes a kind
   (`flight`, `lodging`, `tour`, `day_trip`, `rail`, `transfer`, `rental`,
   `dining`, `other`), a title, a place (city or area), a day or a range
   (`date`, `end_date`; a hotel's are check-in and check-out), times local in
   their zone (a flight's `start` and `end`, with `tz` and `end_tz`, and its
   `from` and `to` airports), a price as `amount_minor` and `currency` (total,
   or `per_person` for `people`), an https `link`, a `provider` and short
   `notes`. An idea moves **idea, shortlisted, booked or dropped**. Several
   ideas may compete for one night.
4. **`idea.book`** turns one idea into a booking on the plan, `idea-<id>`, with
   status `booked`: a tour or a day trip books as an `excursion`, rail as
   `rail`, a hotel as `lodging`. A time the idea does not give is the day's
   usual one (check-in 15:00 and check-out 11:00, a tour 09:00, else 12:00).
   A dropped idea is never booked; a booked idea is not edited or removed as an
   idea.
5. **`note.post`** keeps a text note on the trip.

**`trip.read`** gains the ideas, by day and kind, each with its status, and
the **cost** per currency: what is booked, and what is booked plus
shortlisted. The signed-in **plan page** of a planning or active trip shows
the same ideas, cost and notes, read-only. Ideas and notes are shown only on
the trip's own signed-in surfaces: a visitor, and a driver not assigned to a
private trip, are told nothing of them.

Nothing searches or buys: the client brings the ideas, and only `idea.book`
puts one on the plan.
