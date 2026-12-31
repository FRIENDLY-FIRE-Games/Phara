package messenger

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestChannelInfoMetadataReviewChange(t *testing.T) {
	cv, zero, one := int64(4), int64(0), int64(1)
	proof := strings.Repeat("a", 42) + "A"
	current := channelInfoMetadataReviewValue{CanManage: true, ChannelVersion: cv, MembershipProof: proof}
	h, a := "  A purpose header  ", "@Team_1"
	in := channelInfoMetadataReviewInput{MembershipProof: proof, ChannelVersion: &cv, Version: &zero, Header: &h, Handle: &a}
	got, changed, err := changeChannelInfoMetadataReview(current, in)
	if err != nil || !changed || got.Header != "A purpose header" || got.Handle != "team_1" || got.Version != 1 {
		t.Fatal(got, changed, err)
	}
	in.Version = &one
	next, changed, err := changeChannelInfoMetadataReview(got, in)
	if err != nil || changed || next != got {
		t.Fatal("no-op CAS")
	}
	blank := ""
	in.Header = &blank
	in.Handle = nil
	next, changed, err = changeChannelInfoMetadataReview(got, in)
	if err != nil || !changed || next.Header != "" || next.Handle != "team_1" || next.Version != 2 {
		t.Fatal("clear vs omit")
	}
	for _, bad := range []string{"@", "@1bad", "hi", "foo-bar", "тест", "ab c", "abc\nxyz"} {
		in.Header = nil
		in.Handle = &bad
		if _, _, err = changeChannelInfoMetadataReview(got, in); !errors.Is(err, errChannelInput) {
			t.Fatal("accepted invalid handle", bad)
		}
	}
	in.Handle = &a
	in.Version = &zero
	if _, _, err = changeChannelInfoMetadataReview(got, in); !errors.Is(err, errChannelConflict) {
		t.Fatal("stale CAS")
	}
	in.Version = &one
	in.MembershipProof = strings.Repeat("b", 42) + "A"
	if _, _, err = changeChannelInfoMetadataReview(got, in); !errors.Is(err, errChannelConflict) {
		t.Fatal("cross membership")
	}
	in.MembershipProof = proof
	got.CanManage = false
	if _, _, err = changeChannelInfoMetadataReview(got, in); !errors.Is(err, errChannelForbidden) {
		t.Fatal("member write")
	}
	if e := channelInfoMetadataConflict(&pgconn.PgError{Code: "23505", ConstraintName: "messenger_channel_info_metadata_public_handle"}); !errors.Is(e, errChannelConflict) {
		t.Fatal("alias collision")
	}
}
func TestChannelInfoMetadataReviewKeySeparation(t *testing.T) {
	k := make([]byte, 32)
	if string(channelInfoMetadataReviewKey(k)) == string(channelPreferenceReviewKey(k)) || channelInfoMetadataReviewKey(nil) != nil {
		t.Fatal("separate HMAC key derivation")
	}
}
