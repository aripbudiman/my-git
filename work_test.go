package main

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflow(t *testing.T) {
	ctx, dir, remote := context.Background(), testRepo(t), t.TempDir()
	git := func(repo string, args ...string) {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	status := func() *WorkStatus {
		s, err := workStatus(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	git(remote, "init", "-q", "--bare")
	git(dir, "remote", "add", "origin", remote)
	git(dir, "config", "user.name", "t")
	git(dir, "config", "user.email", "t@t")
	git(dir, "config", "commit.gpgsign", "false")

	write("app.txt", "diubah\n")
	write("file baru.txt", "halo\n")
	if s := status(); len(s.Unstaged) != 2 || len(s.Staged) != 0 || s.Upstream != "" || s.Remote != "origin" {
		t.Fatalf("status awal: %+v", s)
	}
	patch, _, err := workPatch(ctx, dir, "file baru.txt", "", false)
	if err != nil || !strings.Contains(patch, "+halo") {
		t.Fatalf("diff file baru: %q %v", patch, err)
	}
	if patch, _, _ := workPatch(ctx, dir, "/etc/hostname", "", false); patch != "" {
		t.Fatalf("file di luar repo tidak boleh terbaca: %q", patch)
	}

	if err := stage(ctx, dir, []string{"app.txt", "file baru.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := unstage(ctx, dir, []string{"file baru.txt"}); err != nil {
		t.Fatal(err)
	}
	if s := status(); len(s.Staged) != 1 || len(s.Unstaged) != 1 {
		t.Fatalf("setelah unstage: %+v", s)
	}
	if err := createCommit(ctx, dir, "ubah app", "keterangan"); err != nil {
		t.Fatal(err)
	}
	if err := push(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if s := status(); s.Upstream != "origin/main" || s.Ahead != 0 || len(s.Staged) != 0 {
		t.Fatalf("setelah push pertama: %+v", s)
	}
	if err := stage(ctx, dir, []string{"file baru.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := createCommit(ctx, dir, "tambah file", ""); err != nil {
		t.Fatal(err)
	}
	if s := status(); s.Ahead != 1 {
		t.Fatalf("ahead: %+v", s)
	}
	if err := push(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if err := createCommit(ctx, dir, "kosong", ""); err == nil || !strings.Contains(err.Error(), "nothing to commit") {
		t.Fatalf("commit kosong: %v", err)
	}
}

func TestActionsNeedPost(t *testing.T) {
	server, err := newServer(testStore(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"stage", "unstage", "create-commit", "push", "create-tag", "push-tag"} {
		req := httptest.NewRequest("GET", "/api/"+name, nil)
		req.Host = "127.0.0.1:7878"
		req.Header.Set("X-MyGit", "1")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if !strings.Contains(rec.Body.String(), "gunakan POST") {
			t.Errorf("%s: %s", name, rec.Body)
		}
	}
}

func TestBranches(t *testing.T) {
	ctx, dir, remote, other := context.Background(), testRepo(t), t.TempDir(), t.TempDir()
	git := func(repo string, args ...string) {
		args = append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	current := func() string {
		s, err := workStatus(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		return s.Branch
	}
	git(remote, "init", "-q", "--bare")
	git(dir, "config", "user.name", "t")
	git(dir, "config", "user.email", "t@t")
	git(dir, "config", "commit.gpgsign", "false")
	git(dir, "remote", "add", "origin", remote)
	base := current()
	if err := pull(ctx, dir); err == nil {
		t.Fatal("pull tanpa upstream harus gagal")
	}
	git(dir, "push", "-q", "-u", "origin", base)
	git(remote, "symbolic-ref", "HEAD", "refs/heads/"+base)

	for _, name := range []string{"", "-x", "a b", "@{-1}", base} {
		if err := newBranch(ctx, dir, name); err == nil {
			t.Fatalf("newBranch(%q) harus gagal", name)
		}
	}
	if err := newBranch(ctx, dir, "salinan/a"); err != nil || current() != "salinan/a" {
		t.Fatalf("newBranch: %v %q", err, current())
	}
	if err := checkout(ctx, dir, base, false); err != nil || current() != base {
		t.Fatalf("checkout lokal: %v %q", err, current())
	}
	for _, name := range []string{"tidak-ada", "-f", "origin/" + base} {
		if err := checkout(ctx, dir, name, false); err == nil {
			t.Fatalf("checkout(%q) harus gagal", name)
		}
	}

	// Orang lain mendorong commit ke branch utama dan branch baru.
	git(other, "clone", "-q", remote, ".")
	git(other, "commit", "-q", "--allow-empty", "-m", "dari server")
	git(other, "push", "-q", "origin", "HEAD", "HEAD:refs/heads/tim/b")
	git(dir, "fetch", "-q")
	git(dir, "commit", "-q", "--allow-empty", "-m", "lokal") // riwayat bercabang
	if err := pull(ctx, dir); err != nil {
		t.Fatalf("pull: %v", err)
	}
	if s, err := workStatus(ctx, dir); err != nil || s.Behind != 0 {
		t.Fatalf("setelah pull: %+v %v", s, err)
	}

	for range 2 { // kedua kalinya branch lokalnya sudah ada
		if err := checkout(ctx, dir, "origin/tim/b", true); err != nil || current() != "tim/b" {
			t.Fatalf("checkout remote: %v %q", err, current())
		}
		git(dir, "switch", "-q", base)
	}
}
