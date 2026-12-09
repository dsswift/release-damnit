package commitcheck

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// VantageFile is the pointer file a repo keeps at its root to name where its
// program is written down. Only its work and roadmap kinds matter here.
const VantageFile = "vantage.yaml"

// Tracking is a repo's per-commit work tracking. When Kind is set, every
// commit names the item it is part of in a "Work:" trailer: an item of Kind,
// or of Roadmap when the repo names one. When either is set, a commit that
// names one of their items says which lines of its Done when it meets.
//
// Each is a kind's key code (APPW), or a kind's address in a Vantage hub
// (shop/work, or its list shop/work/work). A space there keys all its work
// with one code, which its owner may rename, so an address says nothing of
// the code: where either names an address, any key counts, and the hub
// says which are the space's items.
type Tracking struct {
	Kind    string
	Roadmap string
}

// On reports whether the repo tracks work per commit.
func (t Tracking) On() bool { return t.Kind != "" }

// Named reports whether the repo names any item kind, work or roadmap.
func (t Tracking) Named() bool { return t.Kind != "" || t.Roadmap != "" }

// kinds are the item kinds a Work trailer may name, as vantage.yaml names them.
func (t Tracking) kinds() []string {
	var kinds []string
	if t.Kind != "" {
		kinds = append(kinds, t.Kind)
	}
	if t.Roadmap != "" && t.Roadmap != t.Kind {
		kinds = append(kinds, t.Roadmap)
	}
	return kinds
}

// addressed reports whether vantage.yaml names a kind by its address.
func (t Tracking) addressed() bool {
	return strings.Contains(t.Kind, "/") || strings.Contains(t.Roadmap, "/")
}

// counts reports whether a key's code names one of the repo's items: any
// code as Vantage writes one, upper case, where vantage.yaml names an address.
func (t Tracking) counts(code string) bool {
	if t.addressed() {
		return codePattern.MatchString(code)
	}
	return contains(t.kinds(), code)
}

// Trailer returns the paragraph that names items in a commit message,
// starting with the blank line that sets it apart. Each item must be a key
// like KIND-15, and one of the repo's kinds when it names any. meets is the
// "Meets:" line's lines (KIND-15#2) or "none"; the repo's rule needs it when
// it names a kind.
func (t Tracking) Trailer(items, meets []string) (string, error) {
	if len(items) == 0 {
		return "", errors.New("no work items given")
	}
	for _, item := range items {
		if p := t.itemProblem(item); p != "" {
			return "", errors.New(p)
		}
	}
	trailer := "\n\nWork: " + strings.Join(items, ", ")
	if len(meets) == 0 {
		if t.Named() {
			return "", fmt.Errorf("say which lines of its Done when the work meets: --meets %s#1, or --meets none", items[0])
		}
		return trailer, nil
	}
	if p := meetsProblems(meets, items); len(p) > 0 {
		return "", errors.New(p[0])
	}
	return trailer + "\nMeets: " + strings.Join(meets, ", "), nil
}

var (
	kindPattern    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)
	addressPattern = regexp.MustCompile(`^(?:~|[a-z0-9][a-z0-9-]*)/(?:work/)?[a-z0-9][a-z0-9-]*$`)
	codePattern    = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,11}$`)
)

// ReadTracking reads the work tracking from root's vantage.yaml. A repo with
// no such file, or one that names no work kind, does not track work.
func ReadTracking(root string) (Tracking, error) {
	f, err := os.Open(filepath.Join(root, VantageFile))
	if errors.Is(err, os.ErrNotExist) {
		return Tracking{}, nil
	}
	if err != nil {
		return Tracking{}, err
	}
	defer f.Close()

	var t Tracking
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		key, value, ok := topLevel(scanner.Text())
		if !ok || (key != "work" && key != "roadmap") || value == "" {
			continue
		}
		if !kindPattern.MatchString(value) && !addressPattern.MatchString(value) {
			return Tracking{}, fmt.Errorf("%s: %s %q must be a kind key, letters then letters or digits, or a kind's address, space/kind", VantageFile, key, value)
		}
		if key == "work" {
			t.Kind = value
		} else {
			t.Roadmap = value
		}
	}
	if err := scanner.Err(); err != nil {
		return Tracking{}, fmt.Errorf("read %s: %w", VantageFile, err)
	}
	if !t.Named() {
		return Tracking{}, nil
	}
	return t, nil
}

// topLevel splits a top-level "key: value" line, dropping a trailing
// comment and quotes around the value. Indented lines, comments, and lines
// that are not a key and a value report false.
func topLevel(line string) (key, value string, ok bool) {
	if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
		return "", "", false
	}
	key, value, ok = strings.Cut(line, ":")
	if !ok {
		return "", "", false
	}
	if i := strings.Index(value, " #"); i >= 0 {
		value = value[:i]
	}
	value = strings.TrimSpace(value)
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
		value = value[1 : len(value)-1]
	}
	return strings.TrimSpace(key), value, true
}
