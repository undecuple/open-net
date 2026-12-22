package main

import (
	"errors"
	"syscall"
)

// errorSharingViolation is Windows' ERROR_SHARING_VIOLATION, which package syscall does not name.
const errorSharingViolation = syscall.Errno(32)

// addrFileNotYet: while the server's rename puts the address file in place, Windows refuses other opens of it with a
// sharing violation or access denied; the reader tries again, as the app does.
func addrFileNotYet(err error) bool {
	return errors.Is(err, errorSharingViolation) || errors.Is(err, syscall.ERROR_ACCESS_DENIED)
}
