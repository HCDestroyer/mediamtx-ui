package landing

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
)

// telegramAPI is Telegram's Bot API; tests point it elsewhere.
var telegramAPI = "https://api.telegram.org"

var notifyClient = &http.Client{Timeout: 10 * time.Second}

var methodNames = map[string]string{"transfer": "transferencia", "link": "enlace de pago", "contact": "que lo contacten"}

var periodNames = map[string]string{"month": " al mes", "year": " al año", "once": ""}

func leadText(l Lead) string {
	s := "Nueva solicitud: " + l.Name
	if l.Company != "" {
		s += " (" + l.Company + ")"
	}
	if l.Interest != "" {
		s += " — " + l.Interest
	}
	return s + contactLine(l.Email, l.Phone)
}

func orderText(o Order) string {
	who := o.Customer.Name
	if o.Customer.Company != "" {
		who += " (" + o.Customer.Company + ")"
	}
	period := periodNames[o.Period]
	if o.Yearly {
		period = " por un año"
	}
	return fmt.Sprintf("Nuevo pedido %s: %s — %s, %s%s · %s%s", o.Ref, who, o.PlanName, money(o.Currency, o.Total), period,
		methodNames[o.Method], contactLine(o.Customer.Email, o.Customer.Phone))
}

func receiptText(o Order) string {
	return fmt.Sprintf("Comprobante recibido del pedido %s (%s, %s): revísalo en el panel.", o.Ref, o.Customer.Name,
		money(o.Currency, o.Total))
}

func contactLine(email, phone string) string {
	parts := []string{}
	for _, s := range []string{email, phone} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "\n" + strings.Join(parts, " · ")
}

// notify announces an event in the background: it never makes the visitor wait, and a failure is only logged. The
// payload is encoded now, so the caller may change the state right after.
func (m *Module) notify(n Notify, event, text string, data map[string]any) {
	if !(n.TelegramToken != "" && n.TelegramChat != "") && n.Webhook == "" {
		return
	}
	payload := map[string]any{"event": event}
	for k, v := range data {
		payload[k] = v
	}
	hook, _ := json.Marshal(payload)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := send(ctx, n, text, hook); err != nil {
			m.log.Warn("website notice not delivered", "event", event, "err", err)
		}
	}()
}

// send delivers a notice to Telegram and the webhook, whichever are set up, and returns the first error.
func send(ctx context.Context, n Notify, text string, hook []byte) error {
	var errs []error
	if n.TelegramToken != "" && n.TelegramChat != "" {
		body, _ := json.Marshal(map[string]any{"chat_id": n.TelegramChat, "text": text, "disable_web_page_preview": true})
		if err := postJSON(ctx, telegramAPI+"/bot"+n.TelegramToken+"/sendMessage", body); err != nil {
			errs = append(errs, fmt.Errorf("Telegram: %w", err))
		}
	}
	if n.Webhook != "" {
		if err := postJSON(ctx, n.Webhook, hook); err != nil {
			errs = append(errs, fmt.Errorf("webhook: %w", err))
		}
	}
	return errors.Join(errs...)
}

func postJSON(ctx context.Context, url string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("dirección no válida")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Nodo")
	resp, err := notifyClient.Do(req)
	if err != nil {
		// The URL holds the bot token: never put it in an error the panel shows.
		return fmt.Errorf("no se pudo conectar")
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
