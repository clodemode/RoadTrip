Feature: Sign-in does not send people elsewhere, cannot be guessed at speed, and can be ended
  Audit, 2026-11-16: after a sign-in the site sent the browser to whatever
  "next" said so long as it began with one slash, and browsers read a
  backslash or a tab after that slash as the start of another site. Nothing
  slowed a run of wrong passwords, the form took a body of any size, and a
  session, once issued, could not be ended for thirty days.

  Background:
    Given a site with user ann whose password is known

  Scenario Outline: A next address that leaves the site is refused
    When ann signs in with next "<next>"
    Then she lands on "<lands>"

    Examples:
      | next                  | lands   |
      | /plan                 | /plan   |
      | /\evil.example        | /driver |
      | /<TAB>/evil.example   | /driver |
      | //evil.example        | /driver |
      | https://evil.example  | /driver |
      | /plan\..\evil.example | /driver |

  Scenario: The sixth wrong password from one address is refused before it is checked
    When five wrong passwords for ann arrive from one address
    Then each of them is answered 401
    When a sixth sign-in for ann arrives from that address with the right password
    Then the site answers 429
    And no session is issued
    When ann signs in from another address with the right password
    Then a session is issued

  Scenario: A sign-in body far larger than a form is refused
    When a sign-in arrives with a 64 KB password
    Then the site answers 413
    And no session is issued

  Scenario: Signing out ends the session on every device
    Given ann is signed in on her phone and on her laptop
    When ann signs out on her phone
    Then her laptop's session no longer opens the driver page

  Scenario: A password reset ends the sessions issued before it
    Given ann is signed in on her phone and on her laptop
    When an admin resets ann's password
    Then her phone's session no longer opens the driver page
    And her laptop's session no longer opens the driver page

  Scenario: A wrong sign-in does not write the typed name to the bus
    When a wrong sign-in arrives for the name "hunter2-typed-in-the-wrong-box"
    Then the record of it carries no typed name

  Scenario: The bus is read by an admin only
    When driver ann reads "/driver/melt.json"
    Then the site answers 403

  # todo: todo-roadtrip-security-review-2026-12-01-cross-ride-write-keeper-lockout-no-body-size-cap
  # Security review, 2026-12-01: twenty wrong passwords for a name, from any
  # addresses, refused that name everywhere for fifteen minutes, so a stranger
  # who knew it could lock the trip-keeper out from the car. A browser that has
  # signed in as that name before carries a known-device mark, and the
  # name-wide brake does not apply to it; the per-address brake still does.
  Scenario: A stranger spending the name-wide brake does not lock ann out of a browser she has signed in on
    Given ann has signed in once on her phone
    When twenty wrong passwords for ann arrive from twenty addresses
    And ann signs in on her phone from a new address with the right password
    Then a session is issued

  Scenario: The name-wide brake still holds for a browser that has never signed in as ann
    When twenty wrong passwords for ann arrive from twenty addresses
    And ann signs in from another address with the right password
    Then the site answers 429
    And no session is issued

  Scenario: A signed-in write far larger than any form is refused before it is read
    When ann sends a 2 MB body to "/driver/maps"
    Then the site answers 413

  Scenario: A photo post is still allowed its full size
    When ann sends a 2 MB body to "/driver/post"
    Then the site does not answer 413
