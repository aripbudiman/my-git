package main

import (
	"context"
	"os/exec"
	"testing"
)

func TestTags(t *testing.T) {
	ctx, dir, remote := context.Background(), testRepo(t), t.TempDir()
	git := func(repo string, args ...string) {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	git(remote, "init", "-q", "--bare")
	git(dir, "remote", "add", "origin", remote)
	git(dir, "config", "user.name", "t")
	git(dir, "config", "user.email", "t@t")
	git(dir, "config", "tag.gpgsign", "false")

	for _, name := range []string{"", "-d", "a b", "x..y"} {
		if err := createTag(ctx, dir, name, ""); err == nil {
			t.Fatalf("createTag(%q) harus gagal", name)
		}
	}
	if err := createTag(ctx, dir, "v1.0.0", "rilis pertama"); err != nil {
		t.Fatal(err)
	}
	if err := createTag(ctx, dir, "v1.0.0", ""); err == nil {
		t.Fatal("tag yang sudah ada tidak boleh ditimpa")
	}
	check := func(want string) {
		t.Helper()
		list, err := listTags(ctx, dir, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(list.Tags) != 1 || list.Tags[0].Server != want || list.Tags[0].Commit != list.Head || list.Tags[0].Subject != "rilis pertama" {
			t.Fatalf("mau %q: %+v", want, list)
		}
	}
	check("belum")
	if err := pushTag(ctx, dir, "tidak-ada"); err == nil {
		t.Fatal("push tag yang tidak ada harus gagal")
	}
	if err := pushTag(ctx, dir, "v1.0.0"); err != nil {
		t.Fatal(err)
	}
	check("ada")
	git(dir, "tag", "-f", "-a", "-m", "rilis pertama", "v1.0.0", "HEAD")
	git(remote, "update-ref", "refs/tags/v1.0.0", "refs/tags/v1.0.0^{commit}")
	check("beda")
	if err := pushTag(ctx, dir, "v1.0.0"); err == nil {
		t.Fatal("push tidak boleh menimpa tag di server")
	}
}
