# todo: todo-roadtrip-seed-leg-caveat-is-dropped-at-import-surface-it-on-leg-page-and-geojson
Feature: A leg's caveat is shown on its page and in the route data
  A trip document may carry a caveat on a leg: the one line the driver needs at
  the turn (an entry rule, a pass that may be closed, the road to take instead).
  The import used to keep the route hint and drop the caveat. It is kept now,
  shown under the route hint on the leg's page, and carried in the route data.
  Every place here is invented.

  Scenario: A leg whose document carries a caveat shows it
    Given the fixture trip is pushed with the caveat "Ridge gate shuts at dusk; take the valley road after six" on its first leg
    When the trip-keeper opens the first leg's page
    Then the page shows "Ridge gate shuts at dusk; take the valley road after six"
    And the route data's first leg carries the caveat "Ridge gate shuts at dusk; take the valley road after six"

  Scenario: A leg with no caveat shows none
    Given the fixture trip is pushed as it is
    When the trip-keeper opens the first leg's page
    Then the page has no caveat line
