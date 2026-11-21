//go:build !windows

package safety

import "os"

func platformNorm(p string) string { return p }

func isReparse(os.FileInfo) bool { return false }
