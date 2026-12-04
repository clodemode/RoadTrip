@spec-roadtrip-client-tokens-each-client-forges-its-own-token-an-admin-registers-its-hash-and-the-server-accepts-many-tokens-each-named-scoped-and-revocable
Feature: Each client carries its own token, registered by its hash
  Today one fixed PUSH_TOKEN is the only way a machine gets in: a new client
  can only copy that one secret, nothing says which client made a call, and
  revoking it means rotating it everywhere. A client now forges its own secret
  and gives the server only its sha256. A signed-in admin registers that hash
  on /driver/tokens under a label, optionally bound to one trip, with an
  expiry. The server accepts many tokens, each named, revocable and expiring,
  keeps the hash and never the secret, and records each use against the
  client's label. A client token passes where the push token passes and is
  never an admin. The fixed push token keeps working exactly as before. Every
  trip, person and client here is invented.

  Background:
    Given a site with the fixed push token set, an admin kris and a driver ann

  Scenario: An admin registers a client by its hash and the client's token is accepted
    When kris registers client "laptop-a" by its hash
    Then the site answers 302
    And "laptop-a" sending "POST" to "/driver/trip" is not refused
    And "laptop-a" sending "GET" to "/driver/rides.json" is not refused

  Scenario: Two clients hold different tokens and both are accepted
    Given kris has registered client "laptop-a"
    And kris has registered client "laptop-b"
    Then "laptop-a" sending "GET" to "/driver/rides.json" is not refused
    And "laptop-b" sending "GET" to "/driver/rides.json" is not refused
    When kris revokes client "laptop-a"
    Then "laptop-a" is the same answer as no token
    And "laptop-b" sending "GET" to "/driver/rides.json" is not refused

  Scenario: A revoked token is the same answer as no token
    Given kris has registered client "laptop-a"
    When kris revokes client "laptop-a"
    Then "laptop-a" is the same answer as no token

  Scenario: An expired token is the same answer as no token
    Given kris has registered client "laptop-a" for 1 day
    When 2 days pass
    Then "laptop-a" is the same answer as no token

  Scenario: A token nobody registered is refused
    Given a client "stranger" forged a token nobody registered
    Then "stranger" is the same answer as no token
    And the log says a token was refused and names neither the token nor its hash

  Scenario: The server keeps the hash and never the secret
    Given kris has registered client "laptop-a"
    And kris has registered client "laptop-b"
    Then the tokens file holds each client's hash and neither secret
    And the tokens page lists "laptop-a" and "laptop-b" and shows neither secret

  Scenario Outline: Only an admin session registers, lists or revokes tokens
    Given kris has registered client "laptop-a"
    When <who> sends "<method>" to "<address>"
    Then the site answers 403
    And the tokens are unchanged

    Examples:
      | who                       | method | address                         |
      | ann                       | GET    | /driver/tokens                  |
      | ann                       | POST   | /driver/tokens                  |
      | ann                       | POST   | /driver/tokens/laptop-a/revoke  |
      | the fixed push token      | GET    | /driver/tokens                  |
      | the fixed push token      | POST   | /driver/tokens                  |
      | the fixed push token      | POST   | /driver/tokens/laptop-a/revoke  |
      | a registered client token | GET    | /driver/tokens                  |
      | a registered client token | POST   | /driver/tokens                  |
      | a registered client token | POST   | /driver/tokens/laptop-a/revoke  |

  Scenario Outline: A bad registration is refused and nothing is stored
    Given kris has registered client "laptop-a"
    When kris registers label "<label>" with hash "<hash>" for "<days>" days on ride "<ride>"
    Then the site answers 400
    And the tokens are unchanged

    Examples:
      | label    | hash          | days | ride         |
      | laptop-c | NOT-HEX       |      |              |
      | laptop-c | UPPERCASE     |      |              |
      | laptop-c | SHORT         |      |              |
      | laptop-c | LAPTOP-A-HASH |      |              |
      | laptop-a | FRESH         |      |              |
      |          | FRESH         |      |              |
      | laptop-c | FRESH         | 91   |              |
      | laptop-c | FRESH         |      | no-such-ride |

  Scenario: A client token is never an admin
    Given kris has registered client "laptop-a"
    When "laptop-a" sends "GET" to "/driver/users"
    Then the site answers 403

  Scenario: A token bound to a trip writes to that trip and not the one the site shows
    Given the site shows "Hill Loop" and also holds the trip "Lake Run"
    And kris has registered client "helper" bound to "Lake Run"
    When "helper" drops a pin at 35.2, -101.0
    Then the site answers 200
    And "Lake Run" has one trail point
    And "Hill Loop" has no trail point
    And a visitor is still shown "Hill Loop"

  Scenario: An unbound token writes to the trip the site shows
    Given the site shows "Hill Loop" and also holds the trip "Lake Run"
    And kris has registered client "laptop-a"
    When "laptop-a" drops a pin at 35.2, -101.0
    Then the site answers 200
    And "Hill Loop" has one trail point
    And "Lake Run" has no trail point

  Scenario: Each use is recorded against the client's label
    Given kris has registered client "laptop-a"
    When "laptop-a" sends "GET" to "/driver/rides.json"
    Then the site answers 200
    And the tokens page shows "laptop-a" was last used
    And the log names client "laptop-a" and never its token or its hash

  Scenario: The fixed push token still works exactly as before
    Then the fixed push token sending "POST" to "/driver/trip" is not refused
    And the fixed push token sending "GET" to "/driver/rides.json" is not refused
    And a wrong fixed push token is the same answer as no token

  Scenario: With no fixed push token set, a registered client token still works
    Given the fixed push token is unset
    And kris has registered client "laptop-a"
    Then "laptop-a" sending "GET" to "/driver/rides.json" is not refused
    And the old fixed push token is the same answer as no token
