# todo: todo-roadtrip-nothing-records-a-visitors-photo-page-hits-a-refused-post-or-the-seconds-a-post-takes-and-fly-keeps-only-the-last-hundred-log-lines
Feature: A photo page view, a refused post and the time a post takes are recorded
  After the v50 photo viewer shipped (2026-11-13) nobody could say whether
  visitors opened it, how many posts were refused, or how long an upload took:
  the record held a post only once it was saved, with no size and no time, and
  Fly keeps about the last hundred log lines. Each is now a record in the MELT
  file, with counts, codes and milliseconds only: never a caption, an address
  or a coordinate.

  Background:
    Given the record is kept in a file, the trip is active and the trip-keeper is signed in

  Scenario: A visitor opening a photo page is recorded
    Given a photo post on the ride the site shows
    When a visitor opens its photo page
    Then the record holds a "photo_view" with signed_in false and status 200

  Scenario: A photo page that is not there is recorded too
    When a visitor opens the photo page of a post that does not exist
    Then the record holds a "photo_view" with signed_in false and status 404

  Scenario: A refused post is recorded with its reason and nothing it carried
    When the trip-keeper sends a post with the title "" and no photo
    Then the record holds a "post_refused" with reason "empty" and a time in milliseconds
    And that record holds no title, body or position

  Scenario: A saved post records its size and how long it took
    When the trip-keeper sends a post with the title "a note from the road" and no photo
    Then the record holds a "post_created" with its size in bytes and a time in milliseconds
    And that record holds no title, body or position
