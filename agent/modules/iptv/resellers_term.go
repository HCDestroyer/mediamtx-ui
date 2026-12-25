package iptv

import (
	"errors"
	"fmt"
	"time"
)

// maxSaleMonths is the longest a reseller sells or renews a line for in one go.
const maxSaleMonths = 36

// ErrNoForever is a line without an end date asked for a package the operator did not price that way.
var ErrNoForever = errors.New("that package is not sold without an end date")

// ErrForeverLine is a renewal of a line that never ends.
var ErrForeverLine = errors.New("the line does not end")

// ErrOperatorLine is a change to a line that is no longer the reseller's to make: the operator cut or cancelled it, or
// Argos bills it.
var ErrOperatorLine = errors.New("the operator cut or cancelled this line: only the operator can change it")

// Term is how long a sale or a renewal lasts: whole months, up to a date (every month begun is charged), or for
// good (a one-time price the operator sets per package; only offered when it set one).
type Term struct {
	Months  int   `json:"months"`
	Until   int64 `json:"until,omitempty"`
	Forever bool  `json:"forever,omitempty"`
}

// monthsLabel is "1 mes" or "N meses", for the history.
func monthsLabel(n int) string {
	if n == 1 {
		return "1 mes"
	}
	return fmt.Sprintf("%d meses", n)
}

// monthsUntil counts the months begun from base to until: 1 for any part of the first month.
func monthsUntil(base time.Time, until int64) int {
	n := 1
	for base.AddDate(0, n, 0).Unix() < until && n <= maxSaleMonths {
		n++
	}
	return n
}

// charge prices a term of a package for a line that ends at expires (0 for a new line) and says when it will end
// (0: never) and how the history names it.
func (r Reseller) charge(pkg int64, now time.Time, expires int64, t Term) (cost, ends int64, label string, err error) {
	var p *ResellerPackage
	for i := range r.Packages {
		if r.Packages[i].ID == pkg {
			p = &r.Packages[i]
		}
	}
	if p == nil {
		return 0, 0, "", ErrNotForSale
	}
	base := now
	if expires > now.Unix() {
		base = time.Unix(expires, 0)
	}
	switch {
	case t.Forever:
		if p.Forever <= 0 {
			return 0, 0, "", ErrNoForever
		}
		return p.Forever, 0, "sin vencimiento", nil
	case t.Until > 0:
		if t.Until <= base.Unix() {
			return 0, 0, "", fmt.Errorf("%w: the date must be after %s", ErrInvalid, base.Format("2006-01-02"))
		}
		months := monthsUntil(base, t.Until)
		if months > maxSaleMonths {
			return 0, 0, "", fmt.Errorf("%w: at most %d months", ErrInvalid, maxSaleMonths)
		}
		return p.Credits * int64(months), t.Until, fmt.Sprintf("hasta el %s (%s)", time.Unix(t.Until, 0).Format("02/01/2006"), monthsLabel(months)), nil
	default:
		if t.Months < 1 || t.Months > maxSaleMonths {
			return 0, 0, "", fmt.Errorf("%w: the months must be 1 to %d", ErrInvalid, maxSaleMonths)
		}
		return p.Credits * int64(t.Months), base.AddDate(0, t.Months, 0).Unix(), monthsLabel(t.Months), nil
	}
}

// upgrade is what moving a line to a dearer package costs for the time it already has paid: the difference for each
// month begun. Without it, years of the cheap package would become years of the dear one for the price of a month.
// Moving to a cheaper one gives nothing back, and a package the reseller no longer sells has no price to compare.
func (r Reseller) upgrade(from, to int64, now time.Time, expires int64) int64 {
	if from == to || expires <= now.Unix() {
		return 0
	}
	price := func(id int64) (int64, bool) {
		for _, p := range r.Packages {
			if p.ID == id {
				return p.Credits, true
			}
		}
		return 0, false
	}
	was, ok1 := price(from)
	is, ok2 := price(to)
	if !ok1 || !ok2 || is <= was {
		return 0
	}
	months := int64(1)
	for now.AddDate(0, int(months), 0).Unix() < expires && months < 1200 {
		months++
	}
	return (is - was) * months
}
