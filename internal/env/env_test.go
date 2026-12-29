package env

import "testing"

func TestGetPrefersCanonicalName(t *testing.T) {
	t.Setenv("PRETTYLAMA_FOO", " new ")
	t.Setenv("PRETTYLLAMA_FOO", "old")
	if got := Get("FOO"); got != "new" {
		t.Fatalf("Get = %q, want %q", got, "new")
	}
}

func TestGetFallsBackToLegacyName(t *testing.T) {
	t.Setenv("PRETTYLAMA_FOO", "")
	t.Setenv("PRETTYLLAMA_FOO", "old")
	if got := Get("FOO"); got != "old" {
		t.Fatalf("Get = %q, want %q", got, "old")
	}
}

func TestGetUnset(t *testing.T) {
	t.Setenv("PRETTYLAMA_FOO", "")
	t.Setenv("PRETTYLLAMA_FOO", "")
	if got := Get("FOO"); got != "" {
		t.Fatalf("Get = %q, want empty", got)
	}
}
