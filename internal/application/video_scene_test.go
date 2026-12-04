package application

import (
	"context"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

func TestVideoPromptNeedsNewStill(t *testing.T) {
	scene := []string{
		"a man trades on the stock market, then stands up and throws the computer into the wall",
		"un hombre se levanta y tira el ordenador contra la pared",
		"una chica baila en la playa",
		"мужчина встаёт и бросает компьютер в стену",
		"ein Mann steht auf und wirft den Computer gegen die Wand",
	}
	for _, p := range scene {
		if !videoPromptNeedsNewStill(p) {
			t.Errorf("prompt %q should require a new still", p)
		}
	}

	motion := []string{
		"",
		"slow zoom in on the desk",
		"gentle camera pan from left to right",
		"acercamiento lento a la taza",
		"плавный зум на стол",
		"sanfter Kameraschwenk nach rechts",
	}
	for _, p := range motion {
		if videoPromptNeedsNewStill(p) {
			t.Errorf("prompt %q should stay a motion prompt", p)
		}
	}
}

// A camera-only prompt must not trigger a paid image generation.
func TestPrepareVideoSourceLeavesMotionPromptsAlone(t *testing.T) {
	uc, _, _, _, _, _, _ := newTestBotUseCase(t)
	uc.imageProviders = map[string]ports.ImageProvider{ports.ImageProviderDALLE: &fakeImageProvider{}}

	got := uc.prepareVideoSource(context.Background(), 1, 2, 3, i18n.Language("en"),
		"slow zoom in on the desk", "https://cdn.example/still.png")
	if got != "https://cdn.example/still.png" {
		t.Fatalf("motion prompt changed the source image: %q", got)
	}
}
