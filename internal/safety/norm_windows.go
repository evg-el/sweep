//go:build windows

package safety

import (
	"os"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// platformNorm strips the \\?\ prefix, expands 8.3 short names and turns network paths
// into "" so the caller refuses them as non-absolute.
func platformNorm(p string) string {
	p = strings.TrimPrefix(p, `\\?\`)
	if strings.HasPrefix(p, `\\`) {
		return ""
	}
	if strings.Contains(p, "~") {
		if long, err := longPath(p); err == nil {
			p = long
		}
	}
	return p
}

func longPath(p string) (string, error) {
	in, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return "", err
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetLongPathName(in, &buf[0], uint32(len(buf)))
	if err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf[:n]), nil
}

func isReparse(fi os.FileInfo) bool {
	d, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	return ok && d.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}
