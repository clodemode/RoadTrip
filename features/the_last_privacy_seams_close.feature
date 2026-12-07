Feature: The last privacy seams close
  Audit, 2026-11-16, what remained. A stop's arrival point, an upload on its
  way to the volume, and what Chester is told about a private place are each
  held to the same rule as a post's pin: the door of a private place never
  lands anywhere, and what is said about its cell is true.

  Scenario: An arrival stamped with the phone at a private place keeps that place's cell
    Given the fixture trip is the ride the site shows
    When the public stop "Birch Gate" is stamped arrived with the phone at the private stop "Alder"'s door
    Then the stored point for "Birch Gate" is the cell of "Alder"
    And the door of "Alder" is not on the volume for "Birch Gate"

  Scenario: An arrival stamped away from every private place keeps where the phone stood
    Given the fixture trip is the ride the site shows
    When the public stop "Birch Gate" is stamped arrived with the phone at 41.0123, -101.0456
    Then the stored point for "Birch Gate" is 41.0123, -101.0456

  Scenario: An upload is staged outside the media folder
    Given the fixture trip is the ride the site shows
    When a photo is uploaded and the media folder is looked at while its bytes arrive
    Then the media folder held no file while the bytes arrived
    And the photo is saved

  Scenario: Chester is told a private place is good to about a kilometre
    Given the fixture trip is the ride the site shows
    When Chester's context is built with the phone at the private stop "Alder"'s door
    Then the position line says the point is good to about one kilometre
    And the position line does not say five kilometres
