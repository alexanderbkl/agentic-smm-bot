package application

// video_studio_bot.go wires the Telegram side of the Video Studio: a main
// menu entry, a file-upload state, project browsing and, once processing
// finishes, delivery of the caption files and vertical shorts straight into
// the chat. The heavy pipeline runs in the web API's River worker, so this
// file only creates the project row, polls its status and sends results.

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

const (
	// cbVideoStudio prefixes every Video Studio callback ("vs:<action>:<arg>").
	cbVideoStudio = "vs"

	// videoStudioTelegramLimit is the Bot API's file download cap. Larger
	// uploads are refused with a link to the web studio, which streams files
	// straight to the API server instead of through Telegram.
	videoStudioTelegramLimit = 20 << 20

	// videoStudioMaxSendBytes keeps bot-uploaded videos under Telegram's 50
	// MB send limit, leaving headroom for metadata.
	videoStudioMaxSendBytes = 48 << 20

	// videoStudioWatchInterval is how often an upload is polled while
	// waiting for the web worker to finish.
	videoStudioWatchInterval = 20 * time.Second
	// videoStudioWatchTimeout bounds how long the bot keeps polling; after
	// that the user is pointed at the web studio instead of being left
	// without feedback.
	videoStudioWatchTimeout = 90 * time.Minute
)

var errVideoStudioNotConfigured = fmt.Errorf("video studio is not configured")

// videoUploadOptions reports whether the chat is expected to send a video
// and the shorts options picked on its settings keyboard.
func (u *BotUseCase) videoUploadOptions(chatID int64) (domain.VideoShortsOptions, bool) {
	value, ok := u.videoUploadAwaiting.Load(chatID)
	if !ok {
		return domain.VideoShortsOptions{}, false
	}
	opts, _ := value.(domain.VideoShortsOptions)
	return opts.Normalized(), true
}

// HandleVideoStudioButton opens the Video Studio menu. It is triggered by
// the "🎬 Video Studio" reply-keyboard button and the /video command.
func (u *BotUseCase) HandleVideoStudioButton(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	if u.video == nil {
		return u.tg.SendMessage(chatID, i18n.T(lang, "videostudio.not_configured"))
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "videostudio.menu"), u.videoStudioMenuRows(lang))
}

func (u *BotUseCase) videoStudioMenuRows(lang i18n.Language) [][]ports.InlineButton {
	rows := [][]ports.InlineButton{
		{{Text: i18n.T(lang, "videostudio.menu.upload"), CallbackData: cbVideoStudio + ":upload"}},
		{{Text: i18n.T(lang, "videostudio.menu.list"), CallbackData: cbVideoStudio + ":list"}},
	}
	if link := u.videoStudioWebLink(); link != "" {
		rows = append(rows, []ports.InlineButton{{Text: i18n.T(lang, "videostudio.menu.web"), URL: link}})
	}
	return rows
}

func (u *BotUseCase) videoStudioWebLink() string {
	if strings.TrimSpace(u.webUIBaseURL) == "" {
		return ""
	}
	return strings.TrimRight(u.webUIBaseURL, "/") + "/video-studio"
}

// handleVideoStudioCallback dispatches the inline keyboard actions. payload
// is cb.Data after the "vs:" prefix ("upload", "list", "view:12", ...).
func (u *BotUseCase) handleVideoStudioCallback(ctx context.Context, cb CallbackQuery, payload string) error {
	action, arg, _ := strings.Cut(payload, ":")
	if u.video == nil {
		return u.tg.SendMessage(cb.ChatID, i18n.T(i18n.Default, "videostudio.not_configured"))
	}
	switch action {
	case "menu":
		return u.HandleVideoStudioButton(ctx, cb.ChatID, cb.TelegramUser)
	case "upload":
		return u.beginVideoStudioUpload(ctx, cb.ChatID, cb.TelegramUser)
	case "len", "cnt":
		return u.updateVideoStudioUploadOptions(ctx, cb, action, arg)
	case "list":
		return u.sendVideoStudioProjects(ctx, cb.ChatID, cb.TelegramUser)
	case "view":
		return u.sendVideoStudioProject(ctx, cb.ChatID, cb.TelegramUser, arg)
	case "captions":
		return u.sendVideoStudioCaptions(ctx, cb.ChatID, cb.TelegramUser, arg)
	case "shorts":
		return u.sendVideoStudioShorts(ctx, cb.ChatID, cb.TelegramUser, arg)
	case "delete":
		return u.confirmVideoStudioDelete(ctx, cb.ChatID, cb.TelegramUser, arg)
	case "delete_confirm":
		return u.deleteVideoStudioProject(ctx, cb.ChatID, cb.TelegramUser, arg)
	default:
		return nil
	}
}

// HandleVideoStudioText consumes text while a Video Studio upload is
// pending, so "/cancel" aborts and other text nudges the user to send a file
// instead of falling through to the generic unrecognized-input reply.
func (u *BotUseCase) HandleVideoStudioText(ctx context.Context, chatID int64, tgUser TelegramUser, text string) (bool, error) {
	if _, ok := u.videoUploadAwaiting.Load(chatID); !ok {
		return false, nil
	}
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return true, fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	if strings.EqualFold(strings.TrimSpace(text), "/cancel") {
		u.videoUploadAwaiting.Delete(chatID)
		return true, u.tg.SendMessage(chatID, i18n.T(lang, "videostudio.cancel"))
	}
	opts, _ := u.videoUploadOptions(chatID)
	return true, u.tg.SendMessageWithInlineKeyboard(chatID, videoStudioUploadText(lang, opts), videoStudioOptionRows(lang, opts))
}

// beginVideoStudioUpload waits for a video and shows the shorts settings
// keyboard (length range and number of shorts, both automatic by default).
func (u *BotUseCase) beginVideoStudioUpload(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	opts := domain.VideoShortsOptions{Length: domain.ShortsLengthAuto}
	u.videoUploadAwaiting.Store(chatID, opts)
	return u.tg.SendMessageWithInlineKeyboard(chatID, videoStudioUploadText(lang, opts), videoStudioOptionRows(lang, opts))
}

// updateVideoStudioUploadOptions handles "vs:len:<preset>" and
// "vs:cnt:<n>" taps on the settings keyboard and redraws it in place.
func (u *BotUseCase) updateVideoStudioUploadOptions(ctx context.Context, cb CallbackQuery, action, arg string) error {
	user, _, err := u.getOrCreateUser(ctx, cb.TelegramUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	opts, _ := u.videoUploadOptions(cb.ChatID)
	switch action {
	case "len":
		opts.Length = arg
	case "cnt":
		count, err := strconv.Atoi(arg)
		if err != nil {
			return nil
		}
		opts.Count = count
	}
	opts, err = domain.NewVideoShortsOptions(opts.Length, opts.Count)
	if err != nil {
		return nil
	}
	// Tapping a setting (re)arms the upload, so an old settings message
	// still works after /cancel or a finished upload.
	u.videoUploadAwaiting.Store(cb.ChatID, opts)
	text, rows := videoStudioUploadText(lang, opts), videoStudioOptionRows(lang, opts)
	if cb.MessageID != 0 {
		err := u.tg.EditMessageWithInlineKeyboard(cb.ChatID, cb.MessageID, text, rows)
		if err == nil {
			return nil
		}
		log.Printf("video studio: edit settings message in chat %d: %v", cb.ChatID, err)
	}
	return u.tg.SendMessageWithInlineKeyboard(cb.ChatID, text, rows)
}

func videoStudioUploadText(lang i18n.Language, opts domain.VideoShortsOptions) string {
	return i18n.T(lang, "videostudio.upload_prompt") + "\n\n" +
		i18n.T(lang, "videostudio.settings", videoStudioLengthLabel(lang, opts.Length), videoStudioCountLabel(lang, opts.Count)) +
		"\n\n" + i18n.T(lang, "videostudio.settings_tip")
}

// videoStudioOptionRows builds the length and count keyboard; the current
// choice is marked with a check.
func videoStudioOptionRows(lang i18n.Language, opts domain.VideoShortsOptions) [][]ports.InlineButton {
	opts = opts.Normalized()
	mark := func(selected bool, label string) string {
		if selected {
			return "✅ " + label
		}
		return label
	}
	lengthButtons := make([]ports.InlineButton, 0, len(domain.ShortsLengths))
	for _, length := range domain.ShortsLengths {
		label := videoStudioLengthLabel(lang, length)
		if length == domain.ShortsLengthAuto {
			label = "⏱ " + label
		}
		lengthButtons = append(lengthButtons, ports.InlineButton{
			Text:         mark(opts.Length == length, label),
			CallbackData: cbVideoStudio + ":len:" + length,
		})
	}
	countButtons := make([]ports.InlineButton, 0, domain.MaxVideoShorts+1)
	for count := 0; count <= domain.MaxVideoShorts; count++ {
		label := videoStudioCountLabel(lang, count)
		if count == 0 {
			label = "✂️ " + label
		}
		countButtons = append(countButtons, ports.InlineButton{
			Text:         mark(opts.Count == count, label),
			CallbackData: fmt.Sprintf("%s:cnt:%d", cbVideoStudio, count),
		})
	}
	return [][]ports.InlineButton{lengthButtons[:3], lengthButtons[3:], countButtons}
}

func videoStudioLengthLabel(lang i18n.Language, length string) string {
	return i18n.T(lang, "videostudio.length."+domain.VideoShortsOptions{Length: length}.Normalized().Length)
}

func videoStudioCountLabel(lang i18n.Language, count int) string {
	if count <= 0 {
		return i18n.T(lang, "videostudio.count.auto")
	}
	return strconv.Itoa(count)
}

// HandleVideoStudioVideo handles an incoming Telegram video while an upload
// is pending. It returns handled=false when no upload is in progress so the
// normal wizard routing can take over.
func (u *BotUseCase) HandleVideoStudioVideo(ctx context.Context, chatID int64, tgUser TelegramUser, fileID, filename string, fileSize int64) (bool, error) {
	opts, ok := u.videoUploadOptions(chatID)
	if !ok {
		return false, nil
	}
	u.videoUploadAwaiting.Delete(chatID)

	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return true, fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	if u.video == nil {
		return true, u.tg.SendMessage(chatID, i18n.T(lang, "videostudio.not_configured"))
	}
	if fileSize > videoStudioTelegramLimit {
		return true, u.refuseLargeVideoStudioUpload(chatID, lang, humanMegabytes(fileSize))
	}

	data, err := u.tg.DownloadFile(fileID)
	if err != nil {
		log.Printf("video studio: download upload failed for chat %d: %v", chatID, err)
		return true, u.tg.SendMessage(chatID, i18n.T(lang, "videostudio.upload_failed"))
	}
	return true, u.createVideoStudioProject(ctx, chatID, user, lang, filename, opts, data)
}

// HandleVideoStudioDocument handles a video sent as a file attachment
// (Telegram does this for larger clips and when "send as file" is chosen).
func (u *BotUseCase) HandleVideoStudioDocument(ctx context.Context, chatID int64, tgUser TelegramUser, fileID, filename, mimeType string, fileSize int64) (bool, error) {
	opts, ok := u.videoUploadOptions(chatID)
	if !ok {
		return false, nil
	}
	if !looksLikeVideoDocument(filename, mimeType) {
		user, _, err := u.getOrCreateUser(ctx, tgUser)
		if err != nil {
			return true, fmt.Errorf("get or create user: %w", err)
		}
		return true, u.tg.SendMessage(chatID, i18n.T(i18n.Normalize(user.PreferredLanguage), "videostudio.invalid_file"))
	}
	u.videoUploadAwaiting.Delete(chatID)

	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return true, fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	if u.video == nil {
		return true, u.tg.SendMessage(chatID, i18n.T(lang, "videostudio.not_configured"))
	}
	if fileSize > videoStudioTelegramLimit {
		return true, u.refuseLargeVideoStudioUpload(chatID, lang, humanMegabytes(fileSize))
	}

	data, err := u.tg.DownloadFile(fileID)
	if err != nil {
		log.Printf("video studio: download document failed for chat %d: %v", chatID, err)
		return true, u.tg.SendMessage(chatID, i18n.T(lang, "videostudio.upload_failed"))
	}
	return true, u.createVideoStudioProject(ctx, chatID, user, lang, filename, opts, data)
}

func (u *BotUseCase) refuseLargeVideoStudioUpload(chatID int64, lang i18n.Language, size string) error {
	link := u.videoStudioWebLink()
	if link == "" {
		return u.tg.SendMessage(chatID, i18n.T(lang, "videostudio.upload_too_large_no_link", size))
	}
	return u.tg.SendMessageWithInlineKeyboard(
		chatID,
		i18n.T(lang, "videostudio.upload_too_large", size),
		[][]ports.InlineButton{{{Text: i18n.T(lang, "videostudio.menu.web"), URL: link}}},
	)
}

func (u *BotUseCase) createVideoStudioProject(ctx context.Context, chatID int64, user *domain.User, lang i18n.Language, filename string, opts domain.VideoShortsOptions, data []byte) error {
	if strings.TrimSpace(filename) == "" {
		filename = fmt.Sprintf("video-%d.mp4", time.Now().Unix())
	}
	project, err := u.video.CreateProject(ctx, user.ID, nil, filename, opts, bytes.NewReader(data))
	if err != nil {
		log.Printf("video studio: create project failed for user %d: %v", user.ID, err)
		return u.tg.SendMessage(chatID, i18n.T(lang, "videostudio.upload_failed"))
	}
	rows := [][]ports.InlineButton{
		{{Text: i18n.T(lang, "videostudio.view_project"), CallbackData: fmt.Sprintf("%s:view:%d", cbVideoStudio, project.ID)}},
	}
	if link := u.videoStudioWebLink(); link != "" {
		rows = append(rows, []ports.InlineButton{{Text: i18n.T(lang, "videostudio.open_web"), URL: link}})
	}
	if err := u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "videostudio.upload_received", project.Title)+u.videoStudioChargeLine(lang, *project), rows); err != nil {
		return err
	}
	go u.watchVideoProject(chatID, user.ID, project.ID, lang)
	return nil
}

// videoStudioChargeLine renders the "💳 charged" (or "↩️ refunded") line for
// a project, prefixed with a paragraph break, or "" when billing is off.
func (u *BotUseCase) videoStudioChargeLine(lang i18n.Language, project domain.VideoProject) string {
	if project.ChargedUSD <= 0 {
		return ""
	}
	amount := formatVideoChargeUSD(project.ChargedUSD)
	if project.RefundedAt != nil {
		return "\n\n" + i18n.T(lang, "videostudio.project_refunded", amount)
	}
	return "\n\n" + i18n.T(lang, "videostudio.project_charge", amount, formatVideoStudioDuration(project.DurationSeconds), formatVideoChargeUSD(videoStudioPricePerMinuteUSD))
}

func looksLikeVideoDocument(filename, mimeType string) bool {
	if strings.HasPrefix(strings.ToLower(mimeType), "video/") {
		return true
	}
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".mp4", ".mov", ".m4v", ".webm", ".mkv", ".avi", ".mpeg", ".mpg":
		return true
	default:
		return false
	}
}

func humanMegabytes(bytes int64) string {
	if bytes <= 0 {
		return "?"
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
}

func (u *BotUseCase) sendVideoStudioProjects(ctx context.Context, chatID int64, tgUser TelegramUser) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	if u.video == nil {
		return u.tg.SendMessage(chatID, i18n.T(lang, "videostudio.not_configured"))
	}
	projects, _, err := u.video.ListProjects(ctx, user.ID, nil, 10, 0)
	if err != nil {
		return fmt.Errorf("list video projects: %w", err)
	}
	if len(projects) == 0 {
		return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "videostudio.no_projects"), u.videoStudioMenuRows(lang))
	}
	rows := make([][]ports.InlineButton, 0, len(projects)+1)
	var chargedTotal float64
	for _, project := range projects {
		chargedTotal += project.ChargedUSD
		label := fmt.Sprintf("%s · %s", project.Title, videoStudioStatusLabel(lang, project))
		if project.ChargedUSD > 0 {
			// Price before status so a long title still truncates the
			// least useful part (the status is also on the detail screen).
			label = fmt.Sprintf("%s · %s · %s", project.Title, formatVideoChargeUSD(project.ChargedUSD), videoStudioStatusLabel(lang, project))
		}
		rows = append(rows, []ports.InlineButton{{
			Text:         truncateRunes(label, 64),
			CallbackData: fmt.Sprintf("%s:view:%d", cbVideoStudio, project.ID),
		}})
	}
	rows = append(rows, []ports.InlineButton{{Text: i18n.T(lang, "videostudio.menu.upload"), CallbackData: cbVideoStudio + ":upload"}})
	header := i18n.T(lang, "videostudio.projects_header")
	if chargedTotal > 0 {
		header += "\n\n" + i18n.T(lang, "videostudio.projects_total", formatVideoChargeUSD(chargedTotal))
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, header, rows)
}

func (u *BotUseCase) sendVideoStudioProject(ctx context.Context, chatID int64, tgUser TelegramUser, rawID string) error {
	project, lang, err := u.loadVideoStudioProject(ctx, tgUser, rawID)
	if err != nil {
		return u.replyVideoStudioError(chatID, err)
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, u.videoStudioProjectText(lang, *project), u.videoStudioProjectRows(lang, *project))
}

func (u *BotUseCase) videoStudioProjectText(lang i18n.Language, project domain.VideoProject) string {
	lines := []string{
		i18n.T(lang, "videostudio.project_header", project.Title),
		"",
		i18n.T(lang, "videostudio.project_status", videoStudioStatusLabel(lang, project)),
		i18n.T(lang, "videostudio.project_duration", formatVideoStudioDuration(project.DurationSeconds), strings.ToUpper(project.Language)),
		"",
		i18n.T(lang, "videostudio.project_counts", len(project.Captions), len(project.Shorts)),
		i18n.T(lang, "videostudio.project_shorts_options",
			videoStudioLengthLabel(lang, project.ShortsOptions.Length), videoStudioCountLabel(lang, project.ShortsOptions.Count)),
	}
	if project.Analysis.Summary != "" {
		lines = append(lines, "", project.Analysis.Summary)
	}
	if project.Status == domain.VideoProjectStatusFailed && project.ErrorMessage != "" {
		lines = append(lines, "", i18n.T(lang, "videostudio.project_error", truncateRunes(project.ErrorMessage, 300)))
	}
	if charge := strings.TrimPrefix(u.videoStudioChargeLine(lang, project), "\n\n"); charge != "" {
		lines = append(lines, "", charge)
	}
	return strings.Join(lines, "\n")
}

func (u *BotUseCase) videoStudioProjectRows(lang i18n.Language, project domain.VideoProject) [][]ports.InlineButton {
	var rows [][]ports.InlineButton
	if len(project.Captions) > 0 {
		rows = append(rows, []ports.InlineButton{{
			Text:         i18n.T(lang, "videostudio.project_captions", len(project.Captions)),
			CallbackData: fmt.Sprintf("%s:captions:%d", cbVideoStudio, project.ID),
		}})
	}
	if len(project.Shorts) > 0 {
		rows = append(rows, []ports.InlineButton{{
			Text:         i18n.T(lang, "videostudio.project_shorts", len(project.Shorts)),
			CallbackData: fmt.Sprintf("%s:shorts:%d", cbVideoStudio, project.ID),
		}})
	}
	if link := u.videoStudioWebLink(); link != "" {
		rows = append(rows, []ports.InlineButton{{Text: i18n.T(lang, "videostudio.open_web"), URL: link}})
	}
	rows = append(rows,
		[]ports.InlineButton{
			{Text: i18n.T(lang, "videostudio.refresh"), CallbackData: fmt.Sprintf("%s:view:%d", cbVideoStudio, project.ID)},
			{Text: i18n.T(lang, "videostudio.delete"), CallbackData: fmt.Sprintf("%s:delete:%d", cbVideoStudio, project.ID)},
		},
		[]ports.InlineButton{
			{Text: i18n.T(lang, "videostudio.back_to_list"), CallbackData: cbVideoStudio + ":list"},
		},
	)
	return rows
}

func (u *BotUseCase) loadVideoStudioProject(ctx context.Context, tgUser TelegramUser, rawID string) (*domain.VideoProject, i18n.Language, error) {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return nil, i18n.Default, fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	if u.video == nil {
		return nil, lang, errVideoStudioNotConfigured
	}
	id, err := strconv.ParseInt(strings.TrimSpace(rawID), 10, 64)
	if err != nil {
		return nil, lang, fmt.Errorf("invalid video project id %q", rawID)
	}
	project, err := u.video.GetProject(ctx, user.ID, id)
	if err != nil {
		return nil, lang, err
	}
	return project, lang, nil
}

func (u *BotUseCase) sendVideoStudioCaptions(ctx context.Context, chatID int64, tgUser TelegramUser, rawID string) error {
	project, lang, err := u.loadVideoStudioProject(ctx, tgUser, rawID)
	if err != nil {
		return u.replyVideoStudioError(chatID, err)
	}
	return u.deliverVideoStudioCaptions(chatID, lang, *project)
}

func (u *BotUseCase) deliverVideoStudioCaptions(chatID int64, lang i18n.Language, project domain.VideoProject) error {
	if len(project.Captions) == 0 {
		return u.tg.SendMessage(chatID, i18n.T(lang, "videostudio.no_captions"))
	}
	if err := u.tg.SendMessage(chatID, i18n.T(lang, "videostudio.captions_header", project.Title)); err != nil {
		return err
	}
	for _, code := range domain.CaptionLanguages {
		caption, ok := project.Captions[code]
		if !ok || caption.SRT == "" {
			continue
		}
		data, err := os.ReadFile(caption.SRT)
		if err != nil {
			log.Printf("video studio: read caption %s project %d: %v", code, project.ID, err)
			continue
		}
		name := fmt.Sprintf("captions-%d-%s.srt", project.ID, code)
		if err := u.tg.SendDocumentWithInlineKeyboard(chatID, data, name, i18n.T(lang, "videostudio.caption_document", domain.CaptionLanguageLabel(code)), [][]ports.InlineButton{}); err != nil {
			log.Printf("video studio: send caption %s project %d: %v", code, project.ID, err)
		}
	}
	if link := u.videoStudioWebLink(); link != "" {
		return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "videostudio.captions_more"), [][]ports.InlineButton{
			{{Text: i18n.T(lang, "videostudio.open_web"), URL: link}},
		})
	}
	return nil
}

func (u *BotUseCase) sendVideoStudioShorts(ctx context.Context, chatID int64, tgUser TelegramUser, rawID string) error {
	project, lang, err := u.loadVideoStudioProject(ctx, tgUser, rawID)
	if err != nil {
		return u.replyVideoStudioError(chatID, err)
	}
	return u.deliverVideoStudioShorts(chatID, lang, *project)
}

func (u *BotUseCase) deliverVideoStudioShorts(chatID int64, lang i18n.Language, project domain.VideoProject) error {
	if len(project.Shorts) == 0 {
		return u.tg.SendMessage(chatID, i18n.T(lang, "videostudio.no_shorts"))
	}
	if err := u.tg.SendMessage(chatID, i18n.T(lang, "videostudio.shorts_header", project.Title)); err != nil {
		return err
	}
	for _, short := range project.Shorts {
		if short.FilePath == "" {
			continue
		}
		data, err := os.ReadFile(short.FilePath)
		if err != nil {
			log.Printf("video studio: read short %d project %d: %v", short.Index+1, project.ID, err)
			continue
		}
		if len(data) > videoStudioMaxSendBytes {
			u.sendVideoStudioShortFallback(chatID, lang, short.Index+1)
			continue
		}
		caption := short.Title
		if short.Hook != "" {
			caption = strings.TrimSpace(caption + "\n\n" + short.Hook)
		}
		if caption == "" {
			caption = i18n.T(lang, "videostudio.untitled_short", short.Index+1)
		}
		name := fmt.Sprintf("short-%d-%d.mp4", project.ID, short.Index+1)
		if err := u.tg.SendVideoWithInlineKeyboard(chatID, data, name, caption, nil); err != nil {
			log.Printf("video studio: send short %d project %d: %v", short.Index+1, project.ID, err)
			u.sendVideoStudioShortFallback(chatID, lang, short.Index+1)
		}
	}
	return nil
}

func (u *BotUseCase) sendVideoStudioShortFallback(chatID int64, lang i18n.Language, number int) {
	text := i18n.T(lang, "videostudio.short_send_failed", number)
	if link := u.videoStudioWebLink(); link != "" {
		_ = u.tg.SendMessageWithInlineKeyboard(chatID, text, [][]ports.InlineButton{
			{{Text: i18n.T(lang, "videostudio.open_web"), URL: link}},
		})
		return
	}
	_ = u.tg.SendMessage(chatID, text)
}

func (u *BotUseCase) confirmVideoStudioDelete(ctx context.Context, chatID int64, tgUser TelegramUser, rawID string) error {
	project, lang, err := u.loadVideoStudioProject(ctx, tgUser, rawID)
	if err != nil {
		return u.replyVideoStudioError(chatID, err)
	}
	id := strconv.FormatInt(project.ID, 10)
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "videostudio.delete_confirm", project.Title), [][]ports.InlineButton{
		{{Text: i18n.T(lang, "videostudio.delete"), CallbackData: fmt.Sprintf("%s:delete_confirm:%s", cbVideoStudio, id)}},
		{{Text: i18n.T(lang, "videostudio.cancel_button"), CallbackData: fmt.Sprintf("%s:view:%s", cbVideoStudio, id)}},
	})
}

func (u *BotUseCase) deleteVideoStudioProject(ctx context.Context, chatID int64, tgUser TelegramUser, rawID string) error {
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)
	if u.video == nil {
		return u.tg.SendMessage(chatID, i18n.T(lang, "videostudio.not_configured"))
	}
	id, err := strconv.ParseInt(strings.TrimSpace(rawID), 10, 64)
	if err != nil {
		return u.replyVideoStudioError(chatID, err)
	}
	if err := u.video.DeleteProject(ctx, user.ID, id); err != nil {
		return u.replyVideoStudioError(chatID, err)
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "videostudio.deleted"), u.videoStudioMenuRows(lang))
}

func (u *BotUseCase) replyVideoStudioError(chatID int64, err error) error {
	log.Printf("video studio: callback error: %v", err)
	return u.tg.SendMessage(chatID, i18n.T(i18n.Default, "videostudio.project_not_found"))
}

// watchVideoProject polls the project until the web worker finishes, then
// delivers the caption files and shorts. It is started once per upload and
// bounded by videoStudioWatchTimeout so a stuck job never keeps a goroutine
// alive indefinitely.
func (u *BotUseCase) watchVideoProject(chatID, userID, projectID int64, lang i18n.Language) {
	if u.video == nil {
		return
	}
	if _, loaded := u.videoWatchers.LoadOrStore(projectID, struct{}{}); loaded {
		return
	}
	defer u.videoWatchers.Delete(projectID)

	deadline := time.Now().Add(videoStudioWatchTimeout)
	for time.Now().Before(deadline) {
		time.Sleep(videoStudioWatchInterval)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		project, err := u.video.GetProject(ctx, userID, projectID)
		cancel()
		if err != nil {
			continue
		}
		switch project.Status {
		case domain.VideoProjectStatusReady:
			u.notifyVideoStudioReady(chatID, lang, *project)
			return
		case domain.VideoProjectStatusFailed:
			_ = u.tg.SendMessage(chatID, i18n.T(lang, "videostudio.failed_notice", truncateRunes(project.ErrorMessage, 300))+u.videoStudioChargeLine(lang, *project))
			return
		}
	}
	text := i18n.T(lang, "videostudio.still_processing")
	if link := u.videoStudioWebLink(); link != "" {
		_ = u.tg.SendMessageWithInlineKeyboard(chatID, text, [][]ports.InlineButton{
			{{Text: i18n.T(lang, "videostudio.open_web"), URL: link}},
		})
		return
	}
	_ = u.tg.SendMessage(chatID, text)
}

func (u *BotUseCase) notifyVideoStudioReady(chatID int64, lang i18n.Language, project domain.VideoProject) {
	if err := u.tg.SendMessage(chatID, i18n.T(lang, "videostudio.done_notice", project.Title, len(project.Captions), len(project.Shorts))); err != nil {
		log.Printf("video studio: notify project %d: %v", project.ID, err)
	}
	if len(project.Shorts) > 0 {
		if err := u.deliverVideoStudioShorts(chatID, lang, project); err != nil {
			log.Printf("video studio: deliver shorts project %d: %v", project.ID, err)
		}
	}
	if len(project.Captions) > 0 {
		if err := u.deliverVideoStudioCaptions(chatID, lang, project); err != nil {
			log.Printf("video studio: deliver captions project %d: %v", project.ID, err)
		}
	}
	if link := u.videoStudioWebLink(); link != "" {
		_ = u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "videostudio.open_web_hint"), [][]ports.InlineButton{
			{{Text: i18n.T(lang, "videostudio.open_web"), URL: link}},
		})
	}
}

func videoStudioStatusLabel(lang i18n.Language, project domain.VideoProject) string {
	switch project.Status {
	case domain.VideoProjectStatusUploaded:
		return i18n.T(lang, "videostudio.status.uploaded")
	case domain.VideoProjectStatusQueued:
		return i18n.T(lang, "videostudio.status.queued")
	case domain.VideoProjectStatusProcessing:
		return i18n.T(lang, "videostudio.status.processing", videoStudioProgress(project))
	case domain.VideoProjectStatusReady:
		return i18n.T(lang, "videostudio.status.ready")
	case domain.VideoProjectStatusFailed:
		return i18n.T(lang, "videostudio.status.failed")
	default:
		return project.Status
	}
}

// videoStudioProgress mirrors the HTTP layer's coarse progress mapping so
// Telegram and web show the same number.
func videoStudioProgress(project domain.VideoProject) int {
	switch project.Status {
	case domain.VideoProjectStatusUploaded:
		return 5
	case domain.VideoProjectStatusQueued:
		return 10
	case domain.VideoProjectStatusProcessing:
		if len(project.Transcript.Segments) > 0 {
			if len(project.Shorts) > 0 {
				return 85
			}
			return 55
		}
		return 25
	case domain.VideoProjectStatusReady, domain.VideoProjectStatusFailed:
		return 100
	default:
		return 0
	}
}

func formatVideoStudioDuration(seconds float64) string {
	if seconds <= 0 {
		return "0:00"
	}
	total := int(seconds + 0.5)
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}
