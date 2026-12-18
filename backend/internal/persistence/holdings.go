package persistence

import (
	"context"
	"maps"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"portfolio-dashboard/internal/domain"
)

// HoldingStore owns the holdings collection. Every method is scoped by owner
// user_id (DD-001 §6.1): there is no way to read or write a holding without
// naming whose it is, so cross-user access is impossible by construction.
type HoldingStore struct {
	col *mongo.Collection
}

// scopedFilter composes a holdings filter that always pins user_id, merging
// any extra predicates (e.g. an _id).
func scopedFilter(uid primitive.ObjectID, extra bson.M) bson.M {
	f := bson.M{"user_id": uid}
	maps.Copy(f, extra)
	return f
}

// ListByUser returns uid's holdings sorted by script name.
func (s *HoldingStore) ListByUser(ctx context.Context, uid primitive.ObjectID) ([]domain.Holding, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	opts := options.Find().SetSort(bson.D{{Key: "script", Value: 1}})
	cur, err := s.col.Find(ctx, scopedFilter(uid, nil), opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	var holdings []domain.Holding
	if err := cur.All(ctx, &holdings); err != nil {
		return nil, err
	}
	return holdings, nil
}

// GetScoped returns the holding owned by uid with the given id, or ErrNotFound
// (which also covers a holding owned by someone else — no enumeration).
func (s *HoldingStore) GetScoped(ctx context.Context, uid, id primitive.ObjectID) (domain.Holding, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	var holding domain.Holding
	err := s.col.FindOne(ctx, scopedFilter(uid, bson.M{"_id": id})).Decode(&holding)
	if err != nil {
		return domain.Holding{}, translateFindErr(err)
	}
	return holding, nil
}

// Insert stores a new holding (its UserID must already be set).
func (s *HoldingStore) Insert(ctx context.Context, h domain.Holding) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	_, err := s.col.InsertOne(ctx, h)
	return err
}

// UpdateScopedAndReturn applies set to the holding owned by userId and returns
// the post-update document in one round-trip (FindOneAndUpdate with
// ReturnDocument=After). Returns ErrNotFound when no holding matched the
// owner-scoped filter — either the id is wrong or the caller does not own
// it; both cases collapse to 404 at the handler.
func (s *HoldingStore) UpdateScopedAndReturn(ctx context.Context, userId, id primitive.ObjectID, set bson.D) (domain.Holding, error) {
	return s.findAndSet(ctx, scopedFilter(userId, bson.M{"_id": id}), set)
}

// SetClassification stores a Yahoo lookup's classification on the holding
// owned by userId, but only while the holding is still what the lookup was
// made for (compare-and-set): the same symbol and type, and the classification
// it had when the lookup started (expected, matched by checked_at; nil or a
// zero checked_at means none was stored). A lookup that raced a symbol or type change, or an owner's
// confirmation, never overwrites the newer result, so a stock sector cannot
// land on a fund. Returns ErrNotFound when no holding matched.
func (s *HoldingStore) SetClassification(ctx context.Context, userId, id primitive.ObjectID, symbol, holdingType string, expected *domain.Classification, classification domain.Classification) (domain.Holding, error) {
	filter := bson.M{"_id": id, "symbol": symbol, "type": holdingType, "classification.checked_at": bson.M{"$exists": false}}
	if expected != nil && !expected.CheckedAt.IsZero() {
		filter["classification.checked_at"] = expected.CheckedAt
	}
	return s.findAndSet(ctx, scopedFilter(userId, filter), bson.M{"classification": classification})
}

// ConfirmClassification stores the owner's classification and the type they
// chose on the holding owned by userId, while its symbol is still symbol: a
// confirmation for an earlier symbol never lands on a renamed holding. Returns
// ErrNotFound when no holding matched.
func (s *HoldingStore) ConfirmClassification(ctx context.Context, userId, id primitive.ObjectID, symbol, holdingType string, classification domain.Classification) (domain.Holding, error) {
	return s.findAndSet(ctx, scopedFilter(userId, bson.M{"_id": id, "symbol": symbol}), bson.M{"type": holdingType, "classification": classification})
}

// findAndSet applies $set to the single holding matching filter and returns
// the post-update document, or ErrNotFound when nothing matched.
func (s *HoldingStore) findAndSet(ctx context.Context, filter bson.M, set any) (domain.Holding, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()

	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var out domain.Holding
	err := s.col.FindOneAndUpdate(ctx, filter, bson.M{"$set": set}, opts).Decode(&out)
	if err != nil {
		return domain.Holding{}, translateFindErr(err)
	}
	return out, nil
}

// DeleteScoped removes the holding owned by uid. It returns false when nothing
// matched.
func (s *HoldingStore) DeleteScoped(ctx context.Context, uid, id primitive.ObjectID) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	res, err := s.col.DeleteOne(ctx, scopedFilter(uid, bson.M{"_id": id}))
	if err != nil {
		return false, err
	}
	return res.DeletedCount > 0, nil
}

// DeleteByUser removes every holding owned by uid (used when a user is
// permanently deleted).
func (s *HoldingStore) DeleteByUser(ctx context.Context, uid primitive.ObjectID) error {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	_, err := s.col.DeleteMany(ctx, bson.M{"user_id": uid})
	return err
}

// UpsertByScript inserts the holding, or replaces the existing one owned by the
// same user with the same script. The match is owner-scoped via scopedFilter,
// so the invariant "no write without naming the owner" still holds. Used by the
// copy-holdings migration to mirror a portfolio into another database
// idempotently (re-running upserts rather than duplicating). Returns true when a
// new document was inserted (as opposed to an existing one replaced).
func (s *HoldingStore) UpsertByScript(ctx context.Context, h domain.Holding) (inserted bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()

	// Let the upsert mint a fresh _id on insert and keep the matched _id on
	// replace; carrying a source _id would clash with the destination's.
	h.ID = primitive.NilObjectID
	res, err := s.col.ReplaceOne(ctx,
		scopedFilter(h.UserID, bson.M{"script": h.Script}),
		h,
		options.Replace().SetUpsert(true),
	)
	if err != nil {
		return false, err
	}
	return res.UpsertedCount > 0, nil
}

// AssignUnownedTo stamps every legacy holding that has no owner with uid. It
// returns the matched and modified counts. Used once by the migration that
// backfills pre-auth data (DD-001 §10); this is the only unscoped write the
// holdings store allows.
func (s *HoldingStore) AssignUnownedTo(ctx context.Context, uid primitive.ObjectID) (matched, modified int64, err error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	res, err := s.col.UpdateMany(ctx,
		bson.M{"user_id": bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"user_id": uid}},
	)
	if err != nil {
		return 0, 0, err
	}
	return res.MatchedCount, res.ModifiedCount, nil
}

// CanonicalizeCurrency rewrites every non-canonical holding currency to its
// canonical code (persistence/currency.go). Returns the number changed.
func (s *HoldingStore) CanonicalizeCurrency(ctx context.Context) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	result, err := s.col.UpdateMany(ctx, nonCanonicalCurrency, canonicalCurrencyUpdate)
	if err != nil {
		return 0, err
	}
	return result.ModifiedCount, nil
}

// SetSchemeCodeForSymbol stamps schemeCode onto the holding, but only while
// its symbol still matches — a compare-and-set that prevents a concurrent
// symbol edit from associating the wrong fund's AMFI code with the new symbol.
// Returns ErrNotFound when nothing matched (symbol changed, wrong owner, or
// wrong id); callers should treat ErrNotFound as a benign race, not an error.
func (s *HoldingStore) SetSchemeCodeForSymbol(ctx context.Context, userId, id primitive.ObjectID, symbol string, schemeCode int) (domain.Holding, error) {
	return s.findAndSet(ctx, scopedFilter(userId, bson.M{"_id": id, "symbol": symbol}), bson.M{"scheme_code": schemeCode})
}

// SetSchemeCode stamps schemeCode onto the holding owned by userId.
// Used by the scheme_code backfill migration; does not return the updated doc.
func (s *HoldingStore) SetSchemeCode(ctx context.Context, userId, id primitive.ObjectID, schemeCode int) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	res, err := s.col.UpdateOne(ctx,
		scopedFilter(userId, bson.M{"_id": id}),
		bson.M{"$set": bson.M{"scheme_code": schemeCode}},
	)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// ListMFWithoutSchemeCode returns all holdings for userId that are Indian MF
// symbols (.BO or .NS suffix) and have no scheme_code stored yet.
func (s *HoldingStore) ListMFWithoutSchemeCode(ctx context.Context, userId primitive.ObjectID) ([]domain.Holding, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	filter := scopedFilter(userId, bson.M{
		"type":        bson.M{"$in": []string{"etf", "mutual_fund"}},
		"symbol":      bson.M{"$regex": `\.(BO|NS)$`},
		"scheme_code": bson.M{"$exists": false},
	})
	cur, err := s.col.Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var holdings []domain.Holding
	if err := cur.All(ctx, &holdings); err != nil {
		return nil, err
	}
	return holdings, nil
}

// CountCreatedInRange returns the number of holdings owned by userId whose
// created_at falls in [from, to] inclusive.
func (s *HoldingStore) CountCreatedInRange(ctx context.Context, userId primitive.ObjectID, from, to time.Time) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	return s.col.CountDocuments(ctx, scopedFilter(userId, bson.M{
		"created_at": bson.M{"$gte": from, "$lte": to},
	}))
}

// MoveAliases makes keys aliases of holdingId only: pulled from userId's
// other holdings, added to this one (DD-005 §2.3).
func (s *HoldingStore) MoveAliases(ctx context.Context, userId, holdingId primitive.ObjectID, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	if _, err := s.col.UpdateMany(ctx,
		scopedFilter(userId, bson.M{"_id": bson.M{"$ne": holdingId}}),
		bson.M{"$pull": bson.M{"aliases": bson.M{"$in": keys}}}); err != nil {
		return err
	}
	_, err := s.col.UpdateOne(ctx,
		scopedFilter(userId, bson.M{"_id": holdingId}),
		bson.M{"$addToSet": bson.M{"aliases": bson.M{"$each": keys}}})
	return err
}

// SymbolCount is a held symbol and how many users hold it.
type SymbolCount struct {
	Symbol  string `bson:"_id"`
	Holders int    `bson:"holders"`
	// Name is the script name most holders typed for the symbol (display
	// only; lookup stays by symbol). Empty when no holder named it.
	Name  string       `bson:"-"`
	Votes []ScriptVote `bson:"scripts"`
}

// ScriptVote is one holding's script name and its owner.
type ScriptVote struct {
	UserId primitive.ObjectID `bson:"user"`
	Script string             `bson:"script"`
}

// CommonScript picks the script name to show for a symbol several users
// named differently: the name most holders typed, compared
// case-insensitively after trimming, ties broken alphabetically so the
// choice is stable. A user counts once per name however many holdings of the
// symbol they have, so duplicates can't outvote other holders. The spelling
// returned is the first one seen for the winning name.
func CommonScript(votes []ScriptVote) string {
	counts := make(map[string]int)
	spelling := make(map[string]string)
	counted := make(map[ScriptVote]bool)
	for _, vote := range votes {
		trimmed := strings.TrimSpace(vote.Script)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if counted[ScriptVote{UserId: vote.UserId, Script: key}] {
			continue
		}
		counted[ScriptVote{UserId: vote.UserId, Script: key}] = true
		counts[key]++
		if _, seen := spelling[key]; !seen {
			spelling[key] = trimmed
		}
	}
	best := ""
	for key, count := range counts {
		if best == "" || count > counts[best] || (count == counts[best] && key < best) {
			best = key
		}
	}
	return spelling[best]
}

// HeldSymbols lists every symbol any user holds, upper-cased, with its
// holder count. Unscoped on purpose: only the super admin's Logos page
// (DD-020 §1.3) calls it, after its role check.
func (s *HoldingStore) HeldSymbols(ctx context.Context) ([]SymbolCount, error) {
	return s.heldSymbols(ctx, "")
}

// SymbolName is the script name to show for symbol (already upper-cased):
// the name most users who hold it typed, empty when none did. Unscoped like
// HeldSymbols; LogoService calls it to name a company a suggestion creates,
// so a suggestion is named by the same rule as the New tab.
func (s *HoldingStore) SymbolName(ctx context.Context, symbol string) (string, error) {
	counts, err := s.heldSymbols(ctx, symbol)
	if err != nil || len(counts) == 0 {
		return "", err
	}
	return counts[0].Name, nil
}

// heldSymbols groups holdings by normalized symbol; only restricts it to one
// symbol when non-empty.
func (s *HoldingStore) heldSymbols(ctx context.Context, only string) ([]SymbolCount, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	symbolFilter := bson.M{"$ne": ""}
	if only != "" {
		symbolFilter = bson.M{"$eq": only}
	}
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"symbol": bson.M{"$nin": bson.A{"", nil}}}}},
		{{Key: "$group", Value: bson.M{"_id": bson.M{"$toUpper": bson.M{"$trim": bson.M{"input": "$symbol"}}}, "users": bson.M{"$addToSet": "$user_id"}, "scripts": bson.M{"$push": bson.M{"user": "$user_id", "script": "$script"}}}}},
		{{Key: "$match", Value: bson.M{"_id": symbolFilter}}},
		{{Key: "$project", Value: bson.M{"holders": bson.M{"$size": "$users"}, "scripts": 1}}},
		{{Key: "$sort", Value: bson.M{"_id": 1}}},
	}
	cursor, err := s.col.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	var out []SymbolCount
	if err := cursor.All(ctx, &out); err != nil {
		return nil, err
	}
	for index := range out {
		out[index].Name = CommonScript(out[index].Votes)
		out[index].Votes = nil
	}
	return out, nil
}
