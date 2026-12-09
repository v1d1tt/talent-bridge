package coach

import "testing"

func TestDailyRunCapFromEnv(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k != "COACH_MAX_RUNS_PER_DAY" {
				t.Errorf("read %s", k)
			}
			return v
		}
	}
	for _, c := range []struct {
		in      string
		want    int
		wantErr bool
	}{
		{"", DefaultDailyRunCap, false},
		{"  ", DefaultDailyRunCap, false},
		{"50", 50, false},
		{" 7 ", 7, false},
		{"0", 0, true},  // a setting must not switch the cap off
		{"-1", 0, true}, // nor go negative
		{"many", 0, true},
		{"2000000", 0, true},
	} {
		got, err := DailyRunCapFromEnv(env(c.in))
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("COACH_MAX_RUNS_PER_DAY=%q: got %d, %v; want %d, error %v", c.in, got, err, c.want, c.wantErr)
		}
	}
}
