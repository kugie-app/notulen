// Package datex has Date, a calendar date that reads and writes JSON as
// "YYYY-MM-DD" (also accepting RFC 3339). Use it for every document date in
// request bodies.
package datex

import (
	"encoding/json"
	"fmt"
	"time"
)

// Layout is the wire format.
const Layout = "2006-01-02"

// Date is a calendar date at midnight UTC.
type Date struct{ time.Time }

// Of truncates t to a Date.
func Of(t time.Time) Date { return Date{time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)} }

// Parse parses "YYYY-MM-DD" or RFC 3339.
func Parse(s string) (Date, error) {
	if t, err := time.Parse(Layout, s); err == nil {
		return Date{t}, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return Date{}, fmt.Errorf("invalid date %q", s)
	}
	return Of(t), nil
}

func (d Date) MarshalJSON() ([]byte, error) {
	if d.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(d.Format(Layout))
}

func (d *Date) UnmarshalJSON(b []byte) error {
	if string(b) == "null" || string(b) == `""` {
		*d = Date{}
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, err := Parse(s)
	if err != nil {
		return err
	}
	*d = v
	return nil
}

// Ptr returns nil for a zero date, else a pointer to the time.
func (d Date) Ptr() *time.Time {
	if d.IsZero() {
		return nil
	}
	t := d.Time
	return &t
}
