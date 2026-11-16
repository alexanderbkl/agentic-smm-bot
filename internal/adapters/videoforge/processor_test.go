package videoforge

import (
	"strings"
	"testing"
)

func TestEnvDropsEmptyInheritedSettings(t *testing.T) {
	t.Setenv("WHISPER_EN_MODEL", "")
	t.Setenv("WHISPER_MULTI_MODEL", "")
	t.Setenv("WHISPER_MODELS_DIR", "/inherited/should/not/leak")
	t.Setenv("VIDEOFORGE_FONTS_DIR", "")

	p := New(Config{ModelsDir: "/models", FontsDir: ""})
	env := p.env()

	var whisperModels, whisperEN, whisperMulti, fonts int
	for _, entry := range env {
		switch {
		case strings.HasPrefix(entry, "WHISPER_MODELS_DIR="):
			whisperModels++
			if entry != "WHISPER_MODELS_DIR=/models" {
				t.Fatalf("unexpected models entry: %q", entry)
			}
		case strings.HasPrefix(entry, "WHISPER_EN_MODEL="):
			whisperEN++
		case strings.HasPrefix(entry, "WHISPER_MULTI_MODEL="):
			whisperMulti++
		case strings.HasPrefix(entry, "VIDEOFORGE_FONTS_DIR="):
			fonts++
		}
	}
	if whisperModels != 1 {
		t.Fatalf("expected one WHISPER_MODELS_DIR entry, got %d", whisperModels)
	}
	if whisperEN != 0 || whisperMulti != 0 || fonts != 0 {
		t.Fatalf("empty settings should be dropped, got en=%d multi=%d fonts=%d", whisperEN, whisperMulti, fonts)
	}
}

func TestEnvAppendsConfiguredPaths(t *testing.T) {
	t.Setenv("WHISPER_EN_MODEL", "inherited")
	p := New(Config{
		WhisperCLI: "/bin/whisper",
		ModelsDir:  "/models",
		ENModel:    "/models/en.bin",
		MultiModel: "/models/multi.bin",
		FontsDir:   "/fonts",
	})
	env := strings.Join(p.env(), "\n")
	for _, want := range []string{
		"WHISPER_CLI_PATH=/bin/whisper",
		"WHISPER_MODELS_DIR=/models",
		"WHISPER_EN_MODEL=/models/en.bin",
		"WHISPER_MULTI_MODEL=/models/multi.bin",
		"VIDEOFORGE_FONTS_DIR=/fonts",
	} {
		if !strings.Contains(env, want) {
			t.Fatalf("env missing %q", want)
		}
	}
	if strings.Contains(env, "WHISPER_EN_MODEL=inherited") {
		t.Fatal("inherited value should be replaced, not kept")
	}
}
