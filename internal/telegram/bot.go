package telegram

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/sirupsen/logrus"

	"github.com/remnawave/limiter/internal/i18n"
	"github.com/remnawave/limiter/internal/version"
)

const (
	sendTimeout = 60 * time.Second

	updateTimeout          = 90 * time.Second
	answerTimeout          = 10 * time.Second
	linkedBanLookupTimeout = 5 * time.Second

	pollTimeout = 31 * time.Second
	httpTimeout = pollTimeout + 15*time.Second

	callbackAnswerMaxLen = 200

	usernameRetryInterval = time.Minute
)

const ActionTrafficRestore = "traffic_restore"

type Action struct {
	Name    string
	UserID  int64
	Minutes int
}

type ActionHandler func(ctx context.Context, a Action) (restoreGroupID int64, err error)

var ErrStaleAction error = staleActionError{}

type staleActionError struct{}

func (staleActionError) Error() string { return i18n.T("error.telegram.stale_action") }

func actionData(action string, userID int64) string {
	return fmt.Sprintf("%s:%d", action, userID)
}

func timedActionData(action string, userID int64, minutes int) string {
	return fmt.Sprintf("%s:%d:%d", action, userID, minutes)
}

func parseActionData(data string) (Action, bool) {
	parts := strings.Split(data, ":")
	if len(parts) < 2 || len(parts) > 3 || parts[0] == "" {
		return Action{}, false
	}
	userID, err := strconv.ParseInt(parts[1], 10, 64)
	linked := parts[0] == "enable_linked"
	if err != nil || userID == 0 || (userID < 0) != linked {
		return Action{}, false
	}
	a := Action{Name: parts[0], UserID: userID}
	if len(parts) == 3 {
		minutes, err := strconv.Atoi(parts[2])
		if err != nil || minutes <= 0 {
			return Action{}, false
		}
		a.Minutes = minutes
	}
	return a, true
}

type StatsHandler func(ctx context.Context) (string, error)

func buildHTTPClient(proxyURL string) (*http.Client, error) {
	var proxy func(*http.Request) (*url.URL, error)
	if proxyURL != "" {
		u, err := url.Parse(proxyURL)
		if err != nil {
			var ue *url.Error
			if errors.As(err, &ue) {
				err = ue.Err
			}
			return nil, fmt.Errorf(i18n.T("error.telegram.proxy_parse"), maskProxyURL(proxyURL), err)
		}
		proxy = http.ProxyURL(u)
	}
	transport := &http.Transport{
		Proxy: proxy,
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	return &http.Client{Transport: transport, Timeout: httpTimeout}, nil
}

func maskProxyURL(proxyURL string) string {
	u, err := url.Parse(proxyURL)
	if err != nil {
		return reProxyUserinfo.ReplaceAllString(proxyURL, "//***@")
	}
	return u.Redacted()
}

var reProxyUserinfo = regexp.MustCompile(`//[^/@]*@`)

var reTokenSecret = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func truncateAnswer(s string) string {
	runes := []rune(s)
	if len(runes) <= callbackAnswerMaxLen {
		return s
	}
	return string(runes[:callbackAnswerMaxLen-1]) + "…"
}

type Bot struct {
	api                 *tgbot.Bot
	chatID              int64
	threadID            int64
	adminIDs            map[int64]bool
	logger              *logrus.Logger
	onAction            ActionHandler
	onStats             StatsHandler
	linkedSubscriptions func(context.Context, int64) ([]string, error)

	sendMu sync.Mutex

	settings SettingsProvider
	location *time.Location

	pendingMu sync.Mutex
	pending   map[int64]pendingInput

	pollLog *botLogger

	meMu          sync.Mutex
	username      string
	usernameAsked time.Time
}

func NewBot(token string, chatID, threadID int64, adminIDs []int64, proxyURL string, logger *logrus.Logger) (*Bot, error) {
	return newBot(token, chatID, threadID, adminIDs, proxyURL, logger)
}

func newBot(token string, chatID, threadID int64, adminIDs []int64, proxyURL string, logger *logrus.Logger, extra ...tgbot.Option) (*Bot, error) {
	if !validToken(token) {
		return nil, errors.New(i18n.T("error.telegram.bad_token"))
	}

	client, err := buildHTTPClient(proxyURL)
	if err != nil {
		return nil, fmt.Errorf("TELEGRAM_PROXY: %w", err)
	}
	if proxyURL != "" {
		logger.WithField("proxy", maskProxyURL(proxyURL)).Info(i18n.T("log.telegram_proxy"))
	}

	admins := make(map[int64]bool, len(adminIDs))
	for _, id := range adminIDs {
		admins[id] = true
	}

	b := &Bot{
		chatID:   chatID,
		threadID: threadID,
		adminIDs: admins,
		logger:   logger,
		pending:  make(map[int64]pendingInput),
	}

	bl := newBotLogger(logger, token)
	b.pollLog = bl
	opts := []tgbot.Option{
		tgbot.WithSkipGetMe(),
		tgbot.WithHTTPClient(pollTimeout, &retryClient{
			client:      client,
			maxAttempts: 4,
			startDelay:  time.Second,
			maxDelay:    20 * time.Second,
		}),
		tgbot.WithErrorsHandler(bl.report),
		tgbot.WithDefaultHandler(b.handleUpdate),
		tgbot.WithNotAsyncHandlers(),
		tgbot.WithAllowedUpdates(tgbot.AllowedUpdates{"message", "callback_query"}),
	}
	api, err := tgbot.New(token, append(opts, extra...)...)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("error.telegram.create"), err)
	}
	b.api = api
	return b, nil
}

func validToken(token string) bool {
	id, secret, ok := strings.Cut(token, ":")
	if !ok || len(secret) < 30 {
		return false
	}
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return false
	}
	return reTokenSecret.MatchString(secret)
}

func (b *Bot) SetLocation(loc *time.Location) {
	if loc != nil {
		b.location = loc
	}
}

func (b *Bot) timeLocation() *time.Location {
	if b.location == nil {
		return time.Local
	}
	return b.location
}

func (b *Bot) SetActionHandler(handler ActionHandler) {
	b.onAction = handler
}

func (b *Bot) SetStatsHandler(handler StatsHandler) {
	b.onStats = handler
}

func (b *Bot) SetLinkedSubscriptionsLookup(lookup func(context.Context, int64) ([]string, error)) {
	b.linkedSubscriptions = lookup
}

func (b *Bot) sendRich(ctx context.Context, chatID int64, threadID int, m richMsg) (int, error) {
	sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()

	var reply *models.ReplyParameters
	if m.ReplyTo != 0 {
		reply = &models.ReplyParameters{MessageID: m.ReplyTo, AllowSendingWithoutReply: true}
	}

	sent, err := b.api.SendRichMessage(sendCtx, &tgbot.SendRichMessageParams{
		ChatID:          chatID,
		MessageThreadID: threadID,
		RichMessage:     models.InputRichMessage{HTML: m.render(), SkipEntityDetection: true},
		ReplyParameters: reply,
	})
	if err == nil {
		return sent.ID, nil
	}
	if !errors.Is(err, tgbot.ErrorBadRequest) {
		return 0, err
	}

	b.logger.WithError(err).Warn(i18n.T("log.telegram_rich_rejected"))
	params := &tgbot.SendMessageParams{
		ChatID:             chatID,
		MessageThreadID:    threadID,
		Text:               plainText(m.HTML),
		LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: tgbot.True()},
		ReplyParameters:    reply,
	}
	if len(m.Rows) > 0 {
		params.ReplyMarkup = m.keyboard()
	}
	sent, err = b.api.SendMessage(sendCtx, params)
	if err != nil {
		return 0, err
	}
	return sent.ID, nil
}

func (b *Bot) editRich(ctx context.Context, chatID int64, messageID int, m richMsg) error {
	if chatID == 0 || messageID == 0 {
		return nil
	}
	editCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()

	_, err := b.api.EditMessageText(editCtx, &tgbot.EditMessageTextParams{
		ChatID:      chatID,
		MessageID:   messageID,
		RichMessage: &models.InputRichMessage{HTML: m.render(), SkipEntityDetection: true},
		ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{}},
	})
	if err == nil || isNotModified(err) {
		return nil
	}
	if !errors.Is(err, tgbot.ErrorBadRequest) {
		return err
	}

	b.logger.WithError(err).Warn(i18n.T("log.telegram_rich_edit_rejected"))
	_, err = b.api.EditMessageText(editCtx, &tgbot.EditMessageTextParams{
		ChatID:             chatID,
		MessageID:          messageID,
		Text:               plainText(m.HTML),
		LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: tgbot.True()},
		ReplyMarkup:        m.keyboard(),
	})
	if err != nil && !isNotModified(err) {
		return err
	}
	return nil
}

func isNotModified(err error) bool {
	return err != nil && strings.Contains(err.Error(), "message is not modified")
}

func (b *Bot) sendMsg(ctx context.Context, m richMsg) error {
	b.sendMu.Lock()
	defer b.sendMu.Unlock()

	if _, err := b.sendRich(ctx, b.chatID, int(b.threadID), m); err != nil {
		return fmt.Errorf(i18n.T("error.telegram.send"), err)
	}
	return nil
}

func (b *Bot) SendManualAlert(ctx context.Context, text string, userID int64, disableDuration int, ignoreDuration int) error {
	text = b.withManualLinkedBanNote(ctx, text, userID)
	return b.sendMsg(ctx, richMsg{HTML: text, Rows: manualRows(userID, disableDuration, ignoreDuration)})
}

func (b *Bot) SendSharedHWIDAlert(ctx context.Context, text string, userID int64, disableDuration, ignoreDuration int, buttons SharedHWIDButtons) error {
	if buttons == SharedButtonsNone {
		return b.sendMsg(ctx, richMsg{HTML: text})
	}
	text = b.withManualLinkedBanNote(ctx, text, userID)
	rows := manualRows(userID, disableDuration, ignoreDuration)
	if buttons == SharedButtonsTrafficRestore {
		rows = append([][]richButton{trafficRestoreRow(userID)}, rows...)
	}
	return b.sendMsg(ctx, richMsg{HTML: text, Rows: rows})
}

func (b *Bot) withManualLinkedBanNote(ctx context.Context, text string, userID int64) string {
	if b.linkedSubscriptions == nil {
		return text
	}
	lookupCtx, cancel := context.WithTimeout(ctx, linkedBanLookupTimeout)
	defer cancel()
	usernames, err := b.linkedSubscriptions(lookupCtx, userID)
	if err != nil {
		b.logger.WithError(err).WithField("userID", userID).Warn(i18n.T("log.linked_lookup_failed"))
	}
	return withLinkedBanNote(text, usernames, i18n.T("alert.linked.manual"))
}

func trafficRestoreRow(userID int64) []richButton {
	return []richButton{cbButton(i18n.T("button.traffic_restore"), actionData(ActionTrafficRestore, userID), styleSuccess)}
}

func manualRows(userID int64, disableDuration int, ignoreDuration int) [][]richButton {
	rows := [][]richButton{
		{cbButton(i18n.T("button.drop"), actionData("drop", userID), stylePrimary)},
	}

	disableRow := []richButton{
		cbButton(i18n.T("button.disable_forever"), actionData("disable", userID), styleDanger),
	}
	if disableDuration > 0 {
		tempLabel := fmt.Sprintf("%s %s", i18n.T("button.disable_for"), FormatDuration(disableDuration))
		disableRow = append(disableRow, cbButton(tempLabel, timedActionData("disable_temp", userID, disableDuration), styleDanger))
	}
	rows = append(rows, disableRow)
	rows = append(rows, []richButton{ignoreButton(userID, ignoreDuration)})
	return rows
}

func (b *Bot) SendAutoAlert(ctx context.Context, text string, userID, restoreGroupID int64) error {
	rows := [][]richButton{{enableButton(userID, restoreGroupID)}}
	return b.sendMsg(ctx, richMsg{HTML: text, Rows: rows})
}

func (b *Bot) SendSoftAlert(ctx context.Context, text string, userID int64, ignoreDuration int) error {
	row := []richButton{
		cbButton(i18n.T("button.drop"), actionData("drop", userID), stylePrimary),
		ignoreButton(userID, ignoreDuration),
	}
	return b.sendMsg(ctx, richMsg{HTML: text, Rows: [][]richButton{row}})
}

func ignoreButton(userID int64, ignoreDuration int) richButton {
	if ignoreDuration > 0 {
		label := fmt.Sprintf("%s %s", i18n.T("button.ignore_for"), FormatDuration(ignoreDuration))
		return cbButton(label, timedActionData("ignore_temp", userID, ignoreDuration), styleNone)
	}
	return cbButton(i18n.T("button.ignore"), actionData("ignore", userID), styleNone)
}

func enableButton(userID, restoreGroupID int64) richButton {
	if restoreGroupID != 0 {
		return cbButton(i18n.T("button.enable_linked"), actionData("enable_linked", restoreGroupID), styleSuccess)
	}
	return cbButton(i18n.T("button.enable"), actionData("enable_single", userID), styleSuccess)
}

func undoRows(action string, userID, restoreGroupID int64) [][]richButton {
	if action != "disable" && action != "disable_temp" {
		return nil
	}
	return [][]richButton{{enableButton(userID, restoreGroupID)}}
}

func keptRows(action string, userID, restoreGroupID int64, hasTrafficRestore bool) [][]richButton {
	rows := undoRows(action, userID, restoreGroupID)
	if hasTrafficRestore && action != ActionTrafficRestore {
		rows = append([][]richButton{trafficRestoreRow(userID)}, rows...)
	}
	return rows
}

func messageHasButton(msg *models.Message, data string) bool {
	if msg == nil {
		return false
	}
	if msg.RichMessage != nil {
		for _, blk := range msg.RichMessage.Blocks {
			if blk.Type != models.RichBlockTypeButtons || blk.RichBlockButtons == nil {
				continue
			}
			for _, btn := range blk.RichBlockButtons.Buttons {
				if btn.CallbackData == data {
					return true
				}
			}
		}
	}
	if msg.ReplyMarkup != nil {
		for _, row := range msg.ReplyMarkup.InlineKeyboard {
			for _, btn := range row {
				if btn.CallbackData == data {
					return true
				}
			}
		}
	}
	return false
}

func (b *Bot) SendMessage(ctx context.Context, text string) error {
	return b.sendMsg(ctx, richMsg{HTML: "<p>" + text + "</p>"})
}

func (b *Bot) SendStats(ctx context.Context, text string) error {
	return b.sendMsg(ctx, richMsg{HTML: text, Rows: statsRows()})
}

const statsNewMessageData = "ui:stats:new"

func (b *Bot) SendDailyReport(ctx context.Context, text string) error {
	rows := [][]richButton{{cbButton(i18n.T("button.stats"), statsNewMessageData, styleNone)}}
	return b.sendMsg(ctx, richMsg{HTML: text, Rows: rows})
}

func (b *Bot) SendStartupMessage(ctx context.Context, text string) error {
	rows := [][]richButton{
		{
			cbButton(i18n.T("settings.open"), "cfg:menu", stylePrimary),
			cbButton(i18n.T("button.stats"), "ui:stats", styleNone),
		},
		{urlButton(i18n.T("button.star"), version.RepoURL)},
	}
	return b.sendMsg(ctx, richMsg{HTML: text, Rows: rows})
}

func (b *Bot) SendUpdateNotice(ctx context.Context, current, latest, releaseURL string) error {
	rows := [][]richButton{{urlButton(i18n.T("button.release"), releaseURL)}}
	return b.sendMsg(ctx, richMsg{HTML: FormatUpdateNotice(current, latest), Rows: rows})
}

func statsRows() [][]richButton {
	return [][]richButton{{
		cbButton(i18n.T("button.refresh"), "ui:stats", stylePrimary),
		cbButton(i18n.T("settings.open"), "cfg:menu", styleNone),
	}}
}

func botCommands() []models.BotCommand {
	return []models.BotCommand{
		{Command: "settings", Description: i18n.T("command.settings")},
		{Command: "stats", Description: i18n.T("command.stats")},
	}
}

func (b *Bot) RegisterCommands(ctx context.Context) {
	cmds := botCommands()

	for adminID := range b.adminIDs {
		if _, err := b.api.SetMyCommands(ctx, &tgbot.SetMyCommandsParams{
			Commands: cmds,
			Scope:    &models.BotCommandScopeChat{ChatID: adminID},
		}); err != nil {
			b.logger.WithError(err).WithField("admin", adminID).Warn(i18n.T("log.telegram_commands_admin_failed"))
		}
	}

	if b.chatID < 0 {
		if _, err := b.api.SetMyCommands(ctx, &tgbot.SetMyCommandsParams{
			Commands: cmds,
			Scope:    &models.BotCommandScopeChatAdministrators{ChatID: b.chatID},
		}); err != nil {
			b.logger.WithError(err).Warn(i18n.T("log.telegram_commands_group_failed"))
		}
	}
}

func (b *Bot) botUsername(ctx context.Context) string {
	b.meMu.Lock()
	defer b.meMu.Unlock()

	if b.username != "" || time.Since(b.usernameAsked) < usernameRetryInterval {
		return b.username
	}
	b.usernameAsked = time.Now()

	getCtx, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()

	me, err := b.api.GetMe(getCtx)
	if err != nil {
		if ctx.Err() == nil {
			b.pollLog.report(err)
		}
		return ""
	}
	b.username = me.Username
	return b.username
}

func (b *Bot) StartPolling(ctx context.Context) {
	b.botUsername(ctx)
	b.RegisterCommands(ctx)

	b.logger.Info(i18n.T("log.telegram_polling_started"))

	b.api.Start(ctx)

	b.logger.Info(i18n.T("log.telegram_polling_stopped"))
}

func (b *Bot) handleUpdate(ctx context.Context, _ *tgbot.Bot, update *models.Update) {
	ctx, cancel := context.WithTimeout(ctx, updateTimeout)
	defer cancel()

	switch {
	case update.CallbackQuery != nil:
		b.handleCallback(ctx, update.CallbackQuery)
	case update.Message != nil && update.Message.From != nil:
		b.handleMessage(ctx, update.Message)
	}
}

func (b *Bot) handleMessage(ctx context.Context, msg *models.Message) {
	if !b.adminIDs[msg.From.ID] {
		return
	}

	name, target, addressed := splitCommand(msg.Text)
	if name != "/settings" && name != "/stats" {
		b.handlePendingInput(ctx, msg)
		return
	}
	if addressed {
		username := b.botUsername(ctx)
		if username == "" || !strings.EqualFold(target, username) {
			return
		}
	}

	if name == "/settings" {
		b.handleSettingsCommand(ctx, msg)
		return
	}
	b.handleStatsCommand(ctx, msg)
}

func splitCommand(text string) (name, target string, addressed bool) {
	words := strings.Fields(text)
	if len(words) == 0 || !strings.HasPrefix(words[0], "/") {
		return "", "", false
	}
	return strings.Cut(words[0], "@")
}

func (b *Bot) statsMessage(ctx context.Context) (richMsg, error) {
	text, err := b.onStats(ctx)
	if err != nil {
		return richMsg{}, err
	}
	return richMsg{HTML: text, Rows: statsRows()}, nil
}

func (b *Bot) handleStatsCommand(ctx context.Context, msg *models.Message) {
	if b.onStats == nil {
		return
	}
	m, err := b.statsMessage(ctx)
	if err != nil {
		b.logger.WithError(err).Error(i18n.T("log.telegram_stats_failed"))
		m = richMsg{HTML: "<p>" + escapeHTML(i18n.T("stats.error")) + "</p>"}
	}
	if _, err := b.sendRich(ctx, msg.Chat.ID, b.threadFor(msg.Chat.ID), m); err != nil {
		b.logger.WithError(err).Error(i18n.T("log.telegram_stats_send_failed"))
	}
}

func (b *Bot) handleStatsCallback(ctx context.Context, callback *models.CallbackQuery) {
	if b.onStats == nil {
		b.answerCallback(ctx, callback.ID, "")
		return
	}
	m, err := b.statsMessage(ctx)
	if err != nil {
		b.logger.WithError(err).Error(i18n.T("log.telegram_stats_failed"))
		b.answerCallback(ctx, callback.ID, i18n.T("stats.error"))
		return
	}
	chatID, messageID, _ := callbackMessage(callback)
	if callback.Data == statsNewMessageData {
		messageID = 0
	}
	b.showScreen(ctx, chatID, messageID, m)
	b.answerCallback(ctx, callback.ID, i18n.T("stats.refreshed"))
}

func (b *Bot) answerCallback(ctx context.Context, callbackID, text string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), answerTimeout)
	defer cancel()

	if _, err := b.api.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{
		CallbackQueryID: callbackID,
		Text:            truncateAnswer(text),
	}); err != nil {
		b.logger.WithError(err).Debug(i18n.T("log.telegram_callback_failed"))
	}
}

func (b *Bot) handleCallback(ctx context.Context, callback *models.CallbackQuery) {
	callerID := callback.From.ID

	if !b.adminIDs[callerID] {
		b.logger.WithFields(logrus.Fields{
			"from": callerID,
			"data": callback.Data,
		}).Warn(i18n.T("log.telegram_unauthorized"))
		b.answerCallback(ctx, callback.ID, i18n.T("callback.no_access"))
		return
	}

	switch {
	case strings.HasPrefix(callback.Data, "cfg:"):
		b.handleSettingsCallback(ctx, callback)
		return
	case callback.Data == "ui:stats", callback.Data == statsNewMessageData:
		b.handleStatsCallback(ctx, callback)
		return
	}

	a, ok := parseActionData(callback.Data)
	if !ok {
		b.logger.WithField("data", callback.Data).Warn(i18n.T("log.telegram_callback_stale"))
		b.answerCallback(ctx, callback.ID, i18n.T("callback.stale"))
		return
	}
	fields := logrus.Fields{
		"action": a.Name,
		"admin":  callerID,
	}
	if a.Name == "enable_linked" {
		fields["groupID"] = a.UserID
	} else {
		fields["userID"] = a.UserID
	}
	if a.Minutes > 0 {
		fields["minutes"] = a.Minutes
	}

	adminName := callback.From.FirstName
	if callback.From.LastName != "" {
		adminName += " " + callback.From.LastName
	}
	if callback.From.Username != "" {
		adminName = "@" + callback.From.Username
	}

	var restoreGroupID int64
	if b.onAction != nil {
		var err error
		restoreGroupID, err = b.onAction(ctx, a)
		if err != nil {
			if errors.Is(err, ErrStaleAction) {
				b.logger.WithError(err).WithFields(fields).Warn(i18n.T("log.telegram_action_stale"))
				b.answerCallback(ctx, callback.ID, i18n.T("callback.stale"))
				return
			}
			b.logger.WithError(err).WithFields(fields).Error(i18n.T("log.telegram_action_failed"))
			b.answerCallback(ctx, callback.ID, i18n.T("callback.error")+": "+err.Error())
			return
		}
	}

	b.logger.WithFields(fields).Info(i18n.T("log.telegram_action_done"))

	chatID, messageID, msg := callbackMessage(callback)
	if err := b.markActionDone(ctx, chatID, messageID, msg, a.Name, a.UserID, restoreGroupID, adminName); err != nil {
		b.logger.WithError(err).Error(i18n.T("log.telegram_action_mark_failed"))
	}

	b.answerCallback(ctx, callback.ID, i18n.T("callback.done"))
}

func callbackMessage(cb *models.CallbackQuery) (chatID int64, messageID int, msg *models.Message) {
	switch {
	case cb.Message.Message != nil:
		m := cb.Message.Message
		return m.Chat.ID, m.ID, m
	case cb.Message.InaccessibleMessage != nil:
		m := cb.Message.InaccessibleMessage
		return m.Chat.ID, m.MessageID, nil
	}
	return 0, 0, nil
}

func (b *Bot) showScreen(ctx context.Context, chatID int64, messageID int, m richMsg) int {
	if chatID == 0 {
		return 0
	}
	if messageID != 0 {
		err := b.editRich(ctx, chatID, messageID, m)
		if err == nil {
			return messageID
		}
		if !errors.Is(err, tgbot.ErrorBadRequest) {
			b.logger.WithError(err).Error(i18n.T("log.telegram_message_edit_failed"))
			return messageID
		}
		b.logger.WithError(err).Warn(i18n.T("log.telegram_message_new"))
	}
	id, err := b.sendRich(ctx, chatID, b.threadFor(chatID), m)
	if err != nil {
		b.logger.WithError(err).Error(i18n.T("log.telegram_message_send_failed"))
		return 0
	}
	return id
}

func (b *Bot) markActionDone(ctx context.Context, chatID int64, messageID int, msg *models.Message, action string, userID, restoreGroupID int64, adminName string) error {
	if chatID == 0 {
		return nil
	}
	if msg != nil {
		var err error
		if msg.RichMessage == nil {
			err = b.markTextAlert(ctx, msg, action, userID, restoreGroupID, adminName)
		} else {
			err = b.markRichAlert(ctx, msg, action, userID, restoreGroupID, adminName)
		}
		if err == nil || isNotModified(err) {
			return nil
		}
		if !errors.Is(err, tgbot.ErrorBadRequest) {
			return err
		}
		b.logger.WithError(err).Warn(i18n.T("log.telegram_action_reply"))
	}
	_, err := b.sendRich(ctx, chatID, b.threadFor(chatID), actionReport(action, userID, restoreGroupID, adminName, messageID, b.timeLocation()))
	return err
}

func (b *Bot) markTextAlert(ctx context.Context, msg *models.Message, action string, userID, restoreGroupID int64, adminName string) error {
	originalText := msg.Text
	if originalText == "" {
		originalText = msg.Caption
	}
	editCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()

	_, err := b.api.EditMessageText(editCtx, &tgbot.EditMessageTextParams{
		ChatID:             msg.Chat.ID,
		MessageID:          msg.ID,
		Text:               escapeHTML(originalText) + FormatActionResult(action, adminName),
		ParseMode:          models.ParseModeHTML,
		LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: tgbot.True()},
		ReplyMarkup:        richMsg{Rows: keptRows(action, userID, restoreGroupID, messageHasButton(msg, actionData(ActionTrafficRestore, userID)))}.keyboard(),
	})
	return err
}

func (b *Bot) markRichAlert(ctx context.Context, msg *models.Message, action string, userID, restoreGroupID int64, adminName string) error {
	blocks, dropped := richToInput(msg.RichMessage.Blocks)
	if dropped > 0 {
		b.logger.WithFields(logrus.Fields{
			"messageID": msg.ID,
			"dropped":   dropped,
		}).Warn(i18n.T("log.telegram_alert_content_dropped"))
	}

	now := time.Now()
	blocks = append(blocks, quoteBlock(paragraphBlock(
		boldRich(actionResultText(action)),
		plainRich(" · "+i18n.T("action.admin")+": "+adminName+" · "),
		models.RichText{
			Type: models.RichTextTypeDateTime,
			RichTextDateTime: &models.RichTextDateTime{
				Text:           plainRich(now.In(b.timeLocation()).Format("15:04")),
				UnixTime:       int(now.Unix()),
				DateTimeFormat: "t",
			},
		},
	)))
	for _, row := range keptRows(action, userID, restoreGroupID, messageHasButton(msg, actionData(ActionTrafficRestore, userID))) {
		blocks = append(blocks, buttonsBlock(row))
	}

	editCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()

	_, err := b.api.EditMessageText(editCtx, &tgbot.EditMessageTextParams{
		ChatID:      msg.Chat.ID,
		MessageID:   msg.ID,
		RichMessage: &models.InputRichMessage{Blocks: blocks, IsRTL: msg.RichMessage.IsRTL, SkipEntityDetection: true},
	})
	return err
}

func actionReport(action string, userID, restoreGroupID int64, adminName string, replyTo int, loc *time.Location) richMsg {
	html := "<blockquote><b>" + escapeHTML(actionResultText(action)) + "</b> · " +
		escapeHTML(i18n.T("action.admin")) + ": " + escapeHTML(adminName) + " · "
	if action != "enable_linked" {
		html += escapeHTML(i18n.T("alert.user")) + ": <code>" + strconv.FormatInt(userID, 10) + "</code> · "
	}
	html += tgTime(time.Now(), loc, "t") + "</blockquote>"
	return richMsg{HTML: html, Rows: undoRows(action, userID, restoreGroupID), ReplyTo: replyTo}
}
