package main

// -http-addr-file: after the status listener binds, the server writes the
// address it bound (host:port) to this file, so a program that starts the
// server with -http 127.0.0.1:0 learns the port from the server itself
// instead of picking one beforehand. The open-net app's host helper uses it.
// The file is written whole or not at all (a temporary file in the same
// folder, synced, then renamed into place), mode 0600, and the server removes
// it when it stops. A folder that group or others can write is refused, since
// someone else could then put a file of their own in its place.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// checkAddrFileDir refuses a -http-addr-file whose folder is missing, is not a
// folder, or can be written by group or others (not checked on Windows, where
// the mode bits do not describe access). The error names the setting, never
// the path.
func checkAddrFileDir(name, path string) error {
	fi, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("%s: its folder cannot be used", name)
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s: its folder is not a folder", name)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%s: its folder can be written by group or others; use a folder only you can write (chmod 700)", name)
	}
	return nil
}

// writeAddrFile writes addr and a newline to path: a temporary file beside it
// (mode 0600), synced, then renamed over path, so a reader sees either no file
// or the whole address.
func writeAddrFile(name, path, addr string) error {
	if err := checkAddrFileDir(name, path); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".http-addr-*.tmp")
	if err != nil {
		return fmt.Errorf("%s: could not create the file", name)
	}
	tmp := f.Name()
	err = f.Chmod(0o600)
	if err != nil && runtime.GOOS == "windows" {
		err = nil // CreateTemp already made it private to this user; Windows has no mode bits to set
	}
	if err == nil {
		_, err = f.WriteString(addr + "\n")
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
		return fmt.Errorf("%s: could not write the file", name)
	}
	return nil
}

// removeAddrFile removes path at stop if it still holds addr, so a file put
// there by someone else since is left alone.
func removeAddrFile(path, addr string) {
	if path == "" {
		return
	}
	if b, err := os.ReadFile(path); err == nil && string(b) == addr+"\n" {
		os.Remove(path)
	}
}

var errAddrFileNeedsHTTP = errors.New("-http-addr-file needs -http")

// writeAddrFileIfSet writes the bound status address to path when
// -http-addr-file is set.
func writeAddrFileIfSet(path, addr string) error {
	if path == "" {
		return nil
	}
	return writeAddrFile("-http-addr-file", path, addr)
}
