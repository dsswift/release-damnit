package release

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	createPause = 0
	os.Exit(m.Run())
}

// A provider that fails for a moment, or fails after it made the release,
// must not end a run whose tags are already pushed.
func TestProviderRelease_OutlastsAFailingProvider(t *testing.T) {
	for name, answers := range map[string][]int{
		"fails twice":                    {500, 502, 201},
		"made it, and its answer failed": {500, 409},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(answers[calls])
				calls++
			}))
			defer server.Close()
			_, err := CreateGitLabReleases(gitLabResult(), &GitLabReleaseOptions{APIURL: server.URL, ProjectID: "1", Token: "token"})
			if err != nil || calls != len(answers) {
				t.Fatalf("err %v after %d calls, want none after %d", err, calls, len(answers))
			}
		})
	}
}
