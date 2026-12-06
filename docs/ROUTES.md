# Routes

Every address the server answers, read from `routes()` in `handlers.go`.
"Signed in" means a session cookie or the `PUSH_TOKEN` bearer header (see
[Operations](OPERATIONS.md#pushing-with-the-token)). "On the ride" means
signed in as an admin, or as an editor assigned to the ride being shown.
While `SITE_VISIBILITY=private`, every route marked *open* needs a sign-in
too, except `/healthz`, `/robots.txt`, the login page and the two static
files it renders with.

<!-- LISTEN-INN-ROUTES: `GET /listeninn` and `GET /listeninn/song/{id}` are
     added by a separate change. Document them here when they land. -->

## Open to every visitor

| route | what it is |
|---|---|
| `GET /` | the ride: map, checkpoints, the posts from the road, and the Listen Inn panel when music is configured |
| `GET /legs/{slug}` | one leg: its map, checkpoints, candidate stops and posts |
| `GET /photos` | the photo gallery, grouped by leg |
| `GET /photo/{id}` | one photo, fitted to the screen |
| `GET /plan` | the plan: days, miles, hours and any route options |
| `GET /plan.json` | the same arithmetic as data, with `round_trip` and `topology` (a trip whose finish lies within 0.5 km of its start is a round trip, worked out once in `roundTripOf`); `?opt-<option>=<choice>` prices an alternative without saving it |
| `GET /tracks.json` | the tracks played on the active ride |
| `GET /tracks/{id}/audio` | a 302 to a short-lived address for one played track; 404 when `PUBLIC_LISTEN` is off or no library is configured |
| `GET /media/…` | stored photos and thumbnails; immutable, cached |
| `GET /static/…` | the embedded CSS, JavaScript and images |
| `GET /robots.txt` | excludes `/driver/` and `/media/` |
| `GET /healthz` | answers 200 on any host, whatever the visibility |
| `GET /driver/login`, `POST /driver/login`, `POST /driver/logout` | sign in and out |

## Signed in

| route | what it is |
|---|---|
| `GET /route.geojson` | legs, checkpoints, pinned posts and driven tracks as GeoJSON (on the ride) |
| `GET /driver` | the driver screen |
| `GET /driver/hud.json` | what the driver screen shows, as data |
| `POST /driver/telemetry` | the phone's reports about the page itself (no coordinates are kept) |
| `GET /driver/eta.json` | every ETA shown, scored against the arrival |
| `GET /driver/post`, `POST /driver/post` | the post form (on the ride) |
| `GET /driver/post/{id}/edit`, `POST /driver/post/{id}/edit` | edit a post's kind, leg, checkpoint, zone, time and words |
| `POST /driver/post/{id}/pin` | choose a post's pin source again |
| `POST /driver/post/{id}/fuzz`, `POST /driver/post/{id}/unfuzz` | fuzz or restore a post's published point |
| `POST /driver/post/{id}/delete` | delete a post |
| `POST /driver/post/{id}/photo/remove`, `POST /driver/post/{id}/photo/undo` | remove a post's photo, and bring it back within ten minutes |
| `GET /driver/posts`, `POST /driver/posts/photos/remove`, `POST /driver/posts/photos/undo` | the photo management page |
| `GET /driver/posts.json` | every post with its photo's identity (see [Taking a census](OPERATIONS.md#taking-a-census)) |
| `POST /driver/checkpoint/{id}/arrive` | stamp, re-stamp or clear an arrival (see [Made it to](DESIGN.md#made-it-to)) |
| `GET /driver/lodging`, `POST /driver/lodging` | private addresses and notes for the ride's stops |
| `POST /driver/private` | replace the private overlay by machine; an admin or the push token |
| `POST /driver/private/ride/{slug}` | replace one ride's block of the overlay; 400 naming the entry when one matches no stop; an admin or the push token |
| `GET /driver/ready`, `POST /driver/ready/stop/{ord}` | the readiness page: where each stop's Navigate links go, and a per-stop "Checked" tick; signed in |
| `POST /driver/trip` | push a trip document (see [Trips](TRIPS.md)); an admin or the push token |
| `POST /driver/ride/active` | choose the ride the site shows: what a visitor and the push token see and write; it moves nobody's chosen trip (see [My trip](TRIPS.md#my-trip)); an admin or the push token |
| `POST /driver/ride/mine` | `ride=<slug>`: the trip this signed-in person works on (see [My trip](TRIPS.md#my-trip)); 403 and unchanged for a trip they may not ride; a browser is sent back to `/driver`, any other caller gets JSON; signed in |
| `POST /driver/ride/{slug}/visibility` | mark a ride `visibility=public` or `private` (form or JSON); a private ride is seen only by a signed-in user who may ride it; an admin or the push token |
| `POST /driver/ride/{slug}/visitor-position` | what a signed-out visitor is told of the car's position on this ride: `mode=live` (the default), `coarse` (two decimals, about 1 km) or `delay` with `hours=1`..`72` (only points older than that); form or JSON; applies to play points on `/tracks.json` and the Ride page, the public driven line and dropped pins; signed-in users always see the live position; an admin or the push token |
| `POST /driver/ride/{slug}/delete` | delete a ride nothing has happened on (rows, trip file, private block); 409 for the active ride, an embedded ride, or one with an arrival, post or photo; an admin or the push token |
| `GET /driver/rides.json` | every ride, its row counts, and which one is showing; an admin or the push token |
| `GET /driver/backup/fingerprint` | a cheap fingerprint of the data directory, with table, row, file and byte counts; an admin, the push token or a client token, a backup-scoped one included (see [Backup](OPERATIONS.md#backup)) |
| `POST /driver/backup/capture` | take a capture: the manifest of every file with its size and sha256, the database as SQLite's own copy, held for 2 hours; same gate |
| `GET /driver/backup/capture/{id}/blob/{sha256}` | one file of a capture by its hash, a side file from the copy taken with the capture; 409 when a photo changed since the manifest, 404 for an unknown, released or expired capture or a hash it does not hold; same gate |
| `POST /driver/backup/capture/{id}/release` | free a capture and its copies; 404 after; same gate |
| `POST /driver/plan` | save a plan selection or start date |
| `POST /driver/routing` | add a routing point for the navigation link |
| `POST /driver/freelance/mode`, `…/dest`, `…/picks` | the free-drive mode: no plan, an optional destination |
| `GET /driver/roadtracks/search`, `GET /driver/roadtracks/album/{id}` | album search and one album's tracks |
| `POST /driver/roadtracks/state`, `…/mark`, `…/mark/{id}/delete`, `…/event` | what is playing, favourites, and player trouble |
| `POST /driver/sim/start`, `POST /driver/sim/stop`, `GET /driver/sim.json` | the simulated drive; start is a 404 unless `SIM_ALLOWED=1` |
| `GET /driver/melt.json` | the event log, when `MELT_FILE` is set; admins only |
| `GET /chester`, `POST /chester/ask` | the trip helper (see [Chester](CHESTER.md)) |
| `GET /chester/preferences`, `POST /chester/preferences` | the traveller's standing preferences |
| `GET /driver/chester/memory`, `POST /driver/chester/memory/clear` | what Chester remembers about the signed-in traveller's tastes, and clearing it |
| `GET /driver/chester/log`, `GET /driver/chester/log.json`, `POST /driver/chester/log/{id}` | every question, its cost, and the verdict on it |

## The change API

Every trip change as a named op, planned first and applied by its plan hash
(see [Change API](OPERATIONS.md#change-api)). A caller is a client token with
scope `read` or `change`, or a signed-in person; the fixed push token and an
unscoped or backup token are refused (403). Bodies are JSON.

| route | what it is |
|---|---|
| `GET /driver/change/v1/ops` | the ops, each with its arguments and whether it writes |
| `POST /driver/change/v1/ops/{op}/plan` | `{"args": {...}}`: reads and writes nothing but an audit row; answers `plan_hash`, `summary`, `before`, `after`, `refusals`. A `read` token plans only the ops that write nothing |
| `POST /driver/change/v1/ops/{op}/apply` | `{"args": {...}, "plan_hash": "..."}`: plans again and writes only when the hash matches; 400 `plan_hash is required`, 409 `stale: plan again`, 409 with the refusals; keeps a snapshot and an audit row; a `change` token or a signed-in person |
| `GET /driver/change/v1/audit` | every plan and apply the caller may see, newest first (at most 200) |
| `GET /driver/change/v1/audit/{id}` | one audit row, with its snapshot's before and after |

The ops are listed in [Change API](OPERATIONS.md#change-api); the trip
planner's (`trip.list`, `trip.create`, `idea.*`, `stop.upsert`, `stop.remove`,
`note.post`) are described in [Trip planner](TRIPS.md#trip-planner). Each is
also an MCP tool on `POST /mcp`, read off the same registry.

`GET /plan`, for a signed-in person who may ride the trip shown to them and
while it is unfinished, also lists the trip's ideas by day (price, link,
status), what they cost, and its notes. A visitor's `/plan` never shows them.

## The MCP endpoint

The change API as an MCP server, for Duet (see [MCP endpoint](OPERATIONS.md#mcp-endpoint)).
A caller is a client token with scope `read` or `change`, calling from inside
Anthropic's `160.79.104.0/21` (`Fly-Client-IP`); anything else is 403 before
the body is read. No session, no push token.

| route | what it is |
|---|---|
| `POST /mcp` | one JSON-RPC 2.0 message: `initialize`, `ping`, `tools/list`, `tools/call`; a notification (`notifications/initialized`) is 202 with no body; any other method is `-32601`. Tools: `roadtrip_<op>` for each change op (dots as underscores) and `roadtrip_change_audit`. A write tool without `confirm` plans; with `confirm=<plan_hash>` it applies |
| `GET /mcp` | 405: no server-sent stream |

## Admins only

| route | what it is |
|---|---|
| `GET /driver/users`, `POST /driver/users` | list and create users |
| `POST /driver/users/{name}/reset`, `…/disable`, `…/enable`, `…/rides` | reset a password, disable or enable a user, assign rides |
| `GET /driver/tokens`, `POST /driver/tokens` | list client tokens; register one by its hash (label, hash, optional trip, scope, days) |
| `POST /driver/tokens/{label}/revoke` | revoke a client token, for good |

Neither the push token nor a client token opens these routes. See
[Client tokens](OPERATIONS.md#client-tokens).
