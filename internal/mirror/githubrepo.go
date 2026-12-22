package mirror

import (
	"encoding/json"
	"fmt"
)

// GitHubRepo identifies the upstream GitHub repository named by a webhook
// payload. The only way to get one is ParseGitHubRepo, so its owner and name
// are always safe to put in a clone URL.
type GitHubRepo struct {
	owner, name string
	private     bool
}

// ParseGitHubRepo extracts the repository from a GitHub webhook payload.
//
// The owner may be a plain string or an object carrying "login" or
// "name", since both forms of payload exist in the wild.
func ParseGitHubRepo(payload []byte) (GitHubRepo, error) {
	var p struct {
		Repository struct {
			Owner   json.RawMessage
			Private bool
			Name    string
		}
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return GitHubRepo{}, fmt.Errorf("parsing payload: %w", err)
	}

	owner, err := parseOwner(p.Repository.Owner)
	if err != nil {
		return GitHubRepo{}, err
	}
	if err := checkGitHubComponent("owner", owner); err != nil {
		return GitHubRepo{}, err
	}
	if err := checkGitHubComponent("name", p.Repository.Name); err != nil {
		return GitHubRepo{}, err
	}
	return GitHubRepo{owner, p.Repository.Name, p.Repository.Private}, nil
}

func parseOwner(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", fmt.Errorf("payload has no repository owner")
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s, nil
	}
	var o struct {
		Login string
		Name  string
	}
	if err := json.Unmarshal(raw, &o); err != nil {
		return "", fmt.Errorf("parsing repository owner: %w", err)
	}
	if o.Login != "" {
		return o.Login, nil
	}
	return o.Name, nil
}

// checkGitHubComponent is deliberately stricter than a path component:
// the result is interpolated into a URL that git parses.
func checkGitHubComponent(what, s string) error {
	switch {
	case s == "":
		return fmt.Errorf("repository %s is empty", what)
	case s == "." || s == "..":
		return fmt.Errorf("repository %s %q is not allowed", what, s)
	case s[0] == '-':
		return fmt.Errorf("repository %s %q starts with '-'", what, s)
	}
	for i := 0; i < len(s); i++ {
		switch b := s[i]; {
		case 'a' <= b && b <= 'z', 'A' <= b && b <= 'Z', '0' <= b && b <= '9',
			b == '.', b == '_', b == '-':
		default:
			return fmt.Errorf("repository %s %q contains %q", what, s, b)
		}
	}
	return nil
}

// CloneURL returns the URL to clone r from. Private repositories use ssh;
// public ones use proto (e.g. "git" or "https").
func (r GitHubRepo) CloneURL(proto string) string {
	if r.private {
		return fmt.Sprintf("git@github.com:%s/%s.git", r.owner, r.name)
	}
	return fmt.Sprintf("%s://github.com/%s/%s.git", proto, r.owner, r.name)
}

// String returns "owner/name".
func (r GitHubRepo) String() string { return r.owner + "/" + r.name }
