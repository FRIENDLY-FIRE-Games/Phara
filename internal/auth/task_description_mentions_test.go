package auth

import "testing"

func TestDescriptionAnchorsUnicode(t *testing.T) {
	text := "К🙂 @anna и @bob!"
	valid := []taskDescriptionAnchor{{Start: 3, End: 8, AccountID: 7, HandleSnapshot: "anna"}, {Start: 11, End: 15, AccountID: 8, HandleSnapshot: "bob"}}
	if err := validateDescriptionAnchorShape(text, valid); err != nil {
		t.Fatal(err)
	}
	tests := [][]taskDescriptionAnchor{
		{{Start: 4, End: 9, AccountID: 7, HandleSnapshot: "anna"}}, // UTF-16 offsets after emoji
		{{Start: -1, End: 8, AccountID: 7, HandleSnapshot: "anna"}},
		{{Start: 3, End: 8, AccountID: 0, HandleSnapshot: "anna"}},
		{{Start: 3, End: 8, AccountID: 7, HandleSnapshot: "ANNA"}},
		{{Start: 3, End: 8, AccountID: 7, HandleSnapshot: "anna"}, {Start: 3, End: 8, AccountID: 8, HandleSnapshot: "anna"}},
		{{Start: 3, End: 100, AccountID: 7, HandleSnapshot: "anna"}},
	}
	for i, list := range tests {
		if validateDescriptionAnchorShape(text, list) == nil {
			t.Fatalf("invalid anchors accepted %d", i)
		}
	}
	if validateDescriptionAnchorShape("@anna", []taskDescriptionAnchor{{Start: 0, End: 4, AccountID: 7, HandleSnapshot: "ann"}}) == nil {
		t.Fatal("partial token accepted")
	}
	if err := validateDescriptionAnchorShape("@anna.", []taskDescriptionAnchor{{Start: 0, End: 5, AccountID: 7, HandleSnapshot: "anna"}}); err != nil {
		t.Fatal("selected mention followed by punctuation must remain valid", err)
	}
	if err := validateDescriptionAnchorShape("@anna plain", nil); err != nil {
		t.Fatal(err)
	}
}
