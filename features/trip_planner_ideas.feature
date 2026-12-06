@spec-roadtrip-trip-planner-duet-creates-a-private-planning-trip-and-adds-priced-ideas-for-flights-hotels-tours-and-day-trips-that-move-from-idea-to-shortlisted-to-booked
Feature: The trip planner: a private planning trip, priced ideas, stops and notes, all through the change ops
  Kris, 2026-12-06: "it needs to accept ideas for day trips, tours, hotels,
  flights", and "roadtrip.opeongo.net becomes a trip planner". A client with a
  change token (any Claude surface with the connector) creates a private trip
  in planning, adds priced ideas that move idea, shortlisted, booked or
  dropped, adds and removes planned stops, and posts notes. Several ideas may
  compete for one night; only idea.book puts one on the plan as a booking.
  Ideas work on any unfinished trip the caller may ride, the trip being
  travelled now included. Every write is a named op, planned first and applied
  by its plan hash, with an audit row. Every trip, city, hotel, airline and
  price here is invented.

  Background:
    Given a site with an admin kris
    And a public trip "show-2026-01" under way, which is the ride the site shows
    And kris has registered client "planner" with scope "change"

  Scenario: trip.create makes a private planning trip for the token's admin and never switches the shown ride
    When "planner" creates the planning trip "tour-2031-05" "Velmora and the coast" flying from Velmora to Port Anselm, 2031-05-10 to 2031-05-24
    Then trip "tour-2031-05" is private and in planning
    And kris is assigned to trip "tour-2031-05" and owns it
    And the ride the site shows is still "show-2026-01"
    And the audit holds a plan row and an apply row by "planner" for "trip.create"

  Scenario: trip.create refuses a slug that exists
    When "planner" plans creating the planning trip "show-2026-01"
    Then the plan is refused saying "already exists"
    And "planner" applying that plan is refused with 409

  Scenario: trip.list shows only the trips the caller may ride
    Given the planning trip "tour-2031-05" exists
    And kris has registered client "bound" with scope "read" bound to "show-2026-01"
    And a signed-in driver dana assigned only to "show-2026-01"
    When "planner" lists the trips
    Then the list holds "show-2026-01" as active and "tour-2031-05" as planning and private
    When "bound" lists the trips
    Then the list holds only "show-2026-01"
    When dana lists the trips in the browser
    Then the list holds only "show-2026-01"

  Scenario: idea.add takes a flight with its airports, times in their zones and a price
    Given the planning trip "tour-2031-05" exists
    When "planner" adds a flight idea "Morning hop" on "tour-2031-05" from VLM 2031-05-10T08:15 Europe/Lisbon to PAN 2031-05-10T12:40 Europe/Rome for 41250 EUR
    Then trip "tour-2031-05" reads the idea "Morning hop" on 2031-05-10 as a flight from VLM to PAN at "412.50 EUR", status idea
    And the idea "Morning hop" departs at "2031-05-10T08:15:00+01:00" and arrives at "2031-05-10T12:40:00+02:00"

  Scenario: Two hotels for the same nights both stay ideas
    Given the planning trip "tour-2031-05" exists
    When "planner" adds a lodging idea "Harbour Inn" in Port Anselm on "tour-2031-05" from 2031-05-10 to 2031-05-13 for 60000 EUR
    And "planner" adds a lodging idea "Cliff House" in Port Anselm on "tour-2031-05" from 2031-05-10 to 2031-05-13 for 72000 EUR
    Then trip "tour-2031-05" reads 2 ideas on 2031-05-10, each status idea
    And trip "tour-2031-05" has no bookings

  Scenario: A tour and a day trip are ideas on their own days
    Given the planning trip "tour-2031-05" exists
    When "planner" adds a tour idea "Old town walk" in Port Anselm on "tour-2031-05" on 2031-05-11 for 2500 EUR per person for 4
    And "planner" adds a day_trip idea "Island boat day" in Castrel on "tour-2031-05" on 2031-05-12 for 12000 USD
    Then trip "tour-2031-05" reads the idea "Old town walk" on 2031-05-11 as a tour at "25.00 EUR per person, 4 people", status idea
    And trip "tour-2031-05" reads the idea "Island boat day" on 2031-05-12 as a day_trip at "120.00 USD", status idea

  Scenario: idea.update shortlists one idea and drops another
    Given the planning trip "tour-2031-05" with hotel ideas "Harbour Inn" and "Cliff House"
    When "planner" sets idea "Harbour Inn" to "shortlisted"
    And "planner" sets idea "Cliff House" to "dropped"
    Then the idea "Harbour Inn" is "shortlisted" and the idea "Cliff House" is "dropped"

  Scenario: idea.book puts one idea on the plan as a booking; a dropped idea never appears as one
    Given the planning trip "tour-2031-05" with hotel ideas "Harbour Inn" and "Cliff House"
    And "planner" sets idea "Cliff House" to "dropped"
    When "planner" books idea "Harbour Inn"
    Then trip "tour-2031-05" has a lodging booking "Harbour Inn" from the idea, status booked
    And the idea "Harbour Inn" is "booked" and the idea "Cliff House" is "dropped"
    When "planner" plans booking idea "Cliff House"
    Then the plan is refused saying "dropped"
    And trip "tour-2031-05" has no booking "Cliff House"

  Scenario: A tour and a day trip book as excursions, and rail books as its own kind
    Given the planning trip "tour-2031-05" exists
    And "planner" adds a tour idea "Old town walk" in Port Anselm on "tour-2031-05" on 2031-05-11 for 2500 EUR per person for 4
    And "planner" adds a day_trip idea "Island boat day" in Castrel on "tour-2031-05" on 2031-05-12 for 12000 USD
    And "planner" adds a rail idea "Coast line" in Castrel on "tour-2031-05" on 2031-05-13 for 4800 EUR
    When "planner" books idea "Old town walk"
    And "planner" books idea "Island boat day"
    And "planner" books idea "Coast line"
    Then trip "tour-2031-05" has bookings of kinds "excursion", "excursion" and "rail"
    And the Today page of "tour-2031-05" labels "Coast line" as "Rail"

  Scenario: trip.read totals the cost per currency, booked and booked plus shortlisted
    Given the planning trip "tour-2031-05" with hotel ideas "Harbour Inn" and "Cliff House"
    And "planner" adds a tour idea "Old town walk" in Port Anselm on "tour-2031-05" on 2031-05-11 for 2500 EUR per person for 4
    And "planner" adds a day_trip idea "Island boat day" in Castrel on "tour-2031-05" on 2031-05-12 for 12000 USD
    And "planner" books idea "Harbour Inn"
    And "planner" sets idea "Old town walk" to "shortlisted"
    And "planner" sets idea "Island boat day" to "shortlisted"
    Then trip "tour-2031-05" costs "600.00 EUR" booked
    And trip "tour-2031-05" costs "700.00 EUR" and "120.00 USD" booked plus shortlisted

  Scenario: An idea is planned first and applied by its hash, with an audit row
    Given the planning trip "tour-2031-05" exists
    When "planner" plans adding a lodging idea "Harbour Inn" on "tour-2031-05"
    Then the plan answers a hash and trip "tour-2031-05" has no ideas
    When "planner" applies that idea plan with its hash
    Then trip "tour-2031-05" reads 1 ideas on 2031-05-10, each status idea
    And the audit holds a plan row and an apply row by "planner" for "idea.add"

  Scenario: idea.add refuses a link that is not https and a price that is not whole minor units
    Given the planning trip "tour-2031-05" exists
    When "planner" plans adding an idea on "tour-2031-05" with link "http://example.com/x"
    Then the site answers 400
    When "planner" plans adding an idea on "tour-2031-05" with amount_minor 412.5
    Then the site answers 400

  Scenario: idea.remove deletes an idea never booked, and refuses a booked one
    Given the planning trip "tour-2031-05" with hotel ideas "Harbour Inn" and "Cliff House"
    And "planner" books idea "Harbour Inn"
    When "planner" removes idea "Cliff House"
    Then trip "tour-2031-05" has no idea "Cliff House"
    When "planner" plans removing idea "Harbour Inn"
    Then the plan is refused saying "booked"

  Scenario: An idea on the trip being travelled now shows on its plan page and changes nothing a visitor sees
    Given kris has chosen "show-2026-01" in the browser
    And a visitor's plan page of the site is kept
    When "planner" adds a dining idea "Fish supper" in Loop Town on "show-2026-01" on 2026-01-10 for 5400 USD
    Then kris's plan page shows the idea "Fish supper" at "54.00 USD", status idea
    And a visitor's plan page of the site is unchanged and names no "Fish supper"

  Scenario: The signed-in plan page of a planning trip shows the ideas by day with price, link and status
    Given the planning trip "tour-2031-05" with hotel ideas "Harbour Inn" and "Cliff House"
    And "planner" sets idea "Harbour Inn" to "shortlisted"
    And kris has chosen "tour-2031-05" in the browser
    Then kris's plan page shows the idea "Harbour Inn" at "600.00 EUR", status shortlisted
    And kris's plan page links the idea "Harbour Inn" to "https://example.com/stay/harbour-inn"
    And kris's plan page groups the ideas under "Sat May 10"

  Scenario: A visitor and a driver not assigned to the private trip see nothing of it
    Given the planning trip "tour-2031-05" with hotel ideas "Harbour Inn" and "Cliff House"
    And a signed-in driver dana assigned only to "show-2026-01"
    Then a visitor's plan page names neither "Velmora and the coast" nor "Harbour Inn"
    And dana's plan page names neither "Velmora and the coast" nor "Harbour Inn"
    When dana reads trip "tour-2031-05" in the browser
    Then the site answers 403
    When dana plans an idea on "tour-2031-05" in the browser
    Then the site answers 403

  Scenario: Ideas are refused on a finished trip
    Given trip "show-2026-01" is finished
    When "planner" plans adding a lodging idea "Harbour Inn" on "show-2026-01"
    Then the plan is refused saying "finished"

  Scenario: stop.upsert adds a planned stop and edits it; stop.remove takes it off
    Given the planning trip "tour-2031-05" exists
    When "planner" adds the stop "Castrel" on "tour-2031-05" on 2031-05-13 at 15:00 Europe/Rome as an overnight
    Then trip "tour-2031-05" reads the stops "Velmora, Port Anselm, Castrel"
    When "planner" renames stop 3 of "tour-2031-05" to "Castrel Marina"
    Then trip "tour-2031-05" reads the stops "Velmora, Port Anselm, Castrel Marina"
    When "planner" removes stop 3 of "tour-2031-05"
    Then trip "tour-2031-05" reads the stops "Velmora, Port Anselm"
    And the audit holds a plan row and an apply row by "planner" for "stop.upsert"
    And the audit holds a plan row and an apply row by "planner" for "stop.remove"

  Scenario: A stop change that would reach an arrived stop is refused whole
    Given the planning trip "tour-2031-05" exists
    And stop 1 of "tour-2031-05" is arrived
    When "planner" plans removing stop 1 of "tour-2031-05"
    Then the plan is refused saying "arrived"
    And trip "tour-2031-05" reads the stops "Velmora, Port Anselm"

  Scenario: A stop change on a trip pushed as a routed document is refused
    When "planner" plans adding the stop "Castrel" on "show-2026-01" on 2026-01-10
    Then the plan is refused saying "push the document"

  Scenario: note.post keeps a text note on the trip, shown only to its riders
    Given the planning trip "tour-2031-05" exists
    And a signed-in driver dana assigned only to "show-2026-01"
    When "planner" posts the note "Ask about the ferry timetable" on "tour-2031-05"
    Then trip "tour-2031-05" reads the note "Ask about the ferry timetable" by "planner"
    And kris has chosen "tour-2031-05" in the browser
    And kris's plan page shows the note "Ask about the ferry timetable"
    And a visitor's plan page names neither "Ask about the ferry timetable" nor "Velmora and the coast"

  Scenario: The planner ops are MCP tools, read off the registry, naming no one client
    When "planner" lists the MCP tools from an Anthropic address
    Then the MCP tools include every planner op: "trip.list", "trip.create", "idea.add", "idea.update", "idea.book", "idea.remove", "stop.upsert", "stop.remove" and "note.post"
    And the place arguments of "idea.add" and "stop.upsert" say "city or area, never a street address"
    And no tool description names "Duet", "Cowork" or "Claude Code"
