package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const defaultAPIURL = "https://api.telegram.org"

const (
	longPollTimeoutSec = 30
	clientTimeout      = 40 * time.Second
)

type Bot struct {
	token  string
	apiURL string
	client *http.Client
}

type Update struct {
	UpdateID int      `json:"update_id"`
	Message  *Message `json:"message"`
}

type Message struct {
	MessageID       int             `json:"message_id"`
	Chat            Chat            `json:"chat"`
	Text            string          `json:"text"`
	Entities        []MessageEntity `json:"entities"`
	Caption         string          `json:"caption"`
	CaptionEntities []MessageEntity `json:"caption_entities"`
}

type Chat struct {
	ID int64 `json:"id"`
}

type MessageEntity struct {
	Type          string `json:"type"`
	CustomEmojiID string `json:"custom_emoji_id"`
	Offset        int    `json:"offset"`
	Length        int    `json:"length"`
}

type CustomEmojiEntry struct {
	Tag string
	ID  string
}

type getUpdatesResponse struct {
	OK          bool     `json:"ok"`
	Result      []Update `json:"result"`
	Description string   `json:"description"`
	ErrorCode   int      `json:"error_code"`
}

type sendMessageResponse struct {
	OK          bool   `json:"ok"`
	Description string `json:"description"`
	ErrorCode   int    `json:"error_code"`
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("emoji-idbot: ")

	token := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
	if token == "" {
		log.Fatal("TELEGRAM_BOT_TOKEN is required")
	}

	apiURL := strings.TrimSpace(os.Getenv("TELEGRAM_API_URL"))
	if apiURL == "" {
		apiURL = defaultAPIURL
	}
	apiURL = strings.TrimRight(apiURL, "/")

	bot := &Bot{
		token:  token,
		apiURL: apiURL,
		client: &http.Client{Timeout: clientTimeout},
	}

	offset := 0
	backoff := time.Second

	for {
		ctx, cancel := context.WithTimeout(context.Background(), clientTimeout)
		updates, err := bot.getUpdates(ctx, offset, longPollTimeoutSec)
		cancel()
		if err != nil {
			log.Printf("getUpdates failed: %v", err)
			time.Sleep(backoff)
			if backoff < 30*time.Second {
				backoff *= 2
			}
			continue
		}
		backoff = time.Second

		for _, update := range updates {
			if update.UpdateID >= offset {
				offset = update.UpdateID + 1
			}
			if update.Message == nil {
				continue
			}

			entries := collectCustomEmojiTags(update.Message)
			reply, parseMode := buildReply(entries)

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := bot.sendMessage(ctx, update.Message.Chat.ID, update.Message.MessageID, reply, parseMode)
			cancel()
			if err != nil {
				log.Printf("sendMessage failed: %v", err)
			}
		}
	}
}

func collectCustomEmojiTags(message *Message) []CustomEmojiEntry {
	var entries []CustomEmojiEntry

	entries = append(entries, collectCustomEmojiTagsFromEntities(message.Text, message.Entities)...)
	entries = append(entries, collectCustomEmojiTagsFromEntities(message.Caption, message.CaptionEntities)...)

	return entries
}

func collectCustomEmojiTagsFromEntities(text string, entities []MessageEntity) []CustomEmojiEntry {
	var entries []CustomEmojiEntry

	for _, entity := range entities {
		if entity.Type != "custom_emoji" || entity.CustomEmojiID == "" {
			continue
		}

		emoji, ok := substringByUTF16(text, entity.Offset, entity.Length)
		if !ok || emoji == "" {
			emoji = "?"
		}

		entries = append(entries, CustomEmojiEntry{
			Tag: fmt.Sprintf(`<tg-emoji emoji-id="%s">%s</tg-emoji>`, entity.CustomEmojiID, emoji),
			ID:  entity.CustomEmojiID,
		})
	}

	return entries
}

func substringByUTF16(input string, offset int, length int) (string, bool) {
	if offset < 0 || length < 0 {
		return "", false
	}

	end := offset + length
	runes := []rune(input)

	unitCount := 0
	startRune := -1
	endRune := -1

	for i, r := range runes {
		if startRune == -1 && unitCount == offset {
			startRune = i
		}

		units := utf16UnitLen(r)
		unitCount += units

		if endRune == -1 && unitCount >= end {
			endRune = i + 1
			break
		}
	}

	if startRune == -1 {
		if offset == unitCount {
			startRune = len(runes)
		} else {
			return "", false
		}
	}
	if endRune == -1 {
		if end == unitCount {
			endRune = len(runes)
		} else {
			return "", false
		}
	}
	if startRune > endRune || startRune < 0 || endRune > len(runes) {
		return "", false
	}

	return string(runes[startRune:endRune]), true
}

func utf16UnitLen(r rune) int {
	if r <= 0xFFFF {
		return 1
	}
	return 2
}

func buildReply(entries []CustomEmojiEntry) (string, string) {
	if len(entries) == 0 {
		return "custom_emoji_id not found", ""
	}

	return formatCodeBlocks(entries), "HTML"
}

func formatCodeBlocks(entries []CustomEmojiEntry) string {
	blocks := make([]string, 0, len(entries))
	for _, entry := range entries {
		escapedTag := escapeHTML(entry.Tag)
		escapedID := escapeHTML(entry.ID)
		blocks = append(
			blocks,
			fmt.Sprintf(
				"<pre><code class=\"html\">%s</code></pre>\n\n\n<pre><code>%s</code></pre>",
				escapedTag,
				escapedID,
			),
		)
	}
	return strings.Join(blocks, "\n\n\n\n")
}

func escapeHTML(input string) string {
	replacer := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
	)
	return replacer.Replace(input)
}

func (b *Bot) getUpdates(ctx context.Context, offset int, timeoutSec int) ([]Update, error) {
	params := url.Values{}
	params.Set("timeout", strconv.Itoa(timeoutSec))
	if offset > 0 {
		params.Set("offset", strconv.Itoa(offset))
	}
	endpoint := fmt.Sprintf("%s/bot%s/getUpdates?%s", b.apiURL, b.token, params.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}

	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("getUpdates status: %s", resp.Status)
	}

	var payload getUpdatesResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	if !payload.OK {
		return nil, apiError("getUpdates", payload.ErrorCode, payload.Description)
	}
	return payload.Result, nil
}

func (b *Bot) sendMessage(ctx context.Context, chatID int64, replyTo int, text string, parseMode string) error {
	payload := map[string]any{
		"chat_id":                     chatID,
		"text":                        text,
		"reply_to_message_id":         replyTo,
		"allow_sending_without_reply": true,
	}
	if parseMode != "" {
		payload["parse_mode"] = parseMode
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	endpoint := fmt.Sprintf("%s/bot%s/sendMessage", b.apiURL, b.token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("sendMessage status: %s", resp.Status)
	}

	var payloadResp sendMessageResponse
	if err := json.NewDecoder(resp.Body).Decode(&payloadResp); err != nil {
		return err
	}
	if !payloadResp.OK {
		return apiError("sendMessage", payloadResp.ErrorCode, payloadResp.Description)
	}
	return nil
}

func apiError(method string, code int, desc string) error {
	if desc == "" {
		desc = "unknown error"
	}
	return errors.New(fmt.Sprintf("%s error (%d): %s", method, code, desc))
}
