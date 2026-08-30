package postgres

import (
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/model"
)

func TestGeneratedVideoRepositoryMapping(t *testing.T) {
	tests := []struct {
		name          string
		costUSD       *float64
		expectedCost  *float64
	}{
		{
			name:         "preserves non-nil cost",
			costUSD:      floatPtrVideo(0.025),
			expectedCost: floatPtrVideo(0.025),
		},
		{
			name:         "preserves nil cost",
			costUSD:      nil,
			expectedCost: nil,
		},
		{
			name:         "preserves zero cost",
			costUSD:      floatPtrVideo(0.0),
			expectedCost: floatPtrVideo(0.0),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Test domain to model mapping
			domainVideo := &domain.GeneratedVideo{
				ID:               1,
				ClientID:         100,
				UserID:           200,
				PostDraftID:      nil,
				GeneratedImageID: nil,
				VariationIndex:   0,
				Provider:         "wan25",
				Prompt:           "test motion prompt",
				FilePath:         "/path/to/video.mp4",
				CostUSD:          tt.costUSD,
				Status:           domain.VideoStatusCached,
			}

			// Map to database model (simulate what repository does)
			modelVideo := &model.GeneratedVideo{
				ClientID:         domainVideo.ClientID,
				UserID:           domainVideo.UserID,
				PostDraftID:      domainVideo.PostDraftID,
				GeneratedImageID: domainVideo.GeneratedImageID,
				VariationIndex:   int32(domainVideo.VariationIndex),
				Provider:         domainVideo.Provider,
				Prompt:           domainVideo.Prompt,
				FilePath:         domainVideo.FilePath,
				CostUSD:          domainVideo.CostUSD,
				Status:           domainVideo.Status,
			}

			// Verify cost is preserved in model
			if !floatPtrEqualVideo(modelVideo.CostUSD, tt.expectedCost) {
				t.Errorf("cost not preserved in model: got %v, want %v", modelVideo.CostUSD, tt.expectedCost)
			}

			// Test model to domain mapping (simulate reading back from DB)
			retrievedDomain := toDomainGeneratedVideo(modelVideo)
			if !floatPtrEqualVideo(retrievedDomain.CostUSD, tt.expectedCost) {
				t.Errorf("cost not preserved when mapping back to domain: got %v, want %v", retrievedDomain.CostUSD, tt.expectedCost)
			}
		})
	}
}

func floatPtrVideo(f float64) *float64 {
	return &f
}

func floatPtrEqualVideo(a, b *float64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return (*a-*b) < 0.0001 && (*a-*b) > -0.0001
}
