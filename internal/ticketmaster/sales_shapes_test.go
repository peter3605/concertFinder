package ticketmaster

import (
	"testing"
	"time"
)

// CF-B44b: a sales value of an unexpected type or shape, at any level, reads as
// unknown and never fails the page or the event. salesEvent fails the test if
// the page does not decode to its one event.
func TestOddSalesShapesLeaveTheEventDecoded(t *testing.T) {
	good := time.Date(2027, 1, 9, 15, 0, 0, 0, time.UTC)
	const pre = `,"presales":[{"name":"P","startDateTime":"2027-01-07T15:00:00Z"}]`
	for name, tc := range map[string]struct {
		sales    string
		public   time.Time
		presales int
	}{
		"sales a string":         {`"soon"`, time.Time{}, 0},
		"sales an array":         {`[1,2]`, time.Time{}, 0},
		"sales a number":         {`7`, time.Time{}, 0},
		"public a string":        {`{"public":"2027-01-09T15:00:00Z"` + pre + `}`, time.Time{}, 1},
		"public an array":        {`{"public":[]` + pre + `}`, time.Time{}, 1},
		"number for startTBD":    {`{"public":{"startDateTime":"2027-01-09T15:00:00Z","startTBD":1}}`, time.Time{}, 0},
		"string for startTBA":    {`{"public":{"startDateTime":"2027-01-09T15:00:00Z","startTBA":"false"}}`, time.Time{}, 0},
		"object for a time":      {`{"public":{"startDateTime":{"at":"2027-01-09T15:00:00Z"}}` + pre + `}`, time.Time{}, 1},
		"number for a time":      {`{"public":{"startDateTime":1799506800}}`, time.Time{}, 0},
		"presales a string":      {`{"public":{"startDateTime":"2027-01-09T15:00:00Z"},"presales":"none"}`, good, 0},
		"presales an object":     {`{"public":{"startDateTime":"2027-01-09T15:00:00Z"},"presales":{}}`, good, 0},
		"odd presale entries":    {`{"presales":["x",4,{"name":9,"startDateTime":"2027-01-07T15:00:00Z"},{"startDateTime":{}},{"name":"ok","startDateTime":"2027-01-07T15:00:00Z"}]}`, time.Time{}, 1},
		"the documented example": {`{"public":{"startDateTime":"2027-01-09T15:00:00Z","startTBD":false}` + pre + `}`, good, 1},
	} {
		t.Run(name, func(t *testing.T) {
			e := salesEvent(t, tc.sales)
			if !e.PublicStart.Equal(tc.public) || len(e.Presales) != tc.presales {
				t.Errorf("PublicStart = %v, presales = %+v", e.PublicStart, e.Presales)
			}
			// The rest of the event is as it would be without sales.
			if e.ID != "e1" || e.Name != "Act" || e.LocalDate != "2027-03-04" || e.Timezone != "America/New_York" {
				t.Errorf("event = %+v", e)
			}
		})
	}
}
