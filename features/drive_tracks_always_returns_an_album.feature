Feature: Every Drive Tracks tap ends in one album card, never in words alone
  Kris, 2026-11-14, on the road: three of four taps on "Ask Chester for an
  album" ended with words and no album, because nothing told the model it had
  to use the music tool. Kris, 2026-11-18, on the way to Manor: every tap
  failed at once, because the API stopped accepting a forced tool on the
  Chester models ("thinking.type.between_tools" is not supported, and a
  tool_choice of "tool" or "any" is refused beside adaptive thinking). So no
  request forces a tool and every request thinks adaptively: a turn that ends
  without searching is asked in words to search, and a turn that searched and
  has no card is asked in words to show one. A question the traveller types is
  never pushed. No test calls the real API; the stubbed model does what the
  last words it was sent ask, and otherwise answers in words, which is how the
  live model behaved when it was not told.

  Background:
    Given the music library holds "Abbey Road" by "The Beatles" as album 42, playable
    And the trip-keeper is signed in with Chester and RoadTracks on

  Scenario: A model that would answer in words is asked in words to search, and an album comes back
    Given the model obeys the tool it is told to call and otherwise answers in words
    When the driver taps Drive Tracks
    Then no request to the model forced a tool
    And every request to the model asked for adaptive thinking
    And exactly one album card came back, for album 42
    And the card is told to start album 42 "Abbey Road" by "The Beatles"

  Scenario: A model that searches and then ends without a card is asked in words to show one
    Given the model will search the library for "the beatles"
    And the model will then write "Abbey Road would suit this stretch."
    And the model obeys the tool it is told to call and otherwise answers in words
    When the driver taps Drive Tracks
    Then no request to the model forced a tool
    And the last request to the model asked in words for show_music
    And exactly one album card came back, for album 42

  Scenario: A question the traveller types is never forced
    Given the model will write "Fuel is ahead at Birch Gate."
    When the trip-keeper types "Where is the next fuel?" to Chester
    Then no request to the model forced a tool

  Scenario: With the library down the page says so plainly and shows no card
    Given the library for Drive Tracks is down
    And the model obeys the tool it is told to call and otherwise answers in words
    When the driver taps Drive Tracks
    Then the card is told to start no album
    And no request to the model forced a tool

  # Kris, 2026-12-06: a tap ended in words and no album. Two rounds of four
  # searches each offered nothing (five names not in the library, three whose
  # every album was by an artist picked lately), and the third round could only
  # write. The library has a name search and no browse, so a Drive Tracks
  # question whose searches offered nothing gets one more search round, once.
  Scenario: Two search rounds that offer nothing are followed by one more, and its album comes back
    Given the music library holds no name with "nobody" in it
    And the model will search the library for "nobody one"
    And the model will search the library for "nobody two"
    And the model will search the library for "the beatles"
    And the model will then show the album "m1" because "Familiar and unhurried for the open road"
    When the driver taps Drive Tracks
    Then request 3 to the model was asked in words to search again for different artists, with the searches still open
    And request 4 to the model was told there are no more searches
    And the question took 4 requests to the model
    And exactly one album card came back, for album 42
    And the card is told to start album 42 "Abbey Road" by "The Beatles"
    And the Chester log says one more search round was given

  Scenario: Three search rounds that offer nothing end in the site's plain sentence, with no card and no error
    Given Drive Tracks picked album 42 "Abbey Road" by "The Beatles" 1 days ago on another trip
    And the music library holds no name with "nobody" in it
    And the model will search the library for "the beatles"
    And the model will search the library for "nobody two"
    And the model will search the library for "the beatles"
    And the model will search the library for "nobody four"
    When the driver taps Drive Tracks
    Then request 3 to the model was asked in words to search again for different artists, with the searches still open
    And the question took 4 requests to the model
    And the page got the site's sentence that 4 searches found no album, and no error
    And the card is told to start no album

  Scenario: A typed music question whose searches offer nothing gets no extra round
    Given the music library holds no name with "nobody" in it
    And the model will search the library for "nobody one"
    And the model will search the library for "nobody two"
    And the model will then write "Nothing in the library fits that."
    When the trip-keeper types "Play me something by nobody" to Chester
    Then request 3 to the model was told there are no more searches
    And no request to the model asked for another search round
    And the question took 3 requests to the model
    And the Chester log does not say one more search round was given

  # todo: todo-roadtrip-drive-tracks-tap-that-gives-up-in-words-after-empty-searches-gets-no-extra-search-round
  # Kris ruled 2026-12-06: a tap whose searches offered no album and whose model
  # then gives up in words, with no search in that turn, is asked once to search
  # again, inside the same one extra request. Never more than one per tap.
  Scenario: A tap that gives up in words after empty searches is asked to search again, and its album comes back
    Given the music library holds no name with "nobody" in it
    And the model will search the library for "nobody one"
    And the model will then write "Nothing in the library fits this stretch."
    And the model will search the library for "the beatles"
    And the model will then show the album "m1" because "Familiar and unhurried for the open road"
    When the driver taps Drive Tracks
    Then request 3 to the model was asked in words to search again for different artists, with the searches still open
    And request 4 to the model was told there are no more searches
    And the question took 4 requests to the model
    And exactly one album card came back, for album 42
    And the card is told to start album 42 "Abbey Road" by "The Beatles"
    And the Chester log says one more search round was given

  Scenario: A tap that gives up in words again after the search-again ask gets no second extra round
    Given the music library holds no name with "nobody" in it
    And the model will search the library for "nobody one"
    And the model will then write "Nothing in the library fits this stretch."
    And the model will then write "Still nothing, sorry."
    When the driver taps Drive Tracks
    Then request 3 to the model was asked in words to search again for different artists, with the searches still open
    And only one request to the model asked for another search round
    And the question took 3 requests to the model
    And the card is told to start no album

  Scenario: A tap that searches again and still finds nothing stops at the ceiling of four requests
    Given the music library holds no name with "nobody" in it
    And the model will search the library for "nobody one"
    And the model will then write "Nothing in the library fits this stretch."
    And the model will search the library for "nobody two"
    And the model will then write "Nothing again."
    When the driver taps Drive Tracks
    Then request 3 to the model was asked in words to search again for different artists, with the searches still open
    And request 4 to the model was told there are no more searches
    And only one request to the model asked for another search round
    And the question took 4 requests to the model
    And the card is told to start no album

  Scenario: Boot warns when the day's limit is below a Drive Tracks tap's worst case
    Given Chester boots with a day's limit of $0.60
    Then boot warns that every Drive Tracks tap will be refused, naming $0.72
    And boot does not warn that every quick question will be refused

  Scenario: Boot gives no Drive Tracks warning when a tap fits the day's limit
    Given Chester boots with a day's limit of $0.72
    Then boot does not warn that every Drive Tracks tap will be refused
