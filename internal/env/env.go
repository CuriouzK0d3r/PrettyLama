// Package env reads PrettyLama's own environment variables.
//
// Variables are named PRETTYLAMA_<NAME>. Early builds spelled the prefix
// PRETTYLLAMA_ (double L); that spelling is still honored as a fallback so
// existing shell profiles keep working.
package env

import (
	"os"
	"strings"
)

// Prefix is the canonical prefix for PrettyLama environment variables.
const Prefix = "PRETTYLAMA_"

// legacyPrefix is the original (misspelled) prefix, read as a fallback.
const legacyPrefix = "PRETTYLLAMA_"

// Get returns the trimmed value of PRETTYLAMA_<name>, falling back to the
// legacy PRETTYLLAMA_<name> when the canonical variable is unset or blank.
func Get(name string) string {
	if v := strings.TrimSpace(os.Getenv(Prefix + name)); v != "" {
		return v
	}
	return strings.TrimSpace(os.Getenv(legacyPrefix + name))
}

// Name returns the canonical variable name for name, for messages and docs.
func Name(name string) string { return Prefix + name }
