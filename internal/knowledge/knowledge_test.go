package knowledge

import (
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestRulesAreComplete(t *testing.T) {
	if len(Rules) < 40 {
		t.Fatalf("spec requires at least 40 patterns, have %d", len(Rules))
	}
	for _, r := range Rules {
		if r.Pattern == "" || r.Title == "" || r.Explanation == "" || r.Action == "" {
			t.Errorf("incomplete rule %+v", r)
		}
		switch r.Kind {
		case Cache, System, UserData, App:
		default:
			t.Errorf("%s: bad kind %q", r.Pattern, r.Kind)
		}
	}
}

func TestMacMatching(t *testing.T) {
	list := compile("/Users/u", "darwin", env(nil))
	cases := []struct {
		path, title, category string
		inherited             bool
	}{
		{"/Users/u/Library/Caches/Google/Chrome", "Chrome cache", "chrome-cache", false},
		{"/Users/u/Library/Caches/Spotify", "App caches", "user-caches", true},
		{"/users/u/library/caches", "App caches", "user-caches", false}, // case-insensitive
		{"/Users/u/Library/Foo", "Library", "", true},
		{"/Users/u/code/app/node_modules", "npm dependencies", "node-modules", false},
		{"/Users/u/Movies/Trip", "Movies", "", true},
		{"/Users/u/Pictures/Photos Library.photoslibrary", "Photos library", "", false},
		{"/Users/u/.cache/uv/", "uv cache", "uv-cache", false}, // trailing slash
	}
	for _, c := range cases {
		m := match(list, c.path)
		if m.Title != c.title || m.CategoryID != c.category || m.Inherited != c.inherited {
			t.Errorf("%s: got %q/%q/%v", c.path, m.Title, m.CategoryID, m.Inherited)
		}
	}
	if m := match(list, "/opt/thing"); m.Kind != Unknown || m.CategoryID != "" {
		t.Errorf("unknown path got %+v", m)
	}
	if m := match(list, "/"); m.Kind != Unknown {
		t.Errorf("root got %+v", m)
	}
}

func TestWindowsMatching(t *testing.T) {
	list := compile(`C:\Users\u`, "windows", env(map[string]string{
		"LOCALAPPDATA": `C:\Users\u\AppData\Local`, "SystemRoot": `C:\Windows`, "SystemDrive": "C:",
	}))
	for path, title := range map[string]string{
		"C:/Windows/WinSxS":                        "Component store",
		"C:/Windows/System32":                      "Windows",
		"c:/users/u/appdata/local/temp":            "Temp files",
		"C:/Users/u/AppData/Local/Docker/wsl/data": "Docker Desktop disk",
		"C:/Users/someone":                         "User profiles",
	} {
		if m := match(list, path); m.Title != title {
			t.Errorf("%s: got %q want %q", path, m.Title, title)
		}
	}
	// %ProgramFiles% is unset here, so its rule is dropped rather than matching "".
	if m := match(list, "C:/Program Files"); m.Kind != Unknown {
		t.Errorf("unset variable matched: %+v", m)
	}
	if m := match(list, "D:/stuff"); m.Kind != Unknown {
		t.Errorf("drive root: %+v", m)
	}
}

func TestNoHome(t *testing.T) {
	if len(compile("", "darwin", env(nil))) >= len(compile("/Users/u", "darwin", env(nil))) {
		t.Fatal("home rules must be dropped without a home")
	}
	if Explain("/").Kind != Unknown {
		t.Fatal("Explain(/)")
	}
}
