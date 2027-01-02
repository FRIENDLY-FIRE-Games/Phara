package calendar

import (
	"testing"
	"time"
)

func TestScheduleValidate(t *testing.T) {
	start := time.Date(2027, 1, 1, 23, 30, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	daily := &Rule{Frequency: Daily, Interval: 1}
	for name, test := range map[string]struct {
		schedule Schedule
		rule     *Rule
		valid    bool
	}{
		"unscheduled":         {Schedule{}, nil, true},
		"all day":             {Schedule{StartDate: "2027-01-01", EndDate: "2027-01-02"}, nil, true},
		"timed":               {Schedule{StartsAt: &start, EndsAt: &end}, nil, true},
		"repeating":           {Schedule{StartsAt: &start, EndsAt: &end, TimeZone: "Europe/Berlin"}, daily, true},
		"half a date range":   {Schedule{StartDate: "2027-01-01"}, nil, false},
		"reversed dates":      {Schedule{StartDate: "2027-01-02", EndDate: "2027-01-01"}, nil, false},
		"date and time":       {Schedule{StartDate: "2027-01-01", EndDate: "2027-01-01", StartsAt: &start, EndsAt: &end}, nil, false},
		"empty duration":      {Schedule{StartsAt: &start, EndsAt: &start}, nil, false},
		"unknown zone":        {Schedule{TimeZone: "Mars/Base"}, nil, false},
		"server zone":         {Schedule{TimeZone: "Local"}, nil, false},
		"repeat without zone": {Schedule{StartsAt: &start, EndsAt: &end}, daily, false},
		"repeat without date": {Schedule{TimeZone: "UTC"}, daily, false},
	} {
		if err := test.schedule.Validate(test.rule); (err == nil) != test.valid {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnchorUsesSeriesZone(t *testing.T) {
	start := time.Date(2027, 1, 1, 23, 30, 0, 0, time.UTC)
	anchor, err := Schedule{StartsAt: &start, TimeZone: "Europe/Berlin"}.Anchor()
	if err != nil || anchor.Format(dateLayout) != "2027-01-02" {
		t.Fatal(anchor, err)
	}
	rule := Rule{Frequency: Weekly, Interval: 1}
	if !rule.Occurs(anchor, date(t, "2027-01-09")) || rule.Occurs(anchor, date(t, "2027-01-08")) {
		t.Fatal("weekly occurrences do not follow the anchor")
	}
}
