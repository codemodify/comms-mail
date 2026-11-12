//go:build race

package e2e

// The programs are built with the race detector when the test is.
func init() { buildFlags = []string{"-race"} }
