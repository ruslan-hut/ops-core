package files

import "testing"

func TestZipEntryName(t *testing.T) {
	seen := map[string]bool{}
	tests := []struct {
		in, want string
	}{
		{"photo.png", "photo.png"},
		{"photo.png", "photo (2).png"},
		{"Photo.PNG", "Photo (3).PNG"},
		{"../etc/passwd", ".._etc_passwd"},
		{`a\b.txt`, "a_b.txt"},
		{"", "file"},
		{"..", "file (2)"},
		{".env", ".env"},
		{"звіт.pdf", "звіт.pdf"},
	}
	for _, tt := range tests {
		if got := zipEntryName(tt.in, seen); got != tt.want {
			t.Errorf("zipEntryName(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
