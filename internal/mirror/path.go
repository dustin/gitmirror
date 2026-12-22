// Package mirror holds the types that request input is parsed into
// before it can touch the filesystem or a git command line.
package mirror

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Path is a relative path naming a directory under the mirror root.
//
// The only way to get a non-zero Path is ParsePath, so a Path always has
// at least one component, and no component is empty, ".", or "..". That
// is what makes In safe without any further check.
type Path struct{ s string }

// ParsePath parses a "/"-separated request path, such as
// "dustin/gitmirror.git", into a Path.
func ParsePath(s string) (Path, error) {
	for _, c := range strings.Split(s, "/") {
		if err := checkPathComponent(c); err != nil {
			return Path{}, fmt.Errorf("invalid mirror path %q: %w", s, err)
		}
	}
	return Path{s}, nil
}

func checkPathComponent(c string) error {
	switch c {
	case "":
		return fmt.Errorf("empty component")
	case ".", "..":
		return fmt.Errorf("component %q is not allowed", c)
	}
	for i := 0; i < len(c); i++ {
		if b := c[i]; b == '\\' || b < 0x20 || b == 0x7f {
			return fmt.Errorf("component %q contains byte %#x", c, b)
		}
	}
	return nil
}

// String returns the canonical "/"-separated form of p.
func (p Path) String() string { return p.s }

// In returns the location of p under root.
//
// It panics on the zero Path, which can only come from code that skipped
// ParsePath.
func (p Path) In(root string) string {
	if p.s == "" {
		panic("mirror: In called on zero Path")
	}
	return filepath.Join(root, filepath.FromSlash(p.s))
}
