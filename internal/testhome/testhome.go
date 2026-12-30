// Package testhome isolates tests from the real user home directory.
package testhome

import "testing"

// Set points the home directory at dir for the rest of the test. It sets
// both HOME (read by os.UserHomeDir on Unix) and USERPROFILE (read on
// Windows): setting only HOME left Windows tests sharing the real profile,
// so config, history and keys leaked between them.
func Set(t testing.TB, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}
