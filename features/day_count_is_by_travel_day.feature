Feature: The driver screen counts travel days, not legs
  A flying trip has several legs on one day: a drive to the airport, a
  flight, a connection and a transfer. The driver screen used to count each
  leg as a day, so the first morning of a flying trip read "Day 1 of 5". A
  day is a calendar day: the trip runs from its first travel day to its last,
  and a day between with no leg is a stay day, still counted. On a stay day
  nothing is under way: the screen says where the traveller is staying and
  offers no next stop, never the flight home. "Today" is judged as before, in
  the zone of the leg or of the place the traveller has reached, never in one
  zone for the whole ride. A road trip with one leg a day reads as it did.

  # Invented places only: Elmsford, Brackett Field, Halverton, Saltmere and
  # Corvo Bay are not real.

  Scenario: Four legs on one travel day are one day
    Given a flying trip out on December 6 in four legs and home on December 14 in one
    When the driver screen is drawn on December 6
    Then the driver screen reads "Day 1 of 9"
    And the home page badge reads "Day 1 of 9"

  Scenario: A position on the third leg of the first travel day is still day 1
    Given a flying trip out on December 6 in four legs and home on December 14 in one
    When the driver screen is drawn on December 6 with a position on the third leg
    Then the driver screen reads "Day 1 of 9"

  Scenario: A stay day is counted and nothing is under way
    Given a flying trip out on December 6 in four legs and home on December 14 in one
    And every stop of the outbound legs is arrived at
    When the driver screen is drawn on December 9
    Then the driver screen reads "Day 4 of 9"
    And the home page badge reads "Day 4 of 9"
    And the driver screen says it is staying at "Corvo Bay", with no leg under way and no next stop

  Scenario: The return day is the last day
    Given a flying trip out on December 6 in four legs and home on December 14 in one
    And every stop of the outbound legs is arrived at
    When the driver screen is drawn on December 14
    Then the driver screen reads "Day 9 of 9"
    And the driver screen's next stop is "Brackett Field"

  Scenario: A road trip with one leg a day reads as before
    Given a road trip of 4 legs on 4 days in a row from December 6
    When the driver screen is drawn on December 8
    Then the driver screen reads "Day 3 of 4"
    And the home page badge reads "Day 3 of 4"

  # Kris, 2026-12-07 on the Cabarete trip: "the d1, d2 designations are a
  # total mess. d1 was both flights, d2 is a full day". The d-number on a leg
  # chip, a day's-end mark and a leg page is the calendar day, never the
  # leg's place in the list.
  Scenario: The legs of one travel day all carry that day's d-number
    Given a flying trip out on December 6 in four legs and home on December 14 in one
    When the ride page marks are drawn
    Then the legs read "d1, d1, d1, d1, d9"
    And the stop "Corvo Bay" is marked "d1"

  Scenario: A road trip with one leg a day keeps d1, d2, d3, d4
    Given a road trip of 4 legs on 4 days in a row from December 6
    When the ride page marks are drawn
    Then the legs read "d1, d2, d3, d4"
