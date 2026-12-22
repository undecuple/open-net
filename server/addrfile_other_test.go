//go:build !windows

package main

// addrFileNotYet: a rename is atomic for readers outside Windows, so every open error other than a missing file is real.
func addrFileNotYet(error) bool { return false }
