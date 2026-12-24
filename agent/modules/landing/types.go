package landing

// The JSON shapes of src/core/landing/types.ts.

// Card is a card of a list section; Icon is a key of the landing's icon set.
type Card struct {
	Icon   string   `json:"icon"`
	Title  string   `json:"title"`
	Text   string   `json:"text"`
	Points []string `json:"points,omitempty"`
}

// Faq is a question and its answer.
type Faq struct {
	Q string `json:"q"`
	A string `json:"a"`
}

// FooterLink is a link of the footer.
type FooterLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// CardSection is a section made of cards.
type CardSection struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	Items    []Card `json:"items"`
}

// PointSection is a section made of bullet points.
type PointSection struct {
	Title    string   `json:"title"`
	Subtitle string   `json:"subtitle"`
	Points   []string `json:"points"`
}

// Content is everything the landing page shows (LandingContent in src/core/landing/types.ts).
type Content struct {
	SEO struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	} `json:"seo"`
	Brand struct {
		Name    string `json:"name"`
		Tagline string `json:"tagline"`
		Logo    string `json:"logo"`
		Accent  string `json:"accent"`
	} `json:"brand"`
	Hero struct {
		Eyebrow      string `json:"eyebrow"`
		Title        string `json:"title"`
		Highlight    string `json:"highlight"`
		Subtitle     string `json:"subtitle"`
		PrimaryCta   string `json:"primaryCta"`
		SecondaryCta string `json:"secondaryCta"`
	} `json:"hero"`
	Sectors   []string     `json:"sectors"`
	Solutions CardSection  `json:"solutions"`
	Apps      CardSection  `json:"apps"`
	Steps     CardSection  `json:"steps"`
	Features  CardSection  `json:"features"`
	Radio     PointSection `json:"radio"`
	Panel     PointSection `json:"panel"`
	// Downloads is the heading of the downloads; the downloads themselves are apart.
	Downloads struct {
		Title    string `json:"title"`
		Subtitle string `json:"subtitle"`
	} `json:"downloads"`
	Pricing struct {
		Title          string  `json:"title"`
		Subtitle       string  `json:"subtitle"`
		Currency       string  `json:"currency"`
		YearlyDiscount float64 `json:"yearlyDiscount"`
		Note           string  `json:"note"`
	} `json:"pricing"`
	Faq struct {
		Title string `json:"title"`
		Items []Faq  `json:"items"`
	} `json:"faq"`
	Contact struct {
		Title    string `json:"title"`
		Subtitle string `json:"subtitle"`
		Email    string `json:"email"`
		Phone    string `json:"phone"`
		Whatsapp string `json:"whatsapp"`
		Address  string `json:"address"`
		Hours    string `json:"hours"`
	} `json:"contact"`
	Footer struct {
		Text  string       `json:"text"`
		Links []FooterLink `json:"links"`
	} `json:"footer"`
	Sections map[string]bool `json:"sections"`
}

// Plan is a plan the landing sells; Price 0 is «A cotizar» and only takes a request.
type Plan struct {
	ID          string   `json:"id"`
	Category    string   `json:"category"`
	Name        string   `json:"name"`
	Tagline     string   `json:"tagline"`
	Price       float64  `json:"price"`
	Period      string   `json:"period"` // month | year | once
	Setup       float64  `json:"setup"`
	Features    []string `json:"features"`
	Highlighted bool     `json:"highlighted"`
	Cta         string   `json:"cta"`
	PayLink     string   `json:"payLink"`
	Active      bool     `json:"active"`
}

// PaymentSettings are the ways a customer may pay an order.
type PaymentSettings struct {
	Transfer struct {
		Enabled bool   `json:"enabled"`
		Details string `json:"details"`
	} `json:"transfer"`
	Link struct {
		Enabled bool   `json:"enabled"`
		Label   string `json:"label"`
		URL     string `json:"url"`
	} `json:"link"`
	Contact struct {
		Enabled bool   `json:"enabled"`
		Label   string `json:"label"`
	} `json:"contact"`
}

// Notify is where the new requests, orders and receipts are announced. The token is a secret: the panel only learns
// whether it is set.
type Notify struct {
	TelegramChat  string `json:"telegramChat"`
	TelegramToken string `json:"telegramToken,omitempty"`
	Webhook       string `json:"webhook"`
}

// Settings are the site's settings; Enabled off sends the root of the service straight to the panel.
type Settings struct {
	Enabled  bool            `json:"enabled"`
	Payments PaymentSettings `json:"payments"`
	Notify   Notify          `json:"notify"`
}

// Lead is a request sent from the contact form.
type Lead struct {
	ID       string `json:"id"`
	Created  int64  `json:"created"`
	Name     string `json:"name"`
	Company  string `json:"company"`
	Email    string `json:"email"`
	Phone    string `json:"phone"`
	Interest string `json:"interest"`
	Message  string `json:"message"`
	Status   string `json:"status"` // new | contacted | closed
	Note     string `json:"note"`
}

// OrderEvent is a status change of an order.
type OrderEvent struct {
	At     int64  `json:"at"`
	Status string `json:"status"`
	By     string `json:"by"` // "cliente", an account name, or "sistema"
}

// Customer is who placed an order.
type Customer struct {
	Name    string `json:"name"`
	Company string `json:"company"`
	Email   string `json:"email"`
	Phone   string `json:"phone"`
}

// Receipt is the payment receipt a customer uploaded (<data>/landing-receipts/<order id>).
type Receipt struct {
	Type string `json:"type"`
	Size int64  `json:"size"`
	At   int64  `json:"at"`
}

// Order is a plan ordered from the landing.
type Order struct {
	ID       string       `json:"id"`
	Ref      string       `json:"ref"`
	Created  int64        `json:"created"`
	Updated  int64        `json:"updated"`
	Plan     string       `json:"plan"`
	PlanName string       `json:"planName"`
	Period   string       `json:"period"`
	Yearly   bool         `json:"yearly"`
	Total    float64      `json:"total"`
	Currency string       `json:"currency"`
	Method   string       `json:"method"` // transfer | link | contact
	Customer Customer     `json:"customer"`
	Message  string       `json:"message"`
	Status   string       `json:"status"` // pending | review | paid | rejected | cancelled
	Receipt  *Receipt     `json:"receipt,omitempty"`
	Note     string       `json:"note"`
	History  []OrderEvent `json:"history"`
}

// storedOrder is an order as the state file keeps it: with the SHA-256 of the token its customer holds.
type storedOrder struct {
	Order
	TokenHash string `json:"tokenHash"`
}
