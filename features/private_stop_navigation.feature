Feature: The signed-in trip-keeper navigates to a stop's own address
  (Kris, 2026-11-12.) A friend's address may be in the database, marked
  private: a visitor never sees it and the stop is fuzzed for them. For the
  signed-in trip-keeper the database and the navigation are precise. When the
  stop being navigated to is private and has an address on the volume's private
  overlay, the Waze, Google Maps and Apple Maps links go to that address, as
  search text. A private stop with no address navigates as before, by its
  name. Every navigate link
  is built in one place. Nothing here reaches a visitor: no page and no JSON
  they can read carries the address. Every place and address here is invented.

  Background:
    Given kris is signed in
    And the active trip has stops A, B, C and D in order along a line, none arrived at
    And the drive has started at A
    And no stop is marked navigate by point

  Scenario: The driver screen's links go to the private address
    Given B is a private place
    And B has the private address "7 Quill Hollow Lane, Pemberwick"
    When kris reads the driver screen's navigation
    Then the driver links for Waze, Google Maps and Apple Maps carry the address of B

  Scenario: The Ride page's Navigate buttons go to the private address
    Given B is a private place
    And B has the private address "7 Quill Hollow Lane, Pemberwick"
    When kris reads the Ride page's navigation
    Then the Ride row for B has Waze, Google Maps and Apple Maps links that carry the address of B

  Scenario: The day's end links go to the private address
    Given D is a private place
    And D has the private address "7 Quill Hollow Lane, Pemberwick"
    When kris reads the Ride page's navigation
    Then the day's end links carry the address of D

  # Kris, 2026-11-18: "Must use precise addresses for navigation." A stop with
  # no address and no navigate-by-point mark used to go by its name (private)
  # or its point; it now goes by nothing, and says so in words. Never a link to
  # a guess.
  Scenario: A private stop with no address has no Navigate link
    Given B is a private place
    When kris reads the driver screen's navigation
    Then the driver links are empty and the driver screen says there is no address

  Scenario: A private stop marked navigate by point goes by its name
    Given B is a private place
    And B is marked navigate by point
    When kris reads the driver screen's navigation
    Then the driver links go to B by its name and carry no coordinates

  Scenario: Signed out, no page and no JSON carries the address
    Given B is a private place
    And B has the private address "7 Quill Hollow Lane, Pemberwick"
    When a visitor reads every page and JSON the site offers
    Then none of them carries the address of B

  # Kris, 2026-11-18, made late to a 9:00 appointment: the stop's point was a
  # guess near the town, its address was on file, and Navigate went to the
  # guess. "Must use precise addresses for navigation." A stop is a place the
  # car drives to, so a stop with an address on file is navigated to that
  # address whether or not it is private. A routing point is a swing-past point
  # that only steers the route, and keeps its approximate point.
  Scenario: A stop that is not private still navigates to its address on file
    Given B has the private address "7 Quill Hollow Lane, Pemberwick"
    When kris reads the driver screen's navigation
    Then the driver links for Waze, Google Maps and Apple Maps carry the address of B

  Scenario: The Ride page's Navigate buttons for a stop that is not private go to its address on file
    Given B has the private address "7 Quill Hollow Lane, Pemberwick"
    When kris reads the Ride page's navigation
    Then the Ride row for B has Waze, Google Maps and Apple Maps links that carry the address of B

  # Rewritten 2026-11-18 (Kris: precise addresses for navigation): the
  # coordinates are used only for a stop the trip document marks "nav": "point"
  # (a trailhead, a border crossing). An unmarked stop with no address has no
  # link at all.
  Scenario: A stop marked navigate by point navigates by its coordinates
    Given B is marked navigate by point
    When kris reads the driver screen's navigation
    Then the driver links go to B by its coordinates

  Scenario: Signed out, a stop that is not private carries no address
    Given B has the private address "7 Quill Hollow Lane, Pemberwick"
    When a visitor reads every page and JSON the site offers
    Then none of them carries the address of B

  # Kris, 2026-11-13. A route choice can put a different stop under the same
  # number (a visit on the way pushes the finish from stop 7 to stop 8 and takes
  # number 7 itself). An address may therefore say which stop it was filed for;
  # it is shown only against a stop of that name. An entry with no name behaves as
  # before, by its number alone.
  Scenario: An address filed for a named stop shows against that stop
    Given B is a private place
    And B has the private address "7 Quill Hollow Lane, Pemberwick" filed for its own name
    When kris reads the driver screen's navigation
    Then the driver links for Waze, Google Maps and Apple Maps carry the address of B

  Scenario: An address filed for another stop does not show against the stop that took its number
    Given B is a private place
    And B has the private address "7 Quill Hollow Lane, Pemberwick" filed for the stop "Elsewhere Corners"
    When kris reads the driver screen's navigation
    Then the driver links are empty and the driver screen says there is no address

  Scenario: An address filed for another stop is not on the post form or the Lodging screen, and a Lodging save keeps it
    Given B is a private place
    And B has the private address "7 Quill Hollow Lane, Pemberwick" filed for the stop "Elsewhere Corners"
    When kris opens the post form and the Lodging screen
    Then neither shows the address
    When kris saves the Lodging screen as it stands
    Then the overlay still holds the address filed for "Elsewhere Corners"

  # Kris, 2026-11-18: "the Navigate in Waze button needs to show what the
  # destination is." The button says where the link goes, in the words of what
  # it carries: an address, a search for a name, or a map point. A guess then
  # reads as one before the driver taps it.
  Scenario: The driver screen's Navigate names the address it goes to
    Given B has the private address "7 Quill Hollow Lane, Pemberwick"
    When kris opens the driver screen for its Navigate
    Then the driver screen's Navigate reads "Navigate to 7 Quill Hollow Lane, Pemberwick"
    And the driver screen's navigation says it goes to "7 Quill Hollow Lane, Pemberwick"

  Scenario: A private stop with no address says its Navigate searches its name
    Given B is a private place
    And B is marked navigate by point
    When kris opens the driver screen for its Navigate
    Then the driver screen's Navigate reads "Navigate to a search for the name Birch Gate"

  Scenario: A stop marked navigate by point says its Navigate goes to a map point
    Given B is marked navigate by point
    When kris opens the driver screen for its Navigate
    Then the driver screen's Navigate reads "Navigate to the map point for Birch Gate"
    And the driver screen's navigation says it goes to "the map point for Birch Gate"

  Scenario: The Ride page's Waze button names the address it goes to
    Given B has the private address "7 Quill Hollow Lane, Pemberwick"
    When kris reads the Ride page's navigation
    Then the Ride row for B has a Waze button that reads "Navigate in Waze to 7 Quill Hollow Lane, Pemberwick"

  Scenario: The day's end Waze button names the address it goes to
    Given D has the private address "7 Quill Hollow Lane, Pemberwick"
    When kris reads the Ride page's navigation
    Then the day's end Waze button reads "Navigate in Waze to 7 Quill Hollow Lane, Pemberwick"

  # todo: todo-roadtrip-private-overlay-entries-are-keyed-by-checkpoint-order-within-a-ride-so-a-route-choice-that-adds-a-stop-moves-them-to-the-wrong-checkpoint
  # An address typed on the Lodging screen is filed for the stop it was typed
  # against, so a route choice that puts another stop under its number does
  # not show it there.
  Scenario: An address saved on the Lodging screen is filed for its own stop
    Given B is a private place
    When kris types the address "7 Quill Hollow Lane, Pemberwick" for B on the Lodging screen and saves it
    Then the overlay still holds the address filed for "Birch Gate"
    When the stop "Elsewhere Corners" takes the number of B
    And kris reads the driver screen's navigation
    Then the driver links are empty and the driver screen says there is no address
