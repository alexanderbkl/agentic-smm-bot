package image

import (
	"net/http"
	"testing"
)

func TestExtractCostUSD(t *testing.T) {
	tests := []struct {
		name     string
		headers  http.Header
		expected *float64
	}{
		{
			name:     "extracts from x-openai-cost",
			headers:  http.Header{"X-Openai-Cost": []string{"0.02"}},
			expected: floatPtr(0.02),
		},
		{
			name:     "extracts from openai-cost-usd",
			headers:  http.Header{"Openai-Cost-Usd": []string{"0.03"}},
			expected: floatPtr(0.03),
		},
		{
			name:     "extracts from x-request-cost",
			headers:  http.Header{"X-Request-Cost": []string{"0.01"}},
			expected: floatPtr(0.01),
		},
		{
			name:     "extracts from x-usage-cost-usd",
			headers:  http.Header{"X-Usage-Cost-Usd": []string{"0.015"}},
			expected: floatPtr(0.015),
		},
		{
			name:     "extracts from x-fal-request-cost",
			headers:  http.Header{"X-Fal-Request-Cost": []string{"0.025"}},
			expected: floatPtr(0.025),
		},
		{
			name:     "returns nil when no headers present",
			headers:  http.Header{},
			expected: nil,
		},
		{
			name:     "returns nil when header value is empty",
			headers:  http.Header{"X-Openai-Cost": []string{""}},
			expected: nil,
		},
		{
			name:     "returns nil when header value is not a valid float",
			headers:  http.Header{"X-Openai-Cost": []string{"invalid"}},
			expected: nil,
		},
		{
			name:     "returns nil when header value is negative",
			headers:  http.Header{"X-Openai-Cost": []string{"-0.01"}},
			expected: nil,
		},
		{
			name:     "handles whitespace in header value",
			headers:  http.Header{"X-Openai-Cost": []string{"  0.02  "}},
			expected: floatPtr(0.02),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractCostUSD(tt.headers)
			if !floatPtrEqual(got, tt.expected) {
				t.Errorf("extractCostUSD() = %v, want %v", got, tt.expected)
			}
		})
	}
}

func floatPtr(f float64) *float64 {
	return &f
}

func floatPtrEqual(a, b *float64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	// Use approximate equality for floats
	return (*a-*b) < 0.0001 && (*a-*b) > -0.0001
}
