package publisher

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// MockPublisher is a ports.SocialPublisher adapter that doesn't call any
// external API: it just returns a fake media ID. It's useful for local
// development/testing when Meta credentials aren't configured.
type MockPublisher struct{}

// NewMockPublisher builds a MockPublisher.
func NewMockPublisher() *MockPublisher {
	return &MockPublisher{}
}

// PublishPost implements ports.SocialPublisher without making any network
// call, returning a random fake media ID prefixed with "mock_".
func (MockPublisher) PublishPost(ctx context.Context, client *domain.Client, opts ports.PublishOptions) (string, error) {
	id, err := randomHex(8)
	if err != nil {
		return "", fmt.Errorf("generate mock media id: %w", err)
	}
	return "mock_" + id, nil
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
