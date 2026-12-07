package main

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, err := openStore(filepath.Join(t.TempDir(), "sub dir", "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.db.Close() })
	return s
}

func TestReviewHistory(t *testing.T) {
	ctx, s, dir := context.Background(), testStore(t), testRepo(t)
	git := func(args ...string) {
		args = append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	p, err := s.addProject(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := s.startReview(ctx, p.ID, "fitur", "main", "mr", "")
	if err != nil || preview.ID != 0 || preview.Snapshot.Ahead != 1 {
		t.Fatalf("pratinjau: %+v %v", preview, err)
	}
	if list, _ := s.reviews(ctx, p.ID); len(list) != 0 {
		t.Fatalf("pratinjau tidak boleh masuk daftar: %+v", list)
	}
	first, err := s.startReview(ctx, p.ID, "fitur", "main", "mr", "Fitur baru")
	if err != nil || first.Snapshot.Ahead != 1 {
		t.Fatalf("review baru: %+v %v", first, err)
	}
	notes := json.RawMessage(`[{"text":"a"},{"text":"b","resolved":true}]`)
	if err := s.saveReview(ctx, reviewUpdate{ID: first.ID, Notes: notes}); err != nil {
		t.Fatal(err)
	}
	if again, err := s.startReview(ctx, p.ID, "fitur", "main", "mr", ""); err != nil || again.ID != first.ID || string(again.Notes) != string(notes) {
		t.Fatalf("harus melanjutkan review yang sama: %+v %v", again, err)
	}

	// Setelah di-merge dan branch dihapus, hasil tersimpan tidak boleh hilang.
	git("merge", "-q", "-X", "theirs", "fitur", "-m", "merge")
	merged, err := s.refresh(ctx, first.ID, "")
	if err != nil || merged.Notice == "" || len(merged.Snapshot.Files) == 0 {
		t.Fatalf("setelah merge: %+v %v", merged, err)
	}
	git("branch", "-qD", "fitur")
	if gone, err := s.refresh(ctx, first.ID, ""); err != nil || gone.Notice == "" || len(gone.Snapshot.Files) == 0 {
		t.Fatalf("branch dihapus: %+v %v", gone, err)
	}

	done := "done"
	if err := s.saveReview(ctx, reviewUpdate{ID: first.ID, Status: &done}); err != nil {
		t.Fatal(err)
	}
	git("branch", "fitur")
	second, err := s.startReview(ctx, p.ID, "fitur", "main", "mr", "Putaran dua")
	if err != nil || second.ID == first.ID {
		t.Fatalf("review selesai harus jadi riwayat: %+v %v", second, err)
	}

	// Menghapus project dari sidebar tidak menghapus riwayat.
	if err := s.removeProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.projects(ctx); len(list) != 0 {
		t.Fatalf("project masih tampil: %+v", list)
	}
	if back, err := s.addProject(ctx, dir); err != nil || back.ID != p.ID {
		t.Fatalf("tambah lagi: %+v %v", back, err)
	}
	list, err := s.reviews(ctx, p.ID)
	if err != nil || len(list) != 2 || list[1].Notes != 2 || list[1].OpenNotes != 1 || list[1].Status != "done" || list[1].Title != "Fitur baru" {
		t.Fatalf("daftar: %+v %v", list, err)
	}
}

func TestAddTitleColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lama.db")
	old, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.db.Exec("ALTER TABLE reviews DROP COLUMN title"); err != nil {
		t.Fatal(err)
	}
	old.db.Close()
	s, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	if _, err := s.reviews(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
}
