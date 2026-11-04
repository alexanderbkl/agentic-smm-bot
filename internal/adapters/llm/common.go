package llm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

func buildUserPrompt(req ports.PostIdeasRequest) string {
	topic := strings.TrimSpace(req.UserTopic)
	if topic == "" {
		topic = "AI decides the topic."
	}
	imageLang := strings.TrimSpace(req.ImagePromptLang)
	if imageLang == "" {
		imageLang = req.Lang
	}
	return fmt.Sprintf("Language: %s\nImage prompt language: %s (write every image_prompt strictly in this language, not in English unless it is English)\nTopic: %s\n\n%s", req.Lang, imageLang, topic, ports.PostIdeasJSONContract)
}

// buildModifyUserPrompt renders the user-turn prompt for ModifyPostIdea:
// the original variation (already serialized to text by the caller) plus
// the user's free-text edit instructions and the single-variation JSON
// contract.
func buildModifyUserPrompt(originalText, userInstructions string) string {
	return fmt.Sprintf(
		"Original post variation:\n%s\n\nUser instructions: %s\n\n%s",
		strings.TrimSpace(originalText),
		strings.TrimSpace(userInstructions),
		ports.ModifyPostIdeaJSONContract,
	)
}

// parsePostVariationResponse decodes a single-variation JSON object (the
// shape ModifyPostIdea's callers ask the LLM to return), mirroring
// parsePostIdeasResponse's decode of the 3-variation shape.
func parsePostVariationResponse(raw string) (*ports.PostVariation, error) {
	// The client system prompt asks for 3 variations, so models sometimes
	// wrap the edited one in {"variations":[...]} or a bare array.
	var dto struct {
		variationDTO
		Variations []variationDTO `json:"variations"`
	}
	body := stripJSONFences(raw)
	if strings.HasPrefix(body, "[") {
		if err := json.Unmarshal([]byte(body), &dto.Variations); err != nil {
			return nil, fmt.Errorf("decode llm json response: %w", err)
		}
	} else if err := json.Unmarshal([]byte(body), &dto); err != nil {
		return nil, fmt.Errorf("decode llm json response: %w", err)
	}
	v := dto.variationDTO.toPort()
	if v.Caption == "" && v.CaptionLinkedIn == "" && v.ImagePrompt == "" && len(dto.Variations) > 0 {
		v = dto.Variations[0].toPort()
	}
	if v.Caption == "" && v.CaptionInstagram == "" && v.CaptionTikTok == "" && v.CaptionLinkedIn == "" {
		return nil, fmt.Errorf("llm returned an empty post variation")
	}
	return &v, nil
}

// variationDTO is the JSON shape of one post variation returned by the
// LLM, including the Omni-Channel Splitter platform captions.
type variationDTO struct {
	Caption          string   `json:"caption"`
	CaptionInstagram string   `json:"caption_instagram"`
	CaptionTikTok    string   `json:"caption_tiktok"`
	CaptionLinkedIn  string   `json:"caption_linkedin"`
	Hashtags         []string `json:"hashtags"`
	ImagePrompt      string   `json:"image_prompt"`
}

func (d variationDTO) toPort() ports.PostVariation {
	v := ports.PostVariation{
		Caption:          strings.TrimSpace(d.Caption),
		CaptionInstagram: strings.TrimSpace(d.CaptionInstagram),
		CaptionTikTok:    strings.TrimSpace(d.CaptionTikTok),
		CaptionLinkedIn:  strings.TrimSpace(d.CaptionLinkedIn),
		Hashtags:         d.Hashtags,
		ImagePrompt:      strings.TrimSpace(d.ImagePrompt),
	}
	// Keep the generic caption populated even if the model only filled
	// the platform-specific fields.
	if v.Caption == "" {
		v.Caption = v.CaptionInstagram
	}
	if v.Caption == "" {
		v.Caption = v.CaptionTikTok
	}
	return v
}

// stripJSONFences trims whitespace and tolerates a markdown code fence
// around a JSON payload, which some models emit despite instructions.
func stripJSONFences(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		s = strings.TrimPrefix(s, "```json")
		s = strings.TrimPrefix(s, "```JSON")
		s = strings.TrimPrefix(s, "```")
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	}
	return strings.TrimSpace(s)
}

func parsePostIdeasResponse(raw string) (*ports.PostIdeasResponse, error) {
	var dto struct {
		Variations []variationDTO `json:"variations"`
	}

	if err := json.Unmarshal([]byte(stripJSONFences(raw)), &dto); err != nil {
		return nil, fmt.Errorf("decode llm json response: %w", err)
	}
	if len(dto.Variations) != 3 {
		return nil, fmt.Errorf("expected exactly 3 variations, got %d", len(dto.Variations))
	}

	resp := &ports.PostIdeasResponse{}
	for i := 0; i < 3; i++ {
		resp.Variations[i] = dto.Variations[i].toPort()
	}
	return resp, nil
}

func buildMotionUserPrompt(imagePrompt, postContext string) string {
	return fmt.Sprintf("Image prompt:\n%s\n\nPost context:\n%s",
		strings.TrimSpace(imagePrompt), strings.TrimSpace(postContext))
}

// parseMotionPromptResponse decodes the {"motion_prompt","negative_prompt"}
// JSON object returned for GenerateMotionPrompt.
func parseMotionPromptResponse(raw string) (string, string, error) {
	var dto struct {
		Motion   string `json:"motion_prompt"`
		Negative string `json:"negative_prompt"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &dto); err != nil {
		return "", "", fmt.Errorf("decode llm motion prompt response: %w", err)
	}
	motion := strings.TrimSpace(dto.Motion)
	if motion == "" {
		return "", "", fmt.Errorf("llm returned an empty motion prompt")
	}
	return motion, strings.TrimSpace(dto.Negative), nil
}

// buildNewsjackSystemPrompt combines the client system prompt (brand +
// JSON contract) with the newsjacking directive.
func buildNewsjackSystemPrompt(systemPrompt string) string {
	return strings.TrimSpace(systemPrompt) + "\n\n" + ports.NewsjackSystemDirective
}

func buildNewsjackUserPrompt(trendInput, language string) string {
	return fmt.Sprintf(
		"Language: %s\nImage prompt language: %s\nTrending item:\n<<<\n%s\n>>>\n\n%s",
		language, language, strings.TrimSpace(trendInput), ports.PostIdeasJSONContract,
	)
}

// buildCritiqueSystemPrompt combines the roast persona with the client
// profile the persona is derived from.
func buildCritiqueSystemPrompt(clientProfile string) string {
	return ports.RoastSystemPrompt + "\n\nClient profile:\n" + strings.TrimSpace(clientProfile)
}

func buildCritiqueUserPrompt(draftText string, hasImage bool, language string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Write your feedback in this language: %s.\n", language)
	if hasImage {
		b.WriteString("The draft's image/visual is attached. Judge it too (composition, readability of any text, emotional pull, brand fit).\n")
	}
	if text := strings.TrimSpace(draftText); text != "" {
		fmt.Fprintf(&b, "Draft copy:\n<<<\n%s\n>>>\n", text)
	} else {
		b.WriteString("There is no copy, only the visual.\n")
	}
	return b.String()
}

// detectImageMIME returns a vision-API compatible MIME type for data,
// defaulting to image/jpeg (Telegram photos are always JPEG).
func detectImageMIME(data []byte) string {
	switch ct := http.DetectContentType(data); ct {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return ct
	default:
		return "image/jpeg"
	}
}
