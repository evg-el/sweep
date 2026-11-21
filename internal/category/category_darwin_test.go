package category

import (
	"path/filepath"
	"testing"
)

func TestCacheOwnership(t *testing.T) {
	root := "/u/Library/Caches"
	if topName(root, filepath.Join(root, "Google", "Chrome", "x")) != "Google" {
		t.Error("topName")
	}
	for _, n := range []string{"Google", "com.apple.Safari", "Homebrew", "CloudKit"} {
		if !ownedCache(n) {
			t.Errorf("%s should be excluded from user-caches", n)
		}
	}
	if ownedCache("com.spotify.client") {
		t.Error("third-party cache excluded")
	}
}
