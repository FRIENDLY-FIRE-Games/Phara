package calendar

import (
	"slices"
	"time"
)

// DaysBetween counts whole days between two dates from ParseDate.
func DaysBetween(from, to time.Time) int {
	return int(to.Sub(from) / (24 * time.Hour))
}

// EndingBefore cuts the series off before day.
func (r Rule) EndingBefore(day time.Time) Rule {
	r.Count = 0
	r.Until = day.AddDate(0, 0, -1).Format(dateLayout)
	return r
}

// Remaining is the rule for the part of a series that begins at the occurrence on day.
func (r Rule) Remaining(start, day time.Time) (Rule, error) {
	if r.Count == 0 {
		return r, nil
	}
	before, err := r.Dates(start, start, day.AddDate(0, 0, -1))
	if err != nil || len(before) >= r.Count {
		return r, ErrRule
	}
	r.Count -= len(before)
	return r, nil
}

// Shifted moves the chosen weekdays together with a moved series.
func (r Rule) Shifted(days int) Rule {
	if len(r.Weekdays) == 0 {
		return r
	}
	weekdays := make([]time.Weekday, len(r.Weekdays))
	for i, day := range r.Weekdays {
		weekdays[i] = time.Weekday(((int(day)+days)%7 + 7) % 7)
	}
	r.Weekdays = weekdays
	return r
}

// Same reports whether two rules repeat identically.
func (r Rule) Same(other Rule) bool {
	a, b := slices.Clone(r.Weekdays), slices.Clone(other.Weekdays)
	slices.Sort(a)
	slices.Sort(b)
	return r.Frequency == other.Frequency && r.Interval == other.Interval && r.Until == other.Until && r.Count == other.Count && slices.Equal(a, b)
}

// Moved is the rule of a series moved by whole days.
func (r Rule) Moved(days int) Rule {
	r = r.Shifted(days)
	if until, err := ParseDate(r.Until); err == nil {
		r.Until = until.AddDate(0, 0, days).Format(dateLayout)
	}
	return r
}

// MovedBy moves a schedule by whole days and keeps its local time.
func (s Schedule) MovedBy(days int) (Schedule, error) {
	if days == 0 {
		return s, nil
	}
	if s.dated() {
		first, err := ParseDate(s.StartDate)
		if err != nil {
			return s, ErrSchedule
		}
		last, err := ParseDate(s.EndDate)
		if err != nil {
			return s, ErrSchedule
		}
		s.StartDate = first.AddDate(0, 0, days).Format(dateLayout)
		s.EndDate = last.AddDate(0, 0, days).Format(dateLayout)
		return s, nil
	}
	zone, err := s.zone()
	if err != nil || s.StartsAt == nil || s.EndsAt == nil {
		return s, ErrSchedule
	}
	start := s.StartsAt.In(zone).AddDate(0, 0, days)
	end := start.Add(s.EndsAt.Sub(*s.StartsAt))
	s.StartsAt, s.EndsAt = &start, &end
	return s, nil
}

// At is the schedule of the series occurrence on day.
func (s Schedule) At(day time.Time) (Schedule, error) {
	anchor, err := s.Anchor()
	if err != nil {
		return s, ErrSchedule
	}
	return s.MovedBy(DaysBetween(anchor, day))
}
