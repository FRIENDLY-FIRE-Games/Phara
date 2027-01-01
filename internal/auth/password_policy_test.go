package auth

import (
	"strings"
	"testing"
)

func TestPasswordPolicyBoundaries(t *testing.T) {
	for _, test := range []struct {
		password string
		minimum int
		accepted bool
	}{
		{"1234567",8,false},
		{"12345678",8,true},
		{strings.Repeat("😀",8),8,true},
		{strings.Repeat("a",14),15,false},
		{strings.Repeat("a",15),15,true},
		{strings.Repeat("a",255),256,false},
		{strings.Repeat("😀",256),256,true},
		{strings.Repeat("😀",257),256,false},
		{strings.Repeat("a",1024),15,true},
		{strings.Repeat("a",1025),15,false},
		{strings.Repeat("a",15),7,false},
		{strings.Repeat("a",300),257,false},
	} {
		stored, err := newPasswordWithMinimum(test.password,test.minimum)
		if (err==nil)!=test.accepted { t.Fatalf("minimum=%d bytes=%d expected accepted=%t: %v",test.minimum,len(test.password),test.accepted,err) }
		if test.accepted && !matchesPassword(stored,test.password) {t.Fatal("valid password does not match")}
	}
	hash, err := newPassword("123456789012345")
	if err!=nil || !matchesPassword(hash,"123456789012345") {t.Fatal("default changed")}
	if _,err=newPassword("12345678901234");err==nil {t.Fatal("default shortened")}
}
