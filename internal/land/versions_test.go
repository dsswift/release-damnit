package land

import (
	"strings"
	"testing"
)

const releaseConfig = `{
  "packages": {
    ".": {
      "component": "app",
      "extra-files": [{ "type": "json", "path": "plugin.json", "jsonpath": "$.version" }]
    }
  }
}
`

func manifest(version string) string { return `{ ".": "` + version + `" }` + "\n" }

func plugin(description, version string) string {
	return "{\n  \"name\": \"app\",\n  \"description\": \"" + description + "\",\n  \"version\": \"" + version + "\"\n}\n"
}

// releasedWorld is a world whose main carries a release config and a plugin
// manifest at 1.0.0, then a release to 1.1.0 that a has not seen.
func releasedWorld(t *testing.T) world {
	t.Helper()
	w := newWorld(t)
	write(t, w.b, "release-please-config.json", releaseConfig)
	write(t, w.b, "release-please-manifest.json", manifest("1.0.0"))
	commit(t, w.b, "plugin.json", plugin("old", "1.0.0"), "chore: add the release files")
	run(t, w.b, "push", "-q", "origin", "main")
	run(t, w.a, "pull", "-q", "origin", "main")
	write(t, w.b, "release-please-manifest.json", manifest("1.1.0"))
	commit(t, w.b, "plugin.json", plugin("old", "1.1.0"), "chore: release v1.1.0")
	run(t, w.b, "push", "-q", "origin", "main")
	return w
}

func TestLand_BranchKeepsTheReleasedVersionBesideItsChange(t *testing.T) {
	w := releasedWorld(t)
	run(t, w.a, "checkout", "-q", "-b", "feature")
	commit(t, w.a, "plugin.json", plugin("new", "1.0.0"), "feat: say what it is")

	out, err := land(t, w.a, Options{})
	if err != nil {
		t.Fatalf("land: %v\n%s", err, out)
	}
	if !strings.Contains(out, "changed only the version in plugin.json") {
		t.Errorf("no note of the settled version:\n%s", out)
	}
	if got := run(t, w.remote, "show", "main:plugin.json"); got+"\n" != plugin("new", "1.1.0") {
		t.Errorf("plugin.json on main =\n%s", got)
	}
	if msg := run(t, w.remote, "log", "-1", "--format=%B", "main"); strings.Contains(msg, "Conflicts") {
		t.Errorf("merge message keeps the conflict list:\n%s", msg)
	}
}

func TestLand_MainKeepsTheReleasedVersionBesideItsChange(t *testing.T) {
	w := releasedWorld(t)
	commit(t, w.a, "plugin.json", plugin("new", "1.0.0"), "feat: say what it is")

	out, err := land(t, w.a, Options{})
	if err != nil {
		t.Fatalf("land: %v\n%s", err, out)
	}
	if got := run(t, w.remote, "show", "main:plugin.json"); got+"\n" != plugin("new", "1.1.0") {
		t.Errorf("plugin.json on main =\n%s", got)
	}
}

func TestLand_AConflictBeyondTheVersionStillStops(t *testing.T) {
	w := releasedWorld(t)
	commit(t, w.b, "plugin.json", plugin("theirs", "1.1.0"), "feat: their words")
	run(t, w.b, "push", "-q", "origin", "main")
	run(t, w.a, "checkout", "-q", "-b", "feature")
	commit(t, w.a, "plugin.json", plugin("mine", "1.0.0"), "feat: my words")
	before := w.remoteMain(t)

	_, err := land(t, w.a, Options{})
	if err == nil || !strings.Contains(err.Error(), "does not merge cleanly") {
		t.Fatalf("err = %v", err)
	}
	if w.remoteMain(t) != before {
		t.Error("a conflicted merge was pushed")
	}
}
