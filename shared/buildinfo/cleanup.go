package buildinfo

import "os"

// Cleanup removes a file and drops the error.
func Cleanup() { os.Remove("x") }
