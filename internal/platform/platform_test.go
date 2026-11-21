package platform

import (
	"path/filepath"
	"testing"
)

func TestPlatform(t *testing.T) {
	deny, except := Deny()
	if len(deny) < 5 || len(except) == 0 {
		t.Fatalf("deny=%v except=%v", deny, except)
	}
	if d := Drives(); len(d) != 1 || d[0].TotalBytes == 0 || d[0].FreeBytes > d[0].TotalBytes {
		t.Fatalf("drives=%+v", d)
	}
	if !filepath.IsAbs(LogDir()) {
		t.Fatalf("log dir %q", LogDir())
	}
	_ = Elevated()
	if Home() == "" || inHome("x") == "" {
		t.Fatal("no home")
	}
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	if inHome("x") != "" {
		t.Fatal("inHome must be empty without a home")
	}
}
