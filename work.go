package main

// Menu "Perubahan Lokal": status, add/unstage, commit, push, pull, dan ganti branch.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

type WorkFile struct {
	Status  string `json:"status"` // A, M, D, R, C, T, U (konflik), ? (file baru)
	Path    string `json:"path"`
	OldPath string `json:"oldPath,omitempty"`
}

type WorkStatus struct {
	Branch   string     `json:"branch"`   // kosong jika detached HEAD
	Upstream string     `json:"upstream"` // kosong jika belum pernah di-push
	Remote   string     `json:"remote"`   // tujuan push jika belum ada upstream
	Ahead    int        `json:"ahead"`
	Behind   int        `json:"behind"`
	Staged   []WorkFile `json:"staged"`
	Unstaged []WorkFile `json:"unstaged"`
}

func gitLine(ctx context.Context, repo string, args ...string) string {
	out, err := runGit(ctx, repo, args...)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func workStatus(ctx context.Context, repo string) (*WorkStatus, error) {
	out, err := runGit(ctx, repo, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	s := &WorkStatus{Staged: []WorkFile{}, Unstaged: []WorkFile{}}
	f := strings.Split(string(out), "\x00")
	for i := 0; i < len(f); i++ {
		if len(f[i]) < 4 {
			continue
		}
		x, y, path := f[i][0], f[i][1], f[i][3:]
		old := ""
		if strings.ContainsRune("RC", rune(x)) || strings.ContainsRune("RC", rune(y)) {
			if i+1 < len(f) {
				i++
				old = f[i]
			}
		}
		switch xy := string([]byte{x, y}); {
		case xy == "??":
			s.Unstaged = append(s.Unstaged, WorkFile{Status: "?", Path: path})
		case xy == "DD" || xy == "AA" || x == 'U' || y == 'U':
			s.Unstaged = append(s.Unstaged, WorkFile{Status: "U", Path: path})
		default:
			if x != ' ' {
				s.Staged = append(s.Staged, workFile(x, path, old))
			}
			if y != ' ' {
				s.Unstaged = append(s.Unstaged, workFile(y, path, old))
			}
		}
	}

	s.Branch = gitLine(ctx, repo, "symbolic-ref", "--quiet", "--short", "HEAD")
	s.Upstream = gitLine(ctx, repo, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
	remotes := strings.Fields(gitLine(ctx, repo, "remote"))
	if slices.Contains(remotes, "origin") {
		s.Remote = "origin"
	} else if len(remotes) > 0 {
		s.Remote = remotes[0]
	}
	if s.Upstream != "" {
		counts := strings.Fields(gitLine(ctx, repo, "rev-list", "--left-right", "--count", "@{upstream}...HEAD", "--"))
		if len(counts) == 2 {
			s.Behind, _ = strconv.Atoi(counts[0])
			s.Ahead, _ = strconv.Atoi(counts[1])
		}
	}
	return s, nil
}

func workFile(code byte, path, old string) WorkFile {
	w := WorkFile{Status: string(code), Path: path}
	if code == 'R' || code == 'C' {
		w.OldPath = old
	}
	return w
}

func workPatch(ctx context.Context, repo, path, oldPath string, staged bool) (string, bool, error) {
	if path == "" {
		return "", false, errors.New("nama file kosong")
	}
	var args []string
	untracked := !staged && gitLine(ctx, repo, "ls-files", "--others", "--exclude-standard", "--", path) != ""
	switch {
	case untracked:
		// --no-index bisa membaca file mana pun, jadi hanya dipakai untuk file untracked di repo ini.
		args = diffArgs(false, "--no-index", "--", "/dev/null", path)
	case staged:
		args = diffArgs(false, "--cached", "--", path)
	default:
		args = diffArgs(false, "--", path)
	}
	if oldPath != "" {
		args = append(args, oldPath)
	}
	out, err := runGit(ctx, repo, args...)
	// diff --no-index keluar dengan kode 1 jika ada perbedaan.
	if err != nil && !(untracked && len(out) > 0) {
		return "", false, err
	}
	if len(out) > maxPatchSize {
		return string(out[:maxPatchSize]), true, nil
	}
	return string(out), false, nil
}

func stage(ctx context.Context, repo string, paths []string) error {
	if len(paths) == 0 {
		return errors.New("tidak ada file yang dipilih")
	}
	_, err := runGit(ctx, repo, append([]string{"add", "-A", "--"}, paths...)...)
	return err
}

// unstage hanya mengeluarkan file dari index; isi file di folder tidak diubah.
func unstage(ctx context.Context, repo string, paths []string) error {
	if len(paths) == 0 {
		return errors.New("tidak ada file yang dipilih")
	}
	_, err := runGit(ctx, repo, append([]string{"reset", "-q", "--"}, paths...)...)
	return err
}

func createCommit(ctx context.Context, repo, summary, body string) error {
	if strings.TrimSpace(summary) == "" {
		return errors.New("judul commit kosong")
	}
	args := []string{"commit", "-m", summary}
	if strings.TrimSpace(body) != "" {
		args = append(args, "-m", body)
	}
	out, err := runGit(ctx, repo, args...)
	if err != nil && len(out) > 0 { // alasan kegagalan sering ditulis git ke stdout
		return errors.New(strings.TrimSpace(string(out)) + "\n" + err.Error())
	}
	return err
}

// push mengirim branch aktif. Tidak pernah memakai --force.
func push(ctx context.Context, repo string) error {
	s, err := workStatus(ctx, repo)
	if err != nil {
		return err
	}
	switch {
	case s.Branch == "":
		return errors.New("HEAD sedang detached; checkout sebuah branch dulu")
	case s.Upstream != "":
		_, err = runGit(ctx, repo, "push")
	case s.Remote == "":
		return errors.New("repository ini belum punya remote")
	default:
		_, err = runGit(ctx, repo, "push", "--set-upstream", s.Remote, "refs/heads/"+s.Branch)
	}
	return err
}

// localExists melaporkan apakah branch lokal dengan nama persis itu ada.
func localExists(ctx context.Context, repo, name string) bool {
	_, err := runGit(ctx, repo, "show-ref", "--verify", "--quiet", "refs/heads/"+name)
	return err == nil
}

// checkout pindah ke branch yang sudah ada. Branch remote dibuatkan branch lokal
// yang melacaknya, atau pindah ke branch lokal bernama sama jika sudah ada.
// Perubahan yang belum di-commit tidak pernah dibuang: git menolak jika bentrok.
func checkout(ctx context.Context, repo, name string, remote bool) error {
	if !remote {
		if !localExists(ctx, repo, name) {
			return fmt.Errorf("branch %q tidak ditemukan", name)
		}
		_, err := runGit(ctx, repo, "switch", "--no-guess", name)
		return err
	}
	ref := "refs/remotes/" + name
	if _, err := runGit(ctx, repo, "show-ref", "--verify", "--quiet", ref); err != nil {
		return fmt.Errorf("branch remote %q tidak ditemukan", name)
	}
	for _, r := range strings.Fields(gitLine(ctx, repo, "remote")) {
		local, ok := strings.CutPrefix(name, r+"/")
		if !ok {
			continue
		}
		if localExists(ctx, repo, local) {
			return checkout(ctx, repo, local, false)
		}
		_, err := runGit(ctx, repo, "switch", "-c", local, "--track", ref)
		return err
	}
	return fmt.Errorf("remote untuk %q tidak ditemukan", name)
}

// newBranch setara git checkout -b: branch baru dari posisi sekarang, lalu pindah ke sana.
func newBranch(ctx context.Context, repo, name string) error {
	// --branch juga menerima singkatan seperti @{-1}, jadi hasilnya harus sama persis.
	if name == "" || gitLine(ctx, repo, "check-ref-format", "--branch", name) != name {
		return fmt.Errorf("nama branch %q tidak valid (tanpa spasi)", name)
	}
	_, err := runGit(ctx, repo, "switch", "-c", name)
	return err
}

// pull menarik perubahan upstream ke branch aktif. Jika riwayat bercabang dan
// user belum mengatur pull.rebase / pull.ff, hasilnya digabung dengan merge.
func pull(ctx context.Context, repo string) error {
	s, err := workStatus(ctx, repo)
	switch {
	case err != nil:
		return err
	case s.Branch == "":
		return errors.New("HEAD sedang detached; checkout sebuah branch dulu")
	case s.Upstream == "":
		return errors.New("branch ini belum punya upstream; push dulu")
	}
	args := []string{"pull", "--no-edit"}
	if gitLine(ctx, repo, "config", "pull.rebase") == "" && gitLine(ctx, repo, "config", "pull.ff") == "" {
		args = append(args, "--no-rebase")
	}
	out, err := runGit(ctx, repo, args...)
	if err != nil && len(out) > 0 { // daftar konflik ditulis git ke stdout
		return errors.New(strings.TrimSpace(string(out)) + "\n" + err.Error())
	}
	return err
}

func handleStatus(r *http.Request) (any, error) {
	repo, err := repoRoot(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		return nil, err
	}
	return workStatus(r.Context(), repo)
}

func handleWorkDiff(r *http.Request) (any, error) {
	q := r.URL.Query()
	repo, err := repoRoot(r.Context(), q.Get("path"))
	if err != nil {
		return nil, err
	}
	patch, truncated, err := workPatch(r.Context(), repo, q.Get("file"), q.Get("old"), q.Get("staged") == "1")
	if err != nil {
		return nil, err
	}
	return map[string]any{"patch": patch, "truncated": truncated}, nil
}

type actionRequest struct {
	Paths   []string `json:"paths"`
	Summary string   `json:"summary"`
	Body    string   `json:"body"`
	Branch  string   `json:"branch"`
	Remote  bool     `json:"remote"`
	Tag     string   `json:"tag"`
}

// action membungkus operasi yang mengubah repository dan membalas status terbaru.
func action(run func(ctx context.Context, repo string, req actionRequest) error) handler {
	return mutate(run, func(ctx context.Context, repo string) (any, error) { return workStatus(ctx, repo) })
}

// mutate menjalankan operasi POST pada repository, lalu membalas hasil reply.
func mutate(run func(ctx context.Context, repo string, req actionRequest) error,
	reply func(ctx context.Context, repo string) (any, error)) handler {
	return func(r *http.Request) (any, error) {
		if r.Method != http.MethodPost {
			return nil, errors.New("gunakan POST")
		}
		repo, err := repoRoot(r.Context(), r.URL.Query().Get("path"))
		if err != nil {
			return nil, err
		}
		var req actionRequest
		if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20)).Decode(&req); err != nil {
			return nil, errors.New("isi permintaan tidak valid")
		}
		if err := run(r.Context(), repo, req); err != nil {
			return nil, err
		}
		return reply(r.Context(), repo)
	}
}
