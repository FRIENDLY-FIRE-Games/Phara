package calendar

import (
	"errors"
	"time"
	_ "time/tzdata"
)

const (
	maxDays     = 366
	maxDuration = 14 * 24 * time.Hour
)

var ErrSchedule = errors.New("invalid calendar schedule")

// Schedule is unset, a range of whole dates, or a range of exact instants.
type Schedule struct {
	StartDate string     `json:"startDate,omitempty"`
	EndDate   string     `json:"endDate,omitempty"`
	StartsAt  *time.Time `json:"startsAt,omitempty"`
	EndsAt    *time.Time `json:"endsAt,omitempty"`
	TimeZone  string     `json:"timeZone,omitempty"`
}

func (s Schedule) dated() bool { return s.StartDate != "" || s.EndDate != "" }

func (s Schedule) timed() bool { return s.StartsAt != nil || s.EndsAt != nil }

func (s Schedule) zone() (*time.Location, error) {
	if s.TimeZone == "" || s.TimeZone == "Local" {
		return nil, ErrSchedule
	}
	zone, err := time.LoadLocation(s.TimeZone)
	if err != nil {
		return nil, ErrSchedule
	}
	return zone, nil
}

// Anchor is the date on which a series begins, in the series' own time zone.
func (s Schedule) Anchor() (time.Time, error) {
	if s.StartDate != "" {
		return ParseDate(s.StartDate)
	}
	zone, err := s.zone()
	if err != nil || s.StartsAt == nil {
		return time.Time{}, ErrSchedule
	}
	return ParseDate(s.StartsAt.In(zone).Format(dateLayout))
}

func (s Schedule) Validate(rule *Rule) error {
	if s.dated() && s.timed() {
		return ErrSchedule
	}
	if s.dated() {
		first, err := ParseDate(s.StartDate)
		if err != nil {
			return ErrSchedule
		}
		last, err := ParseDate(s.EndDate)
		if err != nil || last.Before(first) || last.Sub(first) >= maxDays*24*time.Hour {
			return ErrSchedule
		}
	}
	if s.timed() {
		if s.StartsAt == nil || s.EndsAt == nil || !s.EndsAt.After(*s.StartsAt) || s.EndsAt.Sub(*s.StartsAt) > maxDuration ||
			s.StartsAt.UTC().Year() < minYear || s.EndsAt.UTC().Year() > maxYear {
			return ErrSchedule
		}
	}
	if s.TimeZone != "" {
		if _, err := s.zone(); err != nil {
			return err
		}
	}
	if rule == nil {
		return nil
	}
	if s.TimeZone == "" {
		return ErrSchedule
	}
	start, err := s.Anchor()
	if err != nil {
		return ErrSchedule
	}
	return rule.Validate(start)
}

// Occurs reports whether a series that begins on start includes day.
func (r Rule) Occurs(start, day time.Time) bool {
	days, err := r.Dates(start, day, day)
	return err == nil && len(days) == 1
}
