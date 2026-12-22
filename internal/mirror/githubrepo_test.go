package mirror

import "testing"

func TestParseGitHubRepoOrgPushHook(t *testing.T) {
	s, err := ParseGitHubRepo([]byte(testOrgPushHook))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := s.String(), "rotorbench/data"; got != want {
		t.Errorf("String() = %q; want %q", got, want)
	}
	if got, want := s.CloneURL("git"), "git://github.com/rotorbench/data.git"; got != want {
		t.Errorf("CloneURL = %q; want %q", got, want)
	}
}

func TestParseGitHubRepo(t *testing.T) {
	tests := []struct {
		payload string
		want    string // CloneURL("https")
	}{
		{`{"repository": {"owner": "dustin", "name": "gitmirror"}}`,
			"https://github.com/dustin/gitmirror.git"},
		{`{"repository": {"owner": {"name": "dustin"}, "name": "gitmirror"}}`,
			"https://github.com/dustin/gitmirror.git"},
		{`{"repository": {"owner": {"login": "dustin", "name": "Dustin"}, "name": "gitmirror"}}`,
			"https://github.com/dustin/gitmirror.git"},
		{`{"repository": {"owner": "dustin", "name": "gitmirror", "private": true}}`,
			"git@github.com:dustin/gitmirror.git"},
		{`{"repository": {"owner": "dustin", "name": ".github"}}`,
			"https://github.com/dustin/.github.git"},
	}
	for _, test := range tests {
		s, err := ParseGitHubRepo([]byte(test.payload))
		if err != nil {
			t.Errorf("ParseGitHubRepo(%s) = %v", test.payload, err)
			continue
		}
		if got := s.CloneURL("https"); got != test.want {
			t.Errorf("ParseGitHubRepo(%s).CloneURL = %q; want %q", test.payload, got, test.want)
		}
	}
}

func TestParseGitHubRepoRejects(t *testing.T) {
	reject := []string{
		`not json`,
		`{}`,
		`{"repository": {"name": "gitmirror"}}`,
		`{"repository": {"owner": "dustin"}}`,
		`{"repository": {"owner": {}, "name": "gitmirror"}}`,
		`{"repository": {"owner": 42, "name": "gitmirror"}}`,
		`{"repository": {"owner": "..", "name": "x"}}`,
		`{"repository": {"owner": "dustin", "name": "../x"}}`,
		`{"repository": {"owner": "dustin", "name": "-oops"}}`,
		`{"repository": {"owner": "-oops", "name": "x"}}`,
		`{"repository": {"owner": "dustin", "name": "a/b"}}`,
		`{"repository": {"owner": "dustin", "name": "a b"}}`,
		`{"repository": {"owner": "evil@host", "name": "x"}}`,
		`{"repository": {"owner": "host:x", "name": "x"}}`,
	}
	for _, p := range reject {
		if s, err := ParseGitHubRepo([]byte(p)); err == nil {
			t.Errorf("ParseGitHubRepo(%s) = %q; want error", p, s)
		}
	}
}
