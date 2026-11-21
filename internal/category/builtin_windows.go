package category

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func npmDefault() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), "npm-cache", "_cacache") }

func userTemp(now time.Time) {
	Register(Category{
		ID: "user-temp", Group: "system", Title: "User temp files",
		Description: "Temporary files apps left in %TEMP%, older than 24 hours.",
		Level:       Safe,
		Roots:       paths(os.TempDir()),
		Filter:      olderThan(day, now, regularOrDir),
	})
}

var (
	shell32     = windows.NewLazySystemDLL("shell32.dll")
	procQueryRB = shell32.NewProc("SHQueryRecycleBinW")
	procEmptyRB = shell32.NewProc("SHEmptyRecycleBinW")
)

type shQueryRBInfo struct {
	cbSize   uint32
	size     int64
	numItems int64
}

const sherbSilent = 0x1 | 0x2 | 0x4 // NOCONFIRMATION | NOPROGRESSUI | NOSOUND

func bin() {
	Register(Category{
		ID: "recycle-bin", Group: "system", Title: "Recycle Bin",
		Description: "Files you already deleted to the Recycle Bin, on all fixed drives.",
		Level:       Safe,
		Custom: &Custom{
			Method: "api:SHEmptyRecycleBinW",
			Measure: func() (int64, int, error) {
				info := shQueryRBInfo{cbSize: uint32(unsafe.Sizeof(shQueryRBInfo{}))}
				if hr, _, _ := procQueryRB.Call(0, uintptr(unsafe.Pointer(&info))); hr != 0 {
					return 0, 0, fmt.Errorf("SHQueryRecycleBinW: 0x%x", hr)
				}
				return info.size, int(info.numItems), nil
			},
			Clean: func() error {
				if hr, _, _ := procEmptyRB.Call(0, 0, sherbSilent); hr != 0 {
					return fmt.Errorf("SHEmptyRecycleBinW: 0x%x", hr)
				}
				return nil
			},
		},
	})
}
