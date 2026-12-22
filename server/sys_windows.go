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

// privateFolderNote: Windows applies no Unix mode; the folder has the access its parent gives.
const privateFolderNote = "Windows gives it the access of the folder it is in: keep it where only you can open it"
