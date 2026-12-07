package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func testRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(msg string) { git("add", "-A"); git("commit", "-qm", msg) }

	git("init", "-q", "-b", "main")
	write("app.txt", "satu\ndua\ntiga\n")
	write("lama nama.txt", "isi yang sama\nbaris kedua\n")
	commit("awal")

	git("checkout", "-qb", "fitur")
	write("app.txt", "satu\nDUA fitur\ntiga\n")
	git("mv", "lama nama.txt", "baru nama.txt")
	write("bin.dat", "\x00\x01\x02")
	commit("fitur baru")

	git("checkout", "-q", "main")
	write("app.txt", "satu\nDUA main\ntiga\n")
	commit("perubahan di main")
	return dir
}

func TestCompare(t *testing.T) {
	ctx, dir := context.Background(), testRepo(t)

	info, err := repoInfo(ctx, dir)
	if err != nil || len(info.Branches) != 2 || info.Current != "refs/heads/main" {
		t.Fatalf("repoInfo: %+v %v", info, err)
	}

	c, err := compare(ctx, dir, "fitur", "main", false)
	if err != nil {
		t.Fatal(err)
	}
	if c.Ahead != 1 || c.Behind != 1 || len(c.Commits) != 1 || len(c.Missing) != 1 {
		t.Fatalf("hitungan commit salah: %+v", c)
	}
	if !c.ConflictChecked || len(c.Conflicts) != 1 || c.Conflicts[0] != "app.txt" {
		t.Fatalf("konflik: %v", c.Conflicts)
	}
	files := map[string]FileChange{}
	for _, f := range c.Files {
		files[f.Path] = f
	}
	if f := files["app.txt"]; f.Status != "M" || f.Added != 1 || f.Deleted != 1 {
		t.Errorf("app.txt: %+v", f)
	}
	if f := files["baru nama.txt"]; f.Status != "R" || f.OldPath != "lama nama.txt" {
		t.Errorf("rename: %+v", f)
	}
	if f := files["bin.dat"]; f.Status != "A" || !f.Binary {
		t.Errorf("binary: %+v", f)
	}

	patch, _, err := filePatch(ctx, dir, c.From, c.To, "app.txt", "", 3, false)
	if err != nil || !strings.Contains(patch, "+DUA fitur") || !strings.Contains(patch, "-dua") {
		t.Fatalf("patch: %q %v", patch, err)
	}

	first, err := resolve(ctx, dir, c.MergeBase)
	if err != nil {
		t.Fatal(err)
	}
	root, err := commitDiff(ctx, dir, first)
	if err != nil || len(root.Files) != 2 {
		t.Fatalf("commit pertama: %+v %v", root, err)
	}

	if _, err := compare(ctx, dir, "--output=/tmp/x", "main", false); err == nil {
		t.Error("ref yang menyerupai opsi harus ditolak")
	}
}

func TestRequestGuards(t *testing.T) {
	server, err := newServer(testStore(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		host, header string
		want         int
	}{
		{"127.0.0.1:7878", "1", http.StatusOK},
		{"127.0.0.1:7878", "", http.StatusForbidden},
		{"evil.example:7878", "1", http.StatusForbidden},
	} {
		req := httptest.NewRequest("GET", "/api/browse", nil)
		req.Host = tc.host
		req.Header.Set("X-Compare-Git", tc.header)
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%+v: dapat %d", tc, rec.Code)
		}
	}
}
