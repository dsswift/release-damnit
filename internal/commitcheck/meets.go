package commitcheck

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// meetPattern is one line a "Meets:" trailer names: an item key, then the
// line's place in its Done when, from 1 (APPW-15#2).
var meetPattern = regexp.MustCompile(`^#?([A-Za-z][A-Za-z0-9]*-[0-9]+)#([0-9]{1,3})$`)

// meetsValue returns the value of a "Meets:" line; the key matches in any
// case, as git trailer keys do.
func meetsValue(line string) (string, bool) {
	key, value, ok := strings.Cut(line, ":")
	if !ok || !strings.EqualFold(strings.TrimSpace(key), "Meets") {
		return "", false
	}
	return value, true
}

// splitList splits a trailer's value on commas and spaces.
func splitList(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
}

// meetsProblems says what is wrong with the lines a "Meets:" trailer names,
// given the items the commit names: each must be KEY#n of one of them, or
// the whole trailer "none".
func meetsProblems(meets, named []string) []string {
	if len(meets) == 0 {
		return []string{`"Meets:" is empty; name the lines this commit meets, such as "Meets: APPW-15#2", or "Meets: none"`}
	}
	var problems []string
	for _, m := range meets {
		if strings.EqualFold(m, "none") {
			if len(meets) > 1 {
				problems = append(problems, `"Meets: none" stands alone; drop it, or drop the lines beside it`)
			}
			continue
		}
		parts := meetPattern.FindStringSubmatch(m)
		if parts == nil {
			problems = append(problems, fmt.Sprintf("Meets %q is not a line like \"APPW-15#2\": the item key, #, and the line's place in its Done when, from 1", m))
			continue
		}
		if n, _ := strconv.Atoi(parts[2]); n < 1 {
			problems = append(problems, fmt.Sprintf("Meets %q counts lines from 1", m))
			continue
		}
		if !contains(named, parts[1]) {
			problems = append(problems, fmt.Sprintf("Meets %s names %s, which this commit does not name; name it too, in \"Work: %s\"", m, parts[1], parts[1]))
		}
	}
	return problems
}
