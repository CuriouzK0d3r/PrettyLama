// Package version carries the PrettyLama build version.
package version

// Version is stamped at build time:
//
//	go build -ldflags "-X github.com/CuriouzK0d3r/PrettyLama/version.Version=1.2.3" .
//
// Source builds default to "dev".
var Version = "dev"
