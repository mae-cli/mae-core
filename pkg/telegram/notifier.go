package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/bytedance/gopkg/util/logger"
)

// Sends Notifications to Telegram.
type Notifier struct {
	botToken      string
	defaultChatID string
	apiBase       string
	httpClient    *http.Client
}

// Configures a Notifier.
type Option func(*Notifier)

// Creates a Telegram notifier.
func NewNotifier(botToken, defaultChatID string, opts ...Option) *Notifier {
	n := &Notifier{
		botToken:      botToken,
		defaultChatID: defaultChatID,
		apiBase:       telegramBaseAPI,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
	for _, opt := range opts {
		opt(n)
	}
	return n
}

// Delivers standard notifications without buttons.
func (n *Notifier) Send(ctx context.Context, notif Notification) error {
	chatID := notif.ChatID
	if chatID == "" {
		chatID = n.defaultChatID
	}
	if chatID == "" {
		return fmt.Errorf("telegram: no chat id (set a default or Notification.ChatID)")
	}

	payload := telegramPayload{
		ChatID:    chatID,
		Text:      formatMessage(notif),
		ParseMode: "HTML",
	}

	return n.postMessage(ctx, payload)
}

// Deletes a specific message from a chat.
func (n *Notifier) DeleteMessage(ctx context.Context, chatID int64, messageID int) error {
	if chatID == 0 || messageID == 0 {
		return fmt.Errorf("invalid chatID (%d) or messageID (%d)", chatID, messageID)
	}

	url := fmt.Sprintf("%s/bot%s/deleteMessage", n.apiBase, n.botToken)

	payload := map[string]any{
		"chat_id":    chatID,
		"message_id": messageID,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := n.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("telegram API status %s: %s", resp.Status, string(respBody))
	}

	return nil
}

// Replaces the original message text and strips the inline keyboard.
func (n *Notifier) EditMessageText(ctx context.Context, chatID int64, messageID int, newText string) error {
	url := fmt.Sprintf("%s/bot%s/editMessageText", n.apiBase, n.botToken)
	body, _ := json.Marshal(map[string]any{
		"chat_id":    chatID,
		"message_id": messageID,
		"text":       newText,
		"parse_mode": "HTML",
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := n.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

// Sends a notification with [✅ Accept] and [❌ Deny] inline buttons.
func (n *Notifier) SendApprovalRequest(ctx context.Context, taskID, reqID, toolName, args string) error {
	if n.defaultChatID == "" {
		return fmt.Errorf("telegram: no default chat id set")
	}

	approveData := fmt.Sprintf("approve:%s:%s:approved", taskID, reqID)
	denyData := fmt.Sprintf("deny:%s:%s:rejected", taskID, reqID)

	var b strings.Builder
	fmt.Fprintf(&b, "%s <b>Approval Required</b>\n", PriorityWarning.String())
	fmt.Fprintf(&b, "<b>Tool:</b> %s\n", html.EscapeString(toolName))
	fmt.Fprintf(&b, "<pre>args: %s</pre>", html.EscapeString(args))

	payload := telegramPayload{
		ChatID:    n.defaultChatID,
		Text:      b.String(),
		ParseMode: "HTML",
		ReplyMarkup: &InlineKeyboardMarkup{
			InlineKeyboard: [][]InlineButton{
				{
					{Text: "✅ Accept", CallbackData: approveData},
					{Text: "❌ Deny", CallbackData: denyData},
				},
			},
		},
	}

	return n.postMessage(ctx, payload)
}

// Long-polls Telegram's getUpdates API and invokes onCallback when buttons are pressed.
func (n *Notifier) PollUpdates(ctx context.Context, onCallback func(taskID, reqID, decision string)) {
	offset := 0
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		updates, err := n.getUpdates(ctx, offset)
		if err != nil {
			time.Sleep(3 * time.Second)
			continue
		}

		for _, u := range updates {
			if u.CallbackQuery != nil {
				taskID, reqID, decision := ParseCallbackData(u.CallbackQuery.Data)
				if taskID != "" && reqID != "" {
					onCallback(taskID, reqID, decision)
					_ = n.AcknowledgeCallback(ctx, u.CallbackQuery.ID, fmt.Sprintf("Recorded: %s", decision))

					if u.CallbackQuery.Message != nil {
						// Prepare the status badge header
						newHeader := "✅ <b>APPROVED</b>"
						if decision == "rejected" {
							newHeader = "❌ <b>DENIED</b>"
						}

						// Telegram returns unformatted plain text in u.CallbackQuery.Message.Text
						// We escape it for HTML, then replace the original header line
						rawText := u.CallbackQuery.Message.Text
						escapedText := html.EscapeString(rawText)

						// Replace the original header with the decision header
						updatedText := strings.Replace(
							escapedText,
							"⚠️ WARN Approval Required",
							newHeader,
							1,
						)

						// Edit message text & strip the inline keyboard buttons
						err := n.EditMessageText(ctx, u.CallbackQuery.Message.Chat.ID, u.CallbackQuery.Message.MessageID, updatedText)
						if err != nil {
							logger.Error("failed to edit telegram message", "error", err)
						}
					}
				}
			}
			offset = u.UpdateID + 1
		}
	}
}

func (n *Notifier) getUpdates(ctx context.Context, offset int) ([]Update, error) {
	url := fmt.Sprintf("%s/bot%s/getUpdates?offset=%d&timeout=30", n.apiBase, n.botToken, offset)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	resp, err := n.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status code: %s", resp.Status)
	}

	var tr telegramResponse
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil {
		return nil, err
	}

	var updates []Update
	if err := json.Unmarshal(tr.Result, &updates); err != nil {
		return nil, err
	}

	return updates, nil
}

func (n *Notifier) AcknowledgeCallback(ctx context.Context, callbackQueryID, text string) error {
	url := fmt.Sprintf("%s/bot%s/answerCallbackQuery", n.apiBase, n.botToken)
	body, _ := json.Marshal(map[string]string{
		"callback_query_id": callbackQueryID,
		"text":              text,
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := n.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

func (n *Notifier) postMessage(ctx context.Context, payload telegramPayload) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("telegram: marshal payload: %w", err)
	}

	url := fmt.Sprintf("%s/bot%s/sendMessage", n.apiBase, n.botToken)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("telegram: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := n.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("telegram: send request: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusOK {
		var tr telegramResponse
		if json.Unmarshal(respBody, &tr) == nil && tr.Description != "" {
			return fmt.Errorf("telegram: API error (%s): %s", resp.Status, tr.Description)
		}
		return fmt.Errorf("telegram: API returned status %s", resp.Status)
	}

	return nil
}

func ParseCallbackData(data string) (taskID, reqID, decision string) {
	parts := strings.Split(data, ":")
	if len(parts) != 4 {
		return "", "", ""
	}
	return parts[1], parts[2], parts[3]
}

func formatMessage(notif Notification) string {
	var b strings.Builder

	fmt.Fprintf(&b, "%s <b>%s</b>\n", notif.Priority, html.EscapeString(notif.NodeID))
	fmt.Fprintf(&b, "<b>Event:</b> %s\n", html.EscapeString(notif.Title))
	fmt.Fprintf(&b, "<pre>%s</pre>", html.EscapeString(notif.Details))

	return b.String()
}
