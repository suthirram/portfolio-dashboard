package persistence

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"portfolio-dashboard/internal/domain"
)

// TransactionStore owns the transactions collection. Like HoldingStore, every
// method is scoped by owner user_id (DD-001 §6.1) via scopedFilter, so a
// transaction can never be read or written without naming whose it is.
type TransactionStore struct {
	col *mongo.Collection
}

// replayOrder is the ledger's replay order: trade date, then insertion time.
var replayOrder = bson.D{{Key: "date", Value: 1}, {Key: "created_at", Value: 1}}

// dividendOrder extends replayOrder with _id: one import batch shares one
// created_at, and _id (assigned in sheet order) keeps the sheet's order.
var dividendOrder = bson.D{{Key: "date", Value: -1}, {Key: "created_at", Value: -1}, {Key: "_id", Value: 1}}

// find runs a query and decodes every match in the given order.
func (s *TransactionStore) find(ctx context.Context, filter bson.M, sort bson.D) ([]domain.Transaction, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	cursor, err := s.col.Find(ctx, filter, options.Find().SetSort(sort))
	if err != nil {
		return nil, err
	}
	defer func() { _ = cursor.Close(ctx) }()

	var txns []domain.Transaction
	if err := cursor.All(ctx, &txns); err != nil {
		return nil, err
	}
	return txns, nil
}

// ListByHolding returns userId's transactions for one holding in replay order.
func (s *TransactionStore) ListByHolding(ctx context.Context, userId, holdingId primitive.ObjectID) ([]domain.Transaction, error) {
	return s.find(ctx, scopedFilter(userId, bson.M{"holding_id": holdingId}), replayOrder)
}

// ListByUser returns every transaction owned by userId in replay order.
func (s *TransactionStore) ListByUser(ctx context.Context, userId primitive.ObjectID) ([]domain.Transaction, error) {
	return s.find(ctx, scopedFilter(userId, nil), replayOrder)
}

// ListByUserInRange returns userId's transactions with date in [from, to]
// inclusive, in replay order. Used by RecapService to scan a year window.
func (s *TransactionStore) ListByUserInRange(ctx context.Context, userId primitive.ObjectID, from, to time.Time) ([]domain.Transaction, error) {
	return s.find(ctx, scopedFilter(userId, bson.M{
		"date": bson.M{"$gte": from, "$lte": to},
	}), replayOrder)
}

// ListDividends returns userId's dividend events in one currency, in tab order.
// Stored currencies are canonical (ledgerCurrency), so the filter is exact.
func (s *TransactionStore) ListDividends(ctx context.Context, userId primitive.ObjectID, currency string) ([]domain.Transaction, error) {
	return s.find(ctx, scopedFilter(userId, bson.M{
		"type": string(domain.TxnDividend), "currency": currency,
	}), dividendOrder)
}

// ListAllDividends returns every dividend event of userId in tab order — the
// History overlay's input.
func (s *TransactionStore) ListAllDividends(ctx context.Context, userId primitive.ObjectID) ([]domain.Transaction, error) {
	return s.find(ctx, scopedFilter(userId, bson.M{"type": string(domain.TxnDividend)}), dividendOrder)
}

// ListDividendsByHoldings returns the dividend events of the given holdings
// with from ≤ date ≤ to — the duplicate window of an import.
func (s *TransactionStore) ListDividendsByHoldings(ctx context.Context, userId primitive.ObjectID, holdingIds []primitive.ObjectID, from, to time.Time) ([]domain.Transaction, error) {
	return s.find(ctx, scopedFilter(userId, bson.M{
		"type":       string(domain.TxnDividend),
		"holding_id": bson.M{"$in": holdingIds},
		"date":       bson.M{"$gte": from, "$lte": to},
	}), dividendOrder)
}

// ListTradesByHoldings returns the buy and sell events of the given holdings
// with from ≤ date ≤ to — the replace window of a trades import.
func (s *TransactionStore) ListTradesByHoldings(ctx context.Context, userId primitive.ObjectID, holdingIds []primitive.ObjectID, from, to time.Time) ([]domain.Transaction, error) {
	return s.find(ctx, scopedFilter(userId, bson.M{
		"type":       bson.M{"$in": []string{string(domain.TxnBuy), string(domain.TxnSell)}},
		"holding_id": bson.M{"$in": holdingIds},
		"date":       bson.M{"$gte": from, "$lte": to},
	}), dividendOrder)
}

// OpeningsByUser returns uid's opening events keyed by holding id (one per
// holding — the opening is seeded once). Used to enrich the holdings list with
// each holding's opening-date status in a single query.
func (s *TransactionStore) OpeningsByUser(ctx context.Context, uid primitive.ObjectID) (map[primitive.ObjectID]domain.Transaction, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	cur, err := s.col.Find(ctx, scopedFilter(uid, bson.M{"type": string(domain.TxnOpening)}))
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	var txns []domain.Transaction
	if err := cur.All(ctx, &txns); err != nil {
		return nil, err
	}
	out := make(map[primitive.ObjectID]domain.Transaction, len(txns))
	for _, t := range txns {
		out[t.HoldingID] = t
	}
	return out, nil
}

// OpeningByHolding returns the opening event of one holding owned by uid, or
// ErrNotFound when the holding has none. Single-holding counterpart of
// OpeningsByUser so a point read doesn't scan the user's whole ledger.
func (s *TransactionStore) OpeningByHolding(ctx context.Context, uid, holdingID primitive.ObjectID) (domain.Transaction, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	var t domain.Transaction
	err := s.col.FindOne(ctx, scopedFilter(uid, bson.M{
		"type":       string(domain.TxnOpening),
		"holding_id": holdingID,
	})).Decode(&t)
	if err != nil {
		return domain.Transaction{}, translateFindErr(err)
	}
	return t, nil
}

// GetScoped returns the transaction owned by uid with the given id, or
// ErrNotFound (also covering a transaction owned by someone else).
func (s *TransactionStore) GetScoped(ctx context.Context, uid, id primitive.ObjectID) (domain.Transaction, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	var t domain.Transaction
	err := s.col.FindOne(ctx, scopedFilter(uid, bson.M{"_id": id})).Decode(&t)
	if err != nil {
		return domain.Transaction{}, translateFindErr(err)
	}
	return t, nil
}

// Insert stores a new transaction (its UserID and HoldingID must already be set).
func (s *TransactionStore) Insert(ctx context.Context, t domain.Transaction) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	_, err := s.col.InsertOne(ctx, t)
	return err
}

// UpdateScopedAndReturn applies set to the transaction owned by uid and returns
// the post-update document. Returns ErrNotFound when nothing matched.
func (s *TransactionStore) UpdateScopedAndReturn(ctx context.Context, uid, id primitive.ObjectID, set bson.D) (domain.Transaction, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()

	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var out domain.Transaction
	err := s.col.FindOneAndUpdate(ctx,
		scopedFilter(uid, bson.M{"_id": id}),
		bson.M{"$set": set},
		opts,
	).Decode(&out)
	if err != nil {
		return domain.Transaction{}, translateFindErr(err)
	}
	return out, nil
}

// DeleteScoped removes the transaction owned by uid. Returns false when nothing
// matched.
func (s *TransactionStore) DeleteScoped(ctx context.Context, uid, id primitive.ObjectID) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	res, err := s.col.DeleteOne(ctx, scopedFilter(uid, bson.M{"_id": id}))
	if err != nil {
		return false, err
	}
	return res.DeletedCount > 0, nil
}

// DeleteByHolding removes every transaction for one holding (cascade when the
// holding is deleted).
func (s *TransactionStore) DeleteByHolding(ctx context.Context, uid, holdingID primitive.ObjectID) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	_, err := s.col.DeleteMany(ctx, scopedFilter(uid, bson.M{"holding_id": holdingID}))
	return err
}

// DeleteByUser removes every transaction owned by uid (cascade on user delete).
func (s *TransactionStore) DeleteByUser(ctx context.Context, uid primitive.ObjectID) error {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	_, err := s.col.DeleteMany(ctx, bson.M{"user_id": uid})
	return err
}

// HasAny reports whether the holding already has any transaction. Used by the
// holdings→transactions migration as its idempotency guard.
func (s *TransactionStore) HasAny(ctx context.Context, uid, holdingID primitive.ObjectID) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	err := s.col.FindOne(ctx, scopedFilter(uid, bson.M{"holding_id": holdingID})).Err()
	if err != nil {
		if err == mongo.ErrNoDocuments {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// SetCurrencyByHolding rewrites the denormalised currency on every event of
// one holding, so the ledger follows a holding's currency change.
func (s *TransactionStore) SetCurrencyByHolding(ctx context.Context, userId, holdingId primitive.ObjectID, currency string) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	_, err := s.col.UpdateMany(ctx,
		scopedFilter(userId, bson.M{"holding_id": holdingId}),
		bson.M{"$set": bson.M{"currency": currency}})
	return err
}

// CanonicalizeCurrency rewrites every non-canonical ledger event currency to
// its canonical code (persistence/currency.go). Returns the number changed.
func (s *TransactionStore) CanonicalizeCurrency(ctx context.Context) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	result, err := s.col.UpdateMany(ctx, nonCanonicalCurrency, canonicalCurrencyUpdate)
	if err != nil {
		return 0, err
	}
	return result.ModifiedCount, nil
}

// InsertMany inserts txns in order; ordered so a failure stops at that row
// (inside the import transaction the whole batch then rolls back).
func (s *TransactionStore) InsertMany(ctx context.Context, txns []domain.Transaction) error {
	if len(txns) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	docs := make([]any, len(txns))
	for i := range txns {
		docs[i] = txns[i]
	}
	_, err := s.col.InsertMany(ctx, docs, options.InsertMany().SetOrdered(true))
	return err
}

// UnsetImport removes the import sub-document from every transaction that
// carries one (owner-agnostic; migration 20261202_01).
func (s *TransactionStore) UnsetImport(ctx context.Context) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	result, err := s.col.UpdateMany(ctx,
		bson.M{"import": bson.M{"$exists": true}},
		bson.M{"$unset": bson.M{"import": ""}},
	)
	if err != nil {
		return 0, err
	}
	return result.ModifiedCount, nil
}

// DeleteDividends removes userId's dividend events in one currency and
// returns the holdings they belonged to, for recompute.
func (s *TransactionStore) DeleteDividends(ctx context.Context, userId primitive.ObjectID, currency string) ([]primitive.ObjectID, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	filter := scopedFilter(userId, bson.M{"type": string(domain.TxnDividend), "currency": currency})
	distinctIds, err := s.col.Distinct(ctx, "holding_id", filter)
	if err != nil {
		return nil, 0, err
	}
	holdingIds := make([]primitive.ObjectID, 0, len(distinctIds))
	for _, value := range distinctIds {
		if holdingId, ok := value.(primitive.ObjectID); ok {
			holdingIds = append(holdingIds, holdingId)
		}
	}
	result, err := s.col.DeleteMany(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	return holdingIds, result.DeletedCount, nil
}
