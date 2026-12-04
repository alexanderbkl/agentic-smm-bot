package application

import (
	"context"
	"log"
	"regexp"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// A video built from a still can only move the camera. Every text-to-video
// style request ("a man trades, then throws the computer at the wall") was
// therefore rendered as a slow pan over the old photo, at full video price —
// the single most expensive way to lose a user's trust. When the prompt
// describes something that has to be *in* the frame, generate a new still from
// that prompt first and animate that instead.

// scenePromptASCII matches Latin action verbs. Go's \b is ASCII-only, so the
// Cyrillic and umlaut-initial forms live in a separate pattern without
// boundaries (their stems are distinctive enough on their own).
var scenePromptASCII = regexp.MustCompile(`(?i)\b(` +
	`throw|throws|throwing|smash|smashes|breaks|kick|kicks|punch|punches|` +
	`stands?\s+up|gets?\s+up|walks?|runs?|jumps?|dances?|dance|` +
	`takes?|grabs?|picks?\s+up|opens?|closes?|sits?\s+down|lies?\s+down|` +
	`appears?|enters?|leaves?|arrives?|eats?|drinks?|kisses?|hugs?|fights?|` +
	`tira|tirar|lanza|lanzar|golpea|golpear|rompe|romper|se\s+levanta|levantarse|` +
	`camina|caminar|corre|correr|salta|saltar|baila|bailar|entra|entrar|sale|salir|` +
	`coge|coger|agarra|abre|cerrar|aparece|aparecer|come|comer|bebe|beber|pelea|pelear|` +
	`wirft|zerbricht|steht\s+auf|laeuft|läuft|rennt|springt|tanzt|nimmt|schliesst|` +
	`schließt` +
	`)\b`)

// scenePromptUnicode covers Cyrillic verbs and forms starting with an umlaut,
// where an ASCII word boundary would never match.
var scenePromptUnicode = regexp.MustCompile(`(?i)(` +
	`бросает|кидает|кинуть|ломает|разбивает|встаёт|встает|идёт|идет|бежит|прыгает|` +
	`танцует|берёт|берет|открывает|закрывает|появляется|входит|выходит|ест|пьёт|пьет|` +
	`öffnet|erscheint|isst|trinkt` +
	`)`)

// videoPromptNeedsNewStill reports whether prompt asks for on-screen action or
// new subjects rather than camera movement.
func videoPromptNeedsNewStill(prompt string) bool {
	p := strings.ToLower(strings.TrimSpace(prompt))
	if p == "" {
		return false
	}
	if !scenePromptASCII.MatchString(p) && !scenePromptUnicode.MatchString(p) {
		return false
	}
	// "zoom in while the man walks away" still needs the man, so camera words
	// never veto a real action verb.
	return true
}

// prepareVideoSource returns the image URL the video provider should animate.
// When the prompt needs new content it generates that still first (billed as an
// image), stores it with the user's other images, and returns its public URL.
// Any failure falls back to the original still so the video still gets made.
func (u *BotUseCase) prepareVideoSource(ctx context.Context, chatID int64, userID, clientID int64,
	lang i18n.Language, prompt, imageURL string) string {
	if !videoPromptNeedsNewStill(prompt) {
		return imageURL
	}

	providers := u.availableImageProviders()
	if len(providers) == 0 {
		log.Printf("video scene: prompt needs a new still but no image provider is configured (chat %d)", chatID)
		return imageURL
	}
	provider := providers[0]
	estimate := estimateImageCostUSD(provider.Name())

	if ok, err := u.ensureCredit(ctx, chatID, lang, userID, estimate); err != nil || !ok {
		// ensureCredit already told the user; keep the original still so the
		// request does not die over the optional upgrade.
		return imageURL
	}
	if err := u.tg.SendMessage(chatID,
		i18n.T(lang, "video.scene_upgrade", formatCostUSD(estimate))); err != nil {
		return imageURL
	}

	asset, err := provider.GenerateImage(ctx, ports.ImageGenerationRequest{
		Prompt: prompt,
		Lang:   string(lang),
	})
	if err != nil {
		log.Printf("video scene: new still failed (chat %d, provider %s): %v", chatID, provider.Name(), err)
		_ = u.tg.SendMessage(chatID, i18n.T(lang, "video.scene_upgrade_failed"))
		return imageURL
	}

	absPath, err := u.imageStore.Save(asset.Data, asset.Extension)
	if err != nil {
		log.Printf("video scene: saving new still failed (chat %d): %v", chatID, err)
		return imageURL
	}

	record := &domain.GeneratedImage{
		ClientID:       clientID,
		UserID:         userID,
		VariationIndex: imageVariationIndexStandalone,
		Provider:       provider.Name(),
		Prompt:         prompt,
		FilePath:       absPath,
		CostUSD:        asset.CostUSD,
		Status:         domain.ImageStatusSaved,
	}
	if err := u.generatedImages.Create(ctx, record); err != nil {
		log.Printf("video scene: persisting new still failed (chat %d): %v", chatID, err)
		return imageURL
	}

	publicURL, err := u.resolvePublicImageURL(ctx, *record)
	if err != nil {
		log.Printf("video scene: publishing new still failed (chat %d): %v", chatID, err)
		return imageURL
	}

	// Show the still the video will actually animate: if it is wrong, the user
	// sees it now instead of after paying for the clip.
	_ = u.tg.SendPhotoWithInlineKeyboard(chatID, asset.Data, "scene.png",
		i18n.T(lang, "video.scene_upgrade_ready"), nil)
	return publicURL
}

// motionPromptForScene keeps the video prompt from fighting a still that was
// generated from it: the content is already in the frame, so the provider only
// needs gentle motion.
func motionPromptForScene() string {
	return "Subtle natural motion, gentle camera drift, no scene change"
}
