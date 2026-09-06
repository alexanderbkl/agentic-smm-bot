package image

import "testing"

func TestCalculateImageCostUSD(t *testing.T) {
	tests := []struct {
		name  string
		model string
		size  string
		want  float64
	}{
		{name: "dall-e-3 square", model: "dall-e-3", size: "1024x1024", want: 0.040},
		{name: "dall-e-3 portrait", model: "dall-e-3", size: "1024x1792", want: 0.080},
		{name: "dall-e-2 square", model: "dall-e-2", size: "1024x1024", want: 0.020},
		{name: "gpt-image-1 square", model: "gpt-image-1", size: "1024x1024", want: 0.042},
		{name: "gpt-image-1 portrait", model: "gpt-image-1", size: "1024x1536", want: 0.063},
		{name: "case insensitive", model: "DALL-E-3", size: "1024X1024", want: 0.040},
		{name: "unknown model falls back to default", model: "unknown-model", size: "1024x1024", want: defaultImageCostUSD},
		{name: "unknown size falls back to default", model: "dall-e-3", size: "999x999", want: defaultImageCostUSD},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := calculateImageCostUSD(tt.model, tt.size)
			if got == nil {
				t.Fatalf("calculateImageCostUSD(%q, %q) = nil, want %v", tt.model, tt.size, tt.want)
			}
			if *got != tt.want {
				t.Fatalf("calculateImageCostUSD(%q, %q) = %v, want %v", tt.model, tt.size, *got, tt.want)
			}
		})
	}
}
