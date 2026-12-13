package ingest

import (
	"errors"
	"fmt"
	"regexp"
	"time"
)

var (
	ErrInvalid    = errors.New("invalid_request")
	ErrUnknown    = errors.New("unknown_account_or_meter")
	ErrConflict   = errors.New("event_conflict")
	uuidPattern   = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)
	slugPattern   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)
	periodPattern = regexp.MustCompile(`^20[0-9]{2}-(0[1-9]|1[0-2])$`)
	earliestEvent = time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC)
)

type Event struct {
	Account    string    `json:"account"`
	EventID    string    `json:"event_id"`
	Meter      string    `json:"meter"`
	Quantity   int       `json:"quantity"`
	OccurredAt time.Time `json:"occurred_at"`
}

func (event Event) Normalize(now time.Time) (Event, error) {
	if !slugPattern.MatchString(event.Account) || !uuidPattern.MatchString(event.EventID) ||
		!slugPattern.MatchString(event.Meter) || event.Quantity < 1 || event.Quantity > 1_000_000 ||
		event.OccurredAt.Before(earliestEvent) || event.OccurredAt.After(now.Add(5*time.Minute)) {
		return Event{}, ErrInvalid
	}
	event.OccurredAt = event.OccurredAt.UTC().Truncate(time.Microsecond)
	return event, nil
}

func Window(period string) (time.Time, time.Time, error) {
	if !periodPattern.MatchString(period) {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: invalid period", ErrInvalid)
	}
	start, err := time.Parse("2006-01", period)
	return start, start.AddDate(0, 1, 0), err
}
