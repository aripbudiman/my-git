package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMerge(t *testing.T) {
	ctx, dir, remote := context.Background(), t.TempDir(), t.TempDir()
	git := func(repo string, args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(file, body string) {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		git(dir, "add", file)
		git(dir, "commit", "-qm", file)
	}
	git(remote, "init", "-q", "--bare")
	git(dir, "init", "-q")
	for k, v := range map[string]string{"user.name": "t", "user.email": "t@t", "commit.gpgsign": "false"} {
		git(dir, "config", k, v)
	}
	git(dir, "checkout", "-q", "-b", "main")
	commit("a", "1\n")
	git(dir, "remote", "add", "origin", remote)
	git(dir, "push", "-q", "-u", "origin", "main")
	git(dir, "switch", "-q", "-c", "fitur")
	commit("b", "2\n")
	git(dir, "switch", "-q", "-c", "bentrok", "main")
	commit("a", "bentrok\n")
	git(dir, "switch", "-q", "main")
	commit("a", "main\n")
	git(dir, "push", "-q")
	git(dir, "switch", "-q", "-c", "kerja")

	tip := func(ref string) string { return git(dir, "rev-parse", ref) }
	unchanged := func(name string, err error, main string) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: harus gagal", name)
		}
		if tip("main") != main || git(dir, "branch", "--show-current") != "kerja" || git(dir, "status", "--porcelain") != "" {
			t.Fatalf("%s: repository berubah: %v", name, err)
		}
	}
	main := tip("main")
	unchanged("konflik", mergeBranches(ctx, dir, "bentrok", "main", "", tip("bentrok"), false), main)
	unchanged("source berubah", mergeBranches(ctx, dir, "fitur", "main", "", main, false), main)

	hook := filepath.Join(remote, "hooks", "pre-receive")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	unchanged("push ditolak", mergeBranches(ctx, dir, "fitur", "origin/main", "", tip("fitur"), true), main)
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}

	if err := mergeBranches(ctx, dir, "fitur", "origin/main", "Judul MR", tip("fitur"), true); err != nil {
		t.Fatal(err)
	}
	if git(remote, "rev-parse", "main") != tip("main") || tip("main^2") != tip("fitur") {
		t.Fatal("merge tidak sampai ke server")
	}
	if msg := git(dir, "log", "-1", "--format=%B", "main"); !strings.Contains(msg, "Judul MR") {
		t.Fatalf("pesan merge: %q", msg)
	}
	if git(dir, "branch", "--show-current") != "kerja" {
		t.Fatal("branch aktif tidak dipulihkan")
	}
	unchanged("sudah ter-merge", mergeBranches(ctx, dir, "fitur", "main", "", tip("fitur"), false), tip("main"))
}
