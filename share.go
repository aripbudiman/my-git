package main

// Link per MR: http://127.0.0.1:7878/mr/<id>. Browser mendapat aplikasinya,
// sedangkan curl atau AI mendapat isi MR sebagai teks Markdown (juga di /mr/<id>.md).
// Tab MR punya alamat sendiri, misalnya /mr/<id>/perubahan.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strconv"
	"strings"
)

const shareLimit = 600 << 10 // diff yang disertakan dalam satu dokumen

type shareNote struct {
	File      string      `json:"file"`
	Line      int         `json:"line"`
	StartLine int         `json:"startLine"`
	Side      string      `json:"side"`
	Code      string      `json:"code"`
	Author    string      `json:"author"`
	Text      string      `json:"text"`
	Resolved  bool        `json:"resolved"`
	Replies   []shareNote `json:"replies"`
}

// fenced membungkus teks dengan pagar yang tidak muncul di dalam teksnya.
func fenced(text string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + "diff\n" + strings.TrimRight(text, "\n") + "\n" + fence + "\n"
}

// markdown menulis isi MR. only: hanya diff file itu, kosong berarti semua.
func (s *Store) markdown(ctx context.Context, id int64, only, base string) (string, error) {
	r, err := s.refresh(ctx, id, "")
	if err != nil {
		return "", err
	}
	repo, err := s.projectPath(ctx, r.ProjectID)
	if err != nil {
		return "", err
	}
	var notes []shareNote
	if err := json.Unmarshal(r.Notes, &notes); err != nil {
		return "", err
	}
	c := r.Snapshot
	title := r.Title
	if title == "" {
		title = r.Source + " → " + r.Target
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# MR #%d: %s\n\n", r.ID, title)
	fmt.Fprintf(&b, "- Repository: `%s`\n", repo)
	fmt.Fprintf(&b, "- Perubahan dari `%s` yang akan masuk ke `%s` (status: %s)\n", r.Source, r.Target, r.Status)
	fmt.Fprintf(&b, "- Commit diff: `git -C %s diff %s %s`\n", repo, c.From, c.To)
	fmt.Fprintf(&b, "- Komentar per baris di browser: %s/mr/%d/perubahan (klik nomor baris)\n", base, r.ID)
	if r.Notice != "" {
		fmt.Fprintf(&b, "- Catatan: %s\n", r.Notice)
	}
	if len(c.Conflicts) > 0 {
		fmt.Fprintf(&b, "- Konflik jika di-merge: %s\n", strings.Join(c.Conflicts, ", "))
	}

	fmt.Fprintf(&b, "\n## Commit (%d)\n\n", len(c.Commits))
	for _, commit := range c.Commits {
		fmt.Fprintf(&b, "- `%s` %s (%s)\n", commit.Short, commit.Subject, commit.Author)
	}
	fmt.Fprintf(&b, "\n## File berubah (%d)\n\n", len(c.Files))
	for _, f := range c.Files {
		fmt.Fprintf(&b, "- %s `%s` +%d −%d\n", f.Status, f.Path, f.Added, f.Deleted)
	}

	if len(notes) > 0 {
		fmt.Fprintf(&b, "\n## Komentar review (%d)\n", len(notes))
		for _, n := range notes {
			state := "belum selesai"
			if n.Resolved {
				state = "selesai"
			}
			line := strconv.Itoa(n.Line)
			if n.StartLine > 0 && n.StartLine != n.Line {
				line = strconv.Itoa(n.StartLine) + "-" + line
			}
			if n.Side == "old" {
				line += " (versi lama)"
			}
			fmt.Fprintf(&b, "\n### `%s` baris %s, %s\n\n%s\n", n.File, line, state, fenced(n.Code))
			for _, m := range append([]shareNote{n}, n.Replies...) {
				fmt.Fprintf(&b, "**%s:** %s\n\n", m.Author, m.Text)
			}
		}
	}

	b.WriteString("\n## Diff\n")
	used, found := 0, false
	var skipped []string
	for _, f := range c.Files {
		if only != "" && f.Path != only {
			continue
		}
		found = true
		if f.Binary {
			fmt.Fprintf(&b, "\n### `%s`\n\nFile binary.\n", f.Path)
			continue
		}
		patch, truncated, err := filePatch(ctx, repo, c.From, c.To, f.Path, f.OldPath, 3, false)
		if err != nil {
			fmt.Fprintf(&b, "\n### `%s`\n\nDiff tidak bisa dibaca: %v\n", f.Path, err)
			continue
		}
		if only == "" && used+len(patch) > shareLimit {
			skipped = append(skipped, f.Path)
			continue
		}
		used += len(patch)
		fmt.Fprintf(&b, "\n### `%s`\n\n%s", f.Path, fenced(patch))
		if truncated {
			b.WriteString("\nDiff dipotong karena terlalu besar.\n")
		}
	}
	if only != "" && !found {
		return "", fmt.Errorf("file %q tidak ada di MR ini", only)
	}
	if len(skipped) > 0 {
		b.WriteString("\n## Diff yang belum disertakan\n\nDokumen ini terlalu besar. Ambil satu per satu:\n\n")
		for _, path := range skipped {
			fmt.Fprintf(&b, "- %s/mr/%d.md?file=%s\n", base, r.ID, neturl.QueryEscape(path))
		}
	}
	return b.String(), nil
}

func (s *Store) shareHandler(page []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name, md := strings.CutSuffix(r.PathValue("id"), ".md")
		id, err := strconv.ParseInt(name, 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Vary", "Accept")
		h.Set("X-Content-Type-Options", "nosniff")
		if !md && strings.Contains(r.Header.Get("Accept"), "text/html") {
			h.Set("Content-Type", "text/html; charset=utf-8")
			w.Write(page)
			return
		}
		text, err := s.markdown(r.Context(), id, r.URL.Query().Get("file"), "http://"+r.Host)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		h.Set("Content-Type", "text/markdown; charset=utf-8")
		io.WriteString(w, text)
	}
}
