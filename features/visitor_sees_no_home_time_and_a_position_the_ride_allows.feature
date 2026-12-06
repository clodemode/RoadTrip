Feature: A visitor sees no clock time at a private place, and the position the ride allows
  Kris, 2026-12-06, on the 2026-11-16 audit: a signed-out visitor never sees a
  clock time at a fuzzed checkpoint (the home start, a host's stop): the row
  still says Left or Arrived, the time is the trip-keeper's. And each ride may
  turn on, by hand, a visitor position setting: delay the car's live position
  by N hours, or coarsen it to two decimals (about a kilometre). It is off by
  default, because live from the road is the product. The signed-in
  trip-keeper always sees the times and the live position. Every place in it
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

  Scenario: With no setting, a visitor reads the live position
    Given a play 30 minutes ago and a trail point 30 minutes ago on the road
    Then the ride's visitor position is "live"
    And a visitor reads the play's point at 41.346, -101.346
    And a visitor's driven line passes 41.346, -101.346

  Scenario: Coarse shows a visitor two decimals and the trip-keeper the stored point
    Given a play 30 minutes ago and a trail point 30 minutes ago on the road
    When the trip-keeper sets the ride's visitor position to coarse
    Then the ride's visitor position is "coarse"
    And a visitor reads the play's point at 41.35, -101.35
    And a visitor's driven line passes 41.35, -101.35
    And the trip-keeper reads the play's point at 41.346, -101.346

  Scenario: A delay holds back a visitor's newer points and shows the older ones
    Given a play 30 minutes ago and a trail point 30 minutes ago on the road
    And a play 5 hours ago and a trail point 5 hours ago further back
    When the trip-keeper sets the ride's visitor position to a delay of 3 hours
    Then the ride's visitor position is "delay:3"
    And a visitor reads no point on the play from 30 minutes ago
    And a visitor reads the play from 5 hours ago at 41.123, -101.123
    And a visitor's driven line passes 41.123, -101.123
    And a visitor's driven line does not pass 41.346, -101.346
    And the trip-keeper reads the play's point at 41.346, -101.346

  Scenario: The setting refuses what it cannot keep, and a visitor cannot set it
    When the trip-keeper sets the ride's visitor position to a delay of 0 hours
    Then the setting is refused
    When the trip-keeper sets the ride's visitor position to "nearby"
    Then the setting is refused
    When a visitor tries to set the ride's visitor position to live
    Then the setting is refused
    And the ride's visitor position is "live"
