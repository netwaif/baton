// baton2-box receives files, never runs them. Its working directory is the mailbox.
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

const limit = 25 << 20

func secret() string {
	var b [12]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	return base64.RawURLEncoding.EncodeToString(b[:])
}
func safe(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("._-", r) {
			return r
		}
		return '_'
	}, filepath.Base(strings.ReplaceAll(s, `\`, "/")))
}

type item struct {
	name string
	data []byte
}

func split(ct string, b []byte) ([]item, error) {
	typ, p, e := mime.ParseMediaType(ct)
	if typ != "multipart/form-data" {
		return []item{{"body.json", b}}, nil
	}
	if e != nil {
		return nil, e
	}
	m := multipart.NewReader(bytes.NewReader(b), p["boundary"])
	var a []item
	for {
		part, e := m.NextPart()
		if e == io.EOF && len(a) > 0 {
			return a, nil
		}
		if e != nil || len(a) >= 128 {
			return nil, fmt.Errorf("invalid multipart")
		}
		name := part.FileName()
		if name == "" {
			name = part.FormName() + ".txt"
		}
		data, e := io.ReadAll(part)
		if e != nil {
			return nil, e
		}
		a = append(a, item{safe(name), data})
	}
}
func save(dir string, items []item) (names []string, err error) {
	stamp := time.Now().Format("20060102-150405.000000000") + "-" + secret()[:6]
	defer func() {
		if err != nil {
			for _, s := range names {
				os.Remove(filepath.Join(dir, s))
			}
		}
	}()
	for i, v := range items {
		name := fmt.Sprintf("%s-%03d-%s", stamp, i, v.name)
		f, e := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return names, e
		}
		names = append(names, name)
		_, e = f.Write(v.data)
		ce := f.Close()
		if e != nil {
			return names, e
		}
		if ce != nil {
			return names, ce
		}
	}
	return names, nil
}
func box(dir, key string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		reply := func(n int, v any) {
			w.WriteHeader(n)
			json.NewEncoder(w).Encode(v)
			log.Printf("%s %d %dB", r.Method, n, r.ContentLength)
		}
		fail := func(n int) { reply(n, map[string]string{"error": http.StatusText(n)}) }
		base := "/baton2/" + key
		p := strings.TrimRight(r.URL.EscapedPath(), "/")
		if r.Method == "GET" && p == base+"/task" {
			b, e := os.ReadFile(filepath.Join(dir, "outbox", "task.txt"))
			if e != nil && !os.IsNotExist(e) {
				fail(500)
				return
			}
			var task any
			if s := strings.TrimSpace(string(b)); s != "" {
				task = s
			}
			reply(200, map[string]any{"task": task})
			return
		}
		if r.Method != "POST" || p != base {
			fail(403)
			return
		}
		if r.ContentLength > limit || r.ContentLength == 0 {
			fail(413)
			return
		}
		b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
		if e != nil || len(b) == 0 {
			fail(413)
			return
		}
		items, e := split(r.Header.Get("Content-Type"), b)
		if e != nil {
			fail(400)
			return
		}
		names, e := save(filepath.Join(dir, "inbox"), items)
		if e != nil {
			fail(500)
			return
		}
		reply(200, map[string]any{"ok": true, "saved": names})
	})
}
func must(e error) {
	if e != nil {
		log.Fatal(e)
	}
}
func main() {
	for _, d := range []string{"inbox", "outbox"} {
		must(os.MkdirAll(d, 0700))
	}
	if len(os.Args) > 1 && os.Args[1] == "task" {
		b, e := io.ReadAll(os.Stdin)
		must(e)
		s := strings.TrimSpace(string(b))
		if s == "" {
			log.Fatal("빈 일감")
		}
		lock, e := os.OpenFile("outbox/.lock", os.O_CREATE|os.O_EXCL, 0600)
		must(e)
		lock.Close()
		defer os.Remove("outbox/.lock")
		if e := enqueue(s); e != nil {
			log.Print(e)
			os.Remove("outbox/.lock")
			os.Exit(1)
		}
		return
	}
	port := "8787"
	if len(os.Args) > 1 {
		port = os.Args[1]
	}
	l, e := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", port))
	must(e)
	key := secret()
	u := "http://" + l.Addr().String() + "/baton2/" + key
	fmt.Printf("POST %s\nGET %s/task\n", u, u)
	s := http.Server{Handler: box(".", key), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 2 * time.Minute, IdleTimeout: 30 * time.Second}
	log.Fatal(s.Serve(l))
}
func enqueue(s string) error {
	const p = "outbox/task.txt"
	b, e := os.ReadFile(p)
	var n int
	if e == nil && len(bytes.TrimSpace(b)) > 0 {
		if _, e = fmt.Sscanf(string(b), "#P%d", &n); e != nil {
			return e
		}
	} else if e != nil && !os.IsNotExist(e) {
		return e
	}
	text := fmt.Sprintf("#P%d %s\n", n+1, s)
	if e = os.WriteFile(p+".tmp", []byte(text), 0600); e != nil {
		return e
	}
	if e = os.Rename(p+".tmp", p); e == nil {
		fmt.Print(text)
	}
	return e
}
