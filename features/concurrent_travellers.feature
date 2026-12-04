@spec-roadtrip-concurrent-travellers-each-signed-in-person-works-on-their-own-trip-and-the-ride-the-site-shows-is-only-what-a-visitor-sees
Feature: Several trips run at once, and each signed-in person works on their own
  Kris, 2026-12-03: support several road trips at the same time. One trip can
  be in planning while another is on the road, and only a signed-in person
  sees them. The ride the site shows is only what a visitor sees. A signed-in
  person works on "my ride": the trip they chose, else (for a driver) the
  site's ride when they are on it, else the first trip they are assigned to
  that is active, else the first they are assigned to. The choice is stored
  per person and set only by POST /driver/ride/mine; nothing in any other
  address names the trip a write lands on. Every ride and person here is
  invented.

  Background:
    Given a site that shows "Hill Loop", with an active trip "Lake Run" and a planning trip "Coast Week"
    And driver ann is assigned to "Hill Loop"
    And driver bob is assigned to "Lake Run"
    And driver carol is assigned to "Hill Loop" and "Lake Run"
    And kris is an admin

  Scenario: Each driver's screen is their own trip
    When ann opens the driver screen
    Then it names "Hill Loop"
    When bob opens the driver screen
    Then it names "Lake Run"

  Scenario: Two drivers post at the same moment and each post lands on its own trip
    When ann and bob each send a new post
    Then "Hill Loop" has one new post by ann
    And "Lake Run" has one new post by bob

  Scenario: A pin dropped by bob is a trail point on his trip only
    When bob drops a pin at 35.2, -101.8
    Then the site answers 200
    And "Lake Run" has one trail point
    And "Hill Loop" has no trail point

  Scenario Outline: No address names the trip a write lands on
    When bob sends a new post to "<address>"
    Then "Hill Loop" has no new post
    And "Lake Run" has the post

    Examples:
      | address                                |
      | /driver/post                           |
      | /driver/post?ride=hill-loop            |
      | /driver/post?ride=hill-loop&ride=other |

  Scenario: A post of another trip is refused by its number
    Given a post by ann on "Hill Loop"
    When bob sends "POST" to that post's "delete"
    Then the site answers 404
    And that post is unchanged

  Scenario: An admin chooses the trip they work on, and nobody else moves
    When kris chooses "Lake Run" as his trip
    Then the site answers 303
    And kris's driver screen names "Lake Run"
    And a visitor is still shown "Hill Loop"
    And ann's driver screen still names "Hill Loop"

  Scenario: A JSON caller choosing a trip is answered in JSON
    When kris chooses "Lake Run" as his trip, asking for JSON
    Then the site answers 200
    And the answer says the trip is "lake-run"

  Scenario: A driver cannot choose a trip they are not assigned to
    When bob chooses "Hill Loop" as his trip
    Then the site answers 403
    And bob's driver screen still names "Lake Run"

  Scenario: A driver with two trips starts on the one the site shows and keeps the one she chooses
    When carol opens the driver screen
    Then it names "Hill Loop"
    When carol chooses "Lake Run" as her trip
    And carol signs in again
    And carol opens the driver screen
    Then it names "Lake Run"

  Scenario: Changing the trip the site shows moves nobody's chosen trip
    Given kris has chosen "Lake Run"
    And carol has chosen "Hill Loop"
    When the trip-keeper switches the site to "Coast Week"
    Then a visitor is now shown "Coast Week"
    And kris's driver screen still names "Lake Run"
    And carol's driver screen still names "Hill Loop"

  Scenario: The driver screen lists my trips with their state
    When kris opens his driver screen
    Then my trips list "Hill Loop" as "active"
    And my trips list "Lake Run" as "active"
    And my trips list "Coast Week" as "planning"
    When bob opens the driver screen
    Then my trips list "Lake Run" as "active"
    And my trips do not list "Hill Loop"
    And my trips do not list "Coast Week"

  Scenario: A chosen trip that is deleted falls back
    Given kris has chosen "Coast Week"
    When the trip-keeper deletes "Coast Week"
    And kris opens his driver screen
    Then the site answers 200
    And it names "Hill Loop"

  Scenario: A signed-in driver sees nothing of a private trip they are not assigned to
    Given "Lake Run" is private
    When ann opens the driver screen
    Then the page names nothing of "Lake Run"
    When ann looks at "/?ride=lake-run"
    Then the page names nothing of "Lake Run"
    When ann looks at "/plan?ride=lake-run"
    Then the page names nothing of "Lake Run"
    When bob looks at "/?ride=lake-run"
    Then the page names "Lake Run"
    When bob opens the driver screen
    Then it names "Lake Run"

  Scenario: The push token still writes to the trip the site shows
    When the push token sends a new post
    Then "Hill Loop" has the post
    And "Lake Run" has no new post
