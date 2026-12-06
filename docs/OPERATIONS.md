# Operations

Running a RoadTrip instance: every setting, the machine credential, users, and the release workflows this repository ships with. Start with the [README](../README.md).

## Configuration

Every setting is an environment variable, read once at start. The
[README](../README.md#configuration) has the one-line version of this table;
this is the full one. "Unset" and "empty" mean the same thing. Locally the
values live in `.env` (copied from the tracked `.env.example`, ignored by git
and by the image build); on Fly the secrets are Fly secrets and the rest is
`fly.toml [env]`.

### Core

| variable | purpose |
|---|---|
| `PORT` | the port the server listens on; default `8080` |
| `DATA_DIR` | default `/data`; holds `roadtrip.sqlite3`, `users.json`, `media/`, `tmp/` (upload spill, swept at start), the optional `private.json`, the optional `profiles.json`, the optional `tokens.json` (client tokens, by hash) and the trip files in `trips/`. This directory is the whole of an instance's state: back it up |
| `ADMIN_USERNAME` | the first user's name, `admin` when unset; read only when `ADMIN_PASSWORD_HASH` creates that user |
| `ADMIN_PASSWORD_HASH` | a bcrypt hash (print one with the `-hash` flag); used once, to create the first user, an admin named by `ADMIN_USERNAME`, when `$DATA_DIR/users.json` does not exist. After that the users file is the source of truth. No users ⇒ the site is read-only |
| `SESSION_KEY` | HMAC key for session cookies; unset ⇒ random per start (everyone signs in again after a restart) |
| `PUSH_TOKEN` | fixed bearer token accepted wherever the session is; unset ⇒ only registered [client tokens](#client-tokens) are accepted in the header. See [Pushing with the token](#pushing-with-the-token) |
| `COOKIE_SECURE` | default `1`; set `0` only for a plain-HTTP local run, or the session cookie never comes back |
| `SITE_URL` | the canonical origin, e.g. `https://trip.example.com`; unset (the local default) ⇒ no redirect and no canonical/og tags. **The `fly.toml` in this repository sets it to the maintainers' site: change it before you deploy, or every request is redirected there** |
| `SITE_VISIBILITY` | `public` (default in code) or `private`; **private puts the whole site behind sign-in** (see [While the site is private](#while-the-site-is-private)) |
| `RIDE_SLUG` | the ride `/` shows **when no active ride has been set**; default `atx-sjc-2026-09`. The active ride is data, set by `POST /driver/ride/active` (see [Trips](TRIPS.md)) |
| `PIN_PRECISION` | `snap` (default) or `exact`; decides only whether the post form's **Fuzz This** toggle starts ticked at a private place |
| `GOMEMLIMIT` | optional; unset ⇒ the GC's soft limit is 75 % of the cgroup limit or MemTotal (logged at boot as `memory limit: …`) |

Two files on the volume are configuration too:

| file | purpose |
|---|---|
| `$DATA_DIR/trips/<slug>.geojson` | a trip that is not in the image: pushed with `POST /driver/trip`, read at boot after the embedded seeds; never in the repo. Absent = only the embedded rides |
| `$DATA_DIR/profiles.json` | each traveller's profile, keyed by username: `{"<user>":{"display_name":"…","places":{"home":{"label":"Home","address":"…","lat":…,"lng":…}}}}`; mode 0600, written atomically; edited by its owner at `/driver/profile` or replaced whole by the trip-keeper with `PUT /driver/profiles/<user>`; never in the repo, an image, a log, a public page or Chester's context; absent = no profiles |
| `$DATA_DIR/private.json` | private overlay, keyed by ride and then by checkpoint ord: the top-level `{"checkpoints":{"<ord>":{"address":"…","notes":"…"}}}` is the first ride's (`RIDE_SLUG`), every other ride has its own block under `"rides":{"<slug>":{"checkpoints":{…}}}`; rendered on admin pages only, never in the repo or the seed; absent = no private data |

With `SITE_URL` set, every page carries `<link rel="canonical">` and one
link-preview tag block (the `social_meta` partial, in the ride pages and the
player shell alike): `og:*` and `twitter:*` tags naming that origin, with
`og:image` a 1200 by 630 PNG at an absolute https address: the ride's own
route card, `/og/ride/<slug>.png?v=<hash>`, drawn by the binary (see below), or,
when a page has no ride (sign-in), the ride cannot be drawn or the site is
private, the baked fallback card `/static/img/og-card.png`. With
`SITE_VISIBILITY=private` the block names no trip: a generic title and
description over the fallback card, and `/og/ride/` is not served to anyone not
signed in. A request on any
other host (a `.fly.dev` host included) is answered with a 301 to the same path
on `SITE_URL`; only `/healthz` answers on any host, because a platform health
check needs it to.

The fallback card is committed, not drawn at run time; `tools/og_card/README.md`
says how to bake it again. The trip card is drawn live: `GET /og/ride/<slug>.png`
answers the ride's current card (1200 by 630, `Cache-Control: public,
max-age=86400`) for the ride the site shows and for past rides, and 404 for any
other ride or one with no line to draw. Its `?v=` is a short hash of everything
the card shows (name, miles, days, dates, state and day, the route's points) and
of `cardRendererVersion`, so a scraper that caches by address gets a new picture
exactly when the picture changed. The sky, horizon and Odo are the baked layers
in `cardlayers/`. After a deploy that changes the card, Facebook keeps its
old copy until someone presses Scrape Again in its Sharing Debugger.

A photo page (`/photo/<id>`) names its own card instead of the trip card:
`GET /og/photo/<id>.jpg?v=<hash>`, a 1200 by 630 JPEG (`og:image:type` is
`image/jpeg`; the type is a field of `socialMeta`, so the one partial still
writes every tag) under 300 KB, with `Cache-Control: public, max-age=86400`. The
`?v=` is a hash of the photo's content identity, the rendition read, the strip
text and `photoCardRendererVersion`; the handler ignores it. The card reads the
public picture the photo page shows (the thumbnail when the picture has more
than 20 million pixels), only after the photo page's own visibility check, so a
removed photo, a photo of another ride and a private site get a 404 and the page
names the trip card. The machine decodes one photo at a time and keeps the last
six cards in memory. The strip colours are the masthead tokens in
`cardlayers/tokens.json`. Each public page sets its own title and description
from what the page shows (the ride, a leg, Photos, a photo, Plan, Listen Inn).

### Optional features that need an outside account

Each is off when its variable is unset, the page says so, and the rest of
the site is unaffected.

| variable | purpose |
|---|---|
| `ANTHROPIC_API_KEY` | the key Chester asks the Claude API with. **A secret: a Fly secret on the live site, the gitignored `.env` for a local run, never a tracked file**; unset ⇒ Chester is off, its page says so and boot logs `chester: disabled`. See [Chester](CHESTER.md) |
| `CHESTER_MODEL_QUICK`, `CHESTER_MODEL_PLAN` | the model each mode asks; both default `claude-opus-5-5`. It must be a model the web search tool in use (`web_search_20260209`) is documented for: `claude-opus-5-5`, `claude-opus-5`, `claude-opus-4-8`, `claude-opus-4-7`, `claude-opus-4-6`, `claude-sonnet-5-5`, `claude-sonnet-5` or `claude-sonnet-4-6`. Any other leaves Chester off, and boot logs why |
| `CHESTER_EFFORT_QUICK`, `CHESTER_EFFORT_PLAN` | `low`, `medium`, `high`, `xhigh` or `max`; default `low` for quick and `medium` for plan |
| `CHESTER_DAILY_USD` | the most Chester may spend in one day, in dollars (the day runs midnight to midnight in the zone the ride is in); default `5`. Above zero and no more than `100`: anything else (a typo such as `1e308` included) leaves Chester off, and boot logs why |
| `CHESTER_MODEL_BACKUP` | the model a request is asked again on, once, when the API answered the first model with a 5xx or 529 before any of the answer began (nothing was charged for it); default `claude-sonnet-5-5`, `off` turns it off and the old sentence is shown. It is checked like the two above. The row's note says the first model was unavailable and which model answered, its served model is the backup, and its cost is priced at the model that ran |
| `CHESTER_FALLBACK` | `default` (the default) or `off`; whether a question the API's safety classifiers decline is re-run on the model the API recommends for that case. It is sent only for a model the opt-in is documented for (`chesterModels` in `chester.go`: claude-opus-5-5, claude-opus-5, claude-sonnet-5-5); a request to any other model, the backup included, goes without it |
| `ANTHROPIC_BASE_URL` | optional; sends Chester's questions to another address. For a local stub only: the key goes wherever this points |
| `TOMTOM_API_KEY` | a TomTom developer key. With it the driver screen shows traffic incidents on the road ahead, and the free-drive mode ("FreeLance") can search for a destination and route to it. Unset ⇒ the traffic line says "unknown" and destination search is off. Weather alerts need no key: they come from the US National Weather Service and, in Canada, Environment Canada |
| `ROADTRACKS_TOKEN` | a read-only bearer token for the music library behind **Road Tracks** (album search and playback on the driver screen) and the **Listen Inn** (the public list of what played). Unset ⇒ both are off. The library must speak the API of MusicOrgan, the maintainers' own private music server; there is no public server to point at, so for a self-hoster this stays unset today |
| `ROADTRACKS_BASE` | the library's origin; **default `https://music.opeongo.net`, the maintainers' server**. Only read when the token is set |
| `ROADTRACKS_LINK_BASE` | optional; replaces `ROADTRACKS_BASE` at the front of every link handed to the phone, for a library the server reaches at an address the phone cannot open |
| `PUBLIC_LISTEN` | default on; `0`, `off`, `false` or `no` stops a signed-out visitor hearing the tracks played on the active ride. Needs `ROADTRACKS_TOKEN`. Off: `GET /tracks/{id}/audio` answers 404, `/tracks.json` says `"listen": false` and the Listen Inn panel has no Play control. The route redirects (302) to the one short-lived address the library gives for that play's track, so no audio passes through the RoadTrip server and the key never leaves it; one address may ask 30 times a minute, then 429 |

### Diagnostics and testing

The app can keep a log of its own events and errors (called MELT in the
code): what was served, player trouble reported by the phone, ETA scores.
No coordinate, typed destination or private text is ever written to it.

| variable | purpose |
|---|---|
| `MELT_FILE` | optional path of a file that keeps every record as one JSON line, written in the background and rotated to `<path>.1` past 2 MB (the repository's `fly.toml` sets `/data/melt/roadtrip.jsonl`). Read it signed in as an admin at `GET /driver/melt.json?stream=events\|errors\|all&n=200&event=<name>` (newest first, at most 1000); with no file it answers `{"sink":"off","records":[]}` |
| `MELT_REDIS_ADDR` | optional `host:port` of a Redis; the app then also publishes the records to the lists `clode:state:melt:roadtrip:{events,errors}`. Used by the maintainers' own tooling; leave it unset |
| `MELT_VENUE` | the `venue` label stamped on every record; default `kate` (the maintainers' name for a local test instance), `fly` in the repository's `fly.toml`. Any word that names your instance will do |
| `SIM_ALLOWED` | `1` allows a simulated drive on `/driver` (see [Testing the driver screen without driving](#testing-the-driver-screen-without-driving)); anything else and the route is a 404. Never set it on the live site |
| `PLAYER_SHELL` | `0` turns off the frame that keeps music playing across page changes and serves the plain pages. A fall-back if the frame misbehaves on a phone; unset is the normal player |

### Command-line flags

The binary is also three small tools. Each does its one job and exits.

| flag | what it does |
|---|---|
| `-hash '<password>'` | prints a bcrypt hash for `ADMIN_PASSWORD_HASH` |
| `-set-password <username>` | sets an existing user's password, read from standard input (one line), in `$DATA_DIR/users.json`. The running server re-reads the file, so nothing restarts |
| `-convert <route.json> -slug <slug> -start <YYYY-MM-DD>` | converts a planning tool's route document into a trip file; see [Trips](TRIPS.md#converting-a-planning-tools-route) |

## While the site is private

`SITE_VISIBILITY=private` makes every page require a signed-in session. It is
meant for the days before a trip, while the site is still being set up. There is no second credential and no Basic auth: an unauthenticated
request is redirected to `/driver/login?next=…`. Exactly five paths stay open,
and the list is load-bearing:

- `/healthz` — Fly's health check arrives with an arbitrary `Host`; redirect
  it and the machine is marked unhealthy and stops serving.
- `/robots.txt` — so a crawler that arrives while the site is closed reads the
  exclusions instead of a redirect to a login form.
- `/driver/login` (GET and POST) — or there is no way in.
- `/static/css/app.css` and `/static/img/creature.svg` — the only two files
  the login page renders with (the creature is also the favicon). Not
  `/static` wholesale.

So while this is on, link previews are blank to anyone not signed in and
`/route.geojson` is unreachable to them. Opening the site is one setting and
a restart (on Fly: one line in `fly.toml` and a deploy), never a code change. The effective mode is logged at boot beside the canonical-host
line: `site visibility: private (…)`.

## Pushing with the token

`PUSH_TOKEN` is one fixed credential (any long random string, for example
`openssl rand -hex 24`; on Fly it is a secret) that a machine carries in a header instead of holding a session:

```
Authorization: Bearer $PUSH_TOKEN
```

`Auth.IsAuthed` answers yes to it, and `IsAuthed` is the single question both
`requireAuth` and the whole-site `visibility` gate ask. So the token opens
exactly what a signed-in browser opens — every `/driver` route, and
`/route.geojson` while the site is private — and it is not a second auth path
to get wrong, because it is not a second gate. The comparison is
`subtle.ConstantTimeCompare`; an unset `PUSH_TOKEN` never matches an empty
header, and leaves the header to the [client tokens](#client-tokens) alone. Boot logs `push token: set` or
`push token: unset`, never the value.

It exists because signing in puts the plaintext password on the wire and leaves
a cookie jar on whatever machine did it — a poor trade for one POST from a CI
runner or one curl from the roadside.

**A write that rides on the cookie must come from this site.** The session
cookie is `SameSite=Lax`, which stops another site's form but not a page on a
sibling host of the same site: a browser sends the cookie with that page's
POST. So `requireAuth` refuses, with 403, any request that is not a GET, is
signed in by the cookie, and carries an `Origin` header whose host is neither
the host the request was sent to nor `SITE_URL`'s. A request with no `Origin`
header is unchanged, and so is one carrying the token: no browser attaches
that header by itself.

```bash
H="Authorization: Bearer $PUSH_TOKEN"; S=https://your-site.example   # your own origin

# the private overlay, whole document, replaces what is on the volume
curl -s -H "$H" -H 'Content-Type: application/json' --data-binary @private.json $S/driver/private

# one traveller's profile block (display name, saved places), replacing theirs;
# the answer names the place keys, never an address or a point
curl -s -X PUT -H "$H" -H 'Content-Type: application/json' --data-binary @profile-kris.json $S/driver/profiles/kris

# delete a ride nothing has happened on: its rows, its trip file and its private block.
# 409 (with the reason) for the active ride, a ride that ships with the site, or one with an
# arrived checkpoint, a post or a photo; 404 unknown slug; 400 not a slug. Answers {"status":"deleted","ride":"<slug>"}
curl -s -H "$H" -X POST $S/driver/ride/<slug>/delete

# the census, and a post deleted by id (303 = gone)
curl -s -H "$H" $S/driver/posts.json > posts.json
curl -s -o /dev/null -w '%{http_code}\n' -H "$H" -X POST $S/driver/post/<id>/delete

# made it to: adopt a lodging post's published pin, or give a point
curl -s -H "$H" -X POST -d post_id=<post id> $S/driver/checkpoint/<checkpoint id>/arrive
curl -s -H "$H" -X POST -d lat=<lat> -d lng=<lng> $S/driver/checkpoint/<checkpoint id>/arrive

# repairing a checkpoint the seed stopped owning: clear, deploy, stamp it back
curl -s -H "$H" -X POST -d clear=1 $S/driver/checkpoint/<checkpoint id>/arrive
# … deploy, so the seed retakes the now-unstamped checkpoint …
curl -s -H "$H" -X POST -d 'at=2026-09-06T20:06:47-07:00' $S/driver/checkpoint/<checkpoint id>/arrive

# what the ride now says about itself
curl -s -H "$H" $S/route.geojson | jq '.features[] | select(.properties.kind=="checkpoint")
  | {id, order, name, arrived_at, precision}'
```

## Client tokens

The fixed `PUSH_TOKEN` is one secret: a new machine can only copy it, nothing
says which machine made a call, and revoking it means rotating it everywhere.
A **client token** is a machine's own. The client forges its secret and keeps
it; the server is given only its SHA-256 and stores only that, in
`$DATA_DIR/tokens.json` beside `users.json` (written atomically, mode 0600,
re-read when it changes, never in the repo or the image).

1. **Forge** on the client (macOS): `scripts/client_token.sh forge <label>`
   makes 32 random bytes as 64 hex characters, stores them in the login
   Keychain as a generic password (service `roadtrip-client-token`, account
   `<label>`) and prints **only** the hash. `hash <label>` prints it again; it
   refuses to replace an existing item without `--force`. The hash is
   `sha256` of the 64-character secret text, no newline. On another system,
   any 32 random bytes as hex and `printf %s "$secret" | shasum -a 256` do.
2. **Register** on `/driver/tokens`, signed in as an admin: the label (the
   client's name: `a-z`, `0-9`, `.`, `_`, `-`), the hash (exactly 64
   lowercase hex characters), an optional trip, and days until it expires
   (default 30, at most 90), and its scope: none (every keeper route but
   the change API and `/mcp`), `backup` (see [Backup](#backup)), `read` or `change`
   (see [Change API](#change-api)). A duplicate label or hash, an unknown
   trip, a backup token bound to a trip or any other bad field is a 400 and
   nothing is stored. The page lists each token by label with its trip,
   scope, created, expires, last used and state, and has Revoke. It never shows or takes a secret.
3. **Use** it as the push token is used:
   ```bash
   S=https://your-site.example
   curl -s -H "Authorization: Bearer $(security find-generic-password -s roadtrip-client-token -a <label> -w)" $S/driver/rides.json
   ```
   The secret goes from the Keychain straight into the header; it is never
   echoed or kept in a variable.

What a client token with no scope may do: exactly what the push token may
(`IsAuthed`, `requireKeeper`, `mayRide`), and nothing more. A token whose
scope is `backup` opens the four `/driver/backup/…` routes and nothing else:
anywhere else it gets the same answer as a token nobody registered, and its
use there is not stamped. A tokens file written before scopes existed loads
with every token unscoped. It is a machine, never an
admin: `/driver/users`, `/driver/tokens` and every other admin route refuse it,
so no token can mint, list or revive a token. A token **bound to a trip**
works on that trip: `myRide` for its requests is the bound trip (while it
exists), so its pin, its post and its overlay push land there and the ride
the site shows does not change. Unbound, it works on the ride the site shows.

Revoked or expired, a token gets the same answer as no token, and revoking is
final: that label and that hash are never registered again. Each use stamps
`last_used_at` (at most once a minute), and the request log line ends
`client=<label>`. A bearer value nothing matches ends the line
`token=refused`; neither a token nor its hash is ever logged.

## Change API

Every trip change is a named op (`change_ops.go`), planned first and applied
by its plan hash (`change_handlers.go`, routes in
[ROUTES](ROUTES.md#the-change-api)). Phase A has three ops; the trip planner
adds nine more (see [Trip planner](TRIPS.md#trip-planner)):

| op | writes | arguments |
|---|---|---|
| `trip.read` | no | `trip`: any trip the caller may ride, not only the one the site shows. Its kind (Road Trip or Island Trip), state, days, stops (numbered from 1, the start), bookings, arrivals and post count; a private stop is its published cell, and the private overlay is never in it |
| `trip.depart` | yes | `trip`, `at`, `tz`: Traveling now (on every trip, a Road Trip included): the start's departure stamped at `at` or now, and the trip opened |
| `stop.arrive` | yes | `trip`, `stop`, `at`, `tz`, `clear`: stamp, re-stamp or clear one stop's arrival |
| `trip.list` | no | `state` (optional): the trips the caller may ride, each with its slug, title, kind, state, dates, visibility and whether the site shows it. It names no trip of its own |
| `trip.create` | yes | `trip` (the new slug), `title`, `mode` (`FLY` or `CAR`), `start_date` (after today), `end_date`, `origin` and `destination` (a city name each, with its centre's `_lat`, `_lng` and `_tz`): a private trip in planning, its first day from origin to destination, assigned to the person the caller acts for, never the ride the site shows. Refused when the slug exists |
| `idea.add` | yes | `trip`, `kind`, `title`, `place`, `date`, `end_date`, `tz`, `start`, `end`, `end_tz`, `from`, `to`, `amount_minor`, `currency`, `price_basis`, `people`, `link`, `provider`, `notes`: a priced idea, status `idea` |
| `idea.update` | yes | `trip`, `idea`, `status` (`idea`, `shortlisted`, `dropped`) and any field of `idea.add`; refused for a booked idea |
| `idea.book` | yes | `trip`, `idea`: the idea becomes a booking `idea-<id>` in the trip document, status `booked`; refused for a dropped idea |
| `idea.remove` | yes | `trip`, `idea`: deletes an idea never booked |
| `stop.upsert` | yes | `trip`, `stop` (to change one; blank adds), `name`, `lat`, `lng`, `tz`, `date`, `planned_arrive`, `kind`, `travel`: a planned stop on a trip the planner drew |
| `stop.remove` | yes | `trip`, `stop`: removes a planned stop on a trip the planner drew |
| `note.post` | yes | `trip`, `text`: a text note, shown only on the trip's signed-in pages |

`at` is RFC 3339 with an offset, or a local `2006-01-02T15:04` read in `tz`
(default the stop's own zone); blank is now, and a time in the future is
refused, as it is in the browser. A blank `trip` is the trip the caller works
on: a bound token's trip, a person's own trip, else the ride the site shows.

**Plan, then apply.** A plan reads and writes nothing but its audit row, and
answers a summary, the before and after, any refusals, and `plan_hash`: sha256
of the op, its arguments and a fingerprint of every row the plan read. An apply
carries the same arguments and that hash. The server plans again under one
lock; a different hash is `409 stale: plan again` and nothing is written, no
hash is `400 plan_hash is required`, and a plan with refusals is never applied.
Each stamp goes through the one arrival path (`arriveCheckpoint`), the same as
the browser's.

**Snapshot and audit.** Before an apply writes, the rows it touches are kept
in `change_snapshots` (and the trip document under `$DATA_DIR/change/<id>/`
for an op that rewrites it); the backup captures the whole volume, this is the
per-change record. Every plan and apply is a row in `change_audit`: when, the
caller (the token's label or the person's username), the op, the arguments (a
private argument named, never shown), the plan hash and the outcome
(`planned`, `applied`, `stale`, `refused: ...`, `failed`).

**Who may call.** A client token with scope `read` plans the ops that write
nothing and reads the audit; with scope `change` it also plans and applies
every op. Either opens the change API and nothing else: on every old form
route it is the same answer as a token nobody registered. A token bound to a
trip works on that trip and is refused (403) on any other. A signed-in person
is a caller like a token, on the trips they may ride (`mayRide`). The fixed
push token and an unscoped or backup token are refused: the audit always names
a client. Register Duet's token as label `duet`, scope `change`.

**Who a caller acts for.** A token acts for the admin who registered it
(`created_by`), a signed-in person for themselves. `trip.list` lists what that
person may ride (a bound token: its one trip), and `trip.create` assigns the
new trip to them and records them as its owner. A token bound to one trip may
not create a trip.

**The planner's writes** are refused on a finished trip and nowhere else: a
trip in planning and the trip being travelled now both take ideas, stops and
notes. A price is integer minor units (`amount_minor`) of an ISO 4217
`currency`, never a float. A `link` is https. The ideas and notes live in the
`trip_ideas` and `trip_notes` tables; `idea.book`, `trip.create` and the stop
ops write the trip document the way `POST /driver/trip` does (checked whole,
applied through `applyTrip` and the plan guard, then put in place).

## MCP endpoint

`POST /mcp` (`mcp.go`) is the change API as an MCP server, so Duet reads and
changes a trip from claude.ai. It speaks MCP over streamable HTTP, written by
hand with no new module: one JSON-RPC 2.0 message per POST, answered as
`application/json`, no session and no server-sent events (`GET /mcp` is 405).
Methods: `initialize` (protocol `2025-06-18`, or `2025-03-26` when the client
asks for it; server name `roadtrip`), `notifications/initialized` (202, no
body), `ping`, `tools/list`, `tools/call`; anything else is `-32601`.

**Tools.** Each change op is one tool, `roadtrip_` and its name with dots as
underscores (`roadtrip_trip_read`, `roadtrip_trip_depart`,
`roadtrip_stop_arrive`), its input schema read off the op's arguments, so a
new op is a new tool with no change to `mcp.go`. `roadtrip_change_audit`
lists the plans and applies the client may see (`trip` filters, `id` answers
one row with its snapshot). A write tool called without `confirm` plans and
changes nothing: it answers the summary, before and after, refusals and
`plan_hash`, and its description tells the model to show the plan to the
person and call again with `confirm=<plan_hash>` only when they agree. With
`confirm` it applies. Both run the same `changeResolve`, `changePlan` and
`changeApply` as the routes: one write path, the same 409 `stale: plan again`
(a tool error), the same audit row naming the client. `trip.read` through MCP
is the same read, so the private overlay is never in it. No tool deploys,
restarts, scales, sets a secret or touches a certificate.

**The gate**, the cloud Clode MCP's: a client token with scope `read` or
`change` in `Authorization: Bearer`, **and** `Fly-Client-IP` inside
`mcpAllowedCIDRs` (one constant in `mcp.go`: Anthropic's outbound range
`160.79.104.0/21`). Anything else is 403 with `{"error": "forbidden"}`: no
token, the fixed push token, an unscoped or backup token, a revoked or expired
one, or a caller outside the range or with no `Fly-Client-IP`. The refusal is
logged (`refused: POST /mcp, <why>`), never with the token. Fly's edge sets
`Fly-Client-IP`, so on Fly a caller cannot choose it; off Fly the token is
still required. While `SITE_VISIBILITY=private`, a call with no token is
sent to the sign-in page by the site gate before it reaches this one. A `read` token calls `roadtrip_trip_read` and the audit; a
write tool is a tool error for it. A token bound to a trip works on that trip
only.

**Adding the connector** (Kris, by hand):

1. Forge Duet's secret and register its hash on `/driver/tokens` as label
   `duet`, scope `change`, with an expiry (see [Client tokens](#client-tokens)).
2. In claude.ai, add a custom connector: URL `https://roadtrip.opeongo.net/mcp`,
   the secret sent as `Authorization: Bearer <secret>`.
3. In a Duet channel, `roadtrip_trip_read` names the active trip, and a
   `roadtrip_trip_depart` without `confirm` answers a plan and a hash and
   changes nothing until the person confirms.

## Backup

Four routes hand a machine a proven copy of the whole data directory. They
are keeper routes: an admin's session, the push token or any client token
passes; a client token scoped `backup` passes here and nowhere else. A
visitor, a signed-in driver who is not an admin, and an unknown, revoked or
expired token get what they get on any other keeper route (a redirect to the
sign-in page or a 401 without a credential, a 403 for a driver).

| route | answer |
|---|---|
| `GET /driver/backup/fingerprint` | `{"fingerprint":"<64 hex>","commit":"<sha or empty>","at":"<RFC3339 UTC>","db":{"tables":N,"rows":N},"files":{"count":N,"bytes":N}}` |
| `POST /driver/backup/capture` | the manifest, below |
| `GET /driver/backup/capture/<id>/blob/<sha256>` | the bytes of the file with that hash in that capture, streamed with `Content-Length` |
| `POST /driver/backup/capture/<id>/release` | `{"status":"released"}`; the capture and its copies are gone |

The manifest:

```json
{"capture":"<id>","at":"<RFC3339 UTC>","commit":"<sha or empty>","fingerprint":"<64 hex>",
 "db":{"path":"roadtrip.sqlite3","sha256":"<64 hex>","bytes":N,"integrity_check":"ok","tables":{"<table>":N}},
 "files":[{"path":"<relative to the data dir>","bytes":N,"sha256":"<64 hex>"}]}
```

- **The database** is a copy SQLite makes itself (`VACUUM INTO` a file under
  `$DATA_DIR/tmp`), never the live file and its WAL. The copy is opened and
  checked before the manifest is answered: `integrity_check` is its
  `PRAGMA integrity_check` result and `tables` its row count per table. It
  is listed in `files` as `roadtrip.sqlite3`.
- **Every other regular file** under the data directory is listed: media,
  trips, `private.json`, `users.json`, `tokens.json`, `melt/`,
  `photo-holding/`. Not listed: `tmp/`, `lost+found/`, and the live
  database with its `-wal`, `-shm` and `-journal`. Files are hashed as a
  stream, 64 KB at a time, so a capture of a few hundred megabytes of media
  stays small in memory.
- **Side files are copied when the capture is taken.** Every listed file
  outside `media/` and `photo-holding/` (`tokens.json`, `users.json`,
  `private.json`, trips, `melt/`) is copied, as a stream, into the capture's
  own directory, `$DATA_DIR/tmp/backup-<id>/`, beside the database copy; its
  hash is the copy's, and its blob is served from the copy. The running site
  rewrites these files at any time (a client token's use is stamped in
  `tokens.json` at most once a minute, including the backup client's own),
  so a capture that takes longer than that still hands over each one as it
  was at capture time.
- **The copy bound.** One side file is copied only up to 8 MB, and one
  capture's side files only up to 32 MB in all (today they total well under
  5 MB: the melt log rotates at 2 MB and a trip document is at most 4 MB).
  A side file past the bound is not copied: it is listed and served from the
  live file like a photo, and the log says so by path. At most two captures
  are held, so the copies never take more than about 64 MB of the volume
  beyond the two database copies.
- **Photos are served from the live file.** A file under `media/` or
  `photo-holding/` is written once and only ever moved or deleted (removing
  a photo moves it to `photo-holding/`, the undo moves it back, the end of
  the undo window deletes it; the one rewrite in place, the
  `media_gps_stripped_v1` sweep, runs once at boot, before any capture can
  be taken). So a photo is not copied: its blob is hashed again from the
  live file before it is sent, a photo moved, deleted or changed since the
  manifest was built is a 409 (take a new capture), and one that changes
  while it is being sent cuts the response short. A client never receives
  other bytes under a hash.
- **Held** for 2 hours and at most 2 at once: a third capture drops the
  oldest. An expired, released or unknown capture, or a hash a capture does
  not hold, is a 404. A capture's directory, its database copy and its side
  file copies, is removed when it is released, expires or is dropped by the
  third; `$DATA_DIR/tmp` is emptied at boot.
- **The fingerprint** in the manifest is the one the fingerprint route gave
  at the start of the capture, so a write during a capture moves the next
  fingerprint and is caught by the next capture.

**What the fingerprint detects.** It is SHA-256 over every row of every
table of the live database, read in rowid order with each value's type and
bytes, followed by, for each file it covers, the path, size and modification
time. So it moves on any insert, update or delete of a row (including a row an
ordinary request writes), and on any file added,
removed, resized or touched. It does not read media bytes, so a file
rewritten with the same size and the same modification time is not seen;
the capture's own hashes are the proof. It leaves out, as noise: `melt/`
(trouble records), `tmp/` and `lost+found/`, and the `last_used_at` stamps in
`tokens.json` (the file is covered by its content without them). Those
exclusions apply to the fingerprint only; a capture still lists `melt/` and
`tokens.json` as they are. Its cost is one read of the database (under a
megabyte today) and one walk of the directory, no file contents.

The request log names the client (`client=<label>`) and writes a blob's
address without its hash, so the log never holds a capture's file list.

## Taking a census

`GET /driver/posts.json` is every post the ride holds — pinned or not, hidden or
not — with the leg, the checkpoint, the times, the pin decision, the published
point, and the photo's `id`, `path`, `thumb`, `sha256`, `taken_at` and
dimensions.

`/route.geojson` cannot answer this: it is open data and drops any post without
a pin. The image carries only a static busybox shell (no sqlite3), so the
app itself is the only census there is.

What it is for is duplicates, which a phone on a bad hotspot makes: the same
`photo.id` or `photo.sha256` twice, or two rows whose `taken_at` are seconds
apart. Delete the loser with `POST /driver/post/<id>/delete`. The photo bytes
stay on the volume by design — media is content-addressed and another post may
reference the same file.

## People and sign-in

Each person signs in with a username and password. Users live in `$DATA_DIR/users.json` (bcrypt hashes, role `admin` or `editor`, created, disabled); the session cookie is signed and carries the username, and a disabled user's cookie stops working at once. There is **no self sign-up**: only an admin creates a user, at `/driver/users` (add with a password or generate one, shown once; reset; disable). Editors can post, edit, check off and plan; only admins manage users. `PUSH_TOKEN` and a client token still open every `/driver` route except the admin ones (`/driver/users`, `/driver/tokens`).

Reset a password from the machine (the old one cannot be recovered):

```bash
fly ssh console -a <your-fly-app> -C "/app/roadtrip -set-password <username>"   # type the new password, one line, press Enter
```

The image carries a static busybox `sh`, so a plain `fly ssh console -a <your-fly-app>` opens a shell too; `-C` runs the one command without one. A password is six or more characters and length is the only rule. The running server re-reads `users.json` whenever the file changes, so the new password works at once and nothing is restarted.

## Testing the driver screen without driving

A simulated drive is **one position per signed-in driver, held on the server**, so every page and every device signed in as that driver sees the same car at the same instant. Nothing ticks in a tab and nothing is kept in browser storage: the position is computed at request time from the corridor, the seed, the start instant and the compression (`sim.go`, a port of the pure helpers in `static/js/sim.js`), and is only ever consumed server-side or handed to the HUD and Chester the way a phone fix is.

It exists only where `SIM_ALLOWED=1` (set it on a local test instance, never on the live site); otherwise the start route is a 404. Three routes, all signed-in:

- `POST /driver/sim/start` (form: `corridor` = `kgn-yyz`, `seed` blank for random, `x` compression default 60, `mph` cap, `rung` mile cap) then 303 to `/driver`. The "Simulated drive" block on `/driver` posts it; `/driver?sim=1|10|100|all&corridor=kgn-yyz&seed=N&x=` does too, once, and strips itself from the URL.
- `POST /driver/sim/stop` forgets it, everywhere.
- `GET /driver/sim.json` is `{running, corridor, seed, miles_done, mph, started_at}` or `{running:false}`, never the position.

While it runs, every page carries a red sticky banner, drawn by the server, `SIMULATED GPS — Kingston→Toronto corridor, seed N, 12.3 mi at 63 mph x60`, with Stop. The HUD asks the server without a position and `hud.js` does not call `navigator.geolocation` at all (an iPhone never prompts); Chester's question falls back to the simulated position, coarsened by `publishPosition` like a phone's. A browser position, when one is sent, still wins. The drive starts 0-5 mi along the corridor, re-draws its speed each simulated minute in 55-75 mph (`mph` caps it), and jitters each fix up to 30 m sideways. The same seed is the same drive. `hud_served` MELT records say `sim: true` and carry no coordinates. The old `from=`/`to=` straight-line mode is retired.

The behaviour is stated in `features/sim_position.feature` and run by godog from `go test` (`features_test.go`, `sim_steps_test.go`).

## Shipping it

This section describes the GitHub Actions workflows in `.github/workflows/`.
They are the maintainers' release path and **name their Fly app and site
address in the workflow files** (`FLY_APP` and `PROBE_URL` in `deploy.yml`,
`SITE` in `data.yml`). In a fork, change those three values first, or ignore
the workflows and release with `fly deploy` as the README shows. The `gh`
commands below use `-R clodemode/RoadTrip`; name your fork instead.

Two workflows release code, and the split between them is the point.

**`CI`** (`.github/workflows/ci.yml`) runs once per merge to trunk, as the
record: `gofmt`, the JS syntax check and JS tests, `go vet`, `go build`,
`go test` (the behaviour scenarios plain, every other test under `-race`), and a build of the production Docker image — because prod ships
the *image*, so an image that does not build is a broken deploy however green
the Go job is. The checks live in one shared definition,
`.github/actions/gates`. CI touches no secret and cannot reach the live ride.

**`Deploy`** (`.github/workflows/deploy.yml`) is `workflow_dispatch` **only**.
There is deliberately no push trigger: this site is live under someone's thumb
from a car, and auto-releasing every commit would put an unreviewed build in
front of the ride with no explicit go.

Releasing is lean: the suite is not run again on GitHub when CI already proved
the commit. Deploy asks GitHub whether `CI` has a completed, successful run on
trunk for exactly the commit being deployed. If it does, the gates are skipped
and the log names the CI run being trusted. If it does not (CI still running,
red or cancelled, a different commit, or the lookup failed) every gate runs in
the deploy, as before. The lean path is only ever taken on that positive proof.

**The release run sheet:**

1. Merge the PR.
2. Wait for the `CI` run on trunk to go green.
3. Dispatch `Deploy` with `apply`. Run `plan` first only if you want to see the
   image build without releasing.

```bash
# PLAN — the gates (or the CI record), and the image built on Fly's remote
# builder, WITHOUT releasing it. The default, so a slip of the finger does not
# reach the ride.
gh workflow run Deploy -R clodemode/RoadTrip --ref trunk -f mode=plan

# APPLY — the gates (or the CI record), the release, then an INDEPENDENT probe
# that the instance serves. A deploy's own exit code is not a state report.
gh workflow run Deploy -R clodemode/RoadTrip --ref trunk -f mode=apply
```

The probe hits `/healthz` on the `.fly.dev` host, which is the one path exempt
from both the canonical-host 301 and the `SITE_VISIBILITY=private` gate — so it
answers even while the site is closed.

The image keeps the platform path standard: the binary is `/app/roadtrip`
(`WORKDIR /app`) and everything persistent is under `/data`.
[`APP_PROFILE.yaml`](APP_PROFILE.yaml) at the repo root declares those paths
and the Fly app for the maintainers' own tooling; a self-hoster can ignore it.

**One-time setup:** a deploy token in the repo secret `FLY_API_TOKEN`.

```bash
fly tokens create deploy -a <your-fly-app>
# → Settings → Secrets and variables → Actions → New repository secret
```

### The data carriage

Code and data reach the volume by different roads, and only one of them is a
deploy. `fly deploy` replaces the image; it never touches `/data`. So the
private overlay — the addresses and notes that must not enter the repository —
needs a carriage of its own, and `.github/workflows/data.yml` is it.

**It travels in one direction and carries one file.** Prod is the source of
record for everything the ride produces: posts, photos, arrival stamps, all
authored from a phone on the road. Pushing any of that upward would destroy
the only copy. The overlay is the sole exception — operator-authored config
rather than a record, with its canonical copy in a repository secret, and a
freshly provisioned volume comes up without it. That is what makes it the one
thing that can safely ride up, and the one thing that has to.

```bash
# CENSUS — prove the credential, then READ the instance and report what is on
# the volume: post counts, posts sharing a photo, photos taken seconds apart,
# and which checkpoints have been arrived at. Writes nothing, anywhere.
gh workflow run Data -R clodemode/RoadTrip --ref trunk -f mode=census

# PLAN — the same credential proof, plus the secret parses and its keys are
# checkpoint ords. Writes nothing. The default.
gh workflow run Data -R clodemode/RoadTrip --ref trunk -f mode=plan

# APPLY — the same checks, the write, then a read-back comparing the
# checkpoint count the instance reports against what was sent.
gh workflow run Data -R clodemode/RoadTrip --ref trunk -f mode=apply
```

**The token gate runs first, and on its own.** It needs nothing but
`PUSH_TOKEN`, so a run still answers *does the credential work against the live
instance* when `PRIVATE_JSON` has never been set — which is the state a fresh
repository is in, and exactly when you want to know. An unset overlay secret is
a **warning** on `plan` (the useful half already ran) and an **error** on
`apply`, where there is genuinely nothing to push.

`census` is the read direction, and it is here for the same reason the write is:
so neither needs a laptop with the token on it. It answers what
`/route.geojson` cannot — that one is open data and drops an unpinned post,
and the image is `scratch`, so the app is the only census there is. What
reaches the run log is **ids and counts**: no titles, no photo paths, not a
single coordinate. The documents it pulls stay on the runner and die with the
job.

Two repository secrets: **`PUSH_TOKEN`** (the same value as the Fly secret of
that name) and **`PRIVATE_JSON`** (the whole overlay document, keys are
checkpoint ords). The carriage carries the token in one header and posts to
`/driver/private` behind the same `requireAuth` as every other admin route — the
same gate a person goes through, entered by machine, so there is no second auth
path to get wrong. Every mode proves the credential first with a
`GET /driver/posts.json`, which writes nothing. It does not check the repository
out: it talks to a running instance and has no use for the code.

The workflow logs **counts, never content**. The addresses are the whole point
of the overlay and never reach a run log.

### Editing lodging from the road

`/driver/lodging` is the same overlay as a form — every checkpoint's address and
notes for **the ride the site is showing**, editable from the phone. It
rewrites that ride's block and no other: an ord means nothing without its
ride, so one ride's entries are never shown against, or overwritten by,
another's (`privateData.forRide` is the only way to read one). It is the everyday path; the carriage is for
restoring a volume and for keeping a canonical copy off it. Clearing both
fields for a checkpoint removes its entry, which is how a stale address goes
away.

Both writers go through `savePrivate`, which writes a temp file alongside the
overlay and renames it. The overlay is re-read on *every* admin request, so a
half-written file would break the pages that exist to show it; a rename within
the directory is the one write a concurrent reader cannot catch mid-way.

The carriage follows the same rule. The shape it has always sent,
`{"checkpoints":{…}}`, replaces the first ride's block and leaves every other
ride's alone; `POST /driver/private/ride/<slug>` replaces that ride's block (a `?ride=` query parameter is refused: URLs are paths) and refuses the whole push, by name, when an entry matches no stop of the ride, either by number or by its `for` text (the refusal names the entry number and the `for`, never an address);
only a document that carries `"rides"` replaces the whole overlay.

⚠️ The two copies can drift. A `/driver/lodging` edit does not update
`PRIVATE_JSON`, and an `apply` replaces the first ride's block wholesale rather
than merging. After editing on the road, paste the result back into the secret.

### Working on it from Claude Code on the web

`.claude/hooks/session-start.sh` warms the Go module and build caches when a
web session starts, so `go build` / `go vet` / `go test` are ready immediately.
There is nothing else to install — the SQLite driver is pure Go and the tests
seed a throwaway database from the geojson the binary already embeds, so no
service and no network are needed at test time. The hook no-ops outside the web
sandbox (`$CLAUDE_CODE_REMOTE`), so a local checkout is untouched.

