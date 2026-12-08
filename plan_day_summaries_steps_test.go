package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/cucumber/godog"
)

// Steps for features/plan_day_summaries.feature. They ride the marks world: the
// same invented trips, then the Plan page read the way any visitor reads it.
func initPlanDaySummaryScenarios(t *testing.T, sc *godog.ScenarioContext, m *marksWorld) {
	var plan string
	tagRE := regexp.MustCompile(`<[^>]*>`)
	words := func(s string) string { return strings.Join(strings.Fields(tagRE.ReplaceAllString(s, " ")), " ") }
	dayBlock := func(n string) (string, error) {
		re := regexp.MustCompile(`(?s)<button[^>]*class="day-row"[^>]*data-day="` + n + `".*?</button>`)
		g := re.FindString(plan)
		if g == "" {
			return "", fmt.Errorf("the Plan page has no summary for day %s", n)
		}
		return g, nil
	}
	sc.Step(`^anyone opens the Plan page$`, func() error {
		w := doAs(t, m.sim.app, nil, "GET", "/plan?embed=1", nil)
		if w.Code != http.StatusOK {
			return fmt.Errorf("the Plan page answered %d", w.Code)
		}
		plan = w.Body.String()
		return nil
	})
	sc.Step(`^day (\d) reads "([^"]*)", "([^"]*)", "([^"]*)" and "([^"]*)"$`, func(n, a, b, c, d string) error {
		blk, err := dayBlock(n)
		if err != nil {
			return err
		}
		txt := words(blk)
		for _, want := range []string{a, b, c, d} {
			if !strings.Contains(txt, want) {
				return fmt.Errorf("day %s reads %q, which lacks %q", n, txt, want)
			}
		}
		return nil
	})
	sc.Step(`^day (\d) names the milestones "([^"]*)"$`, func(n, want string) error {
		blk, err := dayBlock(n)
		if err != nil {
			return err
		}
		if txt := words(blk); !strings.Contains(txt, "Milestones: "+want) {
			return fmt.Errorf("day %s reads %q, which lacks %q", n, txt, "Milestones: "+want)
		}
		return nil
	})
	sc.Step(`^day (\d) names no milestones$`, func(n string) error {
		blk, err := dayBlock(n)
		if err != nil {
			return err
		}
		if strings.Contains(blk, "day-ms") || strings.Contains(blk, "Home Base") {
			return fmt.Errorf("day %s names a milestone: %q", n, words(blk))
		}
		return nil
	})
	sc.Step(`^the Plan page draws no row of hour dots$`, func() error {
		if strings.Contains(plan, `class="hours-bar"`) {
			return fmt.Errorf("the Plan page still draws an hours bar")
		}
		return nil
	})
	sc.Step(`^the trip line reads "([^"]*)"$`, func(want string) error {
		g := regexp.MustCompile(`(?s)<p class="plan-totals.*?</p>`).FindString(plan)
		if txt := words(g); !strings.Contains(txt, want) {
			return fmt.Errorf("the trip line reads %q, which lacks %q", txt, want)
		}
		return nil
	})
	var tap map[string]any
	sc.Step(`^the pin of night (\d) is tapped on the Plan map$`, func(n int) error {
		g := regexp.MustCompile(`(?s)<script>window\.PLAN = (.*?);</script>`).FindStringSubmatch(plan)
		if g == nil {
			return fmt.Errorf("the Plan page carries no window.PLAN")
		}
		var p any
		if err := json.Unmarshal([]byte(g[1]), &p); err != nil {
			return fmt.Errorf("window.PLAN is not JSON: %v", err)
		}
		o, err := runNode(t, "jstest/plan_harness.mjs", map[string]any{"plan": p, "tapPin": n})
		if err != nil {
			return err
		}
		if !strings.Contains(fmt.Sprint(o["pins"]), fmt.Sprint(n)) {
			return fmt.Errorf("the Plan map drew no pin for night %d: pins %v", n, o["pins"])
		}
		tap = o
		return nil
	})
	sc.Step(`^the Plan map is fitted to the road of day (\d) and no other day$`, func(n int) error {
		if tap["fits"] != float64(1) {
			return fmt.Errorf("the tap fitted the map %v times, want once", tap["fits"])
		}
		// The marks world's two days: the first ends at Belleville, the second at Toronto.
		in := func(name string) bool {
			c := mhTowns[name]
			for _, q := range tap["focusPts"].([]any) {
				ll := q.([]any)
				if math.Abs(ll[0].(float64)-c[0]) < 1e-6 && math.Abs(ll[1].(float64)-c[1]) < 1e-6 {
					return true
				}
			}
			return false
		}
		want, other := "Napanee", "Cobourg"
		if n == 2 {
			want, other = other, want
		}
		if !in(want) || in(other) {
			return fmt.Errorf("the map was fitted to %v: day %d's road has %s and not %s", tap["focusPts"], n, want, other)
		}
		return nil
	})
	sc.Step(`^the pin still opens its popup$`, func() error {
		if tap["popup"] != true {
			return fmt.Errorf("the tapped pin has no popup")
		}
		return nil
	})
	sc.Step(`^the button back to the whole trip is shown$`, func() error {
		if tap["allHidden"] != false {
			return fmt.Errorf("the whole-trip button is hidden after the tap")
		}
		return nil
	})
	script := func(path string) string { return doAs(t, m.sim.app, nil, "GET", path, nil).Body.String() }
	sc.Step(`^the Plan map draws a night's end as its day badge with the town and the Ride and leg maps draw none$`, func() error {
		for _, want := range []string{"day-pin-b", "day-pin-n"} {
			if !strings.Contains(script("/static/js/plan.js"), want) {
				return fmt.Errorf("plan.js lacks %q", want)
			}
			if strings.Contains(script("/static/js/map.js"), want) {
				return fmt.Errorf("map.js still draws a day badge (%q)", want)
			}
		}
		return nil
	})
	sc.Step(`^the Plan map draws the start and the milestones as small plain dots$`, func() error {
		if js := script("/static/js/plan.js"); !strings.Contains(js, "L.circleMarker") || !strings.Contains(js, "'Milestone'") {
			return fmt.Errorf("plan.js draws no small dot for the start and the milestones")
		}
		return nil
	})
}
