package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	commitLimit  = 500
	maxPatchSize = 4 << 20 // 4 MB per file
)

type Branch struct {
	Name    string `json:"name"`
	Ref     string `json:"ref"`
	Remote  bool   `json:"remote"`
	Date    string `json:"date"`
	Author  string `json:"author"`
	Subject string `json:"subject"`
}

type RepoInfo struct {
	Path     string   `json:"path"`
	Current  string   `json:"current"`
	User     string   `json:"user"` // git config user.name, dipakai sebagai nama reviewer
	Branches []Branch `json:"branches"`
}

type Commit struct {
	Hash    string `json:"hash"`
	Short   string `json:"short"`
	Author  string `json:"author"`
	Date    string `json:"date"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
	Merge   bool   `json:"merge"`
}

type FileChange struct {
	Status  string `json:"status"` // A, M, D, R, C, T
	Path    string `json:"path"`
	OldPath string `json:"oldPath,omitempty"`
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
	Binary  bool   `json:"binary"`
}

type Comparison struct {
	From      string       `json:"from"` // commit awal untuk diff
	To        string       `json:"to"`   // commit akhir untuk diff
	MergeBase string       `json:"mergeBase"`
	Ahead     int          `json:"ahead"`
	Behind    int          `json:"behind"`
	Commits   []Commit     `json:"commits"`
	Missing   []Commit     `json:"missing"` // ada di target, belum ada di source
	Files     []FileChange `json:"files"`
	Conflicts []string     `json:"conflicts"`
	// false jika git terlalu lama (< 2.38) untuk simulasi merge
	ConflictChecked bool `json:"conflictChecked"`
}

// runGit menjalankan git di dalam repo dan mengembalikan stdout.
func runGit(ctx context.Context, repo string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	full := append([]string{
		"-C", repo,
		"--no-pager",
		"--literal-pathspecs",
		"-c", "core.quotepath=false",
		"-c", "core.fsmonitor=false",
		"-c", "color.ui=false",
	}, args...)

	cmd := exec.CommandContext(ctx, "git", full...)
	// Jangan sampai git menunggu input password di terminal.
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.Bytes(), fmt.Errorf("git %s: %s: %w", args[0], msg, err)
	}
	return stdout.Bytes(), nil
}

func repoRoot(ctx context.Context, path string) (string, error) {
	if path == "" {
		return "", errors.New("path repository kosong")
	}
	out, err := runGit(ctx, path, "rev-parse", "--show-toplevel")
	if err != nil {
		// bare repository tidak punya working tree
		bare, bareErr := runGit(ctx, path, "rev-parse", "--is-bare-repository")
		if bareErr == nil && strings.TrimSpace(string(bare)) == "true" {
			return path, nil
		}
		return "", fmt.Errorf("%q bukan repository git", path)
	}
	return strings.TrimSpace(string(out)), nil
}

// resolve mengubah nama branch/tag/hash menjadi commit hash penuh.
func resolve(ctx context.Context, repo, ref string) (string, error) {
	out, err := runGit(ctx, repo, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("branch/commit %q tidak ditemukan", ref)
	}
	return strings.TrimSpace(string(out)), nil
}

func repoInfo(ctx context.Context, path string) (*RepoInfo, error) {
	root, err := repoRoot(ctx, path)
	if err != nil {
		return nil, err
	}
	out, err := runGit(ctx, root, "for-each-ref", "--sort=-committerdate",
		"--format=%(refname)%00%(committerdate:iso-strict)%00%(authorname)%00%(contents:subject)%00%(symref)",
		"refs/heads", "refs/remotes")
	if err != nil {
		return nil, err
	}

	info := &RepoInfo{Path: root, Branches: []Branch{}}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, "\x00")
		if len(f) != 5 || f[4] != "" { // lewati symref seperti origin/HEAD
			continue
		}
		b := Branch{Ref: f[0], Date: f[1], Author: f[2], Subject: f[3]}
		if name, ok := strings.CutPrefix(f[0], "refs/heads/"); ok {
			b.Name = name
		} else {
			b.Name = strings.TrimPrefix(f[0], "refs/remotes/")
			b.Remote = true
		}
		info.Branches = append(info.Branches, b)
	}

	if name, err := runGit(ctx, root, "config", "user.name"); err == nil {
		info.User = strings.TrimSpace(string(name))
	}
	if cur, err := runGit(ctx, root, "symbolic-ref", "--quiet", "HEAD"); err == nil {
		info.Current = strings.TrimSpace(string(cur))
	}
	return info, nil
}

func logCommits(ctx context.Context, repo, revRange string) ([]Commit, error) {
	out, err := runGit(ctx, repo, "log", "-z", "--no-show-signature",
		"--max-count="+strconv.Itoa(commitLimit),
		"--format=%H%x1f%h%x1f%an%x1f%aI%x1f%P%x1f%s%x1f%b",
		revRange, "--")
	if err != nil {
		return nil, err
	}
	commits := []Commit{}
	for _, rec := range strings.Split(string(out), "\x00") {
		f := strings.SplitN(rec, "\x1f", 7)
		if len(f) != 7 {
			continue
		}
		commits = append(commits, Commit{
			Hash: f[0], Short: f[1], Author: f[2], Date: f[3],
			Merge:   strings.Contains(f[4], " "),
			Subject: f[5],
			Body:    strings.TrimSpace(f[6]),
		})
	}
	return commits, nil
}

func diffArgs(ignoreWS bool, extra ...string) []string {
	args := []string{"diff", "--no-ext-diff", "--no-textconv", "--find-renames"}
	if ignoreWS {
		args = append(args, "--ignore-all-space")
	}
	return append(args, extra...)
}

func changedFiles(ctx context.Context, repo, from, to string) ([]FileChange, error) {
	status, err := runGit(ctx, repo, diffArgs(false, "--name-status", "-z", from, to, "--")...)
	if err != nil {
		return nil, err
	}
	files := []FileChange{}
	index := map[string]int{}
	f := strings.Split(string(status), "\x00")
	for i := 0; i+1 < len(f); {
		fc := FileChange{Status: f[i][:1]}
		if fc.Status == "R" || fc.Status == "C" {
			if i+2 >= len(f) {
				break
			}
			fc.OldPath, fc.Path = f[i+1], f[i+2]
			i += 3
		} else {
			fc.Path = f[i+1]
			i += 2
		}
		index[fc.Path] = len(files)
		files = append(files, fc)
	}

	stat, err := runGit(ctx, repo, diffArgs(false, "--numstat", "-z", from, to, "--")...)
	if err != nil {
		return nil, err
	}
	n := strings.Split(string(stat), "\x00")
	for i := 0; i < len(n); i++ {
		cols := strings.SplitN(n[i], "\t", 3)
		if len(cols) != 3 {
			continue
		}
		path := cols[2]
		if path == "" && i+2 < len(n) { // rename: path lama & baru menyusul
			path = n[i+2]
			i += 2
		}
		idx, ok := index[path]
		if !ok {
			continue
		}
		if cols[0] == "-" {
			files[idx].Binary = true
			continue
		}
		files[idx].Added, _ = strconv.Atoi(cols[0])
		files[idx].Deleted, _ = strconv.Atoi(cols[1])
	}
	return files, nil
}

// mergeConflicts mensimulasikan merge tanpa menyentuh working tree.
func mergeConflicts(ctx context.Context, repo, target, source string) ([]string, bool) {
	out, err := runGit(ctx, repo, "merge-tree", "--write-tree", "--name-only", "--no-messages", "-z", target, source)
	if err == nil {
		return []string{}, true
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		return []string{}, false
	}
	files := []string{}
	parts := strings.Split(string(out), "\x00")
	for _, p := range parts[1:] { // elemen pertama adalah tree hash
		if p != "" {
			files = append(files, p)
		}
	}
	return files, true
}

// compare membandingkan source (yang direview) terhadap target (tujuan merge).
// direct=false meniru Merge Request GitLab: diff dihitung dari merge base.
func compare(ctx context.Context, repo, source, target string, direct bool) (*Comparison, error) {
	src, err := resolve(ctx, repo, source)
	if err != nil {
		return nil, err
	}
	dst, err := resolve(ctx, repo, target)
	if err != nil {
		return nil, err
	}

	c := &Comparison{From: dst, To: src, Conflicts: []string{}}
	if base, err := runGit(ctx, repo, "merge-base", dst, src); err == nil {
		c.MergeBase = strings.TrimSpace(string(base))
	}
	if !direct {
		if c.MergeBase == "" {
			return nil, errors.New("kedua branch tidak punya commit leluhur bersama; pakai mode \"Langsung\"")
		}
		c.From = c.MergeBase
	}

	counts, err := runGit(ctx, repo, "rev-list", "--left-right", "--count", dst+"..."+src, "--")
	if err != nil {
		return nil, err
	}
	if _, err := fmt.Sscan(string(counts), &c.Behind, &c.Ahead); err != nil {
		return nil, err
	}
	if c.Commits, err = logCommits(ctx, repo, dst+".."+src); err != nil {
		return nil, err
	}
	if c.Missing, err = logCommits(ctx, repo, src+".."+dst); err != nil {
		return nil, err
	}
	if c.Files, err = changedFiles(ctx, repo, c.From, c.To); err != nil {
		return nil, err
	}
	if c.MergeBase != "" {
		c.Conflicts, c.ConflictChecked = mergeConflicts(ctx, repo, dst, src)
	}
	return c, nil
}

// commitDiff mengembalikan rentang dan daftar file untuk satu commit.
func commitDiff(ctx context.Context, repo, hash string) (*Comparison, error) {
	to, err := resolve(ctx, repo, hash)
	if err != nil {
		return nil, err
	}
	from, err := resolve(ctx, repo, to+"^")
	if err != nil { // commit pertama: bandingkan dengan tree kosong
		out, err := runGit(ctx, repo, "hash-object", "-t", "tree", os.DevNull)
		if err != nil {
			return nil, err
		}
		from = strings.TrimSpace(string(out))
	}
	files, err := changedFiles(ctx, repo, from, to)
	if err != nil {
		return nil, err
	}
	return &Comparison{From: from, To: to, Files: files}, nil
}

func filePatch(ctx context.Context, repo, from, to, path, oldPath string, contextLines int, ignoreWS bool) (string, bool, error) {
	args := diffArgs(ignoreWS, "--unified="+strconv.Itoa(contextLines), from, to, "--", path)
	if oldPath != "" {
		args = append(args, oldPath)
	}
	out, err := runGit(ctx, repo, args...)
	if err != nil {
		return "", false, err
	}
	if len(out) > maxPatchSize {
		return string(out[:maxPatchSize]), true, nil
	}
	return string(out), false, nil
}

func isHash(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	return strings.Trim(s, "0123456789abcdef") == ""
}
