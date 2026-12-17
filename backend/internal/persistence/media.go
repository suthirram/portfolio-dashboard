package persistence

import (
	"context"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"portfolio-dashboard/internal/domain"
)

// MediaStore owns the media collection (ADR-0005): immutable image bytes,
// deduplicated by hash.
type MediaStore struct {
	col *mongo.Collection
}

// Put stores media and returns its id, reusing the stored document when the
// same bytes (hash) already exist. It is one upsert that always writes the
// document, stamping last_used_at even on reuse: a transaction reusing an
// image and one deleting it as unreferenced then write the same document,
// so Mongo reports a write conflict and WithTransaction retries one of them.
// A read-only reuse would let both commit, leaving a reference to deleted
// bytes.
func (s *MediaStore) Put(ctx context.Context, media domain.Media) (primitive.ObjectID, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()

	update := bson.M{
		"$set": bson.M{"last_used_at": media.CreatedAt},
		"$setOnInsert": bson.M{
			"_id":          primitive.NewObjectID(),
			"content_type": media.ContentType,
			"bytes":        media.Bytes,
			"width":        media.Width,
			"height":       media.Height,
			"size":         media.Size,
			"uploaded_by":  media.UploadedBy,
			"created_at":   media.CreatedAt,
		},
	}
	upsert := options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After).SetProjection(bson.M{"_id": 1})
	var stored domain.Media
	err := s.col.FindOneAndUpdate(ctx, bson.M{"hash": media.Hash}, update, upsert).Decode(&stored)
	if mongo.IsDuplicateKeyError(err) {
		// Two first uploads of identical bytes raced on the unique hash.
		return primitive.NilObjectID, ErrDuplicate
	}
	return stored.Id, err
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
