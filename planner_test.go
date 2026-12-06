package main

import (
	"testing"
)

// Money is integer minor units, written with the currency's own digits.
func TestFmtMoneyUsesMinorUnits(t *testing.T) {
	for _, c := range []struct {
		minor int64
		cur   string
		want  string
	}{
		{41250, "EUR", "412.50 EUR"},
		{5, "USD", "0.05 USD"},
		{0, "GBP", "0.00 GBP"},
		{12000, "JPY", "12000 JPY"},
		{1500, "KWD", "1.500 KWD"},
	} {
		if got := fmtMoney(c.minor, c.cur); got != c.want {
			t.Errorf("fmtMoney(%d, %s) = %q, want %q", c.minor, c.cur, got, c.want)
		}
	}
}

// A per-person price is counted once per person in the trip's cost.
func TestIdeaCostPerPerson(t *testing.T) {
	amt := int64(2500)
	r := ideaRow{Amount: &amt, Currency: "EUR", Basis: basisPerPerson, People: 4}
	if c, ok := r.cost(); !ok || c != 10000 {
		t.Errorf("cost = %d %v, want 10000", c, ok)
	}
	if got := r.priceShown(); got != "25.00 EUR per person, 4 people" {
		t.Errorf("priceShown = %q", got)
	}
	r.Amount = nil
	if _, ok := r.cost(); ok {
		t.Error("an idea with no price has a cost")
	}
}

// A booked idea's booking holds its zone's offset, so parseBookings takes it.
func TestBookingOfIdeaParses(t *testing.T) {
	r := ideaRow{ID: 7, Kind: "lodging", Title: "Invented Inn", Place: "Port Anselm", Date: "2031-05-10",
		EndDate: "2031-05-13", TZ: "Europe/Rome", Status: ideaShortlisted}
	b, err := bookingOfIdea(r)
	if err != nil {
		t.Fatal(err)
	}
	if b.ID != "idea-7" || b.Kind != "lodging" || b.Start != "2031-05-10T15:00:00+02:00" || b.End != "2031-05-13T11:00:00+02:00" {
		t.Fatalf("booking %+v", b)
	}
	raw, err := withBooking([]byte(`{"type":"FeatureCollection","features":[]}`), b)
	if err != nil {
		t.Fatal(err)
	}
	bs, err := parseBookings(raw)
	if err != nil || len(bs) != 1 || bs[0].Kind != "lodging" {
		t.Fatalf("parseBookings: %v %+v", err, bs)
	}
	r.Kind = "tour"
	if b, _ := bookingOfIdea(r); b.Kind != "excursion" {
		t.Errorf("a tour books as %q", b.Kind)
	}
}

// An idea refuses a link that is not https and a lodging with no check-out.
func TestSetIdeaFieldsRefuses(t *testing.T) {
	s := func(v string) *string { return &v }
	r := ideaRow{}
	if err := setIdeaFields(&r, ideaFields{Kind: s("tour"), Title: s("Walk"), TZ: s("Europe/Rome"), Date: s("2031-05-11"),
		Link: s("http://example.com/x")}); err == nil {
		t.Error("an http link was taken")
	}
	r = ideaRow{}
	if err := setIdeaFields(&r, ideaFields{Kind: s("lodging"), Title: s("Inn"), TZ: s("Europe/Rome"), Date: s("2031-05-11")}); err == nil {
		t.Error("a lodging with no end_date was taken")
	}
	r = ideaRow{}
	if err := setIdeaFields(&r, ideaFields{Kind: s("flight"), Title: s("Hop"), TZ: s("Europe/Rome"), From: s("vlm"), To: s("PAN"),
		Start: s("2031-05-10T08:15")}); err != nil || r.Date != "2031-05-10" || r.From != "VLM" {
		t.Errorf("a flight: %v %+v", err, r)
	}
}
