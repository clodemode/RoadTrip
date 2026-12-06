@spec-roadtrip-driver-screen-stop-actions-one-row-of-one-tap-jobs-and-a-contrast-guard-for-every-control-on-the-masthead
Feature: A flying trip's /driver is the Traveller screen, and a stay day says Staying
  Kris ruled 2026-12-06: on a flying trip (ride mode FLY) the driver screen
  is the Traveller screen. The masthead, the breadcrumb and the page title say
  Traveller. It leads with today's bookings, then Post a photo and Check in.
  It KEEPS the clocks-change strip, the ETA and the music card, which on an
  island trip is titled "Island Vibes" instead of "RoadTracks". It DROPS
  Navigate (Waze and the maps-app choice) and the miles done and left. A road
  trip's driver screen does not change at all.

  On a stay day nothing is under way: the centre of the screen used to read
  "Next" and then "No stop ahead", true but read like a fault. It now reads
  "Staying" and the place the traveller is staying at.

  # todo: todo-next-thread-roadtrip-traveller-screen-for-a-flying-trip-and-the-stay-day-centre-text-before-dec-6
  # todo: todo-roadtrip-a-stay-day-on-the-driver-screen-still-reads-next-no-stop-ahead-say-staying-in-the-centre-and-install-the-pre-push-hook-on-family-imac24
  # Invented places only: Ember Field, Larkspur Junction and Saltreed Bay are not real.

  Scenario: A flying trip's driver screen says Traveller in the masthead, the breadcrumb and the title
    Given the flying fixture trip is active and kris is on it
    When kris opens the driver screen on December 6
    Then the masthead menu reads "Traveller" and not "Driver"
    And the breadcrumb and the page heading read "Traveller"
    And the page title starts with "Traveller"

  Scenario: The Traveller screen leads with today's bookings, then Post a photo and Check in
    Given the flying fixture trip is active and kris is on it
    When kris opens the driver screen on December 6
    Then the screen leads with today's bookings, naming "Flight 12 Larkspur to Saltreed"
    And today's bookings come before the stop row
    And the stop row carries Check in and Post a photo

  Scenario: The Traveller screen keeps the clocks strip, the ETA and the music card, and drops Navigate and the miles
    Given the flying fixture trip is active and kris is on it
    When kris opens the driver screen on December 6
    Then the screen carries the clocks-change strip, the ETA and the music card
    And the screen carries no Navigate, no maps-app choice and no miles done or left

  # Kris ruled 2026-12-06, after PR 150: the next stop's "N mi ahead" line goes
  # too on a flying trip. A road trip keeps it.
  Scenario: The Traveller screen carries no miles-ahead line
    Given the flying fixture trip is active and kris is on it
    When kris opens the driver screen on December 6
    Then the screen carries no miles-ahead line

  Scenario: On an island trip the music card is titled Island Vibes
    Given the flying fixture trip is active and kris is on it
    When kris opens the driver screen on December 6
    Then the music card is titled "Island Vibes"

  Scenario: A road trip's driver screen is unchanged
    Given the road fixture trip is active and kris is on it
    When kris opens the driver screen on December 6
    Then the masthead menu reads "Driver" and not "Traveller"
    And the breadcrumb and the page heading read "Driver"
    And the screen carries Navigate, the maps-app choice and the miles done and left
    And the screen carries the miles-ahead line
    And the music card is titled "RoadTracks"
    And the screen carries no bookings section

  Scenario: A stay day reads Staying and the place in the centre of the screen
    Given the flying fixture trip is active and kris is on it
    And every stop of the flight out is arrived at
    When kris opens the driver screen on December 7
    Then the centre of the screen reads "Staying" and "Saltreed Bay"
    And the centre of the screen does not read "No stop ahead"
    And the live screen's centre text for that stay reads "Staying" and "Saltreed Bay"
