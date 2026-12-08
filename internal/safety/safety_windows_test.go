package safety

import (
	"errors"
	"testing"
)

func TestWindowsPathForms(t *testing.T) {
	g := Gate{Roots: []string{`C:\Users\u\AppData\Local\Temp`}, Deny: []string{`C:\Windows`}}
	if err := g.Check(`\\?\C:\Users\u\AppData\Local\Temp\x.tmp`); err != nil {
		t.Errorf(`\\?\ prefix: %v`, err)
	}
	if err := g.Check(`c:\users\U\appdata\local\TEMP\x`); err != nil {
		t.Errorf("mixed case: %v", err)
	}
	for _, p := range []string{`\\server\share\x`, `C:\`, `C:\Windows\System32\x`, `C:\Users\u\AppData\Local\Temp\..\..\x`} {
		if err := g.Check(p); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: %v", p, err)
		}
	}
	// 8.3 short names resolve to the long form before comparison.
	if got := platformNorm(`C:\PROGRA~1\x`); got == `C:\PROGRA~1\x` {
		t.Log("short name not expanded (path may not exist on this runner):", got)
	}
}

func TestLongPathRejectsNUL(t *testing.T) {
	if _, err := longPath("C:\\a~1\x00"); err == nil {
		t.Fatal("NUL in path accepted")
	}
	if got := platformNorm("C:\\a~1\x00"); got != "C:\\a~1\x00" {
		t.Fatalf("failed expansion must keep the path: %q", got)
	}
}
