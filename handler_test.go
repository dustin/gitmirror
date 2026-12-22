package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withRoot points -dir at a fresh directory for one test. The root is a
// subdirectory of an otherwise empty temp directory, so assertUntouched
// can also catch writes that escape into the root's parent.
func withRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "root")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	oldPath, oldGit := *thePath, *git
	*thePath = root
	// runCommands skips commands that don't exist, so no handler test
	// can reach the network or run a real git.
	*git = filepath.Join(root, "no-such-git")
	t.Cleanup(func() { *thePath, *git = oldPath, oldGit })
	return root
}

func serve(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handleReq(rec, req)
	return rec
}

// assertUntouched checks that nothing was created in root or beside it.
func assertUntouched(t *testing.T, root string) {
	t.Helper()
	ents, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		t.Errorf("%v contains %q; want nothing", root, e.Name())
	}
	parent := filepath.Dir(root)
	ents, err = os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.Name() != filepath.Base(root) {
			t.Errorf("%v contains %q; want only the root", parent, e.Name())
		}
	}
}

func TestHandleReqRejectsTraversal(t *testing.T) {
	root := withRoot(t)
	for _, target := range []string{
		"/?name=../../etc&bg=false",
		"/?name=../../../etc&bg=false",
		"/?name=foo/../../../etc&bg=false",
		"/?bg=false",
		"/?name=/&bg=false",
		"/?name=//etc&bg=false",
		"/a//b?bg=false",
		"/x.git//?bg=false",
	} {
		rec := serve(httptest.NewRequest("GET", target, nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("GET %v = %d; want 400", target, rec.Code)
		}
	}
	assertUntouched(t, root)
}

func TestHandleReqRejectsEscapingCreate(t *testing.T) {
	root := withRoot(t)
	form := url.Values{"payload": {`{"repository": {"owner": "dustin", "name": "gitmirror"}}`}}
	req := httptest.NewRequest("POST", "/?name=../escaped.git&bg=false",
		strings.NewReader(form.Encode()))
	rec := serve(req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("POST = %d; want 400", rec.Code)
	}
	assertUntouched(t, root)
}

func TestHandleReqRejectsBadPayload(t *testing.T) {
	root := withRoot(t)
	form := url.Values{"payload": {`{"repository": {"owner": "-oops", "name": "x"}}`}}
	req := httptest.NewRequest("POST", "/x.git?bg=false",
		strings.NewReader(form.Encode()))
	rec := serve(req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("POST = %d; want 400", rec.Code)
	}
	assertUntouched(t, root)
}

func TestHandleReqMissingMirror(t *testing.T) {
	withRoot(t)
	rec := serve(httptest.NewRequest("GET", "/missing.git?bg=false", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET missing = %d; want 404", rec.Code)
	}
}

func TestHandleReqMethodNotAllowed(t *testing.T) {
	withRoot(t)
	rec := serve(httptest.NewRequest("PUT", "/x.git", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("PUT = %d; want 405", rec.Code)
	}
}

func TestGetMirrorPath(t *testing.T) {
	tests := []struct{ target, want string }{
		{"/gitmirror.git", "gitmirror.git"},
		{"/dustin/gitmirror.git", "dustin/gitmirror.git"},
		{"/gitmirror.git/", "gitmirror.git"},
		{"/dustin/gitmirror.git/", "dustin/gitmirror.git"},
		{"/?name=gitmirror.git", "gitmirror.git"},
		{"/?name=/gitmirror.git", "gitmirror.git"},
		{"/?name=gitmirror.git/", "gitmirror.git"},
		{"/?name=/dustin/gitmirror.git/", "dustin/gitmirror.git"},
		{"/ignored.git?name=dustin/gitmirror.git", "dustin/gitmirror.git"},
	}
	for _, test := range tests {
		p, err := getMirrorPath(httptest.NewRequest("GET", test.target, nil))
		if err != nil {
			t.Errorf("getMirrorPath(%v) = %v; want %q", test.target, err, test.want)
			continue
		}
		if p.String() != test.want {
			t.Errorf("getMirrorPath(%v) = %q; want %q", test.target, p, test.want)
		}
	}
}

// A trailing slash on a webhook URL must still find the mirror rather
// than being rejected as a bad path.
func TestHandleReqTrailingSlash(t *testing.T) {
	withRoot(t)
	for _, target := range []string{
		"/missing.git/?bg=false",
		"/?name=/missing.git/&bg=false",
	} {
		rec := serve(httptest.NewRequest("GET", target, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %v = %d; want 404", target, rec.Code)
		}
	}
}
