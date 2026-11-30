// Package pattern joins and validates route paths
package pattern

import (
	"fmt"
	"path"
	"strings"
	"unicode"
)

// Join joins a group prefix and a relative path, cleaning the result while
// preserving a trailing slash on the relative path
func Join(base, relative string) string {
	if relative == "" {
		return base
	}
	final := path.Join(base, relative)
	if strings.HasSuffix(relative, "/") && !strings.HasSuffix(final, "/") {
		final += "/"
	}
	return final
}

// ValidatePath reports whether p is a usable route or group path. Paths must
// be empty or start with "/", and must not contain whitespace, control
// characters, '?', '#', or "." / ".." segments (which would let a route
// silently escape its group's prefix).
func ValidatePath(p string) error {
	if p != "" && p[0] != '/' {
		return fmt.Errorf("path %q must begin with '/'", p)
	}
	for _, r := range p {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == '?' || r == '#' {
			return fmt.Errorf("path %q contains invalid character %q", p, r)
		}
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "." || seg == ".." {
			return fmt.Errorf("path %q must not contain %q segments", p, seg)
		}
	}
	return nil
}

// ValidMethod reports whether m is a valid HTTP method token (RFC 9110)
func ValidMethod(m string) bool {
	if m == "" {
		return false
	}
	for i := 0; i < len(m); i++ {
		if !isTokenChar(m[i]) {
			return false
		}
	}
	return true
}

func isTokenChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0
}
