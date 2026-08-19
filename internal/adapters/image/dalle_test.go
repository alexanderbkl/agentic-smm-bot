package image

import "testing"

func TestDetectImageMIMEType(t *testing.T) {
	tests := []struct {
		name     string
		data     []byte
		filename string
		want     string
	}{
		{name: "jpeg", data: []byte{0xFF, 0xD8, 0xFF, 0xE0}, filename: "photo.jpg", want: "image/jpeg"},
		{name: "png", data: []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}, filename: "photo.png", want: "image/png"},
		{name: "webp", data: []byte("RIFF\x00\x00\x00\x00WEBPVP8X"), filename: "photo.webp", want: "image/webp"},
		{name: "fallback by extension", data: []byte("not-a-real-image"), filename: "photo.jpeg", want: "image/jpeg"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectImageMIMEType(tt.data, tt.filename)
			if got != tt.want {
				t.Fatalf("detectImageMIMEType(%q, %q) = %q, want %q", tt.data, tt.filename, got, tt.want)
			}
		})
	}
}
