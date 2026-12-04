package telegram

import (
	"encoding/json"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// An empty keyboard must serialise as "no reply_markup", never as
// {"inline_keyboard":null}: Telegram answers that with
// 'Bad Request: field "inline_keyboard" must be of type Array', which silently
// dropped every media message sent without buttons (the non-final images of a
// draft card) and left the user with a draft they could not publish.
func TestInlineKeyboardMarkupIsNilWhenEmpty(t *testing.T) {
	cases := map[string][][]ports.InlineButton{
		"nil":        nil,
		"empty":      {},
		"empty rows": {{}, {}},
	}
	for name, rows := range cases {
		if got := inlineKeyboardMarkup(rows); got != nil {
			t.Errorf("%s: expected nil markup, got %+v", name, got)
		}
	}
}

func TestInlineKeyboardMarkupDropsEmptyRows(t *testing.T) {
	rows := [][]ports.InlineButton{
		{},
		{{Text: "Publish", CallbackData: "publish:1"}},
		{},
	}
	markup := inlineKeyboardMarkup(rows)
	if markup == nil {
		t.Fatal("expected a markup")
	}
	if len(markup.InlineKeyboard) != 1 {
		t.Fatalf("rows = %d, want 1 (empty rows dropped)", len(markup.InlineKeyboard))
	}
	if got := markup.InlineKeyboard[0][0].Text; got != "Publish" {
		t.Fatalf("button text = %q", got)
	}
}

// A real keyboard must marshal as an array, which is what Telegram accepts.
func TestInlineKeyboardMarkupSerialisesAsArray(t *testing.T) {
	markup := inlineKeyboardMarkup([][]ports.InlineButton{{
		{Text: "Publish", CallbackData: "publish:1"},
		{Text: "Docs", URL: "https://example.test"},
	}})
	if markup == nil {
		t.Fatal("expected a markup")
	}
	raw, err := json.Marshal(markup)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded struct {
		InlineKeyboard [][]struct {
			Text         string `json:"text"`
			CallbackData string `json:"callback_data"`
			URL          string `json:"url"`
		} `json:"inline_keyboard"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("inline_keyboard is not an array: %v (%s)", err, raw)
	}
	if len(decoded.InlineKeyboard) != 1 || len(decoded.InlineKeyboard[0]) != 2 {
		t.Fatalf("unexpected keyboard: %s", raw)
	}
	if decoded.InlineKeyboard[0][1].URL != "https://example.test" {
		t.Fatalf("url button lost: %s", raw)
	}
}
