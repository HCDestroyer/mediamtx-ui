package landing

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// sectionKeys are the sections the operator may hide (SECTION_KEYS in src/core/landing/types.ts).
var sectionKeys = []string{"sectors", "solutions", "apps", "steps", "features", "radio", "panel", "downloads", "pricing", "faq", "contact"}

var iconRe = regexp.MustCompile(`^[a-z0-9-]{0,30}$`)

const (
	maxPlans    = 40
	maxCards    = 24
	maxPoints   = 24
	maxFaq      = 40
	maxLinks    = 20
	maxFeatures = 24
)

func tooMany(what string, n int) error {
	return fmt.Errorf("%w: at most %d %s", ErrInvalid, n, what)
}

func cleanList(list []string, n, size int, what string) ([]string, error) {
	if len(list) > n {
		return nil, tooMany(what, n)
	}
	out := make([]string, 0, len(list))
	for _, s := range list {
		if s = cleanText(s, size); s != "" {
			out = append(out, s)
		}
	}
	return out, nil
}

func cleanCards(s CardSection, what string) (CardSection, error) {
	out := CardSection{Title: cleanText(s.Title, 160), Subtitle: cleanText(s.Subtitle, 400), Items: []Card{}}
	if len(s.Items) > maxCards {
		return out, tooMany(what+" cards", maxCards)
	}
	for _, c := range s.Items {
		icon := strings.ToLower(strings.TrimSpace(c.Icon))
		if !iconRe.MatchString(icon) {
			return out, fmt.Errorf("%w: %q is not an icon", ErrInvalid, c.Icon)
		}
		points, err := cleanList(c.Points, 12, 200, what+" card points")
		if err != nil {
			return out, err
		}
		card := Card{Icon: icon, Title: cleanText(c.Title, 120), Text: cleanText(c.Text, 600)}
		if len(points) > 0 {
			card.Points = points
		}
		out.Items = append(out.Items, card)
	}
	return out, nil
}

func cleanPoints(s PointSection, what string) (PointSection, error) {
	points, err := cleanList(s.Points, maxPoints, 200, what+" points")
	return PointSection{Title: cleanText(s.Title, 160), Subtitle: cleanText(s.Subtitle, 400), Points: points}, err
}

// cleanContent checks and trims the landing's content.
func cleanContent(in Content) (Content, error) {
	var c Content
	var err error
	c.SEO.Title, c.SEO.Description = cleanText(in.SEO.Title, 120), cleanText(in.SEO.Description, 300)
	c.Brand.Name, c.Brand.Tagline = cleanText(in.Brand.Name, 60), cleanText(in.Brand.Tagline, 160)
	c.Brand.Logo = strings.TrimSpace(in.Brand.Logo)
	if c.Brand.Logo != "" && !mediaRe.MatchString(c.Brand.Logo) {
		return c, fmt.Errorf("%w: the logo is the name of an uploaded image", ErrInvalid)
	}
	c.Brand.Accent = strings.ToLower(strings.TrimSpace(in.Brand.Accent))
	if !colorRe.MatchString(c.Brand.Accent) {
		return c, fmt.Errorf("%w: the accent color is #rrggbb", ErrInvalid)
	}
	h := in.Hero
	c.Hero.Eyebrow, c.Hero.Title, c.Hero.Highlight = cleanText(h.Eyebrow, 120), cleanText(h.Title, 160), cleanText(h.Highlight, 160)
	c.Hero.Subtitle, c.Hero.PrimaryCta, c.Hero.SecondaryCta = cleanText(h.Subtitle, 600), cleanText(h.PrimaryCta, 40), cleanText(h.SecondaryCta, 40)
	if c.Sectors, err = cleanList(in.Sectors, maxCards, 80, "sectors"); err != nil {
		return c, err
	}
	for _, s := range []struct {
		dst  *CardSection
		src  CardSection
		what string
	}{{&c.Solutions, in.Solutions, "solutions"}, {&c.Apps, in.Apps, "apps"}, {&c.Steps, in.Steps, "steps"}, {&c.Features, in.Features, "features"}} {
		if *s.dst, err = cleanCards(s.src, s.what); err != nil {
			return c, err
		}
	}
	if c.Radio, err = cleanPoints(in.Radio, "radio"); err != nil {
		return c, err
	}
	if c.Panel, err = cleanPoints(in.Panel, "panel"); err != nil {
		return c, err
	}
	c.Downloads.Title, c.Downloads.Subtitle = cleanText(in.Downloads.Title, 160), cleanText(in.Downloads.Subtitle, 400)
	p := in.Pricing
	c.Pricing.Title, c.Pricing.Subtitle, c.Pricing.Note = cleanText(p.Title, 160), cleanText(p.Subtitle, 400), cleanText(p.Note, 400)
	c.Pricing.Currency = cleanText(p.Currency, 8)
	if p.YearlyDiscount < 0 || p.YearlyDiscount > 90 {
		return c, fmt.Errorf("%w: the yearly discount is 0 to 90 %%", ErrInvalid)
	}
	c.Pricing.YearlyDiscount = p.YearlyDiscount
	c.Faq.Title, c.Faq.Items = cleanText(in.Faq.Title, 160), []Faq{}
	if len(in.Faq.Items) > maxFaq {
		return c, tooMany("questions", maxFaq)
	}
	for _, f := range in.Faq.Items {
		if q := cleanText(f.Q, 300); q != "" {
			c.Faq.Items = append(c.Faq.Items, Faq{Q: q, A: cleanBlock(f.A, 2000)})
		}
	}
	k := in.Contact
	c.Contact.Title, c.Contact.Subtitle = cleanText(k.Title, 160), cleanText(k.Subtitle, 400)
	if c.Contact.Email, err = cleanEmail(k.Email); err != nil {
		return c, err
	}
	c.Contact.Phone, c.Contact.Whatsapp = cleanText(k.Phone, 40), cleanText(k.Whatsapp, 40)
	c.Contact.Address, c.Contact.Hours = cleanText(k.Address, 200), cleanText(k.Hours, 120)
	c.Footer.Text, c.Footer.Links = cleanText(in.Footer.Text, 300), []FooterLink{}
	if len(in.Footer.Links) > maxLinks {
		return c, tooMany("footer links", maxLinks)
	}
	for _, l := range in.Footer.Links {
		label := cleanText(l.Label, 60)
		u, err := cleanLink(l.URL)
		if err != nil {
			return c, err
		}
		if label != "" {
			c.Footer.Links = append(c.Footer.Links, FooterLink{Label: label, URL: u})
		}
	}
	c.Sections = map[string]bool{}
	for key, on := range in.Sections {
		if !slices.Contains(sectionKeys, key) {
			return c, fmt.Errorf("%w: %q is not a section", ErrInvalid, key)
		}
		c.Sections[key] = on
	}
	return normalizeContent(c), nil
}

// cleanPlans checks and trims the whole list of plans.
func cleanPlans(in []Plan) ([]Plan, error) {
	if len(in) > maxPlans {
		return nil, tooMany("plans", maxPlans)
	}
	out := make([]Plan, 0, len(in))
	seen := map[string]bool{}
	for _, p := range in {
		p.ID = strings.TrimSpace(p.ID)
		if !idRe.MatchString(p.ID) {
			return nil, fmt.Errorf("%w: the plan id %q is 1 to 40 lower case letters, digits or dashes", ErrInvalid, p.ID)
		}
		if seen[p.ID] {
			return nil, fmt.Errorf("%w: two plans with the id %q", ErrInvalid, p.ID)
		}
		seen[p.ID] = true
		p.Name, p.Category, p.Tagline, p.Cta = cleanText(p.Name, 80), cleanText(p.Category, 60), cleanText(p.Tagline, 160), cleanText(p.Cta, 40)
		if p.Name == "" {
			return nil, fmt.Errorf("%w: the plan %q has no name", ErrInvalid, p.ID)
		}
		if p.Price < 0 || p.Setup < 0 || p.Price > 1e9 || p.Setup > 1e9 {
			return nil, fmt.Errorf("%w: the prices of %q are 0 or more", ErrInvalid, p.ID)
		}
		p.Price, p.Setup = roundCents(p.Price), roundCents(p.Setup)
		if p.Period != "month" && p.Period != "year" && p.Period != "once" {
			return nil, fmt.Errorf("%w: the period of %q is month, year or once", ErrInvalid, p.ID)
		}
		var err error
		if p.Features, err = cleanList(p.Features, maxFeatures, 160, "features per plan"); err != nil {
			return nil, err
		}
		if p.PayLink, err = cleanURL(p.PayLink, "the payment link of "+p.ID); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// cleanPayments checks and trims the payment settings.
func cleanPayments(in PaymentSettings) (PaymentSettings, error) {
	var p PaymentSettings
	var err error
	p.Transfer.Enabled, p.Transfer.Details = in.Transfer.Enabled, cleanBlock(in.Transfer.Details, 2000)
	p.Link.Enabled, p.Link.Label = in.Link.Enabled, cleanText(in.Link.Label, 60)
	if p.Link.URL, err = cleanURL(in.Link.URL, "the payment link"); err != nil {
		return p, err
	}
	p.Contact.Enabled, p.Contact.Label = in.Contact.Enabled, cleanText(in.Contact.Label, 60)
	return p, nil
}
