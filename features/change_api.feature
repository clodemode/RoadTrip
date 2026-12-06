@spec-roadtrip-change-api-every-trip-change-is-a-named-op-planned-then-applied-by-its-hash-from-the-web-page-or-duet-through-roadtrips-own-mcp-endpoint
Feature: A trip change is a named op, planned first and applied by its plan hash
  Kris, 2026-12-06: "goal is to do Trip Planning and Updates from DUET or from
  the web page itself", and the change-API lives in RoadTrip. Every change is
  a named op. A plan reads and writes nothing, and answers a summary and a
  hash. An apply carries that hash, the server plans again, and a hash that
  differs writes nothing. Each apply keeps a snapshot of what it touched, and
  each plan and apply is an audit row naming the client. Phase A: the
  registry, plan and apply, the snapshot, the audit, the read and change
  scopes, and three ops: trip.read, trip.depart and stop.arrive. Every trip,
  person and client here is invented. Stamps are in the past: nobody arrives
  where they have not yet been, so a stamp in the future is refused here as it
  is in the browser.

  Background:
    Given a site with an admin kris
    And an Island Trip "isle-2026-01" from airport A by flight to airport B, then a transfer to resort C
    And a CAR trip "loop-2027-02" with stops P, Q and R
    And "isle-2026-01" is the ride the site shows

  Scenario: The ops are listed with their arguments
    Given kris has registered client "duet" with scope "change"
    When "duet" lists the change ops
    Then the list holds "trip.read", "trip.depart" and "stop.arrive"
    And each op names its arguments and whether it writes

  Scenario: trip.read reads a trip that is not the ride the site shows
    Given kris has registered client "duet" with scope "read"
    When "duet" reads trip "loop-2027-02"
    Then the answer names stops P, Q and R in order and the state "planning"
    And no private address is in the answer

  Scenario: A plan writes nothing and answers a summary and a hash
    Given kris has registered client "duet" with scope "change"
    When "duet" plans "trip.depart" on "isle-2026-01" at "2026-01-10T06:05:00-06:00"
    Then the answer has a plan hash
    And the summary says "Traveling now: depart airport A at 06:05 CST"
    And airport A is not departed

  Scenario: An apply with the plan's hash makes the change, keeps a snapshot and an audit row
    Given kris has registered client "duet" with scope "change"
    And "duet" has planned "trip.depart" on "isle-2026-01" at "2026-01-10T06:05:00-06:00"
    When "duet" applies it with that plan hash
    Then airport A is departed at 06:05 in America/Chicago
    And the audit holds a plan row and an apply row by "duet" for "trip.depart"
    And the apply's snapshot holds airport A with no departure

  Scenario: An apply whose trip changed since the plan is refused as stale and writes nothing
    Given kris has registered client "duet" with scope "change"
    And "duet" has planned "stop.arrive" at airport B on "isle-2026-01" at "2026-01-10T09:48:00-05:00"
    And kris stamps airport B arrived at "2026-01-10T09:50:00-05:00" in the browser
    When "duet" applies it with that plan hash
    Then the answer is 409 and says "stale: plan again"
    And airport B is arrived at 09:50

  Scenario: An apply with no plan hash is refused
    Given kris has registered client "duet" with scope "change"
    When "duet" applies "trip.depart" on "isle-2026-01" with no plan hash
    Then the answer is 400 and says "plan_hash is required"
    And airport A is not departed

  Scenario: A read token may read but not plan or apply
    Given kris has registered client "viewer" with scope "read"
    When "viewer" plans "trip.depart" on "isle-2026-01" at "2026-01-10T06:05:00-06:00"
    Then the site answers 403
    And the audit holds no row by "viewer"

  Scenario: A change token opens the change routes and none of the old form routes
    Given kris has registered client "duet" with scope "change"
    Then "duet" sending "POST" to "/driver/ride/depart" is the same answer as no token
    And "duet" sending "GET" to "/driver/rides.json" is the same answer as no token

  Scenario: A token bound to one trip cannot change another
    Given kris has registered client "duet" with scope "change" bound to "isle-2026-01"
    When "duet" plans "stop.arrive" at stop P on "loop-2027-02" at "2027-02-01T09:00:00-06:00"
    Then the site answers 403

  Scenario: stop.arrive can clear an arrival, and the snapshot keeps the old stamp
    Given kris has registered client "duet" with scope "change"
    And airport B is arrived at "2026-01-10T09:48:00-05:00"
    And "duet" has planned "stop.arrive" at airport B on "isle-2026-01" with clear
    When "duet" applies it with that plan hash
    Then airport B is not arrived
    And the apply's snapshot holds airport B arrived at 09:48

  Scenario: A signed-in browser is a caller like a token, and the audit names the person
    Given kris is signed in to the browser
    When kris plans and applies "trip.depart" on "isle-2026-01" at "2026-01-10T06:05:00-06:00"
    Then the audit holds an apply row by "kris" for "trip.depart"

  # Kris ruled 2026-12-06: Traveling now on every trip, a Road Trip included.
  Scenario: An Island Trip and a CAR trip both say Traveling now
    Given kris is signed in to the browser
    And each trip was opened by a Start post and has not left its start
    When kris opens the driver screen on "isle-2026-01"
    Then the driver screen offers "Traveling now" and not "Driving now"
    When kris opens the driver screen on "loop-2027-02"
    Then the driver screen offers "Traveling now" and not "Driving now"
