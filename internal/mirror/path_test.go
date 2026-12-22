package mirror

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestParsePath(t *testing.T) {
	accept := []string{
		"gitmirror.git",
		"dustin/gitmirror.git",
		"dustin/go/gitmirror.git",
		"dustin/C++/x.git",
		"dustin/Common Lisp/x.git",
		"..git",
		"a/b/c/d",
		"-x",
	}
	for _, s := range accept {
		p, err := ParsePath(s)
		if err != nil {
			t.Errorf("ParsePath(%q) = %v; want success", s, err)
			continue
		}
		if p.String() != s {
			t.Errorf("ParsePath(%q).String() = %q", s, p.String())
		}
	}

	reject := []string{
		"",
		".",
		"..",
		"../../etc",
		"../../../etc/passwd",
		"foo/../../../etc",
		"foo/..",
		"./a",
		"/etc",
		"foo/",
		"a//b",
		`a\b`,
		`..\..\etc`,
		"a\tb",
		"a\x00b",
		"a\x7fb",
	}
	for _, s := range reject {
		if p, err := ParsePath(s); err == nil {
			t.Errorf("ParsePath(%q) = %q; want error", s, p)
		}
	}
}

func TestPathIn(t *testing.T) {
	p, err := ParsePath("a/b")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join("/tmp", "a", "b")
	if got := p.In("/tmp"); got != want {
		t.Errorf("In = %q; want %q", got, want)
	}
}

func TestZeroPathInPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("Path{}.In did not panic")
		}
	}()
	Path{}.In("/tmp")
}

func FuzzParsePath(f *testing.F) {
	for _, s := range []string{"a", "a/b", "..", "a/../b", "/x", "a//b", `a\b`, "C++/x y"} {
		f.Add(s)
	}
	root := filepath.FromSlash("/r")
	f.Fuzz(func(t *testing.T, s string) {
		p, err := ParsePath(s)
		if err != nil {
			return
		}
		if !filepath.IsLocal(filepath.FromSlash(p.String())) {
			t.Fatalf("ParsePath(%q) accepted a non-local path", s)
		}
		if in := p.In(root); !strings.HasPrefix(in, root+string(filepath.Separator)) {
			t.Fatalf("ParsePath(%q).In(%q) = %q escapes the root", s, root, in)
		}
	})
}
