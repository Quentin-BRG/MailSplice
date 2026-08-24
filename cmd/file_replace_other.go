//go:build !windows

package cmd

import "os"

func replaceFile(source, target string) error {
	return os.Rename(source, target)
}
