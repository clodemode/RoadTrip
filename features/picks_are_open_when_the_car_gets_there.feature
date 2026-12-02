# todo: todo-roadtrip-aimless-nearby-picks-get-no-open-at-arrival-hours-check
Feature: Every pick is checked against the hours when the car gets there, Aimless and cached ones too
  PR 95 dropped a coffee or food place closed when the car reaches it, but
  only along a route and only when TomTom was asked. In Aimless there is no
  route: the car reaches a place at now plus the drive to it, so the nearby
  search asks TomTom for opening hours too and drops a place closed by then.
  A set of candidates is kept a day; it is kept as TomTom gave it, and every
  tap checks it again against the time the car would get there now, so a
  place that was open at the first tap is not offered after it has closed.
  TomTom and the Messages API are local stubs.

  Scenario: An Aimless coffee shop closed by the time the car gets there is never sent to Chester
    Given an Aimless driver with Chester on
    And TomTom finds nearby the coffee shop "Far Corner" 6.4 km away, closing 5 minutes from now
    And TomTom finds nearby the coffee shop "Near Corner" 1.2 km away, closing 5 minutes from now
    And TomTom finds nearby the coffee shop "Unlisted Corner" 2 km away, with no opening hours
    When the Aimless driver taps Find picks
    Then the nearby search asked TomTom for opening hours
    And the Aimless ask told Chester about "Near Corner"
    And the Aimless ask told Chester about "Unlisted Corner" with "hours unknown"
    And the Aimless ask did not tell Chester about "Far Corner"

  Scenario: A cached along-route set is checked again against the time of the later tap
    Given a Destined driver heading to "hudson bend" at "2026-11-07T15:15:00-06:00" with Chester on
    And TomTom finds along the route the coffee shop "Late Bean" open until "16:00" today
    When the Destined driver taps Find picks
    And the Destined driver taps Find picks again at "2026-11-07T16:10:00-06:00"
    Then TomTom was searched along the route for coffee once
    And the first picks request named "Late Bean"
    And the second tap offers no coffee, and Chester was not told about "Late Bean" again
