# todo: todo-roadtrip-drive-through-points-feed-navigate-but-are-not-listed-or-drawn-kris-could-not-see-his-parkway-points-on-ride-or-plan
Feature: Waypoints are listed and drawn, not only fed to Navigate
  A routing point changes where Navigate goes, so it is shown wherever the road
  is: listed in order between the stops on the Ride page and the driver screen,
  each said to be passed or ahead, drawn as a small marker on the Ride and Plan
  maps, and listed by day in /plan.json. A person reads it as a Waypoint, a
  point that aids routing (Kris, 2026-11-11); it is never a stop to check in at.
  A point at or beside a private place is never shown to a signed-out visitor.
  Every place and coordinate here is invented.

  Scenario: The Ride page lists the day's waypoints in order between the stops
    Given a trip whose document carries routing points
    And the car has arrived at "Alder"
    When the driver reads the Ride page
    Then the Ride page lists the waypoint "Plum Bridge" between "Alder" and "Birch Gate"
    And the Ride page lists the waypoint "Quince Turn" between "Birch Gate" and "Cedar Camp"
    And the Ride page says the waypoint "Plum Bridge" is ahead
    And no waypoint on the Ride page offers a check-in

  Scenario: A waypoint the car has passed is said to be passed on the Ride page
    Given a trip whose document carries routing points
    And the car has arrived at "Alder"
    And the app holds the car past Plum Bridge
    When the driver reads the Ride page
    Then the Ride page says the waypoint "Plum Bridge" is passed
    And the Ride page says the waypoint "Quince Turn" is ahead

  Scenario: The Ride page says Navigate goes to the waypoint first
    Given a trip whose document carries routing points
    And the car has arrived at "Alder"
    When the driver reads the Ride page
    Then the Ride page says Navigate goes to "Plum Bridge" first

  Scenario: The Ride map draws the waypoints as small markers, not as stops
    Given a trip whose document carries routing points
    When the driver reads the Ride page
    Then the Ride map carries the waypoints "Plum Bridge, Quince Turn"
    And no waypoint is among the Ride map's stops

  Scenario: The driver screen lists the day's waypoints and says where Navigate goes first
    Given a trip whose document carries routing points
    And the car has arrived at "Alder"
    When the trip-keeper opens the driver screen on the routing trip
    Then the driver screen lists the waypoints "Plum Bridge, Quince Turn" in order
    And the driver screen says Navigate goes to "Plum Bridge" first

  Scenario: The driver screen's live answer marks a waypoint passed once the car is past it
    Given a trip whose document carries routing points
    And the car has arrived at "Alder"
    When the car sits past Birch Gate
    Then the driver screen's live answer says "Plum Bridge" is passed and "Quince Turn" is ahead

  Scenario: The plan data lists the waypoints by day and the Plan map is given them
    Given a trip whose document carries routing points
    When a visitor reads /plan.json
    Then day 1 of the plan lists the waypoints "Plum Bridge, Quince Turn"
    And day 2 of the plan lists no waypoint
    And the Plan page gives its map the waypoints "Plum Bridge, Quince Turn"

  Scenario: A road the plan did not take lists none of the waypoints of the road it did
    Given a trip whose document carries routing points
    When a visitor reads /plan.json for the valley road
    Then day 1 of the plan lists no waypoint

  Scenario: A signed-out visitor is not shown a waypoint at or beside a private place
    Given a trip whose document carries routing points
    And a waypoint "Door Lane" is held beside the private start
    When a signed-out visitor reads the Ride page, the Plan page and /plan.json
    Then none of them names "Door Lane"
    And none of them carries a coordinate of "Door Lane"
    And the Ride page still lists the waypoint "Plum Bridge" between "Alder" and "Birch Gate"
