package postgres

import (
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/db/model"
)

func TestGeneratedImageRepositoryMapping(t *testing.T) {
	tests := []struct {
		name          string
		costUSD       *float64
		expectedCost  *float64
	}{
		{
			name:         "preserves non-nil cost",
			costUSD:      floatPtr(0.02),
			expectedCost: floatPtr(0.02),
		},
		{
			name:         "preserves nil cost",
			costUSD:      nil,
			expectedCost: nil,
		},
		{
			name:         "preserves zero cost",
			costUSD:      floatPtr(0.0),
			expectedCost: floatPtr(0.0),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Test domain to model mapping
			domainImage := &domain.GeneratedImage{
				ID:             1,
				ClientID:       100,
				UserID:         200,
				PostDraftID:    nil,
				VariationIndex: 0,
				Provider:       "dalle",
				Prompt:         "test prompt",
				FilePath:       "/path/to/image.png",
				CostUSD:        tt.costUSD,
				Status:         domain.ImageStatusCached,
			}

			// Map to database model (simulate what repository does)
			modelImage := &model.GeneratedImage{
				ClientID:       domainImage.ClientID,
				UserID:         domainImage.UserID,
				PostDraftID:    domainImage.PostDraftID,
				VariationIndex: int32(domainImage.VariationIndex),
				Provider:       domainImage.Provider,
				Prompt:         domainImage.Prompt,
				FilePath:       domainImage.FilePath,
				CostUSD:        domainImage.CostUSD,
				Status:         domainImage.Status,
			}

			// Verify cost is preserved in model
			if !floatPtrEqual(modelImage.CostUSD, tt.expectedCost) {
				t.Errorf("cost not preserved in model: got %v, want %v", modelImage.CostUSD, tt.expectedCost)
			}

			// Test model to domain mapping (simulate reading back from DB)
			retrievedDomain := toDomainGeneratedImage(modelImage)
			if !floatPtrEqual(retrievedDomain.CostUSD, tt.expectedCost) {
				t.Errorf("cost not preserved when mapping back to domain: got %v, want %v", retrievedDomain.CostUSD, tt.expectedCost)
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
	return (*a-*b) < 0.0001 && (*a-*b) > -0.0001
}
