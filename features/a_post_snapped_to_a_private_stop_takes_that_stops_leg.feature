Feature: A post snapped to a private stop is filed on that stop's leg
  A pin at a private place is published as the place's own stop, and the post
  is moved onto that stop so its popup can say "near" it. The leg chosen on
  the form was kept, so a post from the Cloudcroft driveway with leg 2 picked
  read "leg 2 · Cloudcroft, NM", while Cloudcroft ends leg 1. The stop is the
  more specific fact, as a stop picked on the form already is: the post takes
  its leg. The snap itself never changes; privacy beats the leg label.

  Scenario: A note pinned at a private stop on leg 1, with leg 2 picked, is filed on leg 1
    Given the embedded seed trip with kris signed in
    When kris posts a note on leg 2 with the phone at the private stop that ends leg 1
    Then the post is published at that stop's point
    And the post is filed on leg 1 at that stop
