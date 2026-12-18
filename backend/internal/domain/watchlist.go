package domain

import (
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

// WatchlistLimit is the hard cap on one user's watchlist (PRD-021 §4.3).
const WatchlistLimit = 50

// Index names the store tells apart when an insert hits a duplicate key
// (DD-021 §3): the same symbol twice is a conflict, a taken slot means "try
// the next slot". Shared by db.EnsureIndexes and persistence.WatchlistStore.
const (
	WatchlistSymbolIndex = "watchlist_user_symbol"
	WatchlistSlotIndex   = "watchlist_user_slot"
)

// WatchlistEntry is one symbol a user watches. It is not a holding: nothing
// that sums holdings reads it.
type WatchlistEntry struct {
	Id     primitive.ObjectID `bson:"_id,omitempty"`
	UserId primitive.ObjectID `bson:"user_id"`
	// Symbol is stored in CanonicalSymbol form (trimmed, upper-case).
	Symbol string `bson:"symbol"`
	// Name is Yahoo's long name at add time; it names the Logos New row.
	Name      string    `bson:"name"`
	CreatedAt time.Time `bson:"created_at"`
	// Slot is 1..WatchlistLimit; a unique (user_id, slot) index makes the
	// database enforce the cap even for concurrent adds of different symbols.
	Slot int `bson:"slot"`
	// AddedPrice is the raw listing price at add time, in AddedCurrency;
	// nil on entries that predate it. "Change since added" compares raw to raw.
	AddedPrice    *float64 `bson:"added_price,omitempty"`
	AddedCurrency string   `bson:"added_currency,omitempty"`
}
