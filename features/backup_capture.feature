@spec-roadtrip-backup-and-rehydrate-a-beat-fired-lean-container-captures-the-whole-volume-proves-it-and-every-kate-is-born-from-a-proven-backup
Feature: The site hands a machine a proven copy of its whole data directory
  A backup client asks for a cheap fingerprint of the data directory and,
  when it has changed, for a capture: a manifest of every file under the
  data directory with its size and sha256, the database as a consistent copy
  SQLite made itself, and each file served by its hash. Every file outside
  media/ and photo-holding/ is copied when the capture is taken and served
  from that copy, so the site rewriting it later, even to stamp the capturing
  client's own token, changes nothing the client is given. A photo is served
  from the live file and hashed again, so one that changed after the manifest
  was built is a 409, never other bytes. A capture is held for a bounded time
  and count, and its copies go with it. A
  client token can be scoped to backup: then it opens the four backup routes
  and nothing else. Every trip, file and client here is invented.

  Background:
    Given a site with the fixed push token set, an admin kris and a driver ann
    And the data directory holds invented media, a trip file and the side files

  Scenario: A capture lists every file, and each one is served with exactly the bytes listed
    When the fixed push token takes a capture
    Then the site answers 200
    And the manifest lists every regular file of the data directory but tmp, lost+found and the live database
    And every file the manifest lists is served with the bytes whose sha256 it lists

  Scenario: The database copy is SQLite's own and it is whole
    When the fixed push token takes a capture
    Then the manifest's database is "roadtrip.sqlite3" and its integrity_check is "ok"
    And the database copy served opens, passes integrity_check and has the live database's table counts
    And the manifest lists no -wal or -shm file and nothing under tmp or lost+found

  Scenario: The capture carries the same fingerprint the fingerprint route gives
    When the fixed push token reads the fingerprint
    And the fixed push token takes a capture
    Then the capture's fingerprint is the fingerprint read

  Scenario: A mere request does not move the fingerprint
    Given kris has registered client "laptop-a"
    And the fixed push token reads the fingerprint
    When "laptop-a" sends "GET" to "/driver/rides.json"
    And the site writes a MELT record
    And the fixed push token reads the fingerprint again
    Then the fingerprint is unchanged

  Scenario Outline: A write moves the fingerprint
    Given the fixed push token reads the fingerprint
    When <write>
    And the fixed push token reads the fingerprint again
    Then the fingerprint has changed

    Examples:
      | write                                         |
      | the fixed push token drops a pin              |
      | a stored row is changed in place, none added  |
      | a new photo file lands in media               |

  Scenario: A backup token does the whole backup
    Given kris has registered backup client "nightly"
    Then "nightly" reads the fingerprint, takes a capture, fetches every blob and releases it

  Scenario Outline: A backup token is refused everywhere else, as an unknown token is
    Given kris has registered backup client "nightly"
    Then "nightly" sending "<method>" to "<address>" is the same answer as no token

    Examples:
      | method | address                |
      | POST   | /driver/trip           |
      | GET    | /driver/rides.json     |
      | POST   | /driver/private        |
      | GET    | /driver/tokens         |
      | POST   | /driver/pin            |
      | GET    | /driver/posts.json     |
      | GET    | /driver                |

  Scenario: A backup token cannot be bound to a trip
    When kris registers backup client "nightly" bound to the ride the site shows
    Then the site answers 400
    And there is no token "nightly"

  Scenario: An everyday client token opens the backup routes and still works where it did
    Given kris has registered client "laptop-a"
    Then "laptop-a" reads the fingerprint, takes a capture, fetches every blob and releases it
    And "laptop-a" sending "GET" to "/driver/rides.json" is not refused
    And "laptop-a" sending "POST" to "/driver/trip" is not refused

  Scenario: An admin's session does the whole backup
    Then kris reads the fingerprint, takes a capture, fetches every blob and releases it

  Scenario Outline: Everyone else gets on a backup route what they get on a keeper route
    Given the fixed push token has taken a capture
    When <who> sends "<method>" to the backup route "<address>"
    Then the site answers <code>
    And that is the answer <who> gets on a keeper route

    Examples:
      | who                    | method | address                 | code |
      | a visitor              | GET    | /driver/backup/fingerprint | 302 |
      | a visitor              | POST   | /driver/backup/capture  | 401  |
      | a visitor              | GET    | BLOB                    | 302  |
      | a visitor              | POST   | RELEASE                 | 401  |
      | ann                    | GET    | /driver/backup/fingerprint | 403 |
      | ann                    | POST   | /driver/backup/capture  | 403  |
      | ann                    | GET    | BLOB                    | 403  |
      | ann                    | POST   | RELEASE                 | 403  |
      | a revoked backup token | GET    | /driver/backup/fingerprint | 302 |
      | a revoked backup token | POST   | /driver/backup/capture  | 401  |
      | an expired backup token | GET   | BLOB                    | 302  |
      | an expired backup token | POST  | RELEASE                 | 401  |
      | an unknown token       | GET    | /driver/backup/fingerprint | 302 |
      | an unknown token       | POST   | /driver/backup/capture  | 401  |

  Scenario: A capture holds its own copy of every file outside media and photo-holding
    When the fixed push token takes a capture
    Then the capture holds its own copy of every file it lists outside media and photo-holding, and of nothing else

  Scenario: A client whose use is stamped between the manifest and the blob still gets tokens.json as captured
    Given kris has registered client "laptop-a"
    And "laptop-a" has taken a capture
    When 2 minutes pass for the tokens
    And "laptop-a" fetches the blob of "tokens.json" from that capture
    Then the site answers 200
    And the bytes served are the ones the manifest lists for "tokens.json"
    And "tokens.json" on disk is no longer those bytes

  Scenario Outline: A side file the site rewrites after the manifest is served as it was at capture time
    Given the fixed push token has taken a capture
    When "<file>" is rewritten with one byte more
    And the fixed push token fetches the blob of "<file>" from that capture
    Then the site answers 200
    And the bytes served are the ones the manifest lists for "<file>"
    And "<file>" on disk is no longer those bytes

    Examples:
      | file                      |
      | users.json                |
      | private.json              |
      | trips/sample-loop.geojson |
      | melt/roadtrip.jsonl       |

  Scenario Outline: A photo that changed after the manifest was built still answers 409
    Given the fixed push token has taken a capture
    When "<file>" is rewritten with one byte more
    And the fixed push token fetches the blob of "<file>" from that capture
    Then the site answers 409

    Examples:
      | file                         |
      | media/ab/abcdef-invented.jpg |
      | photo-holding/7/held.jpg     |

  Scenario: A photo removed after the manifest was built answers 409
    Given the fixed push token has taken a capture
    When "media/ab/abcdef-invented.jpg" is removed
    And the fixed push token fetches the blob of "media/ab/abcdef-invented.jpg" from that capture
    Then the site answers 409

  Scenario: A side file over 8 MB is not copied: it is served from the live file and answers 409 once it changes
    Given a side file of 9 MB lands at "notes/oversized-invented.bin"
    When the fixed push token takes a capture
    Then the manifest lists "notes/oversized-invented.bin"
    And the capture holds no copy of "notes/oversized-invented.bin"
    When the fixed push token fetches the blob of "notes/oversized-invented.bin" from that capture
    Then the site answers 200
    And the bytes served are the ones the manifest lists for "notes/oversized-invented.bin"
    When "notes/oversized-invented.bin" is rewritten with one byte more
    And the fixed push token fetches the blob of "notes/oversized-invented.bin" from that capture
    Then the site answers 409

  Scenario: A hash the capture does not hold, and a capture nobody took, answer 404
    Given the fixed push token has taken a capture
    When the fixed push token fetches a blob that capture does not hold
    Then the site answers 404
    When the fixed push token fetches a blob from a capture nobody took
    Then the site answers 404

  Scenario: A released capture answers 404 and its database copy is gone
    Given the fixed push token has taken a capture
    When the fixed push token releases that capture
    Then the site answers 200 and says it is released
    And that capture's database copy is gone
    And that capture's copies are gone
    And fetching any blob of that capture answers 404
    And releasing that capture again answers 404

  Scenario: An expired capture answers 404
    Given the fixed push token has taken a capture
    When 3 hours pass for the captures
    Then fetching any blob of that capture answers 404
    And releasing that capture again answers 404
    And that capture's copies are gone

  Scenario: A third capture drops the oldest
    Given the fixed push token has taken 3 captures
    Then the first capture answers 404
    And the second and third captures still serve their database copies
    And only two database copies are left
    And the first capture's copies are gone and the other two keep theirs

  Scenario: A tokens file written before scopes loads, its tokens unscoped
    Given a tokens file from before scopes holds client "old-laptop"
    Then "old-laptop" sending "GET" to "/driver/rides.json" is not refused
    And the tokens page shows "old-laptop" with scope "every keeper route"

  Scenario: The tokens page shows each token's scope
    Given kris has registered client "laptop-a"
    And kris has registered backup client "nightly"
    Then the tokens page shows "laptop-a" with scope "every keeper route"
    And the tokens page shows "nightly" with scope "backup"

  Scenario: The log names the backup client and holds no hash list and no secret
    Given kris has registered backup client "nightly"
    When "nightly" reads the fingerprint, takes a capture, fetches every blob and releases it
    Then the log names client "nightly" and never its token or its hash
    And the log holds none of the manifest's file hashes
