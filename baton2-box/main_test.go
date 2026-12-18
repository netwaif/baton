package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func setup(t *testing.T) (string, func(string, string, string, string, int) string) {
	d := t.TempDir()
	os.Mkdir(d+"/outbox", 0700)
	os.Mkdir(d+"/inbox", 0700)
	h := box(d, "abc")
	return d, func(m, p, b, c string, n int) string {
		r := httptest.NewRequest(m, p, strings.NewReader(b))
		r.Header.Set("Content-Type", c)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != n {
			t.Fatalf("got %d want %d", w.Code, n)
		}
		return strings.TrimSpace(w.Body.String())
	}
}

const path = "/baton2/abc"

func TestTask(t *testing.T) {
	d, q := setup(t)
	for _, s := range []string{"", "#P1 한글"} {
		if s != "" {
			os.WriteFile(d+"/outbox/task.txt", []byte(s), 0600)
		}
		got := q("GET", path+"/task/?x", "", "", 200)
		if s == "" && got != `{"task":null}` || s != "" && got != `{"task":"#P1 한글"}` {
			t.Fatal(got)
		}
	}
}
func TestAuth(t *testing.T) {
	d, q := setup(t)
	q("POST", "/baton2/bad", "{}", "", 403)
	q("GET", "/", "", "", 403)
	q("POST", path+"/task", "{}", "", 403)
	empty(t, d)
	q("POST", path, "{}", "application/json", 200)
	a, _ := os.ReadDir(d + "/inbox")
	if len(a) != 1 || !strings.HasSuffix(a[0].Name(), "-body.json") {
		t.Fatal(a)
	}
	b, _ := os.ReadFile(d + "/inbox/" + a[0].Name())
	if string(b) != "{}" {
		t.Fatal()
	}
}
func empty(t *testing.T, d string) {
	if a, e := os.ReadDir(d + "/inbox"); e != nil || len(a) != 0 {
		t.Fatal(a, e)
	}
}
func TestPNG(t *testing.T) {
	d, q := setup(t)
	var b, p bytes.Buffer
	png.Encode(&p, image.NewRGBA(image.Rect(0, 0, 3, 3)))
	w := multipart.NewWriter(&b)
	w.WriteField("payload_json", "{}")
	f, _ := w.CreateFormFile("files[0]", "../a.png")
	f.Write(p.Bytes())
	w.Close()
	var res struct{ Saved []string }
	json.Unmarshal([]byte(q("POST", path, b.String(), w.FormDataContentType(), 200)), &res)
	if len(res.Saved) != 2 {
		t.Fatal(res)
	}
	v, _ := os.ReadFile(d + "/inbox/" + res.Saved[1])
	if sha256.Sum256(v) != sha256.Sum256(p.Bytes()) {
		t.Fatal("PNG hash")
	}
	t.Logf("PNG %x", sha256.Sum256(v))
}
func TestLimit(t *testing.T) {
	d, q := setup(t)
	q("POST", path, strings.Repeat("a", 25<<20+1), "", 413)
	empty(t, d)
}
func TestRestart(t *testing.T) {
	a, b := secret(), secret()
	w := httptest.NewRecorder()
	box(t.TempDir(), b).ServeHTTP(w, httptest.NewRequest("GET", "/baton2/"+a+"/task", nil))
	if w.Code != 403 || len(b) != 16 {
		t.Fatal(w.Code)
	}
}
