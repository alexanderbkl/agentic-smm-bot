package video

import "testing"

func TestChunkPlan(t *testing.T) {
	cases := []struct {
		name             string
		requestedSeconds int
		fallbackDuration string
		want             []int
	}{
		{name: "fallback when zero", requestedSeconds: 0, fallbackDuration: "5", want: []int{5}},
		{name: "fallback when negative", requestedSeconds: -1, fallbackDuration: "10", want: []int{10}},
		{name: "invalid fallback defaults to 5", requestedSeconds: 0, fallbackDuration: "not-a-number", want: []int{5}},
		{name: "single 5s chunk", requestedSeconds: 5, fallbackDuration: "5", want: []int{5}},
		{name: "single 10s chunk", requestedSeconds: 10, fallbackDuration: "5", want: []int{10}},
		{name: "15s splits into 10+5", requestedSeconds: 15, fallbackDuration: "5", want: []int{10, 5}},
		{name: "20s splits into 10+10", requestedSeconds: 20, fallbackDuration: "5", want: []int{10, 10}},
		{name: "25s splits into 10+10+5", requestedSeconds: 25, fallbackDuration: "5", want: []int{10, 10, 5}},
		{name: "30s splits into 10+10+10", requestedSeconds: 30, fallbackDuration: "5", want: []int{10, 10, 10}},
		{name: "clamps above max to 30s", requestedSeconds: 45, fallbackDuration: "5", want: []int{10, 10, 10}},
		{name: "clamps below min to 5s", requestedSeconds: 2, fallbackDuration: "5", want: []int{5}},
		{name: "rounds down to nearest 5s step", requestedSeconds: 22, fallbackDuration: "5", want: []int{10, 10}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := chunkPlan(tc.requestedSeconds, tc.fallbackDuration)
			if err != nil {
				t.Fatalf("chunkPlan(%d, %q) returned error: %v", tc.requestedSeconds, tc.fallbackDuration, err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("chunkPlan(%d, %q) = %v, want %v", tc.requestedSeconds, tc.fallbackDuration, got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("chunkPlan(%d, %q) = %v, want %v", tc.requestedSeconds, tc.fallbackDuration, got, tc.want)
				}
			}
		})
	}
}

func TestSplitByMaxChunk(t *testing.T) {
	cases := []struct {
		total, max int
		want       []int
	}{
		{5, 15, []int{5}},
		{15, 15, []int{15}},
		{20, 15, []int{15, 5}},
		{25, 15, []int{15, 10}},
		{30, 15, []int{15, 15}},
		{30, 0, []int{30}},
	}
	for _, tc := range cases {
		got := splitByMaxChunk(tc.total, tc.max)
		if len(got) != len(tc.want) {
			t.Fatalf("splitByMaxChunk(%d,%d) = %v, want %v", tc.total, tc.max, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("splitByMaxChunk(%d,%d) = %v, want %v", tc.total, tc.max, got, tc.want)
			}
		}
	}
}
