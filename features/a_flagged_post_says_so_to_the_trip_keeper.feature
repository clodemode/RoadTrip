Feature: A flagged post says so to the signed-in trip-keeper
  The check-in path flags a post it could not take at its word: out of step
  (the position could not be reached in the time, so nothing was checked in),
  time from the phone (the photo's own time was in the future), and held near
  the finish (the check-in would have skipped every stop left). The flag was
  stored and sent to posts.json and the bus, but no page showed it, so a
  trip-keeper reading the timeline could not tell why a post had not checked
  in. The post card now says it in plain words, to a signed-in person only.
  A flagged post is never hidden or dropped.

  Scenario Outline: A flagged post carries its line for the trip-keeper and nothing for a visitor
    Given the embedded seed trip with a note flagged "<flag>"
    When the trip-keeper opens the note's leg page
    Then the note's card says "<line>"
    When a visitor opens the note's leg page
    Then the note is on the page
    And the note's card does not say "<line>"

    Examples:
      | flag            | line                                     |
      | out_of_step     | Kept as out of step                      |
      | time_from_phone | the phone's time was used                |
      | finish_ask      | Held near the finish                     |
