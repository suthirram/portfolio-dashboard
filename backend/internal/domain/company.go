package domain

import (
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

// LogoState is a company's stored logo state (DD-020 §1.1). The UI's
// "Removed" is LogoDecided with no MediaId.
type LogoState string

const (
	LogoNone    LogoState = "none"    // no logo; open for one suggestion
	LogoPending LogoState = "pending" // a user's suggestion awaits review
	LogoDecided LogoState = "decided" // the super admin's call; final
)

// LogoDisplay is the derived four-way state the UI shows (DD-020 §1.1).
type LogoDisplay string

const (
	DisplayNew     LogoDisplay = "new"
	DisplayPending LogoDisplay = "pending"
	DisplayDecided LogoDisplay = "decided"
	DisplayRemoved LogoDisplay = "removed"
)

// PendingLogo is a user's suggestion awaiting super-admin review.
type PendingLogo struct {
	MediaId     primitive.ObjectID `bson:"media_id"`
	SubmittedBy primitive.ObjectID `bson:"submitted_by"`
	SubmittedAt time.Time          `bson:"submitted_at"`
}

// Company owns one logo and the symbols that resolve to it. A symbol
// belongs to at most one company (unique index on symbols).
type Company struct {
	Id        primitive.ObjectID  `bson:"_id,omitempty"`
	Name      string              `bson:"name"`
	Symbols   []string            `bson:"symbols"` // NormalizeSymbol form, at least one
	State     LogoState           `bson:"state"`
	MediaId   *primitive.ObjectID `bson:"media_id,omitempty"` // live logo; Decided only
	Pending   *PendingLogo        `bson:"pending,omitempty"`  // set iff State == LogoPending
	DecidedBy *primitive.ObjectID `bson:"decided_by,omitempty"`
	DecidedAt *time.Time          `bson:"decided_at,omitempty"`
	CreatedAt time.Time           `bson:"created_at"`
	UpdatedAt time.Time           `bson:"updated_at"`
}

// Display derives the UI state. A nil company (unknown symbol) is New.
func (c *Company) Display() LogoDisplay {
	switch {
	case c == nil || c.State == LogoNone:
		return DisplayNew
	case c.State == LogoPending:
		return DisplayPending
	case c.MediaId != nil:
		return DisplayDecided
	default:
		return DisplayRemoved
	}
}

// NormalizeSymbol is the one canonical key for a symbol: trimmed and
// upper-cased, so "jpl.ns" and "JPL.NS" resolve to the same company.
func NormalizeSymbol(symbol string) string {
	return strings.ToUpper(strings.TrimSpace(symbol))
}
