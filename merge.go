package main

// Tombol Merge pada MR: menggabungkan source ke target di repository lokal.

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// mergeBranches menggabungkan source ke target dengan merge commit. expect adalah commit
// source yang direview. Semua atau tidak sama sekali: jika konflik atau push ditolak,
// target dikembalikan. Branch yang sedang aktif dipulihkan setelahnya.
func mergeBranches(ctx context.Context, repo, source, target, title, expect string, doPush bool) (err error) {
	ctx = context.WithoutCancel(ctx) // tab yang ditutup tidak boleh memutus di tengah jalan

	tip, err := resolve(ctx, repo, source)
	if err != nil {
		return err
	}
	if tip != expect {
		return fmt.Errorf("%s sudah berubah sejak direview; buka ulang MR ini lalu cek lagi", source)
	}
	status, err := workStatus(ctx, repo)
	if err != nil {
		return err
	}
	for _, f := range append(status.Staged, status.Unstaged...) {
		if f.Status != "?" {
			return errors.New("masih ada perubahan yang belum di-commit; commit dulu di Perubahan Lokal")
		}
	}

	remote := !localExists(ctx, repo, target)
	original, head := status.Branch, gitLine(ctx, repo, "rev-parse", "HEAD")
	if err := checkout(ctx, repo, target, remote); err != nil {
		return err
	}
	local := gitLine(ctx, repo, "symbolic-ref", "--short", "HEAD")
	defer func() {
		if original == local {
			return
		}
		args := []string{"switch", "--no-guess", original}
		if original == "" { // sebelumnya detached HEAD
			args = []string{"switch", "--detach", head}
		}
		if _, back := runGit(ctx, repo, args...); back != nil {
			err = errors.Join(err, fmt.Errorf("tidak bisa kembali ke branch semula: %w", back))
		}
	}()
	if local == source {
		return fmt.Errorf("source dan target sama-sama branch %s; cukup Push", local)
	}

	// Samakan target dengan server dulu. Tanpa jaringan, push yang akan menolak.
	upstream := gitLine(ctx, repo, "rev-parse", "--symbolic-full-name", "@{upstream}")
	if remote {
		upstream = "refs/remotes/" + target
	}
	if upstream != "" {
		runGit(ctx, repo, "fetch", "--quiet")
		if _, err := runGit(ctx, repo, "merge", "--ff-only", "--quiet", upstream); err != nil {
			return fmt.Errorf("%s dan server sudah bercabang; pull dan selesaikan dulu: %w", local, err)
		}
		if doPush && gitLine(ctx, repo, "rev-list", "--count", upstream+"..HEAD") != "0" {
			return fmt.Errorf("%s punya commit lokal yang belum di-push; push atau periksa dulu", local)
		}
	}
	if _, err := runGit(ctx, repo, "merge-base", "--is-ancestor", tip, "HEAD"); err == nil {
		return fmt.Errorf("%s sudah ada di %s, tidak ada yang perlu di-merge", source, local)
	}

	before := gitLine(ctx, repo, "rev-parse", "HEAD")
	args := []string{"merge", "--no-ff", "--no-edit", "-m", fmt.Sprintf("Merge branch '%s' into %s", source, local)}
	if title != "" {
		args = append(args, "-m", title)
	}
	if out, err := runGit(ctx, repo, append(args, tip)...); err != nil {
		runGit(ctx, repo, "merge", "--abort")
		return fmt.Errorf("merge gagal dan sudah dibatalkan:\n%s\n%w", strings.TrimSpace(string(out)), err)
	}
	if doPush {
		if err := push(ctx, repo); err != nil {
			if _, undo := runGit(ctx, repo, "reset", "--keep", before); undo != nil {
				return errors.Join(err, undo)
			}
			return fmt.Errorf("push ditolak, merge dibatalkan: %w", err)
		}
	}
	return nil
}

// mergeReview me-merge MR yang masih open lalu menandainya selesai.
func (s *Store) mergeReview(ctx context.Context, id int64, expect string, doPush bool) error {
	r, err := s.review(ctx, id)
	if err != nil {
		return err
	}
	if r.Status != "open" {
		return errors.New("MR ini sudah selesai")
	}
	repo, err := s.projectPath(ctx, r.ProjectID)
	if err != nil {
		return err
	}
	if err := mergeBranches(ctx, repo, r.Source, r.Target, r.Title, expect, doPush); err != nil {
		return err
	}
	done := "done"
	return s.saveReview(context.WithoutCancel(ctx), reviewUpdate{ID: id, Status: &done})
}
