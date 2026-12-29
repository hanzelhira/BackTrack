package intake

import (
	"strings"
	"testing"
)

func TestScrub(t *testing.T) {
	in := `jo@example.com called +1 415-555-0100 from 10.0.0.7, card 4111 1111 1111 1111,
Authorization: Bearer abcdef123456 password=hunter2 {"token": "s3cr3tvalue"}
At 2026-12-25 10:11:12 the total was $25.92 not $28.80 with SAVE10`
	got := Scrub(in)
	for _, leak := range []string{"jo@", "555-0100", "10.0.0.7", "4111", "abcdef", "hunter2", "s3cr3t"} {
		if strings.Contains(got, leak) {
			t.Errorf("leaked %q in %s", leak, got)
		}
	}
	for _, keep := range []string{"2026-12-25 10:11:12", "$25.92", "$28.80", "SAVE10"} {
		if !strings.Contains(got, keep) {
			t.Errorf("lost %q in %s", keep, got)
		}
	}
}

func TestIssueRefCannotCarryFlags(t *testing.T) {
	for _, bad := range []string{"--repo=x/y#1", "a/b", "a/b#1;ls", "-a/b#1"} {
		if _, err := FromGitHub(bad); err == nil || !strings.Contains(err.Error(), "use owner/repo") {
			t.Errorf("%q accepted: %v", bad, err)
		}
	}
}
