package calendar

import (
	"slices"
	"testing"
	"time"
	_ "time/tzdata"
)

func date(t *testing.T, value string) time.Time {
	t.Helper()
	day, err := ParseDate(value)
	if err != nil {
		t.Fatal(err)
	}
	return day
}

func TestRuleDates(t *testing.T) {
	for name, test := range map[string]struct {
		rule            Rule
		start, from, to string
		want            []string
	}{
		"every other day":              {Rule{Frequency: Daily, Interval: 2}, "2027-01-01", "2027-01-04", "2027-01-09", []string{"2027-01-05", "2027-01-07", "2027-01-09"}},
		"weekdays every other week":    {Rule{Frequency: Weekly, Interval: 2, Weekdays: []time.Weekday{time.Friday, time.Monday}}, "2027-01-06", "2027-01-01", "2027-01-31", []string{"2027-01-08", "2027-01-18", "2027-01-22"}},
		"short months":                 {Rule{Frequency: Monthly, Interval: 1}, "2027-01-31", "2027-01-01", "2027-04-30", []string{"2027-01-31", "2027-02-28", "2027-03-31", "2027-04-30"}},
		"leap day":                     {Rule{Frequency: Yearly, Interval: 1}, "2028-02-29", "2028-01-01", "2032-12-31", []string{"2028-02-29", "2029-02-28", "2030-02-28", "2031-02-28", "2032-02-29"}},
		"count starts with the series": {Rule{Frequency: Daily, Interval: 1, Count: 3}, "2027-01-01", "2027-01-03", "2027-01-31", []string{"2027-01-03"}},
		"until is inclusive":           {Rule{Frequency: Daily, Interval: 1, Until: "2027-01-03"}, "2027-01-01", "2027-01-01", "2027-01-31", []string{"2027-01-01", "2027-01-02", "2027-01-03"}},
	} {
		t.Run(name, func(t *testing.T) {
			days, err := test.rule.Dates(date(t, test.start), date(t, test.from), date(t, test.to))
			if err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, day := range days {
				got = append(got, day.Format(dateLayout))
			}
			if !slices.Equal(got, test.want) {
				t.Fatalf("got %v, want %v", got, test.want)
			}
		})
	}
}

func TestRuleValidate(t *testing.T) {
	start := date(t, "2027-01-10")
	for name, rule := range map[string]Rule{
		"frequency":           {Frequency: "hourly", Interval: 1},
		"interval":            {Frequency: Daily},
		"weekdays not weekly": {Frequency: Daily, Interval: 1, Weekdays: []time.Weekday{time.Monday}},
		"duplicate weekday":   {Frequency: Weekly, Interval: 1, Weekdays: []time.Weekday{time.Monday, time.Monday}},
		"unknown weekday":     {Frequency: Weekly, Interval: 1, Weekdays: []time.Weekday{7}},
		"two endings":         {Frequency: Daily, Interval: 1, Count: 2, Until: "2027-02-01"},
		"ends before start":   {Frequency: Daily, Interval: 1, Until: "2027-01-09"},
		"negative count":      {Frequency: Daily, Interval: 1, Count: -1},
	} {
		if rule.Validate(start) == nil {
			t.Errorf("%s: rule accepted", name)
		}
	}
}

// The client expands series itself: web/calendar-recurrence.test.mjs expects the same instants.
func TestOccurrenceAtClockChange(t *testing.T) {
	for _, test := range []struct{ zone, start, day, want string }{
		{"Europe/Berlin", "2027-03-27T08:00:00Z", "2027-03-29", "2027-03-29T07:00:00Z"},
		{"Europe/Berlin", "2027-03-27T01:30:00Z", "2027-03-28", "2027-03-28T01:30:00Z"},
		{"Europe/Berlin", "2027-10-30T00:30:00Z", "2027-10-31", "2027-10-31T01:30:00Z"},
		{"America/New_York", "2027-11-06T05:30:00Z", "2027-11-07", "2027-11-07T05:30:00Z"},
	} {
		start, err := time.Parse(time.RFC3339, test.start)
		if err != nil {
			t.Fatal(err)
		}
		end := start.Add(time.Hour)
		got, err := Schedule{StartsAt: &start, EndsAt: &end, TimeZone: test.zone}.At(date(t, test.day))
		if err != nil {
			t.Fatal(err)
		}
		if value := got.StartsAt.UTC().Format(time.RFC3339); value != test.want {
			t.Errorf("%s %s: got %s, want %s", test.zone, test.day, value, test.want)
		}
	}
}

func TestInstantKeepsLocalTime(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	for value, hour := range map[string]int{"2027-03-27": 8, "2027-03-29": 7} {
		if got := Instant(date(t, value), 9*60, zone).UTC().Hour(); got != hour {
			t.Errorf("%s: UTC hour %d, want %d", value, got, hour)
		}
	}
}
