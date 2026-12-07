package main

// Menu "Tag": daftar tag, buat tag di HEAD, dan push tag.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

type Tag struct {
	Name    string `json:"name"`
	Commit  string `json:"commit"`
	Subject string `json:"subject"`
	Date    string `json:"date"`
	Server  string `json:"server,omitempty"` // diisi saat cek server: ada, belum, beda
}

type TagList struct {
	Branch  string `json:"branch"`  // kosong jika detached HEAD
	Head    string `json:"head"`    // kosong jika belum ada commit
	Subject string `json:"subject"` // judul commit HEAD
	Dirty   int    `json:"dirty"`   // file yang belum di-commit
	Remote  string `json:"remote"`
	Tags    []Tag  `json:"tags"`
}

// listTags membaca tag lokal. Remote hanya dihubungi jika check bernilai true.
func listTags(ctx context.Context, repo string, check bool) (*TagList, error) {
	s, err := workStatus(ctx, repo)
	if err != nil {
		return nil, err
	}
	list := &TagList{Branch: s.Branch, Remote: s.Remote, Dirty: dirtyCount(s), Tags: []Tag{}}
	list.Head, list.Subject, _ = strings.Cut(gitLine(ctx, repo, "log", "-1", "--format=%h%x00%s", "HEAD", "--"), "\x00")

	var server map[string]string // nama tag -> hash di remote
	if check {
		if s.Remote == "" {
			return nil, errors.New("repository ini belum punya remote")
		}
		out, err := runGit(ctx, repo, "ls-remote", "--tags", "--refs", s.Remote)
		if err != nil {
			return nil, err
		}
		server = map[string]string{}
		for _, line := range strings.Split(string(out), "\n") {
			if hash, ref, ok := strings.Cut(line, "\t"); ok {
				server[strings.TrimPrefix(ref, "refs/tags/")] = hash
			}
		}
	}

	// Tag beranotasi menunjuk objek tag; %(*objectname) adalah commit-nya.
	out, err := runGit(ctx, repo, "for-each-ref", "--sort=-version:refname", "--sort=-creatordate",
		"--format=%(refname:strip=2)%00%(objectname)%00%(objectname:short)%00%(*objectname:short)%00%(creatordate:iso-strict)%00%(contents:subject)",
		"refs/tags")
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, "\x00")
		if len(f) != 6 {
			continue
		}
		tag := Tag{Name: f[0], Commit: f[2], Date: f[4], Subject: f[5]}
		if f[3] != "" {
			tag.Commit = f[3]
		}
		if server != nil {
			switch server[tag.Name] {
			case "":
				tag.Server = "belum"
			case f[1]:
				tag.Server = "ada"
			default:
				tag.Server = "beda"
			}
		}
		list.Tags = append(list.Tags, tag)
	}
	return list, nil
}

func dirtyCount(s *WorkStatus) int {
	paths := map[string]bool{}
	for _, f := range append(append([]WorkFile{}, s.Staged...), s.Unstaged...) {
		paths[f.Path] = true
	}
	return len(paths)
}

func tagExists(ctx context.Context, repo, name string) bool {
	_, err := runGit(ctx, repo, "show-ref", "--verify", "--quiet", "refs/tags/"+name)
	return err == nil
}

// createTag membuat tag beranotasi di HEAD. Tag yang sudah ada tidak pernah ditimpa.
func createTag(ctx context.Context, repo, name, message string) error {
	_, invalid := runGit(ctx, repo, "check-ref-format", "refs/tags/"+name)
	if invalid != nil || strings.HasPrefix(name, "-") {
		return fmt.Errorf("nama tag %q tidak valid (tanpa spasi)", name)
	}
	if tagExists(ctx, repo, name) {
		return fmt.Errorf("tag %q sudah ada", name)
	}
	if strings.TrimSpace(message) == "" {
		message = name
	}
	_, err := runGit(ctx, repo, "tag", "-a", "-m", message, name)
	return err
}

// pushTag mengirim satu tag. Tidak pernah memakai --force.
func pushTag(ctx context.Context, repo, name string) error {
	if !tagExists(ctx, repo, name) {
		return fmt.Errorf("tag %q tidak ditemukan", name)
	}
	s, err := workStatus(ctx, repo)
	if err != nil {
		return err
	}
	if s.Remote == "" {
		return errors.New("repository ini belum punya remote")
	}
	ref := "refs/tags/" + name
	_, err = runGit(ctx, repo, "push", s.Remote, ref+":"+ref)
	return err
}

func handleTags(r *http.Request) (any, error) {
	q := r.URL.Query()
	repo, err := repoRoot(r.Context(), q.Get("path"))
	if err != nil {
		return nil, err
	}
	return listTags(r.Context(), repo, q.Get("check") == "1")
}
