package category

import (
	"os"
	"path/filepath"
	"time"
)

func home(parts ...string) string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(append([]string{h}, parts...)...)
}

func npmDefault() string { return home(".npm", "_cacache") }

func userTemp(now time.Time) {
	Register(Category{
		ID: "user-temp", Group: "system", Title: "User temp files",
		Description: "Temporary files apps left in your private temp folder, older than 24 hours.",
		Level:       Safe,
		Roots:       paths(os.TempDir()),
		Filter:      olderThan(day, now, regularOrDir),
	})
}

func bin() {
	Register(Category{
		ID: "trash", Group: "system", Title: "Trash",
		Description: "Files you already moved to the Trash.",
		Level:       Safe,
		Roots:       paths(home(".Trash")),
	})
}
