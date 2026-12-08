package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestShare(t *testing.T) {
	ctx, dir, store := context.Background(), testRepo(t), testStore(t)
	p, err := store.addProject(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	r, err := store.startReview(ctx, p.ID, "fitur", "main", "mr", "Judul uji")
	if err != nil {
		t.Fatal(err)
	}
	server, err := newServer(store)
	if err != nil {
		t.Fatal(err)
	}
	get := func(path, accept string) (int, string) {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7878"+path, nil)
		req.Header.Set("Accept", accept)
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	link := fmt.Sprintf("/mr/%d", r.ID)
	if code, body := get(link, "text/html,*/*"); code != 200 || !strings.Contains(body, "<!doctype html>") {
		t.Fatalf("browser: %d %.80s", code, body)
	}
	for _, path := range []string{link + "/perubahan", link + "/commit/abc123", "/project/1/lokal"} {
		if code, body := get(path, "text/html"); code != 200 || !strings.Contains(body, "<!doctype html>") {
			t.Fatalf("%s: %d %.80s", path, code, body)
		}
	}
	for _, c := range []struct{ path, accept string }{{link, "*/*"}, {link + ".md", "text/html"}, {link + "/perubahan", "*/*"}} {
		code, body := get(c.path, c.accept)
		if code != 200 || !strings.Contains(body, "Judul uji") || !strings.Contains(body, "```diff\ndiff --git") {
			t.Fatalf("%s: %d %s", c.path, code, body)
		}
	}
	for _, path := range []string{"/mr/999", "/mr/abc", link + ".md?file=tidak-ada"} {
		if code, _ := get(path, "*/*"); code != 404 {
			t.Fatalf("%s: %d", path, code)
		}
	}
}
