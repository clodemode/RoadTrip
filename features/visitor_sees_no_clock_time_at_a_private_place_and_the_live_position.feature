@spec-roadtrip-traveller-profile-holds-home-like-waze-a-trip-starts-or-finishes-at-home-and-a-round-trip-reads-round-trip
Feature: A visitor sees no clock time at a private place, and the live position
  Kris, 2026-12-06, on the 2026-11-16 audit: a signed-out visitor never sees a
  clock time at a fuzzed checkpoint (the home start, a host's stop): the row
  still says Left or Arrived, the time is the trip-keeper's. The signed-in
  trip-keeper always sees the times. A per-ride setting that delayed or
  coarsened a visitor's view of the live position was added the same day and
  removed on Kris's ruling that it is not wanted: there is no such setting,
  and a visitor reads the live position as it was published. Every place in it
  is invented (testdata/trip-fixture.geojson).

  Background:
    Given the fixture trip is active, left from its private start and arrived at its first public stop

  Scenario: A visitor is told the start was left, and not when
    When a visitor opens the fixture Ride page
    Then the start row says "Left" with no clock time
    And the first public stop's row carries its arrival time
    And the visitor's map payload carries no arrival time at the start
    When the trip-keeper opens the fixture Ride page
    Then the start row carries the time it was left

  Scenario: A visitor whose latest point is the private start sees no time on it
    Given only the start has been left
    When a visitor opens the fixture Ride page
    Then the latest point names the start with no clock time
    When the trip-keeper opens the fixture Ride page
    Then the latest point names the start with the time it was left

  # todo: todo-roadtrip-remove-the-per-ride-visitor-position-delay-and-coarse-setting-kris-ruled-it-is-not-wanted-keep-the-no-clock-time-at-fuzzed-checkpoints-part
  Scenario: There is no visitor position setting, and a visitor reads a fresh play's live position
    Given a play 30 minutes ago and a trail point 30 minutes ago on the road
    When the trip-keeper asks for a visitor position delay of 3 hours
    Then there is no visitor position route
    And the rides list carries no visitor position
    And a visitor reads the play's point at 41.346, -101.346
    And a visitor's driven line passes 41.346, -101.346
