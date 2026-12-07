Feature: A ride can be private, and a visitor sees nothing of it
  Kris, 2026-12-01: "We will be stingy with what we show the public, perhaps
  not even where I am going. This is a private itinerary." SITE_VISIBILITY
  still opens or closes the whole site; a ride's own visibility is a second,
  finer gate. A trip document says "visibility": "private" in its ride block,
  and the ride keeps it until the trip-keeper says otherwise: a re-push that
  says nothing about visibility never opens it. While the ride the site shows
  is private, a visitor is shown the most recent public ride instead, or a
  plain page when there is none. The signed-in trip-keeper sees everything,
  and the driver pages keep working on the private ride.

  Background:
    Given a public ride "Pine Ridge Loop" and a private ride "Hidden Cove Escape" the site shows

  Scenario Outline: A visitor's answer at <path> names nothing of the private ride
    When a private ride visitor opens "<path>"
    Then the answer names nothing of the private ride

    Examples:
      | path                                     |
      | /                                        |
      | /?ride=hidden-cove-escape                |
      | /plan                                    |
      | /plan?ride=hidden-cove-escape            |
      | /plan.json                               |
      | /plan.json?ride=hidden-cove-escape       |
      | /photos                                  |
      | /photos?ride=hidden-cove-escape          |
      | /route.geojson                           |
      | /tracks.json                             |
      | /listeninn                               |
      | /legs/d1-hidden-cove-escape              |
      | /legs/d1-hidden-cove-escape?ride=hidden-cove-escape |
      | /og/ride/hidden-cove-escape.png          |
      | /chester                                 |
      | /chester/preferences                     |
      | /driver/login                            |
      | /robots.txt                              |

  Scenario: The front page shows the most recent public ride while the ride the site shows is private
    When a private ride visitor opens "/"
    Then the answer names "Pine Ridge Loop"
    And the ride picker on the answer does not offer the private ride
    When a private ride visitor opens "/plan"
    Then the answer names "Pine Ridge Loop"

  Scenario: A photo of the private ride is not there for a visitor, and is for the trip-keeper
    Given the private ride has a photo titled "Secret Jetty at dawn"
    When a private ride visitor opens the private ride's photo page
    Then the answer is a 404 that names nothing of the private ride
    When a private ride visitor opens the private ride's photo card
    Then the answer is a 404 that names nothing of the private ride
    When a private ride visitor opens the private ride's photo file
    Then the answer is a 404 that names nothing of the private ride
    When a private ride visitor opens the private ride's thumbnail file
    Then the answer is a 404 that names nothing of the private ride
    When the private ride keeper opens the private ride's photo file
    Then the answer is a 200
    When the private ride keeper opens the private ride's photo page
    Then the answer names "Secret Jetty at dawn"

  Scenario: Music played on the private ride is not on the public list
    Given a song "Harbour Lights" by "The Cove Band" was played on the private ride
    When a private ride visitor opens "/tracks.json"
    Then the answer names nothing of the private ride
    And the answer does not name "Harbour Lights"
    When the private ride keeper opens "/tracks.json"
    Then the answer names "Harbour Lights"

  Scenario: With no public ride a visitor gets a plain page
    Given the trip-keeper marks every other ride private
    When a private ride visitor opens "/"
    Then the answer is a plain page that names no ride
    When a private ride visitor opens "/plan.json"
    Then the answer names nothing of the private ride
    And the answer does not name "Pine Ridge Loop"

  Scenario: The signed-in trip-keeper sees the private ride
    When the private ride keeper opens "/"
    Then the answer names "Hidden Cove Escape"
    When the private ride keeper opens "/plan.json"
    Then the answer names "Cove Harbor"
    When the private ride keeper opens "/driver/rides.json"
    Then the rides list says "hidden-cove-escape" is "private" and "pine-ridge-loop" is "public"

  Scenario: The driver pages keep working on the private ride the site shows
    When the private ride keeper opens "/driver/today"
    Then the answer is a 200
    When the private ride keeper opens "/driver?embed=1"
    Then the answer names "Hidden Cove Escape"

  Scenario: A re-push that says nothing about visibility keeps the ride private
    When the trip-keeper re-pushes "Hidden Cove Escape" without a visibility
    And a private ride visitor opens "/"
    Then the answer names nothing of the private ride
    And the answer names "Pine Ridge Loop"

  Scenario: A ride pushed with no visibility is public
    Given the trip-keeper pushes a ride "Open Prairie Run" with no visibility and the site shows it
    When a private ride visitor opens "/"
    Then the answer names "Open Prairie Run"

  Scenario: A private past ride is never offered to a visitor, even by name
    Given the site shows a later public ride "Summit Dawn Run"
    When a private ride visitor opens "/"
    Then the answer names "Summit Dawn Run"
    And the ride picker on the answer offers "Pine Ridge Loop"
    And the ride picker on the answer does not offer the private ride
    When a private ride visitor opens "/?ride=hidden-cove-escape"
    Then the answer names nothing of the private ride
    When a private ride visitor opens "/legs/d1-hidden-cove-escape?ride=hidden-cove-escape"
    Then the answer names nothing of the private ride

  Scenario: A trip document with a visibility that is neither public nor private is refused whole
    When the trip-keeper pushes a ride whose visibility is "secret"
    Then the push is refused with a 400

  # todo: todo-roadtrip-ride-visibility-has-no-control-on-the-plan-or-driver-page-it-is-curl-only
  # A ride's visibility used to be set only by the trip document or by curl;
  # from a phone the trip-keeper could neither see nor change it. The trip
  # switch on /plan and /driver now marks a private trip, and offers one
  # button for the trip the site shows that names that trip.
  Scenario: The trip-keeper's trip switch marks the private trip, and only that one
    When the private ride keeper opens "/plan"
    Then the trip switch marks "Hidden Cove Escape" private
    And the trip switch does not mark "Pine Ridge Loop" private

  Scenario: The trip-keeper opens the shown trip from the Plan page with a button that names it
    When the private ride keeper opens "/plan"
    Then the trip switch offers "Make Hidden Cove Escape public"
    When the trip-keeper presses "Make Hidden Cove Escape public" on "/plan"
    Then the keeper is sent back to "/plan"
    When the private ride keeper opens "/driver/rides.json"
    Then the rides list says "hidden-cove-escape" is "public" and "pine-ridge-loop" is "public"

  Scenario: The trip-keeper makes the shown trip private again from the driver screen
    Given the trip-keeper made the shown trip public
    When the private ride keeper opens "/driver"
    Then the trip switch offers "Make Hidden Cove Escape private"

  Scenario: A visitor's Plan page carries neither the mark nor the control
    When a private ride visitor opens "/plan"
    Then the answer does not name "Make "
    And the answer does not name "🔒"
