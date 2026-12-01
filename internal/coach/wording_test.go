package coach

import "testing"

func TestTidyRanges(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Your elbow is 12°, while pros range from 3° to 3°.", "Your elbow is 12°, while pros: 3°."},
		{"pros land between 3° and 3° here", "pros land at 3° here"},
		{"you 142°, pros 3 to 3°.", "you 142°, pros 3°."},
		{"pros 1.8–1.8 torso lengths", "pros 1.8 torso lengths"},
		// Real ranges are left alone.
		{"pros range from 158° to 170°.", "pros range from 158° to 170°."},
		{"between 158° and 170°", "between 158° and 170°"},
		{"pros 158 to 171°.", "pros 158 to 171°."},
		{"from −5 to −1°", "from −5 to −1°"},
	} {
		if got := tidyRanges(c.in); got != c.want {
			t.Errorf("tidyRanges(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestTidyReplyKeepsGrounding(t *testing.T) {
	r := tidyReply(Reply{
		Summary:  "Score 40. Pros range from 3° to 3°.",
		FixFirst: FaultNote{Fault: "release.bowling_elbow", Note: "pros between 3° and 3°"},
		Others:   []FaultNote{{Fault: "x", Note: "pros 2 to 2°"}},
	})
	if r.Summary != "Score 40. Pros: 3°." || r.FixFirst.Note != "pros at 3°" || r.Others[0].Note != "pros 2°" {
		t.Fatalf("tidyReply = %+v", r)
	}
}

func TestSpanPrintsOneValueWhenTheEndsRoundTheSame(t *testing.T) {
	if got := span(2.6, 3.4, UnitDegrees); got != "3°" {
		t.Fatalf("span(2.6, 3.4) = %q, want 3°", got)
	}
	if got := span(158, 170, UnitDegrees); got != "158 to 170°" {
		t.Fatalf("span(158, 170) = %q", got)
	}
}
