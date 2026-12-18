package iptv

import (
	"encoding/base64"
	"fmt"
	"strings"
	"unicode/utf8"
)

// PaymentConfig is how subscribers pay, as the TV's payment screen and reminder show it: a line of instructions,
// the accounts to deposit to, and a QR code. A subscriber billed by Argos gets what Argos sends in the account
// statement instead, field by field; what Argos leaves out comes from here.
type PaymentConfig struct {
	Instructions string       `json:"instructions,omitempty"` // "Pague en Banco X, en agencias o por transferencia"
	Accounts     []PayAccount `json:"accounts,omitempty"`
	// QR is the text the TV turns into a QR code: a payment page, or the payload of a bank's QR.
	QR string `json:"qr,omitempty"`
	// QRImage is a QR the bank gave as a picture, as a data: URL (PNG, JPEG or WebP). It is shown as it is.
	QRImage string `json:"qrImage,omitempty"`
	// Currency is the ISO 4217 code of what Nodo bills (GTQ when empty), for the subscribers Nodo bills itself.
	Currency string `json:"currency,omitempty"`
}

// PayAccount is an account the subscriber can deposit or transfer to.
type PayAccount struct {
	Bank   string `json:"bank"`
	Kind   string `json:"kind,omitempty"` // monetaria, ahorro…
	Number string `json:"number"`
	Holder string `json:"holder,omitempty"`
}

const (
	maxPayAccounts = 6
	maxQRText      = 600 // fits a QR the TV can show large enough to scan
	maxQRImage     = 160 << 10
)

var qrImagePrefixes = []string{"data:image/png;base64,", "data:image/jpeg;base64,", "data:image/webp;base64,"}

// cleanPayment checks and tidies the payment setup.
func cleanPayment(p PaymentConfig) (PaymentConfig, error) {
	p.Instructions = clean(p.Instructions, 200)
	p.Currency = strings.ToUpper(strings.TrimSpace(p.Currency))
	if p.Currency == "" {
		p.Currency = "GTQ"
	}
	if len(p.Currency) != 3 || strings.Trim(p.Currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		return p, fmt.Errorf("%w: the currency is a 3-letter code such as GTQ", ErrInvalid)
	}
	if utf8.RuneCountInString(strings.TrimSpace(p.QR)) > maxQRText {
		return p, fmt.Errorf("%w: the QR text is longer than %d characters", ErrInvalid, maxQRText)
	}
	p.QR = clean(p.QR, maxQRText)
	accounts := make([]PayAccount, 0, len(p.Accounts))
	for _, a := range p.Accounts {
		a = PayAccount{Bank: clean(a.Bank, 60), Kind: clean(a.Kind, 30), Number: clean(a.Number, 40), Holder: clean(a.Holder, 80)}
		if a.Number == "" && a.Bank == "" {
			continue
		}
		if a.Number == "" {
			return p, fmt.Errorf("%w: the account of %s has no number", ErrInvalid, a.Bank)
		}
		accounts = append(accounts, a)
	}
	if len(accounts) > maxPayAccounts {
		return p, fmt.Errorf("%w: at most %d payment accounts", ErrInvalid, maxPayAccounts)
	}
	p.Accounts = accounts
	if len(p.Accounts) == 0 {
		p.Accounts = nil
	}
	p.QRImage = strings.TrimSpace(p.QRImage)
	if p.QRImage != "" {
		if len(p.QRImage) > maxQRImage {
			return p, fmt.Errorf("%w: the QR picture is larger than %d KB", ErrInvalid, maxQRImage>>10)
		}
		data, ok := "", false
		for _, pre := range qrImagePrefixes {
			if strings.HasPrefix(p.QRImage, pre) {
				data, ok = p.QRImage[len(pre):], true
			}
		}
		if !ok {
			return p, fmt.Errorf("%w: the QR picture must be PNG, JPEG or WebP", ErrInvalid)
		}
		if _, err := base64.StdEncoding.DecodeString(data); err != nil {
			return p, fmt.Errorf("%w: the QR picture is damaged", ErrInvalid)
		}
	}
	return p, nil
}

// withPayment completes a payment statement with Nodo's own payment setup where Argos said nothing. The QR is, in
// order: the one Argos sends, the subscriber's own payment link, the bank's picture, the text set here.
func (m *Module) withPayment(st Statement, sub Subscriber) Statement {
	if st.Screen != ScreenPayment && st.Screen != ScreenReminder {
		return st
	}
	p := m.config().Payment
	if st.Instructions == "" {
		st.Instructions = p.Instructions
	}
	if len(st.Accounts) == 0 {
		st.Accounts = p.Accounts
	}
	if st.QR == "" && st.QRImage == "" {
		switch {
		case st.PaymentLink != "":
			st.QR = st.PaymentLink
		case p.QRImage != "":
			st.QRImage = p.QRImage
		default:
			st.QR = p.QR
		}
	}
	if !sub.Linked() && st.Reference == "" {
		st.Reference = sub.Username // billed by Nodo: the subscriber pays quoting their user
	}
	return st
}
