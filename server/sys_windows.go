package main

import (
	"errors"
	"os"
)

// privateDir: the Windows temp directory is already per user.
func privateDir(os.FileInfo) error { return nil }

func alive(int) bool { return false }

func terminate(int) error { return errors.New("not supported on Windows") }

// ignoreTerminalStops: Windows has no job-control stops.
func ignoreTerminalStops() {}

// terminalRefused: no read on Windows fails for belonging to another job.
func terminalRefused(error) bool { return false }
