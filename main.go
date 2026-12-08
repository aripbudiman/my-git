package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

//go:embed web
var webFS embed.FS

type handler func(r *http.Request) (any, error)

func api(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Header khusus ini tidak bisa dikirim situs lain tanpa izin CORS.
		if r.Header.Get("X-MyGit") != "1" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		data, err := h(r)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			data = map[string]string{"error": err.Error()}
		}
		if err := json.NewEncoder(w).Encode(data); err != nil {
			log.Println("gagal menulis respons:", err)
		}
	}
}

type DirEntry struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	IsRepo bool   `json:"isRepo"`
}

func handleBrowse(r *http.Request) (any, error) {
	path := r.URL.Query().Get("path")
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		path = home
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	dirs := []DirEntry{}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		full := filepath.Join(path, e.Name())
		_, err := os.Stat(filepath.Join(full, ".git"))
		dirs = append(dirs, DirEntry{Name: e.Name(), Path: full, IsRepo: err == nil})
	}
	sort.Slice(dirs, func(i, j int) bool {
		return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name)
	})
	_, gitErr := os.Stat(filepath.Join(path, ".git"))
	return map[string]any{
		"path":   path,
		"parent": filepath.Dir(path),
		"isRepo": gitErr == nil,
		"dirs":   dirs,
	}, nil
}

func handleRepo(r *http.Request) (any, error) {
	return repoInfo(r.Context(), r.URL.Query().Get("path"))
}

func handleCommit(r *http.Request) (any, error) {
	q := r.URL.Query()
	repo, err := repoRoot(r.Context(), q.Get("path"))
	if err != nil {
		return nil, err
	}
	return commitDiff(r.Context(), repo, q.Get("hash"))
}

func handleDiff(r *http.Request) (any, error) {
	q := r.URL.Query()
	repo, err := repoRoot(r.Context(), q.Get("path"))
	if err != nil {
		return nil, err
	}
	from, to := q.Get("from"), q.Get("to")
	if !isHash(from) || !isHash(to) {
		return nil, errors.New("parameter from/to harus berupa hash")
	}
	lines, err := strconv.Atoi(q.Get("context"))
	if err != nil || lines < 0 || lines > 100000 {
		lines = 3
	}
	patch, truncated, err := filePatch(r.Context(), repo, from, to,
		q.Get("file"), q.Get("old"), lines, q.Get("ws") == "1")
	if err != nil {
		return nil, err
	}
	return map[string]any{"patch": patch, "truncated": truncated}, nil
}

func handleFetch(r *http.Request) (any, error) {
	if r.Method != http.MethodPost {
		return nil, errors.New("gunakan POST")
	}
	repo, err := repoRoot(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		return nil, err
	}
	if _, err := runGit(r.Context(), repo, "fetch", "--all", "--prune"); err != nil {
		return nil, err
	}
	return repoInfo(r.Context(), repo)
}

// localOnly menolak Host selain localhost (mencegah DNS rebinding).
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "localhost" && host != "127.0.0.1" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		// Situs lain tidak boleh memuat aplikasi di iframe (clickjacking tombol Push).
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func newServer(store *Store) (http.Handler, error) {
	static, err := fs.Sub(webFS, "web")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(static)))
	mux.HandleFunc("/api/browse", api(handleBrowse))
	mux.HandleFunc("/api/repo", api(handleRepo))
	mux.HandleFunc("/api/commit", api(handleCommit))
	mux.HandleFunc("/api/diff", api(handleDiff))
	mux.HandleFunc("/api/fetch", api(handleFetch))
	mux.HandleFunc("/api/status", api(handleStatus))
	mux.HandleFunc("/api/workdiff", api(handleWorkDiff))
	mux.HandleFunc("/api/stage", api(action(func(ctx context.Context, repo string, req actionRequest) error {
		return stage(ctx, repo, req.Paths)
	})))
	mux.HandleFunc("/api/unstage", api(action(func(ctx context.Context, repo string, req actionRequest) error {
		return unstage(ctx, repo, req.Paths)
	})))
	mux.HandleFunc("/api/create-commit", api(action(func(ctx context.Context, repo string, req actionRequest) error {
		return createCommit(ctx, repo, req.Summary, req.Body)
	})))
	mux.HandleFunc("/api/pull", api(action(func(ctx context.Context, repo string, _ actionRequest) error {
		return pull(ctx, repo)
	})))
	mux.HandleFunc("/api/checkout", api(action(func(ctx context.Context, repo string, req actionRequest) error {
		return checkout(ctx, repo, req.Branch, req.Remote)
	})))
	mux.HandleFunc("/api/branch", api(action(func(ctx context.Context, repo string, req actionRequest) error {
		return newBranch(ctx, repo, req.Branch)
	})))
	mux.HandleFunc("/api/push", api(action(func(ctx context.Context, repo string, _ actionRequest) error {
		return push(ctx, repo)
	})))
	mux.HandleFunc("/api/tags", api(handleTags))
	tags := func(ctx context.Context, repo string) (any, error) { return listTags(ctx, repo, false) }
	mux.HandleFunc("/api/create-tag", api(mutate(func(ctx context.Context, repo string, req actionRequest) error {
		return createTag(ctx, repo, req.Tag, req.Body)
	}, tags)))
	mux.HandleFunc("/api/push-tag", api(mutate(func(ctx context.Context, repo string, req actionRequest) error {
		return pushTag(ctx, repo, req.Tag)
	}, tags)))
	store.routes(mux)
	page, err := fs.ReadFile(static, "index.html")
	if err != nil {
		return nil, err
	}
	share := store.shareHandler(page)
	mux.HandleFunc("GET /mr/{id}", share)
	mux.HandleFunc("GET /mr/{id}/{view...}", share)
	// Route menu lainnya diurus oleh JavaScript, server cukup mengirim aplikasinya.
	mux.HandleFunc("GET /project/{path...}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
	})
	return localOnly(mux), nil
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		log.Println("tidak bisa membuka browser otomatis, buka manual:", url)
		return
	}
	go cmd.Wait()
}

func main() {
	port := flag.Int("port", 7878, "port server lokal")
	noOpen := flag.Bool("no-open", false, "jangan buka browser otomatis")
	dbPath := flag.String("db", "", "file database SQLite (default: ~/.config/mygit/data.db)")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Pemakaian: mygit [opsi] [folder-repository]")
		flag.PrintDefaults()
	}
	flag.Parse()

	if _, err := exec.LookPath("git"); err != nil {
		log.Fatal("git tidak ditemukan di PATH")
	}
	if *dbPath == "" {
		path, err := defaultDBPath()
		if err != nil {
			log.Fatal(err)
		}
		*dbPath = path
	}
	store, err := openStore(*dbPath)
	if err != nil {
		log.Fatal(err)
	}
	server, err := newServer(store)
	if err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(*port))
	if err != nil {
		log.Fatalf("port %d tidak bisa dipakai (%v). Coba: mygit -port %d", *port, err, *port+1)
	}

	url := "http://" + listener.Addr().String()
	if repo := flag.Arg(0); repo != "" {
		abs, err := filepath.Abs(repo)
		if err != nil {
			log.Fatal(err)
		}
		url += "/#" + neturl.Values{"repo": {abs}}.Encode()
	}
	log.Println("mygit berjalan di", url, "(Ctrl+C untuk berhenti)")
	if !*noOpen {
		openBrowser(url)
	}
	log.Fatal(http.Serve(listener, server))
}
