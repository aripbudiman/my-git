package main

// Penyimpanan SQLite: daftar project di sidebar dan riwayat Merge Request (review).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS projects (
	id     INTEGER PRIMARY KEY,
	path   TEXT NOT NULL UNIQUE,
	hidden INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS reviews (
	id         INTEGER PRIMARY KEY,
	project_id INTEGER NOT NULL REFERENCES projects(id),
	title      TEXT NOT NULL DEFAULT '',
	source     TEXT NOT NULL,
	target     TEXT NOT NULL,
	mode       TEXT NOT NULL,
	status     TEXT NOT NULL DEFAULT 'open',
	snapshot   TEXT NOT NULL,
	notes      TEXT NOT NULL DEFAULT '[]',
	viewed     TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`

type Store struct{ db *sql.DB }

type Project struct {
	ID      int64  `json:"id"`
	Path    string `json:"path"`
	Name    string `json:"name"`
	Missing bool   `json:"missing"` // folder sudah dipindah atau dihapus
}

type Review struct {
	ID        int64           `json:"id"`
	ProjectID int64           `json:"projectId"`
	Title     string          `json:"title"`
	Source    string          `json:"source"`
	Target    string          `json:"target"`
	Mode      string          `json:"mode"`   // mr atau direct
	Status    string          `json:"status"` // open atau done
	Snapshot  *Comparison     `json:"snapshot"`
	Notes     json.RawMessage `json:"notes"`
	Viewed    json.RawMessage `json:"viewed"`
	CreatedAt string          `json:"createdAt"`
	UpdatedAt string          `json:"updatedAt"`
	Notice    string          `json:"notice,omitempty"` // kenapa yang tampil hasil tersimpan
}

type ReviewSummary struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Source    string `json:"source"`
	Target    string `json:"target"`
	Status    string `json:"status"`
	Files     int    `json:"files"`
	Commits   int    `json:"commits"`
	Notes     int    `json:"notes"`
	OpenNotes int    `json:"openNotes"`
	UpdatedAt string `json:"updatedAt"`
}

func defaultDBPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "compare-git", "data.db"), nil
}

func openStore(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	dsn := (&neturl.URL{Scheme: "file", Path: path, RawQuery: "_pragma=busy_timeout(5000)"}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("database %s: %w", path, err)
	}
	// Database versi sebelumnya belum punya kolom title.
	var hasTitle bool
	err = db.QueryRow("SELECT count(*) > 0 FROM pragma_table_info('reviews') WHERE name = 'title'").Scan(&hasTitle)
	if err == nil && !hasTitle {
		_, err = db.Exec("ALTER TABLE reviews ADD COLUMN title TEXT NOT NULL DEFAULT ''")
	}
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("database %s: %w", path, err)
	}
	return &Store{db}, nil
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

func (s *Store) projects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, path FROM projects WHERE hidden = 0 ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Project{}
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Path); err != nil {
			return nil, err
		}
		p.Name = filepath.Base(p.Path)
		_, statErr := os.Stat(p.Path)
		p.Missing = statErr != nil
		list = append(list, p)
	}
	return list, rows.Err()
}

func (s *Store) addProject(ctx context.Context, path string) (*Project, error) {
	root, err := repoRoot(ctx, path)
	if err != nil {
		return nil, err
	}
	if root, err = filepath.Abs(root); err != nil {
		return nil, err
	}
	p := &Project{Path: root, Name: filepath.Base(root)}
	err = s.db.QueryRowContext(ctx,
		"INSERT INTO projects (path) VALUES (?) ON CONFLICT (path) DO UPDATE SET hidden = 0 RETURNING id",
		root).Scan(&p.ID)
	return p, err
}

// removeProject hanya menyembunyikan, supaya riwayat review kembali jika folder ditambah lagi.
func (s *Store) removeProject(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, "UPDATE projects SET hidden = 1 WHERE id = ?", id)
	return err
}

func (s *Store) review(ctx context.Context, id int64) (*Review, error) {
	var r Review
	var snapshot, notes, viewed string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, project_id, title, source, target, mode, status, snapshot, notes, viewed, created_at, updated_at
		 FROM reviews WHERE id = ?`, id).
		Scan(&r.ID, &r.ProjectID, &r.Title, &r.Source, &r.Target, &r.Mode, &r.Status, &snapshot, &notes, &viewed, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("review tidak ditemukan")
	}
	if err != nil {
		return nil, err
	}
	r.Notes, r.Viewed = json.RawMessage(notes), json.RawMessage(viewed)
	return &r, json.Unmarshal([]byte(snapshot), &r.Snapshot)
}

func (s *Store) reviews(ctx context.Context, projectID int64) ([]ReviewSummary, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, title, source, target, status, snapshot, notes, updated_at
		 FROM reviews WHERE project_id = ? ORDER BY status = 'done', updated_at DESC, id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []ReviewSummary{}
	for rows.Next() {
		var r ReviewSummary
		var snapshot, notes string
		if err := rows.Scan(&r.ID, &r.Title, &r.Source, &r.Target, &r.Status, &snapshot, &notes, &r.UpdatedAt); err != nil {
			return nil, err
		}
		var c Comparison
		var n []struct {
			Resolved bool `json:"resolved"`
		}
		if err := errors.Join(json.Unmarshal([]byte(snapshot), &c), json.Unmarshal([]byte(notes), &n)); err != nil {
			return nil, err
		}
		r.Files, r.Commits, r.Notes = len(c.Files), c.Ahead, len(n)
		for _, note := range n {
			if !note.Resolved {
				r.OpenNotes++
			}
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

// openReviewID mencari review yang belum selesai untuk pasangan branch ini; 0 jika tidak ada.
func (s *Store) openReviewID(ctx context.Context, projectID int64, source, target string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx,
		"SELECT id FROM reviews WHERE project_id = ? AND source = ? AND target = ? AND status = 'open' ORDER BY id DESC",
		projectID, source, target).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func (s *Store) insertReview(ctx context.Context, projectID int64, title, source, target, mode string, c *Comparison) (int64, error) {
	snapshot, err := json.Marshal(c)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx,
		"INSERT INTO reviews (project_id, title, source, target, mode, snapshot, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		projectID, title, source, target, mode, string(snapshot), now(), now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) projectPath(ctx context.Context, id int64) (string, error) {
	var path string
	err := s.db.QueryRowContext(ctx, "SELECT path FROM projects WHERE id = ?", id).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.New("project tidak ditemukan")
	}
	return path, err
}

// refresh menghitung ulang review yang masih open. Hasil tersimpan dipertahankan
// jika perbandingan baru gagal atau sudah kosong (branch dihapus atau di-merge).
func (s *Store) refresh(ctx context.Context, id int64, mode string) (*Review, error) {
	r, err := s.review(ctx, id)
	if err != nil || r.Status == "done" {
		return r, err
	}
	if mode == "" {
		mode = r.Mode
	}
	repo, err := s.projectPath(ctx, r.ProjectID)
	if err != nil {
		return nil, err
	}
	fresh, err := compare(ctx, repo, r.Source, r.Target, mode == "direct")
	if err != nil {
		r.Notice = "Tidak bisa membandingkan ulang (" + err.Error() + "). Menampilkan hasil tersimpan."
		return r, nil
	}
	if fresh.Ahead == 0 && r.Snapshot.Ahead > 0 {
		r.Notice = r.Source + " sudah tidak punya commit baru terhadap " + r.Target +
			" (mungkin sudah di-merge). Menampilkan hasil tersimpan."
		return r, nil
	}
	snapshot, err := json.Marshal(fresh)
	if err != nil {
		return nil, err
	}
	if fresh.From != r.Snapshot.From || fresh.To != r.Snapshot.To || mode != r.Mode {
		r.UpdatedAt = now()
	}
	r.Snapshot, r.Mode = fresh, mode
	_, err = s.db.ExecContext(ctx, "UPDATE reviews SET snapshot = ?, mode = ?, updated_at = ? WHERE id = ?",
		string(snapshot), mode, r.UpdatedAt, id)
	return r, err
}

// startReview melanjutkan MR open untuk pasangan branch ini. Jika belum ada, tanpa judul
// hasilnya hanya pratinjau (ID 0, tidak disimpan); dengan judul dibuat MR baru.
func (s *Store) startReview(ctx context.Context, projectID int64, source, target, mode, title string) (*Review, error) {
	if mode != "direct" {
		mode = "mr"
	}
	id, err := s.openReviewID(ctx, projectID, source, target)
	if err != nil {
		return nil, err
	}
	if id != 0 {
		return s.refresh(ctx, id, mode)
	}
	repo, err := s.projectPath(ctx, projectID)
	if err != nil {
		return nil, err
	}
	c, err := compare(ctx, repo, source, target, mode == "direct")
	if err != nil {
		return nil, err
	}
	if title = strings.TrimSpace(title); title == "" {
		return &Review{ProjectID: projectID, Source: source, Target: target, Mode: mode, Status: "open",
			Snapshot: c, Notes: json.RawMessage("[]"), Viewed: json.RawMessage("{}")}, nil
	}
	if id, err = s.insertReview(ctx, projectID, title, source, target, mode, c); err != nil {
		return nil, err
	}
	return s.review(ctx, id)
}

type reviewUpdate struct {
	ID     int64           `json:"id"`
	Title  *string         `json:"title"`
	Status *string         `json:"status"`
	Notes  json.RawMessage `json:"notes"`
	Viewed json.RawMessage `json:"viewed"`
}

// saveReview hanya mengubah bagian yang dikirim.
func (s *Store) saveReview(ctx context.Context, u reviewUpdate) error {
	sets, args := []string{}, []any{}
	if u.Title != nil {
		title := strings.TrimSpace(*u.Title)
		if title == "" {
			return errors.New("judul MR kosong")
		}
		sets, args = append(sets, "title = ?"), append(args, title)
	}
	if u.Status != nil {
		if *u.Status != "open" && *u.Status != "done" {
			return errors.New("status harus open atau done")
		}
		sets, args = append(sets, "status = ?"), append(args, *u.Status)
	}
	if u.Notes != nil {
		var list []map[string]any
		if err := json.Unmarshal(u.Notes, &list); err != nil || list == nil {
			return errors.New("notes harus berupa daftar")
		}
		sets, args = append(sets, "notes = ?"), append(args, string(u.Notes))
	}
	if u.Viewed != nil {
		var m map[string][]string
		if err := json.Unmarshal(u.Viewed, &m); err != nil || m == nil {
			return errors.New("viewed tidak valid")
		}
		sets, args = append(sets, "viewed = ?"), append(args, string(u.Viewed))
	}
	if len(sets) == 0 {
		return errors.New("tidak ada yang disimpan")
	}
	if u.Title != nil || u.Status != nil || u.Notes != nil {
		sets, args = append(sets, "updated_at = ?"), append(args, now())
	}
	_, err := s.db.ExecContext(ctx, "UPDATE reviews SET "+strings.Join(sets, ", ")+" WHERE id = ?", append(args, u.ID)...)
	return err
}

func (s *Store) deleteReview(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM reviews WHERE id = ?", id)
	return err
}

// importReview memindahkan catatan lama dari localStorage. Review yang sudah ada tidak ditimpa.
func (s *Store) importReview(ctx context.Context, path, source, target string, notes, viewed json.RawMessage) error {
	p, err := s.addProject(ctx, path)
	if err != nil {
		return err
	}
	id, err := s.openReviewID(ctx, p.ID, source, target)
	if err != nil || id != 0 {
		return err
	}
	c, err := compare(ctx, p.Path, source, target, false)
	if err != nil { // branch sudah tidak ada: catatannya tetap disimpan
		c = &Comparison{Commits: []Commit{}, Missing: []Commit{}, Files: []FileChange{}, Conflicts: []string{}}
	}
	if id, err = s.insertReview(ctx, p.ID, "", source, target, "mr", c); err != nil {
		return err
	}
	return s.saveReview(ctx, reviewUpdate{ID: id, Notes: notes, Viewed: viewed})
}

/* ---------- Handler ---------- */

// post membaca isi JSON dari permintaan POST.
func post[T any](run func(ctx context.Context, req T) (any, error)) handler {
	return func(r *http.Request) (any, error) {
		if r.Method != http.MethodPost {
			return nil, errors.New("gunakan POST")
		}
		var req T
		if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 16<<20)).Decode(&req); err != nil {
			return nil, errors.New("isi permintaan tidak valid")
		}
		return run(r.Context(), req)
	}
}

func queryID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.URL.Query().Get(name), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parameter %s tidak valid", name)
	}
	return id, nil
}

func (s *Store) routes(mux *http.ServeMux) {
	ok := map[string]bool{"ok": true}
	type idRequest struct {
		ID int64 `json:"id"`
	}

	mux.HandleFunc("/api/projects", api(func(r *http.Request) (any, error) {
		return s.projects(r.Context())
	}))
	mux.HandleFunc("/api/projects/add", api(post(func(ctx context.Context, req struct {
		Path string `json:"path"`
	}) (any, error) {
		return s.addProject(ctx, req.Path)
	})))
	mux.HandleFunc("/api/projects/remove", api(post(func(ctx context.Context, req idRequest) (any, error) {
		return ok, s.removeProject(ctx, req.ID)
	})))
	mux.HandleFunc("/api/reviews", api(func(r *http.Request) (any, error) {
		id, err := queryID(r, "project")
		if err != nil {
			return nil, err
		}
		return s.reviews(r.Context(), id)
	}))
	mux.HandleFunc("/api/review/project", api(func(r *http.Request) (any, error) {
		id, err := queryID(r, "id")
		if err != nil {
			return nil, err
		}
		review, err := s.review(r.Context(), id)
		if err != nil {
			return nil, err
		}
		return map[string]int64{"project": review.ProjectID}, nil
	}))
	mux.HandleFunc("/api/review/compare", api(post(func(ctx context.Context, req struct {
		Project int64  `json:"project"`
		Source  string `json:"source"`
		Target  string `json:"target"`
		Mode    string `json:"mode"`
		Title   string `json:"title"`
	}) (any, error) {
		return s.startReview(ctx, req.Project, req.Source, req.Target, req.Mode, req.Title)
	})))
	mux.HandleFunc("/api/review/open", api(post(func(ctx context.Context, req idRequest) (any, error) {
		return s.refresh(ctx, req.ID, "")
	})))
	mux.HandleFunc("/api/review/save", api(post(func(ctx context.Context, req reviewUpdate) (any, error) {
		return ok, s.saveReview(ctx, req)
	})))
	mux.HandleFunc("/api/review/merge", api(post(func(ctx context.Context, req struct {
		ID     int64  `json:"id"`
		Expect string `json:"expect"`
		Push   bool   `json:"push"`
	}) (any, error) {
		return ok, s.mergeReview(ctx, req.ID, req.Expect, req.Push)
	})))
	mux.HandleFunc("/api/review/delete", api(post(func(ctx context.Context, req idRequest) (any, error) {
		return ok, s.deleteReview(ctx, req.ID)
	})))
	mux.HandleFunc("/api/import", api(post(func(ctx context.Context, req struct {
		Path   string          `json:"path"`
		Source string          `json:"source"`
		Target string          `json:"target"`
		Notes  json.RawMessage `json:"notes"`
		Viewed json.RawMessage `json:"viewed"`
	}) (any, error) {
		return ok, s.importReview(ctx, req.Path, req.Source, req.Target, req.Notes, req.Viewed)
	})))
}
