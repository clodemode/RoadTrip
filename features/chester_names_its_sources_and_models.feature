# todo: todo-roadtrip-chester-shows-and-logs-no-sources-so-a-searched-answer-cannot-be-traced-to-the-pages-it-came-from
# todo: todo-roadtrip-chester-confirm-against-the-live-api-docs-which-models-take-the-web-search-tool-version-and-the-default-fallback-then-make-the-two-gates-agree
# todo: todo-roadtrip-chester-after-pr-90-read-the-new-music-search-counts-on-production-and-list-the-backup-model-in-the-chester-footer
Feature: Chester's log names the pages an answer came from, and Chester says which models it asks
  A row ruled Wrong must say whether the search found a bad page, misread a
  good one or was not run, so a searched answer keeps the title and address
  of every page the web search returned. Only a plain http or https address
  is kept, the same check a place card's address gets, and the log shows each
  as a link the server built.
  The default fallback opt-in is sent only to a model it is documented for
  (claude-opus-5-5, claude-opus-5, claude-sonnet-5-5, and the Fable models):
  sent to any other it could fail every question. One table holds both
  gates, the web search tool and the fallback.
  The Chester page footer and the boot log name the backup model a 5xx is
  asked again on, or say there is none. The Messages API is a local stub.

  Scenario: A searched answer keeps the pages it came from, and only real addresses
    Given the web search returns "Fuel at Birch Gate" at "https://example.com/fuel"
    And the web search returns "A bad page" at "javascript:alert(1)"
    And the web search returns "Fuel at Birch Gate" at "https://example.com/fuel"
    And the model then answers "Fuel is at Birch Gate."
    When the driver asks Chester "Where is fuel?"
    Then the row keeps 1 source, "Fuel at Birch Gate" at "https://example.com/fuel"
    And the log page links "https://example.com/fuel" under the answer
    And the log page does not show "javascript:alert(1)"
    And the log export lists the source "https://example.com/fuel"

  Scenario Outline: The default fallback goes only to a model it is documented for
    Given Chester's quick model is "<model>"
    And the model then answers "Fuel is at Birch Gate."
    When the driver asks Chester "Where is fuel?"
    Then request 1 <sent> the default fallback

    Examples:
      | model             | sent           |
      | claude-opus-5-5   | carries        |
      | claude-sonnet-5-5 | carries        |
      | claude-opus-4-8   | does not carry |
      | claude-sonnet-4-6 | does not carry |

  Scenario: A backup the fallback is not documented for is asked without it
    Given Chester's quick model is "claude-opus-5-5"
    And Chester's backup model is "claude-opus-4-7"
    And the API answers with 503 before the answer begins
    And the model then answers "Fuel is at Birch Gate."
    When the driver asks Chester "Where is fuel?"
    Then request 1 carries the default fallback
    And request 2 does not carry the default fallback

  Scenario: The Chester page names the backup model
    Given Chester's backup model is "claude-sonnet-5"
    When the driver opens the Chester page
    Then the footer says "A 5xx is asked again once on claude-sonnet-5."

  Scenario: The Chester page says when there is no backup model
    Given Chester's backup model is "off"
    When the driver opens the Chester page
    Then the footer says "No backup model is set."
