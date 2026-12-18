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

// SetPending makes pending company id's suggestion when the company is open
// (state none) or already holds this submitter's suggestion. Returns the
// company as it was; ErrNotFound when the guard fails, i.e. someone else's
// suggestion or a decision got there first.
func (s *CompanyStore) SetPending(ctx context.Context, id primitive.ObjectID, pending domain.PendingLogo) (domain.Company, error) {
	filter := bson.M{"_id": id, "$or": bson.A{
		bson.M{"state": domain.LogoNone},
		bson.M{"state": domain.LogoPending, "pending.submitted_by": pending.SubmittedBy},
	}}
	update := bson.M{"$set": bson.M{"state": domain.LogoPending, "pending": pending, "updated_at": pending.SubmittedAt}}
	return s.findAndUpdate(ctx, filter, update)
}

// Approve makes the reviewed pending image (mediaId) company id's live
// logo. ErrNotFound when the company is no longer pending with that image,
// e.g. the submitter replaced it during review.
func (s *CompanyStore) Approve(ctx context.Context, id, mediaId, decidedBy primitive.ObjectID, at time.Time) (domain.Company, error) {
	filter := bson.M{"_id": id, "state": domain.LogoPending, "pending.media_id": mediaId}
	update := bson.M{
		"$set":   bson.M{"state": domain.LogoDecided, "media_id": mediaId, "decided_by": decidedBy, "decided_at": at, "updated_at": at},
		"$unset": bson.M{"pending": ""},
	}
	return s.findAndUpdate(ctx, filter, update)
}

// ClearPending reopens company id (state none): a reject, or a withdraw
// when submittedBy is set. ErrNotFound when it is not pending (for that
// submitter).
func (s *CompanyStore) ClearPending(ctx context.Context, id primitive.ObjectID, submittedBy *primitive.ObjectID, at time.Time) (domain.Company, error) {
	filter := bson.M{"_id": id, "state": domain.LogoPending}
	if submittedBy != nil {
		filter["pending.submitted_by"] = *submittedBy
	}
	update := bson.M{"$set": bson.M{"state": domain.LogoNone, "updated_at": at}, "$unset": bson.M{"pending": ""}}
	return s.findAndUpdate(ctx, filter, update)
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

// UpdateDetails renames company id and/or replaces its symbol list, and
// returns it after the change. A symbol linked to another company returns
// ErrDuplicate.
func (s *CompanyStore) UpdateDetails(ctx context.Context, id primitive.ObjectID, name *string, symbols []string, at time.Time) (domain.Company, error) {
	set := bson.M{"updated_at": at}
	if name != nil {
		set["name"] = *name
	}
	if symbols != nil {
		set["symbols"] = symbols
	}
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	var after domain.Company
	err := s.col.FindOneAndUpdate(ctx, bson.M{"_id": id}, bson.M{"$set": set},
		options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&after)
	if mongo.IsDuplicateKeyError(err) {
		return domain.Company{}, ErrDuplicate
	}
	return after, translateFindErr(err)
}

// ReleaseSymbols frees symbols owned by open companies (state none, no
// suggestion, no decision) other than keep, so they can be linked elsewhere:
// the symbols are taken off those companies, and a company left with none is
// deleted. A company with a suggestion or a decision keeps its symbols, so
// linking one of them is still refused by the unique index.
func (s *CompanyStore) ReleaseSymbols(ctx context.Context, symbols []string, keep primitive.ObjectID) error {
	// The open companies are read with a constant filter and the change is
	// worked out here, so no caller-supplied symbol ever sits in a query
	// filter: writes go by _id with the state guard, so a company that gained
	// a suggestion or decision since the read is left alone.
	open, err := s.ByDisplay(ctx, domain.DisplayNew)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	for index := range open {
		company := open[index]
		if company.Id == keep {
			continue
		}
		remaining, changed := withoutSymbols(company.Symbols, symbols)
		if !changed {
			continue
		}
		guard := bson.M{"_id": company.Id, "state": domain.LogoNone}
		if len(remaining) == 0 {
			_, err = s.col.DeleteOne(ctx, guard)
		} else {
			_, err = s.col.UpdateOne(ctx, guard, bson.M{"$set": bson.M{"symbols": remaining}})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// withoutSymbols returns have minus drop, and whether anything was removed.
func withoutSymbols(have, drop []string) ([]string, bool) {
	dropped := make(map[string]bool, len(drop))
	for _, symbol := range drop {
		dropped[symbol] = true
	}
	remaining := make([]string, 0, len(have))
	for _, symbol := range have {
		if !dropped[symbol] {
			remaining = append(remaining, symbol)
		}
	}
	return remaining, len(remaining) != len(have)
}

// Delete removes company id; its symbols become unknown (New).
func (s *CompanyStore) Delete(ctx context.Context, id primitive.ObjectID) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	_, err := s.col.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

// ByDisplay lists the companies in one stored display state (New is
// derived from holdings by the caller, so it lists state none here).
func (s *CompanyStore) ByDisplay(ctx context.Context, display domain.LogoDisplay) ([]domain.Company, error) {
	var filter bson.M
	switch display {
	case domain.DisplayPending:
		filter = bson.M{"state": domain.LogoPending}
	case domain.DisplayDecided:
		filter = bson.M{"state": domain.LogoDecided, "media_id": bson.M{"$exists": true}}
	case domain.DisplayRemoved:
		filter = bson.M{"state": domain.LogoDecided, "media_id": bson.M{"$exists": false}}
	default:
		filter = bson.M{"state": domain.LogoNone}
	}
	return s.find(ctx, filter)
}
