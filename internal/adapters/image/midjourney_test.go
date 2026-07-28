package image

import "testing"

func TestExtensionForContentType(t *testing.T) {
	cases := map[string]string{
		"image/png":  ".png",
		"image/jpeg": ".jpg",
		"image/jpg":  ".jpg",
		"image/webp": ".webp",
		"":           ".png",
		"image/gif":  ".png",
	}

	for contentType, want := range cases {
		if got := extensionForContentType(contentType); got != want {
			t.Fatalf("extensionForContentType(%q) = %q, want %q", contentType, got, want)
		}
	}
}
