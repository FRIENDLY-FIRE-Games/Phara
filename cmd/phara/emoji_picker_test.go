package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func verifyEmojiPicker(t *testing.T, ctx context.Context, mux *http.ServeMux, tokens []string) {
	t.Helper()
	const base = "/api/emojis"
	const origin = "http://127.0.0.1:8080"
	req := func(actor int, method, path, source string, status int, body any) *httptest.ResponseRecorder {
		t.Helper()
		var data []byte
		if body != nil {
			var err error
			data, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequestWithContext(ctx, method, origin+path, bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", source)
		if actor >= 0 {
			r.AddCookie(&http.Cookie{Name: "phara_session", Value: tokens[actor]})
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s actor %d: %d want %d %s", method, path, actor, w.Code, status, w.Body.String())
		}
		return w
	}
	call := func(actor int, method, path string, status int, body any, out any) {
		t.Helper()
		w := req(actor, method, path, origin, status, body)
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	type custom struct {
		ID, Name            string
		CanManage, Archived bool
	}
	type category struct {
		ID, Name string
		Items    []string
	}
	type usage struct {
		Value string
		Uses  int
	}
	type catalog struct {
		Custom     []custom
		Categories []category
		Recent     []usage
		Tone       int
	}
	read := func(actor int) catalog { t.Helper(); var c catalog; call(actor, "GET", base, 200, nil, &c); return c }
	call(-1, "GET", base, 401, nil, nil)
	if c := read(1); c.Custom == nil || c.Categories == nil || c.Recent == nil || c.Tone != 0 {
		t.Fatalf("default catalog: %+v", c)
	}
	req(1, "POST", base, "https://outside.test", 403, map[string]any{"name": "bad", "image": []byte("<svg/>")})
	call(1, "POST", base, 400, map[string]any{"name": "bad", "image": []byte("<svg onload='x'/>")}, nil)
	src := image.NewNRGBA(image.Rect(0, 0, 20, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 20; x++ {
			src.SetNRGBA(x, y, color.NRGBA{255, 0, 0, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, src); err != nil {
		t.Fatal(err)
	}
	var icon custom
	call(1, "POST", base, 400, map[string]any{"name": "<img>", "image": b.Bytes()}, nil)
	call(1, "POST", base, 201, map[string]any{"name": "Fixture_Logo", "image": b.Bytes()}, &icon)
	if icon.ID == "" || icon.Name != "fixture_logo" || !icon.CanManage || icon.Archived {
		t.Fatalf("created: %+v", icon)
	}
	call(2, "POST", base, 409, map[string]any{"name": "fixture_logo", "image": b.Bytes()}, nil)
	value := ":emoji:" + icon.ID + ":"
	imagePath := base + "/" + icon.ID + "/image"
	req(-1, "GET", imagePath, origin, 401, nil)
	imageRec := req(2, "GET", imagePath, origin, 200, nil)
	if imageRec.Header().Get("Content-Type") != "image/png" || imageRec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal(imageRec.Header())
	}
	normalized, err := png.Decode(bytes.NewReader(imageRec.Body.Bytes()))
	if err != nil || normalized.Bounds() != image.Rect(0, 0, 128, 128) {
		t.Fatal(normalized, err)
	}
	if _, _, _, a := normalized.At(64, 0).RGBA(); a != 0 {
		t.Fatal("aspect ratio was cropped")
	}
	if red, _, _, a := normalized.At(64, 64).RGBA(); red != 65535 || a != 65535 {
		t.Fatal("opaque image was damaged")
	}
	other := read(2)
	if len(other.Custom) != 1 || other.Custom[0].ID != icon.ID || other.Custom[0].CanManage {
		t.Fatalf("shared icon catalog: %+v", other)
	}
	call(2, "PUT", base+"/"+icon.ID, 404, map[string]any{"archived": true}, nil)
	var c category
	call(1, "POST", base+"/categories", 201, map[string]any{"name": "Любимое"}, &c)
	cp := base + "/categories/" + c.ID
	call(1, "POST", base+"/categories", 409, map[string]any{"name": "ЛЮБИМОЕ"}, nil)
	call(2, "PUT", cp, 404, map[string]any{"name": "Other"}, nil)
	call(2, "DELETE", cp, 404, nil, nil)
	call(2, "PUT", cp+"/items", 404, map[string]any{"value": "🚀"}, nil)
	call(1, "PUT", cp+"/items", 400, map[string]any{"value": ":emoji:AAAAAAAAAAAAAAAAAAAAAA:"}, nil)
	call(1, "PUT", cp+"/items", 200, map[string]any{"value": value}, nil)
	call(1, "PUT", cp+"/items", 200, map[string]any{"value": "👩🏽‍💻"}, nil)
	call(1, "PUT", cp+"/items", 200, map[string]any{"value": value}, &c)
	if !reflect.DeepEqual(c.Items, []string{value, "👩🏽‍💻"}) {
		t.Fatalf("category duplicates: %+v", c)
	}
	call(1, "PUT", cp, 200, map[string]any{"name": "Новая"}, nil)
	call(1, "PUT", cp+"/items", 200, map[string]any{"value": "👩🏽‍💻", "remove": true}, nil)
	call(1, "POST", base+"/used", 400, map[string]any{"value": "<img>"}, nil)
	for i := 0; i < 2; i++ {
		call(1, "POST", base+"/used", 200, map[string]any{"value": value}, nil)
	}
	call(1, "PUT", base+"/tone", 400, map[string]any{"tone": 9}, nil)
	call(1, "PUT", base+"/tone", 200, map[string]any{"tone": 3}, nil)
	own := read(1)
	if len(own.Categories) != 1 || own.Categories[0].Name != "Новая" || !reflect.DeepEqual(own.Categories[0].Items, []string{value}) || len(own.Recent) != 1 || own.Recent[0].Value != value || own.Recent[0].Uses != 2 || own.Tone != 3 {
		t.Fatalf("own catalog: %+v", own)
	}
	if other = read(2); len(other.Categories) != 0 || len(other.Recent) != 0 || other.Tone != 0 {
		t.Fatalf("private preferences leaked: %+v", other)
	}
	space := "/api/spaces/1/emoji"
	call(0, "PUT", space, 400, map[string]any{"emoji": ":emoji:BBBBBBBBBBBBBBBBBBBBBB:"}, nil)
	call(1, "PUT", space, 404, map[string]any{"emoji": value}, nil)
	call(0, "PUT", space, 200, map[string]any{"emoji": value}, nil)
	call(1, "PUT", base+"/"+icon.ID, 200, map[string]any{"name": "НОВЫЙ_ЛОГОТИП", "archived": true}, &icon)
	if !icon.Archived || icon.Name != "новый_логотип" || value != fmt.Sprintf(":emoji:%s:", icon.ID) {
		t.Fatalf("unstable emoji: %+v", icon)
	}
	if other = read(2); len(other.Custom) != 0 {
		t.Fatalf("archived emoji in other's picker: %+v", other)
	}
	if got := req(2, "GET", "/api/spaces/1", origin, 200, nil).Body.String(); !bytes.Contains([]byte(got), []byte(value)) {
		t.Fatal(got)
	}
	if got := req(2, "GET", imagePath, origin, 200, nil).Body.Bytes(); !bytes.Equal(got, imageRec.Body.Bytes()) {
		t.Fatal("archiving changed existing image")
	}
	call(1, "POST", base+"/used", 400, map[string]any{"value": value}, nil)
	call(1, "PUT", base+"/"+icon.ID, 200, map[string]any{"archived": false}, nil)
	if len(read(2).Custom) != 1 {
		t.Fatal("restored icon missing")
	}
	call(0, "PUT", space, 200, map[string]any{"emoji": ""}, nil)
	call(1, "DELETE", cp, 200, nil, nil)
	if len(read(1).Categories) != 0 {
		t.Fatal("category not deleted")
	}
}
