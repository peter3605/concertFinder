package config

import (
	"strings"
	"testing"
)

// CF-B44b: unset or 0 is off and lets the server start; anything that is not a
// whole number of hours from 0 to 168 stops startup.
func TestOnSaleReminderHours(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://unused.invalid/db") // Load requires one
	for raw, tc := range map[string]struct {
		hours int
		bad   bool
	}{
		"": {0, false}, "0": {0, false}, "1": {1, false}, "24": {24, false}, " 48 ": {48, false}, "168": {168, false},
		"169": {0, true}, "-1": {0, true}, "24h": {0, true}, "1.5": {0, true}, "off": {0, true},
	} {
		t.Setenv("ON_SALE_REMINDER_HOURS", raw)
		c, err := Load()
		if err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		if c.OnSaleReminderHours != tc.hours {
			t.Errorf("%q: hours = %d, want %d", raw, c.OnSaleReminderHours, tc.hours)
		}
		stops := false
		for _, e := range c.Validate() {
			stops = stops || strings.Contains(e.Error(), "ON_SALE_REMINDER_HOURS")
		}
		if stops != tc.bad {
			t.Errorf("%q: stops startup = %v, want %v", raw, stops, tc.bad)
		}
	}
}
