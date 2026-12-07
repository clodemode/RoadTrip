Feature: A plan change that gives an open stop a new place drops the stop's unscored ETAs
  A plan write rewrites an open stop in place, by its number, so the row keeps
  its id when the trip-keeper moves a night (Hudson Bend became Lindale TX on
  2026-11-13). An ETA made while the car was headed for the old place stayed on
  the row and would have been scored against the new one at the check-in. An
  ETA is about the place it was made for: when a plan write changes an open
  stop's name or leg, its unscored ETAs go in the same write. A stop the plan
  does not change keeps its ETAs.

  Scenario: Renaming an open stop drops its unscored ETAs and keeps another stop's
    Given the fixture trip is pushed and shown
    And an ETA is recorded for "Cedar Camp" and one for "Dogwood"
    When the trip is pushed again with "Cedar Camp" renamed "Cypress Camp"
    Then the stop now named "Cypress Camp" has no ETA
    And "Dogwood" still has its ETA
