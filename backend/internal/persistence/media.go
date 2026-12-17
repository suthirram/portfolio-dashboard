package persistence

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"

	"portfolio-dashboard/internal/domain"
)

// MediaStore owns the media collection (ADR-0005): immutable image bytes,
// deduplicated by hash.
type MediaStore struct {
	col *mongo.Collection
}

// Put stores media and returns its id, reusing the stored document when the
// same bytes (hash) already exist. Losing an insert race to an identical
// upload is the same outcome, so it reads the winner back.
func (s *MediaStore) Put(ctx context.Context, media domain.Media) (primitive.ObjectID, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()

	existing, err := s.byHash(ctx, media.Hash)
	if err == nil {
		return existing.Id, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return primitive.NilObjectID, err
	}
	media.Id = primitive.NewObjectID()
	if _, err := s.col.InsertOne(ctx, media); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			winner, findErr := s.byHash(ctx, media.Hash)
			return winner.Id, findErr
		}
		return primitive.NilObjectID, err
	}
	return media.Id, nil
}

func (s *MediaStore) byHash(ctx context.Context, hash string) (domain.Media, error) {
	var out domain.Media
	err := s.col.FindOne(ctx, bson.M{"hash": hash}).Decode(&out)
	return out, translateFindErr(err)
}

// Get returns one media document; ErrNotFound when absent.
func (s *MediaStore) Get(ctx context.Context, id primitive.ObjectID) (domain.Media, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	var out domain.Media
	err := s.col.FindOne(ctx, bson.M{"_id": id}).Decode(&out)
	return out, translateFindErr(err)
}

// Delete removes one media document. Callers check references first.
func (s *MediaStore) Delete(ctx context.Context, id primitive.ObjectID) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	_, err := s.col.DeleteOne(ctx, bson.M{"_id": id})
	return err
}
