package main

import (
	"html"
	"regexp"
	"strings"
	"testing"
)

// The Chester log page is read by a person: its prices note says where the
// raw counts are kept in plain words, and names no field of the export.
func TestChesterLogPricesNoteNamesNoField(t *testing.T) {
	app := activeTripApp(t)
	page := html.UnescapeString(send(t, app, "GET", "/driver/chester/log", testToken, "", nil).Body.String())
	i := strings.Index(page, "Dollars are worked out")
	if i < 0 {
		t.Fatal("the log page shows no prices note; the check below would pass on nothing")
	}
	note := page[i:]
	if j := strings.Index(note, "</p>"); j > 0 {
		note = note[:j]
	}
	if field := regexp.MustCompile(`\b[a-z]+_[a-z_]+\b`).FindString(note); field != "" {
		t.Errorf("the prices note names the field %q: %s", field, note)
	}
	if !strings.Contains(note, "export") {
		t.Errorf("the prices note does not say the raw counts are kept in the export: %s", note)
	}
}
