// Package intake loads a bug report and removes personal data before anything else sees it.
package intake

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// Report is already scrubbed. The original text is not kept.
type Report struct {
	Source    string `json:"source"`
	Text      string `json:"text"`
	Telemetry string `json:"telemetry,omitempty"`
}

var scrubbers = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[a-z0-9._~+/=-]{8,}`), "$1 [secret]"},
	{regexp.MustCompile(`\b(sk|pk|rk|ghp|gho|xox[abp])[-_][A-Za-z0-9_-]{10,}`), "[secret]"},
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`), "[secret]"},
	{regexp.MustCompile(`(?i)("?(?:password|passwd|secret|token|api[_-]?key|session[_-]?id|cookie)"?\s*[:=]\s*)("[^"]*"|[^\s,;&]+)`), "${1}[secret]"},
	{regexp.MustCompile(`(?i)[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}`), "[email]"},
	{regexp.MustCompile(`\b\d{4}[ -]\d{4}[ -]\d{4}[ -]\d{1,7}\b|\b\d{15,16}\b`), "[card]"},
	{regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`), "[ssn]"},
	{regexp.MustCompile(`(?:\+\d{1,3}[ .-]?)?\(?\b\d{3}\)?[ .-]\d{3}[ .-]\d{4}\b|\+\d{9,15}\b`), "[phone]"},
	{regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`), "[ip]"},
}

// Scrub is pattern matching: it catches structured data, not names or street addresses.
func Scrub(s string) string {
	for _, r := range scrubbers {
		s = r.re.ReplaceAllString(s, r.with)
	}
	return s
}

func FromFiles(report, telemetry string) (Report, error) {
	b, err := os.ReadFile(report)
	if err != nil {
		return Report{}, err
	}
	r := Report{Source: report, Text: Scrub(string(b))}
	if telemetry != "" {
		if b, err = os.ReadFile(telemetry); err != nil {
			return Report{}, err
		}
		r.Telemetry = Scrub(string(b))
	}
	return r, nil
}

var issueRef = regexp.MustCompile(`^([A-Za-z0-9][\w.-]*/[\w.-]+)#(\d+)$`)

// FromGitHub reads owner/repo#123 through the gh CLI, read-only.
func FromGitHub(ref string) (Report, error) {
	m := issueRef.FindStringSubmatch(ref)
	if m == nil {
		return Report{}, fmt.Errorf("issue %q: use owner/repo#123", ref)
	}
	out, err := exec.Command("gh", "issue", "view", m[2], "--repo", m[1], "--json", "title,body,comments,url").Output()
	if err != nil {
		return Report{}, fmt.Errorf("gh issue view: %w", err)
	}
	var i struct {
		Title, Body, URL string
		Comments         []struct{ Body string }
	}
	if err := json.Unmarshal(out, &i); err != nil {
		return Report{}, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n%s\n", i.Title, i.Body)
	for _, c := range i.Comments {
		fmt.Fprintf(&b, "\nComment:\n%s\n", c.Body)
	}
	return Report{Source: i.URL, Text: Scrub(b.String())}, nil
}
