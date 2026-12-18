//go:build !windows

package app

import "os"

func openCoverFile(path string) (*os.File, error) { return os.Open(path) }
func coverFileID(file *os.File) string            { return "" }
