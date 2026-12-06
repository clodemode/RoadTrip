Feature: One Drop Pin button in the header drops a dot on the map
  Kris, 2026-11-18, on the road: "Provide a single button drop point on all
  screens, in header, for driver or rider." Ruled the same morning: a pin is a
  dot on the map only, never a post on the timeline. One tap stores where the
  phone is, as a published point (a private place is its snapped cell), on the
  active ride. A pin never checks in at a stop and never skips one: that
  morning a post from home checked in at the round trip's finish and ended the
  trip. The button is for anyone signed in; a visitor has none.

  Background:
    Given kris is signed in
    And the active trip has stops A, B, C and D in order along a line, none arrived at
    And the drive has started at A

  Scenario Outline: The header carries one Drop Pin button on every page for a signed-in user
    When kris opens the page "<page>"
    Then the header carries exactly one Drop Pin button

    Examples:
      | page    |
      | /       |
      | /driver |
      | /plan   |
      | /photos |

  Scenario: The Drop Pin button is a solid light button its words and icon stand out on
    Kris, 2026-11-18: "the contrast on the button background is poor. It's
    hard to see the word and the icon." It was a dark outline on the dark
    masthead.
    When kris opens the page "/"
    Then the Drop Pin button carries no dark outline style
    And the Drop Pin button's words contrast with its own background at least 7 to 1
    And the Drop Pin button's background is light against the dark masthead

  Scenario: A visitor's header has no Drop Pin button
    When a visitor opens the Ride page for its header
    Then the header carries no Drop Pin button

  Scenario: A pin dropped at the last stop is a dot on the map and checks in nowhere
    When kris drops a pin with the phone at D
    Then the pin is accepted
    And no stop after A is arrived at or skipped
    And the pin made no post
    And the Ride map carries one pin

  Scenario: A visitor cannot drop a pin
    When a visitor drops a pin with the phone at D
    Then the pin is refused
    And the Ride map carries no pin

  Scenario: A pin dropped by mistake is deleted from the driver screen
    A pin dropped by mistake, or by a client token aimed at the wrong trip,
    used to stay until the database was opened by hand
    (todo-roadtrip-a-dropped-pin-trail-point-has-no-delete-route).
    When kris drops a pin with the phone at D
    And kris opens the page "/driver"
    Then the driver screen lists the pin with a delete control
    When kris deletes that pin
    Then the pin is deleted
    And the Ride map carries no pin

  Scenario: A pin on another trip cannot be deleted, and says only "not found"
    Given a pin was dropped on another trip
    When kris deletes that pin
    Then the delete answers not found
    And that pin is still stored

  Scenario: A visitor cannot delete a pin
    When kris drops a pin with the phone at D
    And a visitor deletes that pin
    Then the delete is refused
    And the Ride map carries one pin
