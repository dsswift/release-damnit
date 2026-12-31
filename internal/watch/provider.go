package watch

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// output runs a provider's own command line, which holds the sign-in.
func output(dir, name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		said := ""
		if exit, ok := err.(*exec.ExitError); ok {
			said = strings.TrimSpace(string(exit.Stderr))
		}
		return nil, fmt.Errorf("%s %s: %v %s", name, args[0], err, said)
	}
	return out, nil
}

// GitHubRuns lists the repository's newest push runs through gh.
func GitHubRuns(dir string) ([]Run, error) {
	out, err := output(dir, "gh", "run", "list", "--event", "push", "--limit", "100",
		"--json", "databaseId,workflowName,headSha,status,conclusion,createdAt,url")
	if err != nil {
		return nil, err
	}
	return parseGitHub(out)
}

func parseGitHub(data []byte) ([]Run, error) {
	var rows []struct {
		DatabaseID   int64
		WorkflowName string
		HeadSha      string
		Status       string
		Conclusion   string
		CreatedAt    time.Time
		URL          string
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("read gh's runs: %w", err)
	}
	runs := make([]Run, len(rows))
	for i, r := range rows {
		state := Red
		switch {
		case r.Status != "completed":
			state = Going
		case r.Conclusion == "success" || r.Conclusion == "neutral":
			state = Green
		case r.Conclusion == "cancelled" || r.Conclusion == "skipped":
			state = Cancelled
		}
		runs[i] = Run{ID: strconv.FormatInt(r.DatabaseID, 10), Workflow: r.WorkflowName, SHA: r.HeadSha, URL: r.URL, State: state, Created: r.CreatedAt}
	}
	return runs, nil
}

// GitLabRuns lists the project's newest push pipelines through glab.
func GitLabRuns(dir string) ([]Run, error) {
	out, err := output(dir, "glab", "api", "projects/:fullpath/pipelines?source=push&per_page=100")
	if err != nil {
		return nil, err
	}
	return parseGitLab(out)
}

// parseGitLab reads pipelines. A branch's pipelines are one workflow and the
// tags' another: a tag's pipeline builds what the branch's versioned.
func parseGitLab(data []byte) ([]Run, error) {
	var rows []struct {
		ID        int64
		SHA       string
		Ref       string
		Status    string
		CreatedAt time.Time `json:"created_at"`
		WebURL    string    `json:"web_url"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("read glab's pipelines: %w", err)
	}
	runs := make([]Run, len(rows))
	for i, r := range rows {
		state := Going
		switch r.Status {
		case "success":
			state = Green
		case "failed":
			state = Red
		// A pipeline that waits for a click released nothing and moves no
		// further by itself.
		case "canceled", "skipped", "manual":
			state = Cancelled
		}
		workflow := "pipeline for " + r.Ref
		if semver.MatchString(r.Ref) {
			workflow = "tag pipeline"
		}
		runs[i] = Run{ID: strconv.FormatInt(r.ID, 10), Workflow: workflow, SHA: r.SHA, URL: r.WebURL, State: state, Created: r.CreatedAt}
	}
	return runs, nil
}
