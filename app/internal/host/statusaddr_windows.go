package host

import (
	"errors"

	"golang.org/x/sys/windows"
)

// notWrittenYet reports an open error that means the server is still putting the status address file in place: while
// a rename replaces or creates the file, Windows refuses other opens of it with a sharing violation or access denied.
func notWrittenYet(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)
}
