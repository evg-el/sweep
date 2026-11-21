// Package platform holds the OS-specific paths, denylists and system queries.
package platform

import (
	"os"
	"path/filepath"
)

// Drive is free space on one volume.
type Drive struct {
	Root       string `json:"root"`
	TotalBytes uint64 `json:"total_bytes"`
	FreeBytes  uint64 `json:"free_bytes"`
}

// Home is the user's home directory ("" if unknown, which makes every home-based root invalid).
func Home() string {
	h, _ := os.UserHomeDir()
	return h
}

func inHome(parts ...string) string {
	h := Home()
	if h == "" {
		return ""
	}
	return filepath.Join(append([]string{h}, parts...)...)
}
