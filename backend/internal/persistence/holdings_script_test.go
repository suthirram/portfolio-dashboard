package persistence

import "testing"

// Several users name the same symbol differently; the Logos page shows the
// most common name, ignoring case and padding, and picks the same one every
// time when counts tie.
func TestCommonScript(t *testing.T) {
	tests := []struct {
		name    string
		scripts []string
		want    string
	}{
		{"most frequent wins", []string{"Jio Platforms", "JIO", "Jio Platforms", "Reliance Jio"}, "Jio Platforms"},
		{"case and padding are the same name", []string{"jio platforms", " Jio Platforms ", "JIO"}, "jio platforms"},
		{"tie goes alphabetical", []string{"Zomato", "Eternal"}, "Eternal"},
		{"blank names are ignored", []string{"", "  ", "TCS"}, "TCS"},
		{"no names gives empty", []string{"", " "}, ""},
		{"nil gives empty", nil, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := CommonScript(test.scripts); got != test.want {
				t.Errorf("CommonScript(%q) = %q, want %q", test.scripts, got, test.want)
			}
		})
	}
}
