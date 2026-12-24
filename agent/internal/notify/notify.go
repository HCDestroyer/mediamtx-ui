// Package notify tells the operator something outside the panel: a Telegram chat (the operator's bot) and/or a webhook
// of its own (a JSON POST).
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// TelegramAPI is Telegram's Bot API; tests point it elsewhere.
var TelegramAPI = "https://api.telegram.org"

var client = &http.Client{Timeout: 10 * time.Second}

// Target is where the messages go.
type Target struct {
	// TelegramToken is the bot's token; TelegramChat is the chat or group id.
	TelegramToken string
	TelegramChat  string
	// Webhook gets {"event", "text", "at", "server", "data"} as JSON.
	Webhook string
}

// Any says whether there is somewhere to send to.
func (t Target) Any() bool { return (t.TelegramToken != "" && t.TelegramChat != "") || t.Webhook != "" }

// Clean trims and checks a target.
func Clean(t Target) (Target, error) {
	t.TelegramToken, t.TelegramChat, t.Webhook = strings.TrimSpace(t.TelegramToken), strings.TrimSpace(t.TelegramChat), strings.TrimSpace(t.Webhook)
	if t.TelegramToken != "" && (len(t.TelegramToken) > 100 || !strings.Contains(t.TelegramToken, ":") || strings.ContainsAny(t.TelegramToken, "/?# ")) {
		return t, errors.New("the Telegram token looks like 123456:ABC… (from @BotFather)")
	}
	if utf8.RuneCountInString(t.TelegramChat) > 40 || strings.ContainsAny(t.TelegramChat, "\r\n") {
		return t, errors.New("the Telegram chat is its id, up to 40 characters")
	}
	if t.Webhook != "" && !strings.HasPrefix(t.Webhook, "https://") && !strings.HasPrefix(t.Webhook, "http://") || len(t.Webhook) > 500 {
		return t, errors.New("the webhook starts with https://")
	}
	return t, nil
}

// Send delivers one message everywhere it is set up. It says whether it reached at least one place (so it is not sent
// again, twice to the place that works) and returns the first error.
func Send(ctx context.Context, t Target, server, event, text string, data any) (reached bool, first error) {
	if server != "" {
		text = server + " · " + text
	}
	if t.TelegramToken != "" && t.TelegramChat != "" {
		body, _ := json.Marshal(map[string]any{"chat_id": t.TelegramChat, "text": text, "disable_web_page_preview": true})
		if err := post(ctx, TelegramAPI+"/bot"+t.TelegramToken+"/sendMessage", body); err != nil {
			first = fmt.Errorf("Telegram: %w", err)
		} else {
			reached = true
		}
	}
	if t.Webhook != "" {
		body, _ := json.Marshal(map[string]any{"event": event, "text": text, "at": time.Now().Unix(), "server": server, "data": data})
		if err := post(ctx, t.Webhook, body); err != nil {
			if first == nil {
				first = fmt.Errorf("webhook: %w", err)
			}
		} else {
			reached = true
		}
	}
	return reached, first
}

func post(ctx context.Context, url string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		// The URL holds the bot token: never put it in an error the panel shows.
		return errors.New("la dirección no es válida")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Nodo")
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("no se pudo conectar")
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		var tg struct {
			Description string `json:"description"`
		}
		if json.Unmarshal(msg, &tg) == nil && tg.Description != "" {
			return fmt.Errorf("respondió %d: %s", resp.StatusCode, tg.Description)
		}
		return fmt.Errorf("respondió %d", resp.StatusCode)
	}
	return nil
}

// Span says a duration the way a person would: "4 min", "2 h 10 min".
func Span(d time.Duration) string {
	m := int(d.Round(time.Minute).Minutes())
	switch {
	case m < 1:
		return "menos de 1 min"
	case m < 60:
		return fmt.Sprintf("%d min", m)
	case m%60 == 0:
		return fmt.Sprintf("%d h", m/60)
	default:
		return fmt.Sprintf("%d h %d min", m/60, m%60)
	}
}
