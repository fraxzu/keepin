# Laporan serah terima Phase 4 — Keepin Desktop (antrean, riwayat, lanjutkan)

```text
Keepin Desktop · Phase 4 · 0.4.0-phase4 · 19 Desember 2026 · acuan PRD v1.3
Keputusan        Diserahkan kepada pemilik untuk persetujuan merge. Belum di-merge.
                 Phase 5 belum dimulai.
Repositori       github.com/fraxzu/keepin (PRIVATE), branch feature/phase4-queue dari main 8a68702
Artefak          Keepin.exe · 20.061.696 byte (20,06 MB) · build bersih commit 84ec2f4
                 (scripts\build.ps1 tanpa argumen, versi 0.4.0-phase4; cache dikosongkan lalu
                 dibangun ulang, hash sama)
                 SHA-256 4d746eaac13614df89098509c1b124e8eec0c5e2dc7054ba9678a78b12686e6d
                 (Phase 3 final edd45a9: 19.585.024 byte)
Build terukur    Semua angka di bawah diukur pada artefak ini (§7). MB desimal (PRD 12.1).
Metrik           Target   Hasil                                                          Status
EXE              < 25 MB  20,06 MB                                                       Lulus
Startup          < 1 dtk  seri 22 peluncuran: median 316 / 338 ms, P95 741 / 570 ms;
                          6 peluncuran pertama dari folder baru 550–929 ms;
                          A/B lawan Phase 3 pada kondisi sama: 323 lawan 329 ms           Lulus
RAM privat idle  < 70 MB  profil baru 50,10 / 49,43 MB; 500 riwayat 50,29 / 50,29 MB;
                          layar Riwayat terbuka dengan 500 catatan 61,32 / 61,83 MB       Lulus
                          peluncuran PERTAMA dari folder baru 83,41 MB (Riwayat terbuka   MELAMPAUI,
                          95,52 MB); pengecualian sampai WPR Phase 5                      pengecualian pemilik
                          setelah beban (TikTok, Facebook, MP3): Keepin 69,5 MB           Di bawah target, tipis
CPU idle         < 1%     0–0,0082%                                                      Lulus
Installer        < 15 MB  —                                                              Phase 5
Belum diuji      Narrator didengar langsung, Windows 10, cold start setelah reboot, Deno nyata
                 (§10), lanjutkan unduhan komponen terhadap GitHub nyata (diuji dengan server
                 lokal), logs\ (PRD 10.1, belum dibuat)
```

## 1. Ringkasan

Phase 4 menambahkan antrean yang tersimpan antarsesi, jeda dan lanjutkan
dengan validasi rentang, pemulihan setelah koneksi putus atau Keepin
ditutup paksa tanpa salinan ganda, riwayat unduhan, dan lanjutkan unduhan
komponen (keputusan pemilik). Pemilik juga meminta `go test -race` di CI;
job itu kini berjalan di setiap push dan hijau.

Alur kerja mengikuti keputusan pemilik setelah Phase 3: Opus
mengimplementasikan, lalu meninjau dengan subagen reviewer terpisah tanpa
konteks implementasi. Lima putaran review menemukan 20 masalah yang
terkonfirmasi, dan benchmark menemukan satu lagi. Semuanya direproduksi,
diperbaiki dan dijaga tes permanen. Tes reviewer disimpan di
`review_phase4_test.go`.

## 2. Cakupan terhadap PRD

| PRD | Hasil |
| --- | --- |
| 4.2 tempel banyak baris | Sudah ada sejak Phase 2/3; diuji ulang dengan 100 tautan (U13, §6) |
| 4.4 koneksi putus | Menunggu jaringan dengan posisi terakhir dan hitung mundur; mencoba lagi sendiri (15, 30, 60, lalu tiap 120 dtk); lanjut hanya bila sumber dan posisi cocok |
| 4.4 tutup jendela | "Tetap di sini" (fokus, Enter) dan "Simpan antrean dan keluar" |
| 4.4 dibuka kembali | Spanduk "N unduhan tertunda" dengan Lanjutkan dan Lihat antrean; tidak memakai jaringan sebelum dipilih; jeda pengguna tetap dihormati |
| 4.4 berhenti mendadak | Nama hasil diklaim dan disimpan sebelum dipindah; `Settle` menyelesaikannya saat mulai, tanpa salinan kedua |
| 5.4 antrean lengkap | Filter, Jeda, Lanjutkan, Coba sekarang, Unduh dari awal, Ubah folder, Detail (nama, platform, format, folder, ukuran, percobaan, alasan, kode, biaya unduh ulang, alasan Jeda tidak tersedia) |
| 5.5 riwayat | Per tanggal, cari judul, saring platform, Buka folder, "Berkas tidak ditemukan" dengan Hapus catatan, Bersihkan riwayat dengan jumlah catatan; Simpan riwayat di Pengaturan |
| 8.1 siklus | Status baru Dijeda dan Menunggu jaringan; Batal membersihkan berkas sementara milik pekerjaan |
| 8.2 lanjutkan dengan aman | Catatan per trek: identitas, ukuran, ETag, Last-Modified, byte tersimpan, ditulis setelah sinkron ke disk; lanjut hanya dengan 206 yang cocok; selain itu "Unduh dari awal" tanpa membuang bagian sebelum keputusan pengguna |
| 10.1 berkas | `queue.json` dan `history.json` dengan `schemaVersion` |
| 10.2 konsistensi | Satu penulis, tulis atomik, berkas lebih baru tidak pernah ditulis, berkas rusak disalin `.damaged`, berkas yang tidak terbaca tidak pernah ditimpa |
| 10.3 privasi | `queue.json` tidak memuat URL media, header, cookie atau teks diagnostik (diuji) |
| 15 keputusan sebelum uji Phase 4 | Usulan PRD dipakai: MP4 hingga 1080p, dua transfer, 500 catatan riwayat |
| Keputusan pemilik: lanjutkan unduhan komponen | `Range` + `If-Range`, `Content-Range`, ukuran, identitas paket, SHA-256 seluruh paket (§4) |
| Permintaan pemilik: `go test -race` di CI | Job "Windows · race detector" dengan gcc MinGW runner; build tetap `CGO_ENABLED=0` |

## 3. Arsitektur

- `internal/transfer`: `Source.Saved` dipanggil setelah setiap rentang
  ditulis dan disinkronkan, dengan byte tersimpan, ukuran total dan
  validator. Titik lanjut tidak pernah mendahului data.
- `internal/engine`: setiap pekerjaan punya folder `.keepin-<key>` yang
  sama di setiap run. `Checkpoint` menyimpan per trek identitas, ukuran,
  validator dan byte tersimpan, lalu nama yang diklaim saat finalisasi.
  `resumeTracks` hanya melanjutkan bila opsi, identitas, ukuran, validator
  dan panjang berkas lokal cocok. Folder disimpan bila dihentikan untuk
  dilanjutkan, jaringan putus, disk penuh, dibatasi platform atau sumber
  berubah. `Storage` kini Claim lalu Move, dan `Settle` menyelesaikan
  pemindahan yang terputus.
- `internal/jobs`: `queue.json` lewat `FileStore`, penulisan digabung (paling
  sering tiap 500 ms) kecuali klaim nama yang disimpan sinkron. Ada `Restore`,
  `Pause`, `Resume`, `ResumeAll`, `StartOver`, `ChangeDir`, `Pending`,
  `SaveErr` dan `OnDone`.
- `internal/history` (inti baru, ikut cek Android): 500 catatan, satu per
  pekerjaan, notifikasi perubahan.
- `internal/fsutil.StateFile`: penulis tunggal berkas JSON berskema.
- `internal/components`: unduhan paket yang terputus disimpan di
  `staging/<nama>-<versi>.part` beserta catatannya.
- `internal/ui`: layar Riwayat (daftar virtual), spanduk, aksi antrean,
  Detail, dan sakelar Simpan riwayat.

Shared core tetap tanpa kode OS: `archtest` lulus, Android ARM64 24 paket
build dan vet, 18 biner uji tertaut.

## 4. Lanjutkan unduhan komponen (keputusan pemilik)

- Unduhan yang putus menyimpan bagiannya dan catatannya: aset, URL,
  ukuran, SHA-256, ETag, Last-Modified dan byte yang dikonfirmasi di disk.
- Percobaan berikutnya meminta sisanya dengan `Range` dan `If-Range`.
  `If-Range` hanya memakai validator kuat, atau tanggal bila server tidak
  memberi entity tag sama sekali. Tanpa validator, unduhan dimulai dari awal.
- Yang disambung hanya `206` tepat di posisi tersimpan, dengan total
  disetujui, validator sama dan panjang sesuai. `200` memulai berkas dari
  awal dari paket utuh. `416` atau jawaban lain memulai dari awal sekali.
- `200` dengan panjang selain yang disetujui ditolak langsung
  (`tool_integrity`).
- SHA-256 seluruh paket tetap diperiksa. Bagian yang sudah lengkap cukup
  di-hash tanpa unduh ulang.
- Batal, paket yang ditolak, Hapus, Nanti dan pemasangan yang selesai
  membuang bagian itu. Saat mulai, bagian hanya disimpan bila izin ada dan
  rilisnya belum terpasang.

## 5. UI dan Astryx

Rujukan Astryx 0.7.27 (`npx @astryxdesign/cli@0.7.27`, di lingkungan desain
di luar repo):

| Pola | Penerapan |
| --- | --- |
| `Banner` | Unduhan tertunda (aksi Lanjutkan, Lihat antrean), antrean tidak tersimpan, rusak atau tidak terbaca, folder tidak bisa ditulis |
| `List` + `EmptyState` | Riwayat per tanggal, daftar virtual MyGo (hanya baris yang tampak dibuat), keadaan kosong dengan judul |
| `AlertDialog` | Bersihkan riwayat (Batal default, aksi destruktif bernama "Bersihkan"); tutup jendela (aksi aman default dan terfokus) |
| `Switch` | Simpan riwayat, langsung berlaku, kembali ke nilai tersimpan bila gagal |
| `MetadataList` | Detail pekerjaan |
| `SegmentedControl` | Filter antrean (Dijeda dan Menunggu jaringan termasuk Aktif) |

Penyesuaian Windows: tombol tutup diurutkan "Simpan antrean dan keluar",
lalu "Tetap di sini". `AlertDialog` MyGo menjadikan tombol nondestruktif
terakhir sebagai default, sehingga pilihan aman mendapat fokus dan Enter.

Tangkapan layar ada di `docs/phase4/tester/` (terang, gelap, sempit, 500
catatan) dan di `docs/phase4/window/` (jendela nyata lewat PrintWindow,
media di `subst K:` sementara, tanpa gambar pratinjau pihak ketiga).

## 6. Pengujian

**Otomatis.** gofmt, `go mod verify` dan `go vet ./...` bersih.
`go test -count=1 ./...` menjalankan 322 fungsi uji: 318 lulus, 4 dilewati
(uji nyata dan tangkapan layar), 0 gagal, ditambah 117 subtes. Phase 3
menutup dengan 256. Daftarnya ada di `docs/phase4/evidence/03-…`.
`go test -race ./...` berjalan di CI.

Matriks PRD 14.1:

| ID | Tes |
| --- | --- |
| U13 | `TestHundredLinksInOnePaste`: 100 baris dengan duplikat dan baris salah; 92 masuk berurutan dalam < 1 dtk, 8 bermasalah dengan nomor barisnya, tersimpan utuh |
| U14 | `TestPauseCancelAndWaitLetOthersRun`, `TestYtDlpTransfersAreNotPausable` |
| U15 | `transfer`: 206 cocok, salah posisi, 200, 416, validator berubah (tes Phase 1); `engine`: `TestStoppedRunGoesOnToTheSameFile` (hash hasil lanjutan sama dengan hasil utuh, yang diunduh hanya sisanya), `TestGoingOnNeedsTheSameRepresentation` (versi, ETag, berkas lokal lebih pendek, format lain) |
| U16 | `TestStopWhileSavingKeepsAWholeQueue`, `TestStateFileSurvivesAStopWhileSaving`, `TestCompleteTracksAreNotDownloadedAgain` (putus saat penggabungan), `TestFinalizingSavesTheClaimFirst`, `TestFinalClaimIsSavedBeforeTheMove`, `TestSettleMakesOneResult`, `TestRestoreSettlesTheFinalMove` |
| U17 | `TestRemoveAndClearKeepTheMedia`, `TestHistorySwitchSaves`, `TestOneEntryPerJob`, `TestHistoryScreen` |

Selain matriks:

- Restore: `TestRestoreWaitsForTheUser`, `TestUserPauseOutlastsARestart`.
- Jaringan dan disk: `TestOfflineWaitsAndTriesAgain`,
  `TestFullDiskAsksForAnotherFolder`, `TestStartOverAfterTheSourceChanged`.
- Privasi: `TestQueueIsSavedWithoutSecrets`.
- Berkas antrean: `TestQueueFileRules`,
  `TestUnreadableStateFileIsNeverWritten`,
  `TestHeldStateFileIsNeverWrittenLater`.
- Lanjutkan komponen: delapan tes di `components/resume_test.go` dan enam
  tes reviewer.
- Riwayat besar: `TestFullHistoryMakesOnlyRowsInView`.

**Uji mutasi.** 29 pertahanan dimatikan satu per satu pada salinan
terpisah, dan setiap mutasi terkompilasi. Hasilnya:

- 28 ditangkap tes bernama.
- 1 ekuivalen: P22, karena Batal selalu berakhir dengan pembatalan, yang
  memang tidak pernah menyimpan bagian unduhan.
- Putaran pertama menemukan tiga celah tes: berkas yang hanya tertahan
  saat dibaca, satu catatan per pekerjaan sebelum dimuat ulang, dan 206
  dari versi lain. Satu lagi muncul kemudian: 206 dari byte pertama yang
  konsisten sendiri. Keempatnya ditutup dengan tes baru.

Log ada di `docs/phase4/evidence/01-…02-…`.

**Jendela nyata** (`p4-real.ps1`, UI Automation, YouTube "Big Buck Bunny"
480p 42,4 MB):

1. Unduh lalu Jeda: 1,9 MB tersimpan.
2. Tutup dan buka lagi: tanpa spanduk, baris tetap "Dijeda".
3. Lanjutkan dari 1.942.214 byte.
4. Tutup saat mengunduh: fokus pada "Tetap di sini", lalu "Simpan antrean
   dan keluar". Pekerjaan tersimpan sebagai terputus.
5. Buka lagi: spanduk "1 unduhan tertunda", lalu Lanjutkan.
6. Hasil: satu berkas 42.406.030 byte, satu catatan riwayat, antrean
   kosong, tanpa folder sementara.

Lulus pada build `5102db6` dan pada build final. Percobaan pertama berakhir
`source_refused` dari YouTube, penolakan sesi yang sudah dikenal (catatan
Phase 1), lalu diulang. Pada putaran pertama baris "Dijeda" menampilkan
3,7 MB tersimpan padahal 1,9 MB di disk. Ini diperbaiki: kini hanya byte
terkonfirmasi yang ditampilkan.

## 7. Benchmark pada build final `84ec2f4`

Mesin yang sama dengan Phase 3. Aplikasi lain pengguna (termasuk Codex,
Kilo dan sesi Claude lain) tetap berjalan, sehingga beban sistem lebih tinggi
daripada pagi hari. Untuk startup, build Phase 3 diukur bersamaan. MB desimal.

| Metrik | Phase 3 `edd45a9` | Phase 4 `84ec2f4` | Target |
| --- | --- | --- | --- |
| EXE | 19.585.024 B | 20.061.696 B (+476.672) | < 25 MB |
| Startup A/B, kondisi sama (10 pasang, dua urutan) | median 329 / 334 ms | median 323 / 330 ms | < 1.000 ms |
| Startup seri 22 peluncuran (beban median 23%, maks 50%) | — | median 316 / 338, P95 741 / 570 ms | < 1.000 ms |
| Peluncuran pertama dari folder baru (6) | 562–2.336 ms | 550–929 ms | < 1.000 ms |
| RAM idle, profil baru (pembukaan ulang) | 49,49–50,00 MB | 50,10 / 49,43 MB | < 70 MB |
| RAM idle, 500 catatan riwayat | — | 50,29 / 50,29 MB | < 70 MB |
| RAM idle, layar Riwayat terbuka, 500 catatan | — | 61,32 / 61,83 MB | < 70 MB |
| RAM peluncuran pertama | 83,53 MB | 83,41 MB (Riwayat terbuka 95,52 MB) | pengecualian pemilik |
| CPU idle | 0% | 0–0,0082% | < 1% |

- **Temuan benchmark, diperbaiki.** Dengan 500 catatan dan layar Riwayat
  terbuka, build `e02ff0d` membuat semua baris dan diam di 84,15 / 86,22 MB
  (peluncuran pertama 121,23 MB), di atas target. Riwayat kini memakai
  daftar virtual MyGo, dengan tes `TestFullHistoryMakesOnlyRowsInView`.
  Hasilnya 61,32 / 61,83 MB.
- **Startup.** Kedua build sama lambatnya pada sore hari karena beban
  sistem. A/B menunjukkan tidak ada regresi. Satu peluncuran dingin Phase 3
  mencapai 2.336 ms. Semua peluncuran Phase 4 di bawah 1 detik.
- **Beban** (pohon proses per 250 ms; profil dengan yt-dlp dan FFmpeg):

| Fase | Durasi | Puncak WS privat pohon | Rincian | CPU rata-rata |
| --- | --- | --- | --- | --- |
| Diam sebelum | 20 dtk | 50,2 MB | Keepin 50,2 | 0,1% |
| Pencarian TikTok | 26,4 dtk | 116,7 MB | Keepin 65,9, yt-dlp 53,5 | 1,3% |
| Unduhan TikTok | 30,2 dtk | 121,1 MB | Keepin 66,6, yt-dlp 54,3 | 0,8% |
| Pencarian Facebook | 6,5 dtk | 113,8 MB | Keepin 62,5, yt-dlp 50,0 | 1,7% |
| MP3 | 5,0 dtk | 78,2 MB | Keepin 71,9, FFmpeg 6,7 | 0,5% |
| Diam sesudah | 40 dtk | 69,5 MB | Keepin 69,5 | 0,0% |

  Tidak ada proses anak tersisa, dan media uji dihapus. Keepin setelah
  beban 69,5 MB (Phase 3: 68,3 MB). Angka ini bukan target idle dari awal,
  tetapi tipis, dan diserahkan ke investigasi WPR Phase 5 bersama RAM
  peluncuran pertama.

## 8. Review independen

| Putaran | Cakupan | Temuan | Status |
| --- | --- | --- | --- |
| 1a | Inti: transfer, engine, jobs, history, state file | Tinggi: klaim nama tersimpan setelah pemindahan sehingga bisa ada salinan kedua (U16). Sedang: Batal setelah Jeda meninggalkan folder; berkas yang tidak terbaca ditimpa (kehilangan data). Rendah: Jeda saat pencarian hilang; Batal dikalahkan kegagalan run; klaim kosong tertinggal; trek tanpa ukuran tidak bisa dilanjutkan; glob dengan `[` | Diperbaiki, tes reviewer disimpan |
| 1b | Komponen, UI, main | Riwayat bisa melewatkan entri; Jeda ditawarkan untuk yt-dlp; paket pendek dianggap offline berulang; lanjutkan tanpa validator; bagian unduhan tak pernah dibuang; bagian lengkap diunduh ulang; If-Range dengan tanggal; pemberitahuan antrean rusak hilang sendiri | Diperbaiki, tes disimpan |
| 2 | Perbaikan 1a/1b | Jawaban pencarian yang terlambat dipakai dengan URL lama; Batal saat pencarian meninggalkan folder; urutan riwayat belum tuntas; pembaruan URL sumber tanpa ukuran ditolak | Diperbaiki |
| 3 | Perbaikan putaran 2 | Rendah: pembaruan URL yang menyatakan ukuran ditolak bila ukuran belum diketahui | Diperbaiki |
| Benchmark | Build `e02ff0d` | Riwayat 500 catatan 84–86 MB | Diperbaiki (§7) |

Setiap temuan direproduksi sebelum diperbaiki. Uji mutasi menutup celah
yang tersisa (§6).

## 9. Catatan untuk audit

- **Perubahan asing di working tree.** Sekitar 16.00 alat lain mengubah 11
  berkas (`mp4mux`, `mp4check`, `planner`, `platform/youtube`,
  `platform/ytdlp`) dan menambah dua `*_fix_test.go` di folder proyek. Isinya
  bukan pekerjaan Opus dan tidak disentuh, di-stash atau di-commit. Phase 4
  dikerjakan di worktree terpisah (branch lokal `phase4-work`) lalu di-push
  ke `feature/phase4-queue`. Semua angka diukur dari worktree bersih.
  Pemilik perlu memutuskan nasib perubahan itu.
- Race detector hanya berjalan di CI (mesin ini tanpa gcc); job itu hijau.
- Bukti: `docs/phase4/evidence/` berisi uji mutasi, suite penuh, jendela
  nyata, build, idle, startup, beban dan sampel pohon proses mentah.
  Executable dan media tidak disimpan.

## 10. Belum diuji atau belum dibuat

| Butir | Alasan atau usulan |
| --- | --- |
| Lanjutkan unduhan komponen terhadap GitHub nyata | Diuji dengan server HTTPS lokal (`ServeContent`, If-Range); unduhan nyata Phase 3 memperlihatkan pemutusan GitHub yang kini akan dilanjutkan |
| `logs\` diagnostik lokal (PRD 10.1, 10.3) | Belum dibuat; usul Phase 5 bersama ekspor diagnostik |
| "Tinjau data sementara" di Privasi (PRD 5.5) | Belum ada; Detail menampilkan bagian tersimpan per pekerjaan |
| Narrator didengar langsung, Windows 10, cold start setelah reboot | Belum, seperti fase sebelumnya |
| Ubah folder saat Dijeda membuang bagian tersimpan | Disengaja (byte di volume lain), dijelaskan di commit |
| Hapus komponen saat pemasangan berjalan (hanya lewat API) | Tombol Hapus disembunyikan selama pemasangan |
| Dialog tutup tidak muncul bila hanya ada pekerjaan "Menunggu jaringan" | Antrean tetap tersimpan dan dipulihkan sebagai tertunda |

## 11. Commit

Branch `feature/phase4-queue` dari `main` `8a68702` (merge PR #5):

```text
9a3e012 ci: run the tests under the race detector
cbd8b7c test(fsutil): give the timed schema tests room under the race detector
7068091 feat(history): keep finished downloads in history.json
54763fb feat(engine): resume a stopped job from its saved bytes
4ec933f feat(jobs): keep the queue between runs, pause, resume and recover
48a1fcf fix(jobs): keep a user's pause across a restart, and retry after a full disk
b7d11df feat(ui): history, recovery actions and the queue kept between runs
8dab331 feat(app): load the queue and history at start and save them at exit
a291387 feat(components): go on with a cut package download
5102db6 test(jobs): a hundred links, pause beside cancel, and a stop while saving
609435d fix(jobs): show only the bytes confirmed on disk as kept
6feff2b fix(jobs): save the claimed name before the move, and remember a cancel
83b9cf3 fix(fsutil): never write over a state file that could not be read
f4518bc fix(engine): finish tracks of unknown size, and leave no empty claim
7a886b0 fix(components): resume only what can be identified, and keep no stale part
6537646 fix(ui): no Jeda where pausing starts over, and notices that stay
66566e4 fix: late lookup answers, unknown-size renewals and history refresh
e02ff0d fix(transfer): take the size a renewal states when none was known
84ec2f4 perf(ui): show the history in a virtual list
```

Ditambah commit dokumen ini. Build dari commit dokumen hanya berbeda pada
`vcs.revision`. Tidak ada perubahan pada `PRD.md`, Keepin Web, backend atau
VPS. Tidak ada executable, media, cookie atau token di commit. Repo tetap
PRIVATE.
