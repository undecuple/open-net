//go:build !windows

package host

// notWrittenYet: a rename is atomic for readers outside Windows, so every open error other than a missing file is real.
func notWrittenYet(error) bool { return false }
