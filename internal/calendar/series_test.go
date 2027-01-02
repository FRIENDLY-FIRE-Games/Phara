package calendar

import (
	"slices"
	"testing"
	"time"
)

func TestSplitSeries(t *testing.T) {
	start, day := date(t, "2027-01-01"), date(t, "2027-01-04")
	rule := Rule{Frequency: Daily, Interval: 1, Count: 10}
	head := rule.EndingBefore(day)
	if head.Count != 0 || head.Until != "2027-01-03" {
		t.Fatal(head)
	}
	tail, err := rule.Remaining(start, day)
	if err != nil || tail.Count != 7 {
		t.Fatal(tail, err)
	}
	if _, err := rule.Remaining(start, date(t, "2027-02-01")); err == nil {
		t.Fatal("split after the series ended")
	}
}

func TestShiftedWeekdays(t *testing.T) {
	rule := Rule{Frequency: Weekly, Interval: 1, Weekdays: []time.Weekday{time.Monday, time.Saturday}}
	if got := rule.Shifted(1).Weekdays; !slices.Equal(got, []time.Weekday{time.Tuesday, time.Sunday}) {
		t.Fatal(got)
	}
	if got := rule.Shifted(-2).Weekdays; !slices.Equal(got, []time.Weekday{time.Saturday, time.Thursday}) {
		t.Fatal(got)
	}
	if rule.Weekdays[0] != time.Monday {
		t.Fatal("original rule changed")
	}
}

func TestMovedRule(t *testing.T) {
	rule := Rule{Frequency: Weekly, Interval: 1, Weekdays: []time.Weekday{time.Friday, time.Monday}, Until: "2027-02-01"}
	reordered := rule
	reordered.Weekdays = []time.Weekday{time.Monday, time.Friday}
	if !rule.Same(reordered) || rule.Same(rule.Moved(1)) {
		t.Fatal("rule comparison")
	}
	if got := rule.Moved(2); got.Until != "2027-02-03" || !slices.Equal(got.Weekdays, []time.Weekday{time.Sunday, time.Wednesday}) {
		t.Fatal(got)
	}
}

func TestScheduleAt(t *testing.T) {
	start := time.Date(2027, 3, 27, 8, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	moved, err := Schedule{StartsAt: &start, EndsAt: &end, TimeZone: "Europe/Berlin"}.At(date(t, "2027-03-29"))
	if err != nil || !moved.StartsAt.Equal(time.Date(2027, 3, 29, 7, 0, 0, 0, time.UTC)) || moved.EndsAt.Sub(*moved.StartsAt) != time.Hour {
		t.Fatal(moved, err)
	}
	dated, err := Schedule{StartDate: "2027-01-30", EndDate: "2027-01-31", TimeZone: "UTC"}.At(date(t, "2027-02-27"))
	if err != nil || dated.StartDate != "2027-02-27" || dated.EndDate != "2027-02-28" {
		t.Fatal(dated, err)
	}
}
