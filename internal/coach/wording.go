package coach

import (
	"regexp"
	"strings"
)

// A range whose two ends print the same ("from 3° to 3°", "between 3° and
// 3°", "3–3°") reads like a mistake. The tools round each end, so equal
// ends are common for a set of one or two pros. tidyRanges writes such a
// range as the one value; numbers and units stay as they were, so the
// grounding check's verdict does not change.
var (
	num  = `(−?-?\d+(?:\.\d+)?)`
	unit = `((?:°| ?degrees| torso lengths)?)`

	sameFrom    = regexp.MustCompile(`(?i)\s+(?:range|ranges)\s+from\s+` + num + unit + `\s+to\s+` + num + unit)
	sameBetween = regexp.MustCompile(`(?i)\bbetween\s+` + num + unit + `\s+and\s+` + num + unit)
	sameTo      = regexp.MustCompile(num + unit + `\s*(?:to|–|-)\s*` + num + unit)
)

// same reports whether two captured ends are the same value with a compatible unit.
func same(a, ua, b, ub string) bool {
	return a == b && (ua == "" || ub == "" || strings.TrimSpace(ua) == strings.TrimSpace(ub))
}

func pick(ua, ub string) string {
	if ub != "" {
		return ub
	}
	return ua
}

func tidyRanges(s string) string {
	s = sameFrom.ReplaceAllStringFunc(s, func(m string) string {
		g := sameFrom.FindStringSubmatch(m)
		if !same(g[1], g[2], g[3], g[4]) {
			return m
		}
		return ": " + g[3] + pick(g[2], g[4])
	})
	s = sameBetween.ReplaceAllStringFunc(s, func(m string) string {
		g := sameBetween.FindStringSubmatch(m)
		if !same(g[1], g[2], g[3], g[4]) {
			return m
		}
		return "at " + g[3] + pick(g[2], g[4])
	})
	return sameTo.ReplaceAllStringFunc(s, func(m string) string {
		g := sameTo.FindStringSubmatch(m)
		if !same(g[1], g[2], g[3], g[4]) {
			return m
		}
		return g[3] + pick(g[2], g[4])
	})
}

// tidyReply applies tidyRanges to every text field of an accepted reply.
func tidyReply(r Reply) Reply {
	r.Summary = tidyRanges(r.Summary)
	r.FixFirst.Note = tidyRanges(r.FixFirst.Note)
	others := make([]FaultNote, len(r.Others))
	for i, o := range r.Others {
		o.Note = tidyRanges(o.Note)
		others[i] = o
	}
	r.Others = others
	return r
}
