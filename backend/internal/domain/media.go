package domain

import (
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

// Media is one stored image (ADR-0005). Never updated in place: a change
// stores a new document and moves the reference.
type Media struct {
	Id          primitive.ObjectID `bson:"_id,omitempty"`
	Hash        string             `bson:"hash"` // sha256 hex of Bytes, unique
	ContentType string             `bson:"content_type"`
	Bytes       []byte             `bson:"bytes"`
	Width       int                `bson:"width"`
	Height      int                `bson:"height"`
	Size        int                `bson:"size"`
	UploadedBy  primitive.ObjectID `bson:"uploaded_by"`
	CreatedAt   time.Time          `bson:"created_at"`
}
