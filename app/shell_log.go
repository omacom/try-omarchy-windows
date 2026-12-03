package main

import "os"

// suspendLogFile closes *log and returns a function that reopens it for
// appending. Windows refuses to rename a folder while a file inside it is
// open, and the session log lives in vm, which a snapshot restore moves
// aside. *stderr follows the log when it had been pointed at it.
func suspendLogFile(log, stderr **os.File, console *os.File) (resume func()) {
	file := *log
	if file == nil {
		return func() {}
	}
	path := file.Name()
	redirected := *stderr == file
	if redirected {
		*stderr = console
	}
	*log = nil
	file.Close()
	return func() {
		if *log != nil {
			return
		}
		reopened, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return
		}
		*log = reopened
		if redirected {
			*stderr = reopened
		}
	}
}
