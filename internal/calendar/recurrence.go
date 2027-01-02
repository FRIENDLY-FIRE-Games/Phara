// Package calendar holds the calendar scheduling rules that need no database.
package calendar

import (
	"errors"
	"slices"
	"time"
)

type Frequency string

const (
	Daily   Frequency = "daily"
	Weekly  Frequency = "weekly"
	Monthly Frequency = "monthly"
	Yearly  Frequency = "yearly"
)

const (
	dateLayout = "2006-01-02"
	minYear    = 1970
	maxYear    = 2200
	maxStep    = 999
)

var ErrRule = errors.New("invalid recurrence rule")

type Rule struct {
	Frequency Frequency      `json:"frequency"`
	Interval  int            `json:"interval"`
	Weekdays  []time.Weekday `json:"weekdays,omitempty"`
	Until     string         `json:"until,omitempty"`
	Count     int            `json:"count,omitempty"`
}

// ParseDate returns a calendar date as midnight UTC.
func ParseDate(value string) (time.Time, error) {
	day, err := time.Parse(dateLayout, value)
	if err != nil || day.Year() < minYear || day.Year() > maxYear {
		return time.Time{}, ErrRule
	}
	return day, nil
}

func (r Rule) Validate(start time.Time) error {
	switch r.Frequency {
	case Daily, Weekly, Monthly, Yearly:
	default:
		return ErrRule
	}
	if r.Interval < 1 || r.Interval > maxStep || r.Count < 0 || r.Count > maxStep ||
		(r.Count > 0 && r.Until != "") || (len(r.Weekdays) > 0 && r.Frequency != Weekly) {
		return ErrRule
	}
	var seen [7]bool
	for _, day := range r.Weekdays {
		if day < time.Sunday || day > time.Saturday || seen[day] {
			return ErrRule
		}
		seen[day] = true
	}
	if r.Until != "" {
		until, err := ParseDate(r.Until)
		if err != nil || until.Before(start) {
			return ErrRule
		}
	}
	return nil
}

// Dates returns the occurrences in [from, to] of a series that begins on start.
// All three dates come from ParseDate.
func (r Rule) Dates(start, from, to time.Time) ([]time.Time, error) {
	if err := r.Validate(start); err != nil {
		return nil, err
	}
	last := to
	if r.Until != "" {
		until, err := ParseDate(r.Until)
		if err != nil {
			return nil, err
		}
		if until.Before(last) {
			last = until
		}
	}
	var result []time.Time
	seen := 0
	for index := 0; ; index++ {
		for _, day := range r.period(start, index) {
			if day.Before(start) {
				continue
			}
			if day.After(last) {
				return result, nil
			}
			seen++
			if !day.Before(from) {
				result = append(result, day)
			}
			if seen == r.Count {
				return result, nil
			}
		}
	}
}

func (r Rule) period(start time.Time, index int) []time.Time {
	step := index * r.Interval
	switch r.Frequency {
	case Daily:
		return []time.Time{start.AddDate(0, 0, step)}
	case Weekly:
		monday := start.AddDate(0, 0, 7*step-mondayOffset(start.Weekday()))
		offsets := []int{}
		for _, day := range r.Weekdays {
			offsets = append(offsets, mondayOffset(day))
		}
		if len(offsets) == 0 {
			offsets = append(offsets, mondayOffset(start.Weekday()))
		}
		slices.Sort(offsets)
		days := make([]time.Time, len(offsets))
		for i, offset := range offsets {
			days[i] = monday.AddDate(0, 0, offset)
		}
		return days
	case Monthly:
		return []time.Time{clampedDate(start.Year(), start.Month()+time.Month(step), start.Day())}
	default:
		return []time.Time{clampedDate(start.Year()+step, start.Month(), start.Day())}
	}
}

func mondayOffset(day time.Weekday) int {
	return (int(day) + 6) % 7
}

// A day missing from a shorter month falls on that month's last day.
func clampedDate(year int, month time.Month, day int) time.Time {
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	return first.AddDate(0, 0, min(day, first.AddDate(0, 1, -1).Day())-1)
}

// Instant keeps the local time of an occurrence stable across daylight saving changes.
func Instant(day time.Time, minutes int, zone *time.Location) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, minutes, 0, 0, zone)
}
