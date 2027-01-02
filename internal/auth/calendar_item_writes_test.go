package auth

import (
	"context"
	"errors"
	"testing"

	"phara/internal/calendar"
)

func TestCalendarSeriesEndFollowsMove(t *testing.T) {
	day := func(date string) calendar.Schedule {
		return calendar.Schedule{StartDate: date, EndDate: date, TimeZone: "Europe/Moscow"}
	}
	rule := calendar.Rule{Frequency: calendar.Daily, Interval: 1, Until: "2027-01-04"}
	input := func(scope string) calendarItemInput {
		return calendarItemInput{CategoryID: 1, Title: "t", Schedule: day("2027-01-06"), Rule: &rule, Scope: scope, Occurrence: "2027-01-04"}
	}
	for _, scope := range []string{"following", "all"} {
		moved := input(scope)
		if err := moved.prepare(); err != nil {
			t.Fatalf("%s: %v", scope, err)
		}
		if moved.Rule.Until != rule.Until {
			t.Fatalf("%s: the sent rule changed", scope)
		}
	}
	created := input("")
	if created.prepare() == nil {
		t.Fatal("a series may not end before it starts")
	}
	// A changed rule keeps the chosen end date, which is refused before any write.
	stored := rule
	item := calendarItem{id: 1, categoryID: 1, schedule: day("2027-01-02"), rule: &stored}
	for _, scope := range []string{"following", "all"} {
		changed := input(scope)
		changed.Rule = &calendar.Rule{Frequency: calendar.Daily, Interval: 2, Until: "2027-01-01"}
		_, err := changeCalendarItem(context.Background(), nil, item, changed)
		var refused calendarInputError
		if !errors.As(err, &refused) || refused != "calendar-schedule" {
			t.Fatalf("%s: %v", scope, err)
		}
	}
}
