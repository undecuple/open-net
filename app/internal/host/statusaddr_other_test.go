//go:build !windows

package host

// holdLocked: only Windows refuses opens of a file another process holds; fakeChild's locked mode exits elsewhere.
func holdLocked(string) bool { return false }
