package auth

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
	"time"
)

func TestNormalizeProfile(t *testing.T) {
	for _, test := range []struct {
		handle, name string
		ok           bool
	}{
		{" @IvAn ", "Иван", true}, {"a_2", "e\u0301", true}, {"everyone", "name", false}, {"admin", "name", false},
		{"@a b", "name", false}, {"@K", "name", false}, {"@иван", "name", false}, {"handle", "\u202eabc", false}, {"handle", "👩‍💻", true},
	} {
		got, name, ok := normalizeProfile(test.handle, test.name)
		if ok != test.ok {
			t.Fatalf("%q %q: %v", test.handle, test.name, ok)
		}
		if ok && (!profileHandlePattern.MatchString(got) || len(name) == 0) {
			t.Fatal(got, name)
		}
	}
}
func TestNormalizeAvatar(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 500, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 500; x++ {
			src.SetNRGBA(x, y, color.NRGBA{uint8(x % 255), uint8(y % 255), 100, 255})
		}
	}
	for _, encode := range []func(*bytes.Buffer) error{func(b *bytes.Buffer) error { return png.Encode(b, src) }, func(b *bytes.Buffer) error { return jpeg.Encode(b, src, nil) }} {
		var buf bytes.Buffer
		if err := encode(&buf); err != nil {
			t.Fatal(err)
		}
		result, err := normalizeAvatar(buf.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(result))
		if err != nil || format != "png" || cfg.Width != 256 || cfg.Height != 256 || len(result) > 512<<10 {
			t.Fatal(cfg, format, err)
		}
		if _, err := normalizeAvatar(append(buf.Bytes(), []byte("<svg/>")...)); err == nil {
			t.Fatal("trailing polyglot accepted")
		}
	}
	if _, err := normalizeAvatar([]byte("<svg xmlns='http://www.w3.org/2000/svg'/>")); err == nil {
		t.Fatal("SVG accepted")
	}
}

func TestPeopleRateLimiter(t *testing.T) {
	var lim peopleRateLimiter
	now := time.Now()
	for i := 0; i < 120; i++ {
		if !lim.allow(1, now) {
			t.Fatal(i)
		}
	}
	if lim.allow(1, now) || !lim.allow(2, now) {
		t.Fatal("rate limit not scoped")
	}
	if !lim.allow(1, now.Add(time.Minute)) {
		t.Fatal("rate limit not reset")
	}
}
