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

// CompanyStore owns the companies collection (DD-020 §1.1). Symbols are
// stored in domain.NormalizeSymbol form; callers pass normalized keys.
type CompanyStore struct {
	col *mongo.Collection
}

// BySymbol returns the company a symbol links to; ErrNotFound when none.
func (s *CompanyStore) BySymbol(ctx context.Context, symbol string) (domain.Company, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	var out domain.Company
	err := s.col.FindOne(ctx, bson.M{"symbols": symbol}).Decode(&out)
	return out, translateFindErr(err)
}

// BySymbols returns every company linking any of symbols.
func (s *CompanyStore) BySymbols(ctx context.Context, symbols []string) ([]domain.Company, error) {
	if len(symbols) == 0 {
		return nil, nil
	}
	return s.find(ctx, bson.M{"symbols": bson.M{"$in": symbols}})
}

// ByMedia returns every company referencing mediaId as its live logo or as
// a pending suggestion. Identical images dedup, so several may match.
func (s *CompanyStore) ByMedia(ctx context.Context, mediaId primitive.ObjectID) ([]domain.Company, error) {
	return s.find(ctx, bson.M{"$or": bson.A{bson.M{"media_id": mediaId}, bson.M{"pending.media_id": mediaId}}})
}

func (s *CompanyStore) find(ctx context.Context, filter bson.M) ([]domain.Company, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	cursor, err := s.col.Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	var out []domain.Company
	if err := cursor.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Insert stores a new company, setting its id. A symbol already linked to
// another company returns ErrDuplicate (unique index on symbols).
func (s *CompanyStore) Insert(ctx context.Context, company *domain.Company) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	company.Id = primitive.NewObjectID()
	if _, err := s.col.InsertOne(ctx, company); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return ErrDuplicate
		}
		return err
	}
	return nil
}

// SetDecided records the super admin's decision: mediaId is the live logo,
// nil means "removed" (letters, locked). Any pending suggestion is dropped.
// Returns the company as it was before the change.
func (s *CompanyStore) SetDecided(ctx context.Context, id primitive.ObjectID, mediaId *primitive.ObjectID, decidedBy primitive.ObjectID, at time.Time) (domain.Company, error) {
	set := bson.M{"state": domain.LogoDecided, "decided_by": decidedBy, "decided_at": at, "updated_at": at}
	unset := bson.M{"pending": ""}
	if mediaId != nil {
		set["media_id"] = *mediaId
	} else {
		unset["media_id"] = ""
	}
	return s.findAndUpdate(ctx, bson.M{"_id": id}, bson.M{"$set": set, "$unset": unset})
}

// findAndUpdate applies update to the one company matching filter and
// returns it as it was before. ErrNotFound when the filter matches nothing,
// which guarded transitions read as "state changed underneath you".
func (s *CompanyStore) findAndUpdate(ctx context.Context, filter, update bson.M) (domain.Company, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	var before domain.Company
	err := s.col.FindOneAndUpdate(ctx, filter, update, options.FindOneAndUpdate().SetReturnDocument(options.Before)).Decode(&before)
	return before, translateFindErr(err)
}
