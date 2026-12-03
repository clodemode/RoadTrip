# todo: todo-roadtrip-ride-page-passed-routing-point-reads-only-held-positions-so-a-drive-with-no-ask-play-or-post-never-drops-it
Feature: The driver screen's own fix drops a passed routing point, and no visitor ever sees it
  A routing point was passed only by a position the app held: a post, a Chester
  ask, a track play or a dropped pin. The driver screen sends the phone's fix
  every few seconds and kept none, so a drive with none of those kept sending
  Waze back to a point already behind the car. Kris ruled 2026-12-02: the
  driver screen may store a throttled point from the phone's real, moving fix
  in Trip mode, used only to drop passed routing points. It is published
  through the store's fuzz seam like every trail point, is never shown to a
  visitor and never joins the public trail. Every place and coordinate here is
  invented.

  Scenario: Driving past a routing point with only the driver screen open drops it
    Given a trip whose document carries routing points
    And the car has arrived at "Alder"
    When the driver screen is polled with a moving phone fix past Plum Bridge
    And the driver reads the Ride page
    Then the Ride page Waze link goes to "Quince Turn"

  Scenario: The driver screen's point never reaches a visitor
    Given a trip whose document carries routing points
    And the car has arrived at "Alder"
    And the trail a visitor sees is noted
    When the driver screen is polled with a moving phone fix past Plum Bridge
    Then the trail a visitor sees is unchanged
    And the ride holds one driver-screen point

  Scenario: A parked phone stores nothing
    Given a trip whose document carries routing points
    And the car has arrived at "Alder"
    When the driver screen is polled with a parked phone fix past Plum Bridge
    Then the ride holds no driver-screen point

  Scenario: A phone polling every few seconds stores one point, not one per poll
    Given a trip whose document carries routing points
    And the car has arrived at "Alder"
    When the driver screen is polled with a moving phone fix past Plum Bridge
    And the driver screen is polled with a moving phone fix past Quince Turn
    Then the ride holds one driver-screen point
