package persistence

import (
	"testing"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

// Several users name the same symbol differently; the Logos page shows the
// name most holders typed, ignoring case and padding, and picks the same one
// every time when counts tie. A user counts once per name, however many
// holdings of the symbol they have.
func TestCommonScript(t *testing.T) {
	first, second, third := primitive.NewObjectID(), primitive.NewObjectID(), primitive.NewObjectID()
	tests := []struct {
		name  string
		votes []ScriptVote
		want  string
	}{
		{"most holders win", []ScriptVote{{first, "Jio Platforms"}, {second, "JIO"}, {third, "Jio Platforms"}, {third, "Reliance Jio"}}, "Jio Platforms"},
		{"case and padding are the same name", []ScriptVote{{first, "jio platforms"}, {second, " Jio Platforms "}, {third, "JIO"}}, "jio platforms"},
		{"tie goes alphabetical", []ScriptVote{{first, "Zomato"}, {second, "Eternal"}}, "Eternal"},
		{"one user's duplicate holdings count once", []ScriptVote{{first, "JIO"}, {first, "JIO"}, {first, "jio "}, {second, "Jio Platforms"}, {third, "Jio Platforms"}}, "Jio Platforms"},
		{"one user with two different names votes for each", []ScriptVote{{first, "Eternal"}, {first, "Zomato"}, {second, "Zomato"}}, "Zomato"},
		{"blank names are ignored", []ScriptVote{{first, ""}, {second, "  "}, {third, "TCS"}}, "TCS"},
		{"no names gives empty", []ScriptVote{{first, ""}, {second, " "}}, ""},
		{"nil gives empty", nil, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := CommonScript(test.votes); got != test.want {
				t.Errorf("CommonScript(%v) = %q, want %q", test.votes, got, test.want)
			}
		})
	}
}
