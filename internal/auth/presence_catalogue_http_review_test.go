package auth

import "testing"

func TestPresenceCatalogueReviewHTTPStrictIntent(t *testing.T) {
	good := `{"id":"","expectedCatalogue":1,"expectedTemplate":0,"name":"Working","emoji":"😎","enabled":true}`
	if _, ok := parsePresenceCatalogueIntentReview([]byte(good)); !ok {
		t.Fatal("valid intent")
	}
	for _, raw := range []string{`{"id":"","expectedCatalogue":1,"expectedTemplate":0,"name":"Working","emoji":"😎"}`, `{"id":"","expectedCatalogue":1,"expectedTemplate":0,"name":"Working","emoji":"😎","enabled":null}`, `{"id":"","expectedCatalogue":9007199254740992,"expectedTemplate":0,"name":"Working","emoji":"😎","enabled":true}`, `{"id":"","expectedCatalogue":1,"expectedTemplate":0,"name":"Working","emoji":"😎","enabled":true,"actor":1}`} {
		if _, ok := parsePresenceCatalogueIntentReview([]byte(raw)); ok {
			t.Fatal("unsafe intent accepted")
		}
	}
}
