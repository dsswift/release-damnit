// Package commitcheck enforces the commit convention: a conventional header
// whose scope names the one package the commit touches, and, in a repo that
// tracks work, a reference naming the item the commit is part of.
package commitcheck

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dsswift/release-damnit/internal/config"
)

// Rules is what a message is checked against.
type Rules struct {
	Types            []string
	Scopes           []string
	SubjectMaxLength int

	// Config maps files to packages. Nil when the repo has no
	// release-please config: then only the header rules apply and any scope
	// is accepted.
	Config *config.Config

	// Work is the repo's work tracking from its vantage.yaml. When it is
	// on, every message names its item, in any form Vantage reads.
	Work Tracking
}

// RulesFor builds the rules from a loaded config, or the defaults when cfg is nil.
func RulesFor(cfg *config.Config) Rules {
	if cfg == nil {
		return Rules{Types: config.DefaultTypes, SubjectMaxLength: config.DefaultSubjectMaxLength}
	}
	return Rules{Types: cfg.Types, Scopes: cfg.Scopes, SubjectMaxLength: cfg.SubjectMaxLength, Config: cfg}
}

// Header is a parsed conventional commit header: type(scope)!: description.
type Header struct {
	Type        string
	Scope       string
	HasScope    bool
	Breaking    bool
	Description string
}

var headerPattern = regexp.MustCompile(`^([A-Za-z]+)(\(([^()]*)\))?(!)?: (.*)$`)

// ParseHeader parses a header line. It reports false when the line is not in
// the type(scope)!: description shape at all.
func ParseHeader(line string) (Header, bool) {
	m := headerPattern.FindStringSubmatch(line)
	if m == nil {
		return Header{}, false
	}
	return Header{Type: m[1], HasScope: m[2] != "", Scope: m[3], Breaking: m[4] == "!", Description: m[5]}, true
}

// skipPrefixes mark messages git or the release tooling writes. They pass
// without a check.
var skipPrefixes = []string{"Merge ", `Revert "`, "fixup! ", "squash! ", "chore: release", "chore(release):"}

// Result is the outcome of checking one message.
type Result struct {
	// Header is the first line of the message.
	Header string

	// Skipped is true for merge, revert, fixup, squash and release commits.
	Skipped bool

	// Problems are the rule violations, one actionable line each. Empty
	// means the message passes.
	Problems []string
}

// OK reports whether the message passed.
func (r Result) OK() bool { return len(r.Problems) == 0 }

// Headline returns the header of a raw commit message: its first line once
// comment lines and leading blank lines are dropped.
func Headline(message string) string {
	for _, line := range strings.Split(message, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		return line
	}
	return ""
}

// Check checks a commit message against the rules, with files being every
// path the commit touches (both sides of a rename, and deletions).
func Check(rules Rules, message string, files []string) Result {
	header := Headline(message)
	result := Result{Header: header}

	if header == "" {
		result.Problems = []string{"the commit message is empty"}
		return result
	}
	for _, prefix := range skipPrefixes {
		if strings.HasPrefix(header, prefix) {
			result.Skipped = true
			return result
		}
	}

	h, ok := ParseHeader(header)
	if !ok {
		result.Problems = []string{fmt.Sprintf("header %q must look like type(scope): description, with one space after the colon", header)}
	} else {
		result.Problems = append(result.Problems, checkHeader(rules, h)...)
		result.Problems = append(result.Problems, checkScope(rules, h, files)...)
	}
	result.Problems = append(result.Problems, checkWork(rules.Work, message)...)
	return result
}

func checkHeader(rules Rules, h Header) []string {
	var problems []string

	if !contains(rules.Types, h.Type) {
		problems = append(problems, fmt.Sprintf("type %q is not allowed; use one of: %s", h.Type, strings.Join(rules.Types, ", ")))
	}
	if h.Breaking && h.Type != "feat" {
		problems = append(problems, fmt.Sprintf("the breaking marker ! is allowed only on feat; write feat!: or feat(scope)!:, not %s!", h.Type))
	}
	if h.HasScope && h.Scope == "" {
		problems = append(problems, "the scope is empty; drop the parentheses or name the scope")
	}

	desc := h.Description
	switch {
	case strings.TrimSpace(desc) == "":
		problems = append(problems, "the description after the colon is empty")
	case strings.HasPrefix(desc, " "):
		problems = append(problems, "use exactly one space after the colon")
	default:
		if first, _ := utf8.DecodeRuneInString(desc); unicode.IsUpper(first) {
			problems = append(problems, fmt.Sprintf("start the description with a lowercase letter: %q", desc))
		}
		if strings.HasSuffix(desc, ".") {
			problems = append(problems, "drop the period at the end of the description")
		}
		if n := utf8.RuneCountInString(desc); n > rules.SubjectMaxLength {
			problems = append(problems, fmt.Sprintf("the description is %d characters; the limit is %d", n, rules.SubjectMaxLength))
		}
	}
	return problems
}

func checkScope(rules Rules, h Header, files []string) []string {
	if rules.Config == nil {
		return nil
	}
	cfg := rules.Config
	single := len(cfg.Packages) == 1

	byPackage := map[*config.Package][]string{}
	for _, f := range files {
		if pkg := cfg.FindPackageForPath(f); pkg != nil {
			byPackage[pkg] = append(byPackage[pkg], f)
		}
	}

	switch len(byPackage) {
	case 0:
		if h.Scope == "" {
			if len(cfg.Packages) > 1 {
				return []string{scopeRequiredProblem(rules)}
			}
			return nil
		}
		if !contains(rules.Scopes, h.Scope) {
			return []string{fmt.Sprintf("scope %q is not a repo scope and this commit touches no package; %s", h.Scope, scopeChoices(rules))}
		}
		return nil

	case 1:
		for pkg, pkgFiles := range byPackage {
			if h.Scope == pkg.Scope() || (h.Scope == "" && single) {
				return nil
			}
			if h.Scope == "" {
				return []string{fmt.Sprintf("add the scope %q: this commit changes that package (%s)", pkg.Scope(), summarize(pkgFiles))}
			}
			return []string{fmt.Sprintf("scope %q does not match the package this commit changes; use %q (%s)", h.Scope, pkg.Scope(), summarize(pkgFiles))}
		}
	}

	packages := make([]*config.Package, 0, len(byPackage))
	for pkg := range byPackage {
		packages = append(packages, pkg)
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].Scope() < packages[j].Scope() })

	var b strings.Builder
	fmt.Fprintf(&b, "this commit changes %d packages; split into one commit per package:", len(packages))
	for _, pkg := range packages {
		fmt.Fprintf(&b, "\n  %s: %s", pkg.Scope(), strings.Join(byPackage[pkg], ", "))
	}
	return []string{b.String()}
}

var itemPattern = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]*)-([0-9]+)$`)

// keyPattern finds a word shaped like an item key anywhere in a message.
var keyPattern = regexp.MustCompile(`[A-Za-z][A-Za-z0-9]*-[0-9]+`)

// checkWork checks that the message names an item of the repo's work or
// roadmap kind, in any form Vantage reads: a "Work:" trailer, "#APPW-15",
// a bare "APPW-15", or a forge's closing words ("Fixes APPW-15"), in the
// header or the body. A "Work:" line must still name only keys of the
// repo's kinds, since it says nothing else.
func checkWork(t Tracking, message string) []string {
	if !t.Named() {
		return nil
	}
	paragraphs := bodyParagraphs(message)
	var problems, named, meets []string
	saidMeets := false
	for _, p := range paragraphs {
		for _, line := range p {
			if value, ok := meetsValue(line); ok {
				saidMeets = true
				meets = append(meets, splitList(value)...)
				continue
			}
			for _, key := range t.keysIn(line) {
				if !contains(named, key) {
					named = append(named, key)
				}
			}
		}
		for _, value := range workValues(p) {
			for _, item := range strings.Split(value, ",") {
				if pr := t.itemProblem(strings.TrimSpace(item)); pr != "" {
					problems = append(problems, fmt.Sprintf("\"Work: %s\": %s", strings.TrimSpace(value), pr))
				}
			}
		}
	}
	if t.On() && len(named) == 0 && len(problems) == 0 {
		ex := t.Example()
		return []string{fmt.Sprintf("no item named; name the %s item this commit is part of, in any form: \"Work: %s\", \"#%s\", \"Fixes %s\", or a bare %s (%s)", t.kindNames(), ex, ex, ex, ex, VantageFile)}
	}
	switch {
	case len(named) > 0 && !saidMeets:
		problems = append(problems, fmt.Sprintf("names %s and not the lines it meets; add \"Meets: %s#1\" for each line of its Done when this commit meets, or \"Meets: none\"", strings.Join(named, ", "), named[0]))
	case saidMeets:
		problems = append(problems, meetsProblems(meets, named)...)
	}
	return problems
}

// keysIn returns the item keys of the repo's kinds that stand as whole
// words in a line: not inside a longer word, a path segment's middle, or a
// version such as SHA-256 of a kind the repo does not name.
func (t Tracking) keysIn(line string) []string {
	var keys []string
	for _, loc := range keyPattern.FindAllStringIndex(line, -1) {
		if loc[0] > 0 && wordByte(line[loc[0]-1]) {
			continue
		}
		if loc[1] < len(line) && (wordByte(line[loc[1]]) || line[loc[1]] == '-' && loc[1]+1 < len(line) && line[loc[1]+1] >= '0' && line[loc[1]+1] <= '9') {
			continue
		}
		key := line[loc[0]:loc[1]]
		kind, _, _ := strings.Cut(key, "-")
		if t.counts(kind) {
			keys = append(keys, key)
		}
	}
	return keys
}

// wordByte reports whether b continues a word a key cannot sit inside.
func wordByte(b byte) bool {
	return b == '_' || b == '-' || b >= '0' && b <= '9' || b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
}

// itemProblem says what is wrong with one item key, or nothing.
func (t Tracking) itemProblem(item string) string {
	m := itemPattern.FindStringSubmatch(item)
	if m == nil {
		return fmt.Sprintf("%q is not an item key like %q; name one or more, comma separated", item, t.Example())
	}
	if t.Named() && !t.counts(m[1]) {
		return fmt.Sprintf("%s is of kind %s; name the %s item this commit is part of (%s)", item, m[1], t.kindNames(), VantageFile)
	}
	return ""
}

// Example is a key the repo's commits may name, to show in a message.
func (t Tracking) Example() string {
	if !t.Named() || t.addressed() {
		return "KIND-15"
	}
	return t.kinds()[0] + "-15"
}

func (t Tracking) kindNames() string { return strings.Join(t.kinds(), " or ") }

// bodyParagraphs splits a raw message into its paragraphs, the header's
// first, as git keeps it: comment lines are dropped, and nothing below the
// scissors line of a verbose commit counts.
func bodyParagraphs(message string) [][]string {
	var paragraphs [][]string
	var current []string
	for _, line := range strings.Split(message, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "# ------------------------ >8 ------------------------") {
			break
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		if strings.TrimSpace(line) == "" {
			if len(current) > 0 {
				paragraphs = append(paragraphs, current)
				current = nil
			}
			continue
		}
		current = append(current, line)
	}
	if len(current) > 0 {
		paragraphs = append(paragraphs, current)
	}
	return paragraphs
}

// workValues returns the value of each "Work:" line in a paragraph. The key
// matches in any case, as git trailer keys do.
func workValues(paragraph []string) []string {
	var values []string
	for _, line := range paragraph {
		key, value, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(key, "Work") {
			values = append(values, value)
		}
	}
	return values
}

func scopeRequiredProblem(rules Rules) string {
	return "this commit touches no package, so it needs a repo scope; " + scopeChoices(rules)
}

func scopeChoices(rules Rules) string {
	if len(rules.Scopes) == 0 {
		return "the config lists no repo scopes; add one to \"scopes\" in " + config.ConfigFile
	}
	return "use one of: " + strings.Join(rules.Scopes, ", ")
}

// summarize names up to three files, so a long list does not flood the hook output.
func summarize(files []string) string {
	if len(files) <= 3 {
		return strings.Join(files, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(files[:3], ", "), len(files)-3)
}

func contains(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}
