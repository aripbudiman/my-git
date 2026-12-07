# Compare Git

Aplikasi lokal untuk membandingkan branch A ke branch B dan me-review perubahannya di browser, tanpa API/MCP GitLab. Semua data dibaca langsung dari repository di komputer Anda.

## Kebutuhan

- Git 2.38 atau lebih baru (versi lebih lama tetap jalan, tanpa deteksi konflik)
- Go 1.22 atau lebih baru (hanya untuk build)

## Build dan jalankan

```bash
cd ~/Documents/compare-git
go build -o compare-git .
./compare-git
```

Browser terbuka otomatis di <http://127.0.0.1:7878>. Tekan `Ctrl+C` di terminal untuk berhenti.

Opsi:

```bash
./compare-git ~/Documents/nama-project   # langsung buka satu repository
./compare-git -port 9000                 # ganti port
./compare-git -no-open                   # jangan buka browser otomatis
```

Agar bisa dipanggil dari folder mana saja:

```bash
go build -o ~/.local/bin/compare-git .
cd ~/Documents/nama-project && compare-git .
```

(Pastikan `~/.local/bin` ada di `PATH`.)

## Cara pakai

1. **Pilih folder.** Klik **Pilih folder…** lalu klik folder bertanda `git repo`, atau tempel path-nya dan klik **Buka**.
2. **Pilih branch.**
   - **Source (A)**: branch yang mau direview, misalnya `origin/feature/login`.
   - **Target (B)**: tujuan merge, misalnya `origin/main`.
3. Klik **Bandingkan**.

Untuk me-review branch milik orang lain, klik **Fetch** dulu lalu pilih branch yang berawalan `origin/`. Branch lokal bisa saja tertinggal dari server.

### Mode perbandingan

| Mode | Setara dengan | Isi diff |
| --- | --- | --- |
| Seperti Merge Request | `git diff B...A` | Hanya perubahan di A sejak bercabang dari B. Sama seperti tab *Changes* di GitLab. |
| Langsung | `git diff B..A` | Semua perbedaan isi antara ujung B dan ujung A. |

### Yang bisa dilihat

- Diagram percabangan, jumlah commit di depan dan di belakang, serta file yang akan **konflik** jika di-merge.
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

Catatan disimpan di `localStorage` browser, per pasangan repository, source, dan target. Catatan hilang jika data browser dihapus, dan tidak ikut terbawa jika port diganti. Jadi ekspor dulu jika penting.

## Keamanan

- Server hanya mendengarkan di `127.0.0.1`, sehingga tidak bisa diakses dari komputer lain di jaringan.
- Aplikasi tidak mengubah branch maupun working tree Anda. Cek konflik memakai `git merge-tree`, yang hanya bisa menambah objek sementara di dalam `.git`.
- Koneksi ke remote hanya terjadi saat tombol **Fetch** diklik (`git fetch --all --prune`, memakai kredensial Git yang sudah ada). Perintah ini memperbarui branch `origin/*` dan menghapus yang sudah tidak ada di server.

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
