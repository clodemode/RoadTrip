Feature: A leg's day is judged in the zone the leg starts in
  A leg's zone decides which leg is "today". It is documented as the zone the
  leg starts in, but it was read from the leg's first own stop, and every leg
  after the first owns only the stops it arrives at, so it was the zone the leg
  ends in. On a leg that crosses a zone line, the day badge and the default
  leg for a new post rolled over an hour early or late around midnight.
  The stop between two legs still belongs to the earlier leg: posts,
  arrivals and the open data rely on it.

  Scenario: A leg that crosses a zone line is today from midnight where it starts
    Given the embedded seed trip as stored
    And a leg after the first whose start and end are in different zones
    Then that leg's zone is the zone of the stop it leaves from
    And at an instant on the leg's date where it starts, but not where it ends, that leg is today
