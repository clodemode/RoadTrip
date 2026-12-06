@spec-roadtrip-change-api-every-trip-change-is-a-named-op-planned-then-applied-by-its-hash-from-the-web-page-or-duet-through-roadtrips-own-mcp-endpoint
Feature: Duet reads and changes a trip through RoadTrip's own MCP endpoint
  Kris, 2026-12-06: "Duet needs to read and write with RoadTrip API." POST
  /mcp speaks MCP over streamable HTTP: JSON-RPC 2.0, one request per POST,
  answered as application/json, no session. Each change op is one tool, named
  roadtrip_ and the op with its dots as underscores, so a new op is a new tool
  with no change to the endpoint. A write tool called without confirm plans
  and changes nothing; called with confirm set to that plan's hash it
  applies, through the same plan and apply the change API's routes use. The
  gate is the cloud Clode MCP's: a client token with scope read or change,
  and a caller address (Fly-Client-IP) inside Anthropic's 160.79.104.0/21,
  else 403. Every trip, person, client and address here is invented.

  Background:
    Given a site with an admin kris
    And an Island Trip "isle-2026-01" from airport A by flight to airport B, then a transfer to resort C
    And a CAR trip "loop-2027-02" with stops P, Q and R
    And "isle-2026-01" is the ride the site shows

  Scenario: initialize answers the protocol version and the server's name
    Given kris has registered client "duet" with scope "change"
    When "duet" calls MCP method "initialize" from an Anthropic address
    Then the MCP answer carries protocol version "2025-06-18" and server name "roadtrip"
    And the MCP answer says the server has tools

  Scenario: notifications/initialized is accepted with no body
    Given kris has registered client "duet" with scope "change"
    When "duet" sends MCP notification "notifications/initialized" from an Anthropic address
    Then the site answers 202 with no body

  Scenario: tools/list has one tool per op and the audit, each with a JSON input schema
    Given kris has registered client "duet" with scope "change"
    When "duet" calls MCP method "tools/list" from an Anthropic address
    Then the tools include "roadtrip_change_audit", "roadtrip_stop_arrive", "roadtrip_trip_depart" and "roadtrip_trip_read"
    And each tool has an object input schema naming the op's arguments
    And each write tool takes "confirm" and says to show the plan before calling again with it

  Scenario: A write tool without confirm answers the plan and its hash and changes nothing
    Given kris has registered client "duet" with scope "change"
    When "duet" calls tool "roadtrip_trip_depart" on "isle-2026-01" at "2026-01-10T06:05:00-06:00" from an Anthropic address
    Then the tool answers a plan hash and the summary "Traveling now: depart airport A at 06:05 CST"
    And airport A is not departed

  Scenario: The same write tool with confirm set to the plan hash applies it, and the audit names the client
    Given kris has registered client "duet" with scope "change"
    And "duet" has called tool "roadtrip_trip_depart" on "isle-2026-01" at "2026-01-10T06:05:00-06:00" from an Anthropic address
    When "duet" calls it again with confirm set to that plan hash
    Then the tool answers that it was applied
    And airport A is departed at 06:05 in America/Chicago
    And the audit holds a plan row and an apply row by "duet" for "trip.depart"

  Scenario: A stale confirm is a tool error and writes nothing
    Given kris has registered client "duet" with scope "change"
    And "duet" has called tool "roadtrip_stop_arrive" at airport B on "isle-2026-01" at "2026-01-10T09:48:00-05:00" from an Anthropic address
    And kris stamps airport B arrived at "2026-01-10T09:50:00-05:00" in the browser
    When "duet" calls it again with confirm set to that plan hash
    Then the tool answers an error saying "stale: plan again"
    And airport B is arrived at 09:50

  Scenario: A read token may call the read tool but a write tool is an error
    Given kris has registered client "viewer" with scope "read"
    When "viewer" calls tool "roadtrip_trip_read" on "loop-2027-02" from an Anthropic address
    Then the tool answers stops P, Q and R
    When "viewer" calls tool "roadtrip_trip_depart" on "isle-2026-01" at "2026-01-10T06:05:00-06:00" from an Anthropic address
    Then the tool answers an error saying "plans and applies no op that writes"
    And airport A is not departed

  Scenario: trip.read through MCP never carries a private overlay field
    Given kris has registered client "duet" with scope "change"
    When "duet" calls tool "roadtrip_trip_read" on "loop-2027-02" from an Anthropic address
    Then the tool answers stops P, Q and R
    And no private address is in the MCP answer

  Scenario: roadtrip_change_audit lists the client's plans and applies
    Given kris has registered client "duet" with scope "change"
    And "duet" has called tool "roadtrip_trip_depart" on "isle-2026-01" at "2026-01-10T06:05:00-06:00" from an Anthropic address
    When "duet" calls tool "roadtrip_change_audit" from an Anthropic address
    Then the tool answers an audit row by "duet" for "trip.depart"

  Scenario Outline: The gate refuses at HTTP with 403 and logs no token
    Given kris has registered client "backup-box" with scope "backup"
    And kris has registered client "old-laptop" with scope ""
    And kris has registered client "duet" with scope "change"
    When <who> posts an MCP "tools/list" from <where>
    Then the site answers 403
    And the log says the MCP gate refused and names no token

    Examples:
      | who                        | where                 |
      | a caller with no token     | an Anthropic address  |
      | the fixed push token       | an Anthropic address  |
      | "backup-box"               | an Anthropic address  |
      | "old-laptop"               | an Anthropic address  |
      | "duet"                     | an address outside it |
      | "duet"                     | no address at all     |

  Scenario: An unknown method answers JSON-RPC method not found
    Given kris has registered client "duet" with scope "change"
    When "duet" calls MCP method "resources/list" from an Anthropic address
    Then the MCP answer is the JSON-RPC error -32601
