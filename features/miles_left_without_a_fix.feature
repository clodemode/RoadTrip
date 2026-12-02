# todo: todo-roadtrip-driver-miles-left-falls-back-to-the-plan-position-without-a-phone-fix-and-showed-453-miles-to-winchester-on-arrival
@spec-roadtrip-driver-aids-test-round-on-a-local-kate-with-melt-on-hey-lean-sim-corridor-eta-policy-and-photo-fed-trip-log
Feature: Without a phone fix the driver screen never passes off a check-in as where the car is
  On 2026-11-11, parked in Winchester with the night stop not yet checked in,
  the driver screen read 453 miles to Winchester: with no fix from the phone it
  measured from the last stop checked in (Thousand Islands), and showed that as
  live. Without a fix the figure says where it is measured from, and nothing
  live (miles done, the next stop's miles, the ETA, the MELT miles_left) is
  drawn from it. Every place and coordinate here is invented.

  Background:
    Given a one-day drive from Elm Harbour by Birch Gate to Cedar Falls, with Birch Gate checked in and Cedar Falls not

  Scenario: Without a fix, miles left says it is measured from the last check-in
    When the driver screen is drawn with no phone fix
    Then miles left reads "mi from Birch Gate"
    And the screen claims no live miles

  Scenario: With a fix, miles left is live
    When the driver screen is drawn with a moving fix halfway between Birch Gate and Cedar Falls
    Then miles left is a plain live figure
