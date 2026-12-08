# MyGit

Aplikasi lokal untuk membandingkan branch A ke branch B dan me-review perubahannya di browser, tanpa API/MCP GitLab. Semua data dibaca langsung dari repository di komputer Anda.

## Kebutuhan

- Git 2.38 atau lebih baru (versi lebih lama tetap jalan, tanpa deteksi konflik)
- Go 1.26 atau lebih baru (hanya untuk build; versi 1.21+ akan mengunduhnya otomatis)

## Build dan jalankan

```bash
cd ~/Documents/my-git
go build -o mygit .
./mygit
```

Browser terbuka otomatis di <http://127.0.0.1:7878>. Tekan `Ctrl+C` di terminal untuk berhenti.

Opsi:

```bash
./mygit ~/Documents/nama-project   # langsung buka satu repository
./mygit -port 9000                 # ganti port
./mygit -no-open                   # jangan buka browser otomatis
./mygit -db ~/review.db            # ganti lokasi database
```

Agar bisa dipanggil dari folder mana saja:

```bash
go build -o ~/.local/bin/mygit .
cd ~/Documents/nama-project && mygit .
```

(Pastikan `~/.local/bin` ada di `PATH`.)

## Cara pakai

1. **Tambah project.** Klik **Tambah project** di sidebar, lalu klik **+ Tambah** pada tiap folder bertanda repository (bisa beberapa sekaligus), dan **Selesai**. Klik nama project di sidebar untuk membukanya: ada menu **Merge Request** (beserta daftar MR) dan **Perubahan Lokal**.
2. **Pilih branch.**
   - **Source (A)**: branch yang mau direview, misalnya `origin/feature/login`.
   - **Target (B)**: tujuan merge, misalnya `origin/main`.
3. Klik **Bandingkan**. Hasilnya berupa **pratinjau** yang tidak disimpan.
4. Jika mau direview, isi **Judul MR** lalu klik **Simpan ke Daftar MR**. Komentar hanya bisa dibuat setelah disimpan.

### Merge

Tombol **Merge** pada MR yang masih Open menggabungkan source ke target dengan *merge commit*, lalu menandai MR selesai.

- Centang **Push ke remote** agar hasilnya terkirim ke server. Tanpa itu, merge hanya ada di komputer ini.
- Perubahan yang belum di-commit harus dibereskan dulu.
- Jika konflik atau push ditolak (misalnya branch diproteksi), merge dibatalkan dan tidak ada yang berubah. Selesaikan konflik lewat terminal atau editor.
- Jika source bertambah commit setelah direview, merge ditolak sampai MR dibuka ulang.

### Alamat tiap halaman

Alamat di browser mengikuti menu dan tab yang sedang dibuka, jadi link-nya membuka tujuan yang sama. Tombol back/forward juga jalan.

| Halaman | Alamat |
| --- | --- |
| Daftar MR | `/project/1/mr` |
| Perubahan Lokal | `/project/1/lokal` |
| Tag | `/project/1/tag` |
| Tab MR | `/mr/3/overview`, `/mr/3/perubahan`, `/mr/3/commit`, `/mr/3/network` |
| Satu commit di MR | `/mr/3/commit/<hash>` |
| Pratinjau (belum disimpan) | `/project/1/compare/perubahan?source=…&target=…&mode=mr` |

Link hanya berlaku di komputer yang menjalankan MyGit.

### Membagikan MR ke AI

Link MR yang sama melayani dua pembaca: browser mendapat halamannya, sedangkan `curl` mendapat teks Markdown berisi repository, branch, commit, daftar file, komentar, dan diff. Alamat `/mr/3.md` selalu berisi Markdown.

- **Salin link**: menyalin alamat tab yang sedang dibuka. Untuk AI yang memberi komentar lewat browser, buka tab **Perubahan** dulu (`/mr/3/perubahan`). Untuk AI yang hanya membaca: `Review MR ini: curl http://127.0.0.1:7878/mr/3.md`.
- **Salin isi MR**: untuk AI di web (ChatGPT, Claude.ai), karena mereka tidak bisa membuka alamat di komputer Anda.

### Daftar MR (riwayat review)

- MR, komentar, dan tanda "sudah dilihat" tersimpan di SQLite, jadi tetap ada setelah reload atau restart.
- Selama **Open**, MR dibandingkan ulang setiap dibuka. Jika branch sudah di-merge atau dihapus, hasil terakhir yang tersimpan tetap ditampilkan.
- **Tandai selesai** membekukan MR sebagai riwayat. Membandingkan branch yang sama lagi membuat MR baru.
- Menghapus project dari sidebar tidak menghapus riwayatnya.

Untuk me-review branch milik orang lain, klik **Fetch** dulu lalu pilih branch yang berawalan `origin/`. Branch lokal bisa saja tertinggal dari server.

### Mode perbandingan

| Mode | Setara dengan | Isi diff |
| --- | --- | --- |
| Seperti Merge Request | `git diff B...A` | Hanya perubahan di A sejak bercabang dari B. Sama seperti tab *Changes* di GitLab. |
| Langsung | `git diff B..A` | Semua perbedaan isi antara ujung B dan ujung A. |

### Yang bisa dilihat

- Tab **Network** (diagram percabangan), jumlah commit di depan dan di belakang, serta file yang akan **konflik** jika di-merge.
- Tab **Perubahan**: daftar file, diff *unified* atau *side by side*, pilihan jumlah baris konteks, dan abaikan spasi.
- Tab **Commit**: daftar commit di kedua sisi. Klik satu commit untuk melihat diff commit itu saja.
- Centang **Sudah dilihat** untuk menandai file yang selesai direview. Tanda ini direset jika ada commit baru.

### Catatan review

1. Pilih baris di kolom **nomor baris**, tulis komentar, lalu simpan (`Ctrl+Enter`, atau `Esc` untuk batal):
   - satu baris: klik nomornya;
   - beberapa baris: tahan klik lalu geser, atau klik baris pertama lalu `Shift`+klik baris terakhir.

   Komentar menampilkan rentangnya, misalnya `baris -3 sampai +5` (`-` baris yang dihapus, `+` baris yang ditambah). Arahkan kursor ke komentar untuk menyorot baris yang dimaksud. Pada tampilan *side by side*, seleksi dilakukan per sisi.
2. Buka tab **Overview** untuk melihat semua komentar beserta potongan kode yang disorot:
   - **Lihat di diff** melompat ke baris tersebut;
   - **Kirim** menambah balasan, **Resolve** / **Reopen** menandai selesai;
   - jika ada commit baru yang mengubah baris itu, muncul tanda **Baris ini sudah diubah** dengan tombol **Bandingkan perubahan** (klik **Fetch** atau **Bandingkan** dulu);
   - **Salin sebagai Markdown** atau **Unduh .md** untuk ditempel ke Merge Request atau chat.

Nama penulis komentar diambil dari `git config user.name`. Overview hanya berisi komentar yang dibuat di aplikasi ini, bukan komentar dari GitLab.

Database ada di `~/.config/mygit/data.db`. Salin file itu untuk backup. Yang disimpan adalah daftar file dan hash commit, bukan isi diff; isi diff dibaca dari repository, sehingga commit dari branch yang sudah lama dihapus bisa hilang setelah `git gc`.

Catatan versi lama (di `localStorage`) dipindahkan otomatis saat aplikasi pertama kali dibuka di browser dan port yang sama.

## Perubahan lokal (add, commit, push)

Buka project di sidebar, lalu klik **Perubahan Lokal**.

1. Klik file untuk melihat diff-nya.
2. Klik **Add** (atau **Add semua**) untuk memasukkan file ke *staged*. **Unstage** mengeluarkannya lagi tanpa mengubah isi file.
3. Isi judul commit, lalu klik **Commit** atau **Commit & Push**.
4. Tombol **Push** mengirim commit yang belum terkirim. Jika branch belum punya upstream, dipakai `git push -u origin <branch>`.

### Menu branch

Klik nama branch di kiri atas:

- **Pull** menarik perubahan upstream ke branch aktif. Jika riwayat bercabang dan `pull.rebase` / `pull.ff` belum diatur, hasilnya di-*merge*.
- **Branch baru** menyalin branch aktif lalu pindah ke sana (seperti `git checkout -b`).
- **Checkout** pindah ke branch yang dipilih. Memilih branch remote membuat branch lokal yang melacaknya.

Aplikasi tidak pernah memakai `--force` atau membuang perubahan yang belum di-commit: jika bentrok, git menolak dan pesannya ditampilkan. Jika push ditolak karena tertinggal dari server, pull dulu lalu push lagi.

## Tag

Menu **Tag** di sidebar, di bawah **Perubahan Lokal**:

- **Buat tag** membuat tag beranotasi di commit terakhir (HEAD). Perubahan yang belum di-commit tidak ikut.
- **Buat & Push** atau tombol **Push** pada daftar mengirim satu tag ke remote (`origin` jika ada).
- **Cek server** menunjukkan tag mana yang sudah ada di remote.

Tag yang sudah ada tidak pernah ditimpa, dan push tidak memakai `--force`.

## Docker (Linux)

MyGit memakai jaringan host dan hanya bisa diakses dari komputer ini di <http://127.0.0.1:7878>. Hentikan dulu `./mygit` jika masih jalan di port yang sama.

Jalankan dari folder repository ini:

```bash
mkdir -p ~/.config/mygit     # sekali saja, agar tidak dibuat sebagai milik root
docker compose up -d --build       # build sendiri
docker compose pull && docker compose up -d   # atau: ambil image dari GitHub
```

Setelah itu container otomatis jalan lagi setelah komputer restart. Hentikan dengan `docker compose down`; data tidak ikut terhapus.

Pengaturan lewat variabel lingkungan (atau file `.env`):

| Variabel | Default | Keterangan |
|---|---|---|
| `PROJECTS_DIR` | `~/Documents` | folder berisi repository (path penuh) |
| `PUID`, `PGID` | `1000` | isi dengan hasil `id -u` dan `id -g` |

Hal yang berbeda dari menjalankan binary langsung:

- File `~/.gitconfig` dan folder `~/.ssh` harus sudah ada. Keduanya hanya dibaca.
- Hubungkan sekali ke server git dari terminal (misalnya `ssh -T git@github.com`) agar tercatat di `known_hosts`.
- Git hook yang butuh program lain (Node, Python, dll.) tidak jalan di dalam container.
- Remote HTTPS yang memakai credential helper dari host tidak bisa dipakai; gunakan SSH.

### macOS

User macOS tidak tercatat di `/etc/passwd`, sehingga push dan fetch lewat SSH gagal dengan `No user exists for uid ...`. Jalankan sekali dari folder repository ini:

```bash
mkdir -p ~/.config/mygit
printf 'root:x:0:0:root:/root:/bin/sh\n%s:x:%s:%s::%s:/bin/sh\n' "$(id -un)" "$(id -u)" "$(id -g)" "$HOME" > ~/.config/mygit/passwd
printf 'PUID=%s\nPGID=%s\nPASSWD_FILE=%s\n' "$(id -u)" "$(id -g)" "$HOME/.config/mygit/passwd" > .env
docker compose up -d
```

Aktifkan juga **host networking** di pengaturan Docker Desktop (tidak perlu jika memakai Docker lain yang sudah mendukungnya).

Image `ghcr.io/aripbudiman/mygit` dibuat otomatis oleh GitHub Actions setiap ada push ke `master`.

## Keamanan

- Server hanya mendengarkan di `127.0.0.1`, sehingga tidak bisa diakses dari komputer lain di jaringan.
- Menu **Merge Request** tidak mengubah branch maupun working tree Anda. Menu **Perubahan Lokal** hanya mengubah repository saat Anda mengklik Add, Unstage, Commit, atau Push. Cek konflik memakai `git merge-tree`, yang hanya bisa menambah objek sementara di dalam `.git`.
- Koneksi ke remote hanya terjadi saat tombol **Push**, **Commit & Push**, **Buat & Push**, **Cek server**, atau **Fetch** diklik. Fetch menjalankan (`git fetch --all --prune`, memakai kredensial Git yang sudah ada). Perintah ini memperbarui branch `origin/*` dan menghapus yang sudah tidak ada di server.

## Masalah umum

| Pesan | Solusi |
| --- | --- |
| `port 7878 tidak bisa dipakai` | Aplikasi mungkin sudah berjalan. Jika bukan, pakai `-port 7879`. |
| Fetch gagal karena autentikasi | Aplikasi tidak bisa meminta password. Jalankan `git fetch` sekali di terminal, atau pakai SSH key / credential helper. |
| Branch teman tidak muncul | Klik **Fetch**. |

## Pengembangan

```bash
go test ./...
```

File UI ada di `web/` dan ikut tertanam di binary, jadi build ulang setiap kali mengubahnya.

Tampilan memakai Tailwind CSS. `web/style.css` adalah hasil build, jangan diedit langsung. Setelah mengubah [ui/input.css](ui/input.css) atau class di `web/`, jalankan (butuh Node 20+, hanya untuk pengembangan):

```bash
npm install
npm run css      # atau: npm run css:watch
```
