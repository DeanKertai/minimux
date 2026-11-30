package pattern

import (
	"strings"
	"testing"
)

func TestJoin(t *testing.T) {
	tests := []struct{ base, rel, want string }{
		{"/", "", "/"},
		{"/api", "", "/api"},
		{"/", "/users", "/users"},
		{"/api", "/users", "/api/users"},
		{"/api", "/users/", "/api/users/"},
		{"/api/", "/users", "/api/users"},
		{"/", "/", "/"},
		{"/api", "/", "/api/"},
		{"/api", "//users", "/api/users"},
	}
	for _, tc := range tests {
		if got := Join(tc.base, tc.rel); got != tc.want {
			t.Errorf("Join(%q, %q) = %q, want %q", tc.base, tc.rel, got, tc.want)
		}
	}
}

func TestValidatePath(t *testing.T) {
	for _, p := range []string{"", "/", "/users", "/users/{id}", "/static/{rest...}", "/a.b/c..d", "/{$}"} {
		if err := ValidatePath(p); err != nil {
			t.Errorf("ValidatePath(%q) = %v, want nil", p, err)
		}
	}

	tests := []struct{ path, wantErr string }{
		{"users", "must begin with '/'"},
		{"/a b", "invalid character"},
		{"/a\tb", "invalid character"},
		{"/a\x00b", "invalid character"},
		{"/a\u00a0b", "invalid character"}, // non-ASCII space
		{"/a?b", "invalid character"},
		{"/a#b", "invalid character"},
		{"/..", "must not contain"},
		{"/a/../b", "must not contain"},
		{"/./a", "must not contain"},
	}
	for _, tc := range tests {
		err := ValidatePath(tc.path)
		if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("ValidatePath(%q) = %v, want error containing %q", tc.path, err, tc.wantErr)
		}
	}
}

func TestValidMethod(t *testing.T) {
	for _, m := range []string{"GET", "POST", "PROPFIND", "M-SEARCH", "x!#$%&'*+-.^_`|~9"} {
		if !ValidMethod(m) {
			t.Errorf("ValidMethod(%q) = false, want true", m)
		}
	}
	for _, m := range []string{"", "GE T", "GET\n", "GET/", "GÉT", "(GET)"} {
		if ValidMethod(m) {
			t.Errorf("ValidMethod(%q) = true, want false", m)
		}
	}
}
