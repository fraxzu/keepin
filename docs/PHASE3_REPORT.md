# Laporan serah terima Phase 3 — Keepin Desktop (lima platform)

```text
Keepin Desktop · Phase 3 · Revisi 2 · 0.3.0-phase3 · 19 Desember 2026 · acuan PRD v1.3
Keputusan        Revisi 2 atas re-review Codex (PR #5, head 2a5e103): P3-R1-01 dan P3-R1-02
                 diperbaiki, ditambah temuan tiga review independen subagen (§R2). Diajukan
                 kepada pemilik untuk persetujuan merge. PR #5 belum di-merge. Phase 4 belum
                 dimulai.
Repositori       github.com/fraxzu/keepin (PRIVATE), branch feature/phase3-platforms
Artefak          Keepin.exe · 19.585.024 byte (19,59 MB) · build bersih commit edd45a9
                 (scripts\build.ps1 tanpa argumen, versi 0.3.0-phase3; cache dikosongkan lalu
                 dibangun ulang, hash sama)
                 SHA-256 0e9f8f43e250502be50ce2257967f525ca0a468f9be88d5093fc3abe15099cfd
                 (Revisi 1, b3286f7: 19.565.056 byte, ac261915…; Revisi 0, 758cc52: 19.539.456)
Build terukur    Semua angka di bawah diukur pada artefak ini (§R2.6). MB desimal (PRD 12.1).
Metrik           Target   Hasil                                                          Status
EXE              < 25 MB  19,59 MB                                                       Lulus
Startup          < 1 dtk  dua seri @22 peluncuran: peluncuran berikutnya median 209 / 211 ms,
                          P95 278 / 242 ms; 12 peluncuran pertama dari folder baru
                          341–497 ms (sama dengan Revisi 1)                               Lulus
                          satu pencilan: peluncuran pertama seri pertama 1.002 ms, tidak    Dicatat
                          terulang pada seri ulang (397 ms) dan 12 uji dingin
RAM privat idle  < 70 MB  peluncuran berikutnya: 50,00 / 49,49 MB (P95)                   Lulus
                          peluncuran PERTAMA dari folder baru: 83,53 MB                   MELAMPAUI,
                          (Revisi 1: 83,24); pengecualian sampai WPR Phase 5               pengecualian pemilik
                          setelah beban (yt-dlp TikTok + Facebook, MP3): Keepin 68,3 MB    Di bawah target, tipis
CPU idle         < 1%     0%                                                             Lulus
Installer        < 15 MB  —                                                              Belum terukur (Phase 5)
Belum diuji      Narrator didengar langsung, Windows 10, cold start setelah reboot, profil 500
                 riwayat (Phase 4), Deno yang benar-benar dipicu cadangan YouTube (§10),
                 race detector (tanpa cgo di mesin ini)
Uji nyata        Pemasangan baru yt-dlp, FFmpeg dan Deno dari penerbit, MP3 dan lima platform
                 lulus pada kode Revisi 2 (unduhan GitHub ~24–45 kB/s, §R2.5)
```

## R2. Revisi 2 — tanggapan atas re-review Codex dan review subagen

Re-review Codex atas `2a5e103` (build `b3286f7`, hash identik) menyatakan
P3-01 sampai P3-04 lulus dan menemukan dua sisa: **P3-R1-01** (tinggi) dan
**P3-R1-02** (sedang). Keduanya direproduksi dulu, tes Codex disimpan
permanen (`internal/components/review_p3r1_audit_test.go`), lalu akar
masalahnya diperbaiki.

**Alur kerja sementara (keputusan pemilik).** Karena kuota Codex terbatas,
review lanjutan dilakukan tiga subagen reviewer terpisah, masing-masing
mulai dari nol tanpa konteks implementasi. Mereka bekerja di worktree
sendiri tanpa mengubah repositori. Tiap reviewer menulis tes reproduksi
sendiri. Setiap temuan yang terkonfirmasi direproduksi lagi di sini
sebelum diperbaiki, lalu tesnya disimpan permanen. Tidak ada perubahan pada
`PRD.md`, Keepin Web, backend atau VPS.

### R2.1 Reproduksi sebelum perbaikan

| Temuan | Tes | Hasil sebelum |
| --- | --- | --- |
| P3-R1-01 | Codex `TestAuditFutureLayout/new_layout` | Gagal 3/3 pada `2a5e103`: skema 2 dengan `components` berbentuk array dianggap rusak; Install menghubungi penerbit dan menimpa berkas |
| P3-R1-02 | Codex `TestAuditRequiredFiles/incomplete_record` | Gagal 3/3: DLL wajib tidak tercatat dan tidak ada di disk, tetapi Ready dan Acquire memberi akses |
| (kontrol) | `same_layout`, `complete`, `missing_file` | Lulus 3/3 |
| Akar masalah sama di `settings.json` (ditemukan saat menelusuri) | `TestNewerFileOfAnotherShapeIsNeverOverwritten` | Gagal pada `2a5e103`: `settings.json` skema baru berbentuk lain dianggap rusak, lalu ditimpa saat disimpan |
| Review 1: P3-R1-02 lolos lewat sumber lain | `TestApprovedVersionFromAnotherSourceIsNotCurrent` | Gagal pada `cb93aae`: versi disetujui dengan publisher atau aset lain dan DLL hilang tetap Ready; Install tidak berbuat apa-apa |
| Review 1: kunci skema peka huruf (regresi) | `TestNewerRecordKeyedInAnotherCaseIsHeld`, `TestNewerFileKeyedInAnotherCaseIsNeverOverwritten` | Gagal pada `cb93aae`, lulus pada `2a5e103`: `"SchemaVersion": 2` tidak lagi dilindungi |
| Review 1: tampilan setelah gagal simpan | `TestFailedSaveOverNewerSettingsGoesBack` | Gagal: pesan "kembali ke nilai yang tersimpan" muncul, tetapi tampilan tidak kembali |
| Review 2: instalasi lama hilang | `TestLostReplacementIsBrokenNotReady` | Gagal pada `e764dc0`: folder pengganti tertahan Windows sehingga folder lama hilang bersama staging, tetapi status Ready dan Acquire memberi exe yang tidak ada |
| Review 2: waktu kuadratik | `TestSchemaOfIsLinear` | Gagal pada `e764dc0`: 3 juta digit `schemaVersion` butuh 10,5 dtk di setiap startup |
| Review 2: `null` ganda, pembulatan 256 bit | `TestSchemaOfReadsOnlyTheVersion`, `TestNewerRecordWithANullDuplicateIsHeld` | Gagal pada `e764dc0` |

Log: `docs/phase3/evidence-r2/01-…04-…`.

### R2.2 Akar masalah dan perbaikan

**P3-R1-01 (`82ce253`, `cb93aae`, `a90c1f8`, `04dc243`).** Isi berkas
didekode sebagai struktur skema 1 **sebelum** `schemaVersion` diperiksa.
Akibatnya struktur yang berubah gagal didekode dan berkas dianggap rusak,
bukan lebih baru. Perbaikannya:

- `fsutil.SchemaOf` membaca `schemaVersion` sendirian lebih dulu, apa pun
  bentuk anggota lain. Kuncinya dicocokkan seperti `encoding/json`: tidak
  peka huruf, yang terakhir berlaku, dan `null` tidak mengubah apa pun.
  Angkanya dibaca persis dari digit dalam waktu linear. Bilangan bulat
  tetap. Pecahan di atas 1 dibulatkan ke atas, sehingga terbaca lebih baru.
  Pecahan di bawah 1 tidak sah. Nilai di luar int32 dipotong ke batasnya.
- Skema lebih baru ditahan apa pun bentuknya: tidak dipakai, dipasang,
  ditulis, disalin sebagai `.damaged` atau dibersihkan, dan penerbit tidak
  dihubungi.
- `settings.json` memakai urutan yang sama. Berkas lebih baru menjadi hanya
  baca, dan nilai yang masih terbaca sebagai skema 1 dipakai.
- Berkas tanpa `schemaVersion` tetap dibaca seperti sebelumnya.

**P3-R1-02 (`82ce253`, `0c779e6`).** Kesiapan hanya memeriksa berkas yang
tercatat, sehingga catatan yang menghilangkan DLL tidak pernah tahu DLL itu
wajib. Kini:

- Untuk versi yang disetujui, setiap berkas yang disimpan manifes wajib
  tercatat dengan SHA-256 valid dan ada di disk. Ini berlaku apa pun
  publisher atau aset catatannya. Bila tidak, statusnya Rusak, Acquire
  menolak, dan Coba lagi memasang ulang. Pemeriksaan pertama Acquire juga
  mengecek daftar ini.
- Versi lama (dipakai sampai pembaruannya berhasil) dipasang dari manifes
  versinya sendiri, yang tidak dimiliki Keepin ini. Daftar dari catatannya
  sendiri tetap berlaku, ditambah executable wajib. Dengan begitu rollback
  tetap berjalan (`TestEarlierVersionKeepsItsOwnFileList`).
- `Installed.Is(rel)` (versi, publisher, aset) adalah satu-satunya definisi
  "rilis yang disetujui" untuk Install dan `UpdateAvailable`. Versi yang sama
  dari sumber lain ditawarkan sebagai pembaruan, dengan label "Versi 9.1
  dari sumber resmi tersedia" (`dec0965`).

**Pengganti untuk versi yang sama (`0c779e6`, `cd4077d`, `edd45a9`).**
Install kini bisa berjalan dari Ready untuk versi yang sama. Kode lama
menghapus folder versi itu sebelum memindahkan yang baru, jadi gagal tulis
catatan membuat catatan menunjuk berkas yang terhapus.

- Folder lama dipindah ke staging dan kembali utuh bila langkah mana pun
  gagal.
- Bila folder lama tidak bisa kembali (Windows menahan berkas), komponen
  menjadi Rusak, tidak dijalankan berdasarkan pemeriksaan lamanya, dan Coba
  lagi memasang ulang.
- Restore hanya menyentuh folder yang diketahui sudah ditempatkan.
- Pemeriksaan pertama Acquire yang gagal saat transaksi berjalan tidak lagi
  menimpa fasenya. Itu sebelumnya membuka jalan bagi transaksi kedua. Kini
  hasilnya jatuh ke Rusak bila transaksi gagal, dan hanya berlaku untuk
  catatan yang diperiksa.

**UI (`e764dc0`).** Setelah gagal menyimpan ke `settings.json` yang lebih
baru, tampilan kembali ke nilai yang terbaca. Pesannya muncul dalam bahasa
yang tampil.

### R2.3 Review independen subagen

| Review | Cakupan | Temuan terkonfirmasi | Tindakan |
| --- | --- | --- | --- |
| 1 | `2a5e103..cb93aae` | Sedang: P3-R1-02 lolos lewat publisher/aset lain. Rendah: kunci skema peka huruf (regresi). Lain-lain: tampilan setelah gagal simpan | Diperbaiki, tes permanen |
| 2 | `cb93aae..e764dc0` | Sedang: instalasi lama hilang saat restore gagal; waktu kuadratik `SchemaOf`. Rendah: pembulatan 256 bit; `null` ganda; tes pengganti yang tidak menangkap restore kosong | Diperbaiki, tes permanen |
| 3 | `e764dc0..dec0965`, dengan fuzz 300.000 angka terhadap `big.Rat` dan 50.000 objek terhadap `encoding/json` | Tidak ada. Dugaan rendah: restore mengandalkan `Stat`; `checked` tanpa cek catatan | Keduanya dikeraskan (`edd45a9`); tes reviewer disimpan (`replace_branches_test.go`, `schema_reference_test.go`, seed tetap) |

Juga diselidiki: satu kegagalan `TestDecisions` ("transaction never ended")
pada satu run penuh saat mesin sangat sibuk. Tes lain yang biasanya
< 0,1 dtk saat itu butuh 2–6 dtk. Reviewer 1 tidak menemukan siklus kunci
atau jalur tanpa batas waktu. Tes itu lulus 300 kali dengan `-cpu 1,2,8`
dan 120 kali di samping 16 suite paralel, terlambat paling lama 1,07 dtk
dari batas 10 dtk. Kesimpulannya beban mesin. Tidak muncul lagi pada lima
run penuh sesudahnya.

### R2.4 Tes regresi dan uji mutasi

Tes baru (31 fungsi):

- Codex, 2 fungsi dengan 5 subtes: `review_p3r1_audit_test.go`.
- `internal/components/revision2_test.go`, 14 fungsi:
  - skema lebih baru berbentuk apa pun (10 bentuk);
  - skema tanpa angka, sehingga rusak (7 bentuk);
  - skema `1.0`;
  - berkas wajib tidak tercatat, baik ada maupun tidak di disk;
  - Acquire memeriksa daftar wajib;
  - versi lama memakai daftarnya sendiri;
  - executable wajib untuk setiap versi;
  - versi disetujui dari sumber lain, tidak lengkap maupun lengkap;
  - kunci beda huruf;
  - pengganti gagal dengan berkas penanda;
  - pengganti hilang menjadi Rusak;
  - pemeriksaan gagal saat transaksi;
  - `null` ganda.
- `internal/components/replace_branches_test.go` (reviewer 3), 4 fungsi:
  setiap cabang gagal pengganti versi sama.
- `internal/fsutil`, 6 fungsi: `schema_test.go` (bentuk, angka, kunci,
  waktu linear) dan `schema_reference_test.go` (reviewer 3: acuan persis
  `big.Rat`, eksponen besar, `encoding/json`, masukan puluhan MB).
- `internal/settings`, 3 fungsi: berkas lebih baru berbentuk lain, berkas
  tanpa skema, kunci beda huruf dan `null`.
- `internal/ui`, 2 fungsi: kembali setelah gagal simpan, label sumber resmi.

**Uji mutasi.** 32 pertahanan dimatikan satu per satu pada salinan
terpisah. Semuanya ditangkap tes bernama, dan setiap mutasi tetap
terkompilasi. Log: `05-…07-mutation-*.log`.

| Pertahanan | Tes yang gagal |
| --- | --- |
| Skema dibaca lebih dulu / skema lebih baru ditahan | `TestAuditFutureLayout`, `TestNewerRecordIsHeld`, `TestNewerRecordOfAnyShapeIsHeld` |
| Pembulatan pecahan, batas int32, string bukan angka | `TestSchemaOfReadsOnlyTheVersion`, `TestNewerRecordOfAnyShapeIsHeld`, `TestRecordWithoutANumericSchemaIsDamaged` |
| Kunci tidak peka huruf, yang terakhir, `null` diabaikan, data sesudah objek | `TestSchemaOfReadsOnlyTheVersion`, `TestNewerRecordKeyedInAnotherCaseIsHeld`, `TestNewerFileKeyedInAnotherCaseIsNeverOverwritten`, `TestNewerRecordWithANullDuplicateIsHeld` |
| Daftar wajib di validasi dan di Acquire | `TestAuditRequiredFiles`, `TestRecordWithoutARequiredFileIsBroken`, `TestAcquireChecksTheRequiredFiles`, `TestApprovedVersionFromAnotherSourceIsNotCurrent` |
| Versi lama memakai daftarnya sendiri | `TestEarlierVersionKeepsItsOwnFileList` |
| `Is` untuk Install dan `UpdateAvailable` | `TestFailedReplacementOfTheSameVersionKeepsIt`, `TestCompleteRecordFromAnotherSourceIsAnUpdate` |
| Pindah ke samping, kembali, Rusak bila hilang | `TestFailedReplacementOfTheSameVersionKeepsIt`, `TestLostReplacementIsBrokenNotReady` |
| `failCheck` per catatan dan saat transaksi | `TestFailedCheckDuringATransaction` |
| `settings.json` lebih baru hanya baca; berkas tanpa skema | `TestNewerFileIsNeverOverwritten`, `TestNewerFileOfAnotherShapeIsNeverOverwritten`, `TestFileWithoutSchemaIsRead` |
| UI kembali dan pesan sesudahnya; label sumber resmi | `TestFailedSaveOverNewerSettingsGoesBack`, `TestSameVersionFromAnotherSourceSaysSo` |

Dua pengerasan terakhir (`edd45a9`: penanda `placed` dan `checked` hanya
untuk catatan yang diperiksa) menutup dugaan yang tidak bisa direproduksi
secara deterministik. Keduanya tidak tercakup uji mutasi.

### R2.5 Hasil sesudah perbaikan

- Perintah Codex pada `edd45a9`: kelima subtes audit lulus 3/3, dan
  `^TestReview` di components dan ui lulus 3/3 (`08-…`).
- gofmt, `go mod verify`, `go vet ./...` bersih. `go test -count=1 ./...`:
  256 fungsi uji, 252 lulus, 4 dilewati, 0 gagal, ditambah 102 subtes
  (Revisi 1: 225 dan 221). Rinciannya di `09-full-suite-edd45a9.log`.
- Android ARM64 (sama dengan CI): 23 paket shared core build dan vet,
  17 biner uji tertaut. `fsutil` juga build untuk `GOARCH=386` dan
  `android/arm` (int 32 bit).
- Satu catatan untuk bisect: `0c779e6` memuat satu tes kunci beda huruf
  yang baru lulus di `a90c1f8`. Setiap commit tetap terkompilasi.
- **Uji nyata pada kode Revisi 2:**
  - Profil yang dipasang kode lama (yt-dlp 2026.12.12, FFmpeg 9 berkas,
    Deno 2.9.9) lolos validasi baru tanpa perubahan. `TestRealMP3`
    mengonversi dan FFmpeg asli mendekodekan hasilnya (`10-…`).
  - Pemasangan baru yt-dlp dari penerbit lulus, termasuk tanda tangan
    OpenPGP dan probe. Unduhan 23,7 MB itu butuh 8 mnt 36 dtk.
  - Pemasangan baru FFmpeg dan Deno dari penerbit juga lulus, ke folder yang
    sama, meskipun unduhan GitHub hanya sekitar 24–45 kB/s (TikTok pada
    menit yang sama cepat):
    - Dua percobaan pertama dihentikan karena batas waktunya tidak cukup
      (`11-…`, `12-…`). Sweep membuang staging yang terputus saat pembukaan
      berikutnya.
    - Pada percobaan ketiga (`13-…`), GitHub memutus unduhan FFmpeg setelah
      sekitar 32 menit (HTTP/2 `PROTOCOL_ERROR`, sama dengan §V). Keepin
      menanganinya dengan benar: `offline`, Belum dipasang, staging
      dibersihkan. `TestRealMP3` di run yang sama lalu memasang FFmpeg baru
      dalam 24 mnt 9 dtk (9 berkas), dan konversi MP3 lulus.
    - `TestRealPlatforms` lulus, dengan penolakan platform yang sama seperti
      sebelumnya: dua format TikTok dan satu sampel Instagram `offline`.
    - Percobaan keempat (`14-…`) memasang Deno 2.9.9 dalam 26 mnt 23 dtk.
      `TestRealComponents` lulus untuk ketiga komponen.
    - Melanjutkan unduhan yang terputus tetap pekerjaan Phase 4.
- Race detector tidak dijalankan (tanpa cgo).

### R2.6 Benchmark pada build final `edd45a9`

Mesin yang sama dan aplikasi lain pengguna tetap berjalan; bebannya
dicatat. MB desimal. Sebagian pengukuran berlangsung bersamaan dengan
unduhan uji nyata yang lambat (CPU hampir nol).

| Metrik | Revisi 1 `b3286f7` | Codex atas `b3286f7` | Revisi 2 `edd45a9` | Target |
| --- | --- | --- | --- | --- |
| EXE | 19.565.056 B | 19.565.056 B | 19.585.024 B | < 25 MB |
| Startup, peluncuran berikutnya | median 188, P95 229 ms | median 237, P95 529 ms | median 209 / 211, P95 278 / 242 ms (dua seri) | < 1.000 ms |
| Startup, peluncuran pertama dari folder baru | 256 ms | 249 ms | 341–497 ms (6 uji dingin; Revisi 1 pada uji yang sama 341–456 ms); satu pencilan 1.002 ms | < 1.000 ms |
| RAM peluncuran pertama | 83,24 MB | 82,79 MB | **83,53 MB** | < 70 MB (pengecualian) |
| RAM pembukaan ulang (P95) | 49,91–50,03 MB | 49,33–50,00 MB | 49,49–50,00 MB | < 70 MB |
| CPU idle | 0–0,0085% | 0% | 0% | < 1% |

- **Startup:** abinput (UI Automation, kolom tautan menerima teks), beban
  median 9–22%.
  - A/B 10 pasang: Revisi 1 lawan Revisi 2 median 198 lawan 222 ms. Dengan
    urutan dibalik, 212 lawan 193 ms. Seri file yang sama juga menunjukkan
    posisi kedua sekitar 20 ms lebih lambat, jadi selisihnya bias posisi,
    bukan regresi.
  - Pencilan 1.002 ms adalah peluncuran pertama salinan baru pada seri
    pertama (beban maks 40%). Seri ulang dengan salinan baru mulai dari
    397 ms, dan 12 uji dingin di folder baru 341–497 ms. Pencilan ini dicatat
    dan tidak dibuang.
- **Idle:** tiga putaran dari folder baru, 30 dtk stabil lalu 60 sampel.
  Putaran pertama adalah peluncuran pertama build ini dari jalur itu,
  83,53 MB. Tetap di bawah pengecualian pemilik sampai WPR Phase 5, tanpa
  trimming dan tanpa perubahan kriptografi Go.
- **Beban** (pohon proses per 250 ms; profil dengan yt-dlp dan FFmpeg dari
  Revisi 0 yang lolos validasi baru). Fase TikTok yang tidak terukur pada
  Revisi 1 kini terukur.

| Fase | Durasi | Puncak WS privat pohon | Rincian puncak | CPU rata-rata (8 CPU) |
| --- | --- | --- | --- | --- |
| Diam sebelum | 20 dtk | 49,7 MB | Keepin 49,7 | 0,1% |
| Pencarian TikTok (yt-dlp) | 4,6 dtk | 114,6 MB | Keepin 59,6, yt-dlp 53,2 | 3,1% |
| Unduhan TikTok (yt-dlp) | 8,1 dtk | 123,2 MB | Keepin 67,7, yt-dlp 53,9 | 1,6% |
| Pencarian Facebook (yt-dlp + probe) | 7,5 dtk | 120,2 MB | Keepin 68,4, yt-dlp 50,1 | 1,2% |
| MP3 2 mnt 16 dtk (unduh, pisah audio, FFmpeg, cek) | 19,3 dtk | 75,6 MB | Keepin 68,3, FFmpeg 6,6 | 0,3% |
| Diam sesudah | 40 dtk | 68,3 MB | Keepin 68,3 | 0,0% |

  Tidak ada proses anak tersisa. Media uji (MP4 655.824 B, MP3
  1.842.931 B) ditaruh lewat `subst K:` sementara, lalu dihapus dan `K:`
  dilepas. Setelah beban, Keepin 68,3 MB, 1,5 MB lebih tinggi dari Revisi 1
  karena kini satu unduhan TikTok ikut berjalan. Target 70 MB berlaku untuk
  kondisi diam dari awal (§9.3). Angka ini diserahkan ke investigasi WPR
  Phase 5 bersama RAM peluncuran pertama.

### R2.7 Dicatat, belum dikerjakan

Ditemukan reviewer, tidak bisa dicapai dari UI atau di luar cakupan.
Usulannya untuk Phase 4:

- Hapus saat transaksi berjalan hanya membatalkan, lalu versi sebelumnya
  tetap Ready dengan izin dicabut. Tombol Hapus disembunyikan selama
  pemasangan, jadi ini hanya terjangkau lewat API.
- Batal setelah pemeriksaan gagal saat transaksi meninggalkan Rusak tanpa
  teks rincian.
- Kedua penulis berkas tidak memeriksa ulang berkas di disk tepat sebelum
  menimpa. Kalau Keepin lebih baru menulis selama sesi ini berjalan,
  tulisannya tertimpa. Satu instans membuat ini kecil kemungkinannya.
- Bila manifes masa depan mengganti nama executable, catatan versi lama
  menjadi rusak, bukan dipakai sebagai cadangan.
- Tes mengubah variabel paket `stallTimeout` saat transaksi latar mungkin
  membacanya. Race detector akan menandainya, tetapi ini hanya terjadi di
  tes.

### R2.8 Bukti untuk audit akhir Codex

Semua log teks ada di `docs/phase3/evidence-r2/`, dengan jalur lokal
disamarkan:

- reproduksi sebelum (`01`–`04`);
- uji mutasi (`05`–`07`);
- perintah Codex sesudah (`08`);
- suite penuh (`09`);
- uji nyata (`10`–`14`);
- build (`20`);
- idle, startup dan beban, termasuk sampel pohon proses mentah (`21`–`29`).

Executable dan media tidak disimpan. Build dapat direproduksi dari
`edd45a9` dengan `scripts\build.ps1`.

## R1. Revisi 1 — tanggapan atas review Codex (PR #5)

Review independen Codex atas `43ccda7` (build `758cc52`, `a9f667b1…`, hash
identik di kedua mesin) memutuskan **perlu perbaikan**: dua temuan tinggi
dan dua sedang. Keempatnya direproduksi dulu dengan tes Codex, diperbaiki
pada akar masalahnya, dan tes Codex disimpan permanen. Tidak ada perubahan
pada `PRD.md`, Keepin Web, backend atau VPS.

### R1.1 Reproduksi sebelum perbaikan

Tes Codex dari paket review, dijalankan `-count=3` pada `43ccda7` di salinan
kerja ini sebelum kode diubah:

| Temuan | Tes Codex | Hasil sebelum (3 dari 3) |
| --- | --- | --- |
| P3-01 | `TestReviewNewerStatePreserved` | Gagal: berkas komponen versi skema lebih baru terhapus saat dibuka |
| P3-01 | `TestReviewIncompleteState/null` | Gagal: panic `nil pointer dereference` saat startup |
| P3-01 | `TestReviewIncompleteState/{}` | Gagal: entri kosong dinyatakan Ready |
| P3-02 | `TestReviewRememberedComponent/yt-dlp`, `/ffmpeg` | Gagal: 0 pemasangan untuk dua pekerjaan dengan izin Granted |
| P3-03 | `TestReviewRemovalWriteFailure` | Gagal: UI Absent, setelah restart Ready, izin kosong |
| P3-04 | `TestReviewStalledMetadata//v1/SUMS`, `/SUMS.sig` | Gagal: masih Fetching setelah enam kali ambang diam |
| (kontrol) | `TestReviewRetryAfterCut` | Lulus: koneksi putus mempertahankan versi lama |

### R1.2 Akar masalah dan perbaikan

**P3-01 (`aeb651d`).** `readState` menganggap skema asing sama dengan profil
kosong, lalu `sweep` menghapus setiap folder versi yang tidak tercatat.
Entri tidak divalidasi: `null` di-dereference, `{}` menjadi Ready tanpa
berkas untuk diperiksa, dan `Dir` kosong membuat Hapus menunjuk akar profil
(`m.abs("")`). Perbaikannya:

- Setiap entri divalidasi sebelum dipakai: versi berupa satu nama folder
  biasa, folder tepat `bin/<komponen>/<versi>`, daftar berkas dengan nama
  relatif aman dan SHA-256 heksadesimal, termasuk executable rilis.
  Entri yang tidak lolos menjadi Rusak, tidak pernah Ready atau dijalankan.
- Empat keadaan dibedakan. Tanpa berkas berarti profil baru. Berkas valid
  dipakai seperti biasa. Skema lebih baru **ditahan**: tidak dipakai, tidak
  ditulis, tanpa pembersihan, sementara Pasang dan Hapus ditolak sebelum ada
  unduhan (Nanti tetap bisa, karena hanya menyentuh `settings.json`). Berkas
  rusak (bukan JSON, tanpa skema atau komponen, atau ada entri tidak valid)
  dibiarkan apa adanya tanpa pembersihan. Perubahan pertama oleh pengguna
  menyimpan salinannya sebagai `components.json.damaged`, lalu komponen
  yang entrinya tak terbaca menjadi Belum dipasang, sama seperti setelah
  restart.
- Semua penghapusan folder komponen (sweep, Hapus, ganti versi, rollback)
  lewat satu penjaga yang hanya menerima `bin/<komponen dikenal>/<versi aman>`.
- Entri komponen yang tidak dikenal Keepin ini ditulis kembali utuh.
- Pengaturan dan antrean menjelaskan keadaannya: "Data dari Keepin lebih
  baru" tanpa tombol, atau catatan rusak beserta cara memulihkannya. Fungsi
  native (YouTube) tetap berjalan.

**P3-02 (`b3286f7`).** Pemasangan otomatis dengan izin tersimpan hanya ada
pada jalur satu tautan (`needTool`). Pekerjaan antrean yang masuk
`WaitingTool` hanya menampilkan panel, dan ringkasan layar utama
melewatinya karena menganggap izin berarti sedang dipasang. Perbaikannya:

- Pekerjaan yang **baru** menunggu sebuah komponen memicu satu pemasangan
  untuk semua yang menunggu, baik dari satu tautan, tempel banyak tautan,
  maupun MP3 dari tombol Unduh. Manager tetap satu transaksi per komponen;
  model hanya meminta sekali per kebutuhan.
- Tidak ada pemasangan otomatis setelah Nanti atau Hapus (izin tidak ada),
  saat komponen terpasang, sedang dipasang atau rusak, atau setelah
  kegagalan atau Batal pada sesi yang sama. Setelah gagal atau Batal,
  pekerjaan baru pun tidak memicu ulang sampai pengguna menekan Coba lagi
  atau Pasang. Ini mencegah percobaan berulang otomatis.
- Ringkasan menampilkan pekerjaan yang menunggu kecuali komponennya sedang
  dipasang.

**P3-03 (`aeb651d`, UI `b3286f7`).** `deleteLocked` mengosongkan catatan dan
menyatakan Absent sebelum `components.json` ditulis, tanpa mengembalikannya
saat gagal. Kini catatan baru ditulis lebih dulu. Bila gagal, komponen tetap
terpasang dan bisa dipakai, berkasnya utuh, dan `RemoveErr` diisi. Izin
tetap dicabut (tidak dipulihkan diam-diam), sama dengan keadaan setelah
restart. Pengaturan menampilkan "Gagal dihapus", pesan `state_write_failed`
dan Coba lagi. Jalur Hapus setelah selesai mengikuti aturan yang sama dan
mengizinkan pemakaian lagi.

**P3-04 (`aeb651d`).** Penjaga macet hanya ada di unduhan paket, sedangkan
batas waktu header transport berakhir begitu header tiba. Daftar checksum
dan tanda tangan kini memakai penjaga yang sama, yang direset di setiap
pembacaan. Hasilnya `offline`, staging dibersihkan, versi lama tetap
dipakai, dan Batal tetap berakhir tanpa galat.

### R1.3 Tes regresi permanen

- Tes Codex disimpan dengan namanya:
  `internal/components/review_p3_state_test.go`,
  `review_p3_network_test.go`, `internal/ui/review_p3_consent_test.go`.
- Tes tambahan di `internal/components/state_test.go`:
  - `TestNewerRecordIsHeld`: catatan, folder versi lain dan staging utuh
    byte demi byte; Pasang tanpa unduhan; Hapus ditolak; Nanti tetap bisa.
  - `TestDamagedRecordKeepsFilesUntilRepaired`: empat bentuk kerusakan;
    salinan `.damaged`; perbaikan bertahan setelah restart.
  - `TestRecordOutsideItsFolderIsNeverUsed`: sepuluh entri, dari `null`
    sampai `bin/yt-dlp/../..`, `bin/ffmpeg/1` dan nama berkas `../../`.
    Tidak ada yang Ready, dan Hapus tidak menyentuh berkas penjaga di akar
    profil, `bin/ffmpeg` maupun `bin/yt-dlp`.
  - `TestRepairSettlesTheUnreadableEntry` dan
    `TestUnknownComponentRecordIsKept`.
  - `TestFailedRemovalKeepsTheComponent` dan
    `TestFailedRemovalAfterTheRunShows` (Hapus setelah selesai).
  - `TestStalledMetadataKeepsTheOldVersion`: macet dan Batal, untuk daftar
    checksum dan tanda tangan.
- Tes tambahan di `internal/ui/consent_test.go`:
  - `TestConsentInstallsOncePerNeed`: tempel banyak tautan dalam dua
    snapshot saat pemasangan berjalan, lalu satu MP3.
  - `TestConsentNeverRetriesByItself`: gagal dan Batal, termasuk ringkasan.
  - `TestNoConsentNoInstall`: Nanti dan Hapus.
  - `TestSettingsShowFailedRemoval` dan `TestSettingsExplainTheRecord`.

**Uji mutasi.** Setiap pertahanan dimatikan satu per satu pada salinan
kerja terpisah; setiap mutasi ditangkap tes bernama:

| Pertahanan yang dimatikan | Tes yang gagal |
| --- | --- |
| Tanpa sweep untuk catatan ditahan atau rusak | `TestReviewNewerStatePreserved`, `TestNewerRecordIsHeld`, `TestDamagedRecordKeepsFilesUntilRepaired` |
| Validasi entri | `TestReviewIncompleteState`, `TestRecordOutsideItsFolderIsNeverUsed` |
| Pemeriksaan folder milik versi | `TestRecordOutsideItsFolderIsNeverUsed` |
| Skema lebih baru ditahan | `TestNewerRecordIsHeld` |
| Status berubah hanya setelah catatan tertulis | `TestReviewRemovalWriteFailure`, `TestFailedRemovalKeepsTheComponent`, `TestFailedRemovalAfterTheRunShows` |
| Salinan catatan rusak | `TestDamagedRecordKeepsFilesUntilRepaired` |
| Entri tak dikenal dipertahankan | `TestUnknownComponentRecordIsKept` |
| Entri tak terbaca menjadi Belum dipasang setelah perbaikan | `TestRepairSettlesTheUnreadableEntry` |
| Penjaga macet untuk metadata | `TestReviewStalledMetadata`, `TestStalledMetadataKeepsTheOldVersion` |
| Pekerjaan antrean memicu pemasangan | `TestConsentInstallsOncePerNeed`, `TestReviewRememberedComponent` |
| Tanpa percobaan ulang setelah gagal atau Batal | `TestConsentNeverRetriesByItself` |
| Ringkasan menampilkan pekerjaan yang menunggu | `TestConsentNeverRetriesByItself` |
| Tanpa tombol untuk catatan lebih baru | `TestSettingsExplainTheRecord` |
| Kegagalan Hapus ditampilkan | `TestSettingsShowFailedRemoval` |

### R1.4 Hasil sesudah perbaikan

- Keenam fungsi uji Codex lulus 3 dari 3 (`-count=3`, termasuk kontrol
  `TestReviewRetryAfterCut`).
- gofmt, `go mod verify`, `go vet ./...` bersih. `go test -count=1 ./...`:
  225 fungsi uji, 221 lulus, 4 dilewati, 0 gagal (Revisi 0: 206, 202
  lulus). Tambahan: 6 tes Codex dan 13 tes baru. Suite penuh juga diulang
  dua kali berturut-turut tanpa kegagalan.
- Android ARM64 (sama dengan CI): 23 paket shared core build dan vet,
  17 biner uji tertaut.
- Commit `aeb651d` dibangun dan diuji tersendiri.
- Race detector tidak dijalankan: memerlukan cgo, dan mesin ini tidak
  punya kompilator C.

### R1.5 Benchmark pada build final `b3286f7`

Mesin yang sama dengan Revisi 0. Aplikasi lain milik pengguna (Spotify,
VS Code, ChatGPT, Discord dan lain-lain) tetap berjalan dan bebannya
dicatat. MB desimal.

| Metrik | Revisi 0 (Opus, dikoreksi ke MB) | Codex atas `758cc52` | Revisi 1 `b3286f7` | Target |
| --- | --- | --- | --- | --- |
| EXE | 19.539.456 B | 19.539.456 B | 19.565.056 B | < 25 MB |
| Startup P95 | 332 ms | 520 ms | 229 ms (median 188, maks 235; pertama 256) | < 1.000 ms |
| RAM peluncuran pertama, folder baru | tidak diukur | 91,67 MB | **83,24 MB** dan 83,91 MB | < 70 MB (pengecualian) |
| RAM pembukaan ulang (P95) | 49,30–49,73 MB | 49,73–49,96 MB | 49,70–50,03 MB | < 70 MB |
| CPU idle | 0% | 0–0,013% | 0–0,0085% | < 1% |

- **Startup:** 22 peluncuran berturut-turut dari satu salinan, metode UI
  Automation (`abinput.ps1`), beban sebelum tiap pasang median 13%, maks
  25%. A/B berselang 10 pasang, build Revisi 0 `758cc52` (dibangun ulang,
  hash `a9f667b1…` sama dengan Codex) lawan Revisi 1: median 192 lawan
  198 ms. P95 602 lawan 465 ms berasal dari pasangan pertama, yaitu
  peluncuran pertama tiap biner dari folder baru. Tanpa regresi.
- **Idle:** dua seri, masing-masing tiga putaran dari folder baru. Putaran
  pertama adalah peluncuran pertama build itu dari jalur tersebut: 83,24 MB
  (seri MB desimal) dan 83,91 MB (seri pertama, dikonversi dari MiB).
  Putaran berikutnya 49,70–50,03 MB. WS total P95 sekitar 93,8 MB, Private
  Bytes sekitar 124 MB. Peluncuran pertama tetap di atas target dan berada
  di bawah pengecualian pemilik sampai investigasi WPR Phase 5, tanpa
  trimming dan tanpa perubahan kriptografi Go.
- **Beban** (pohon proses Keepin per 250 ms, profil dengan yt-dlp dan
  FFmpeg terpasang dari Revisi 0, yang lolos validasi baru tanpa perubahan):

| Fase | Durasi | Puncak WS privat pohon | Rincian puncak | CPU rata-rata (8 CPU) |
| --- | --- | --- | --- | --- |
| Diam sebelum | 20 dtk | 59,1 MB | Keepin 59,1 | 0,1% |
| Pencarian TikTok (yt-dlp), ditolak platform | 120 dtk | 114,2 MB | Keepin 62,2, yt-dlp 53,0 | 0,3% |
| Pencarian Facebook (yt-dlp + probe) | 6,8 dtk | 115,8 MB | Keepin 64,0, yt-dlp 51,4 | 1,9% |
| MP3 2 mnt 16 dtk (unduh, pisah audio, FFmpeg, cek) | 22,5 dtk | 73,1 MB | Keepin 66,8, FFmpeg ≥ 6,5 | 0,3% |
| Diam sesudah | 40 dtk | 66,8 MB | Keepin 66,8 | 0,0% |

  Tidak ada proses anak tersisa; hasil MP3 (1.842.931 B) dihapus.
  **Fase unduhan TikTok tidak terukur.** Pencarian TikTok berakhir
  `source_refused`. Pada menit yang sama sampel itu ditolak juga di build
  Revisi 0 (`offline`, 76 detik) lewat uji nyata. yt-dlp yang sama dengan
  argumen persis Keepin berhasil sekali lalu gagal sembilan detik kemudian
  (`Could not resolve host: www.tiktok.com`). Jadi ini kegagalan
  platform dan jaringan yang berselang, bukan regresi; sampel yang sama
  lulus pukul 08.18 (§V).
- **Harness yang diperbaiki** (bukan bug aplikasi):
  - Pengambil sampel pohon proses mencocokkan anak hanya lewat
    `ParentProcessId`, sehingga karena PID dipakai ulang Windows, proses
    Discord ikut terhitung pada satu putaran (dibuang). Kini anak harus
    dibuat setelah induknya.
  - Putaran beban Revisi 0 hanya memuat Keepin, yt-dlp, conhost dan
    FFmpeg, sehingga angkanya tidak terpengaruh.

### R1.6 Koreksi satuan RAM idle

Skrip idle (`finalbench.ps1`, juga dipakai untuk benchmark final Phase 2)
membagi dengan `1MB` PowerShell (1.048.576 byte) tetapi menuliskannya
"MB". PRD 12.1 menetapkan MB desimal. Angka idle Revisi 0 dalam MiB:

- WS privat P95 47,02 / 47,43 / 47,13 = **49,30 / 49,73 / 49,42 MB**.
- WS total 88,88–89,37 = 93,20–93,71 MB.
- Private Bytes 116,84–117,83 = 122,52–123,55 MB.

Angka idle Phase 2 (`PHASE2_REPORT.md`, misalnya 46,84 / 46,99) juga MiB;
laporan Phase 2 yang sudah diterima tidak diubah. Kesimpulan lulus tidak
berubah. Skrip kini menulis MB desimal dan byte mentah. Angka beban
(`treesample.ps1`) dan angka Codex sudah desimal.

### R1.7 Keputusan pemilik pada revisi ini

- Melanjutkan unduhan komponen disetujui untuk **Phase 4**: validasi
  `Range`, `Content-Range`, ukuran, identitas paket dan SHA-256 seluruh
  paket. Dicatat sebagai pekerjaan Phase 4 (§11), belum diterapkan.
- Pengecualian RAM peluncuran pertama tetap sampai WPR Phase 5; tanpa
  trimming, tanpa perubahan kriptografi Go.
- Repo tetap PRIVATE. PR #5 tidak di-merge. Phase 4 belum dimulai.

## V. Verifikasi final (19 Desember 2026)

Sesi Claude sebelumnya berhenti saat verifikasi final. Sesi lanjutan
memeriksa ulang setiap angka laporan ini terhadap log mentah dan menjalankan
ulang yang bisa dijalankan, tanpa mengubah kode aplikasi.

| Pemeriksaan | Hasil |
| --- | --- |
| Status Git | Sesuai catatan Codex: HEAD `9549c0c`, 4 commit lokal, laporan dan 19 tangkapan belum di-commit. Tidak ada proses uji yang tertinggal; drive `subst K:` sisa uji jendela nyata (folder kosong) dilepas. |
| gofmt, `go mod verify`, `go vet ./...` | Bersih |
| `go test -count=1 ./...` | 206 fungsi uji, 202 lulus, 4 dilewati, 0 gagal (§8.1) |
| Android ARM64 (sama dengan CI) | 23 paket shared core build dan vet; 17 biner uji tertaut (ELF aarch64) |
| Uji nyata `internal/integration` di `9549c0c` | Lulus semua (rincian di bawah) |
| Build rilis dari worktree bersih | `9549c0c` dengan `-Version 0.2.0-phase2` menghasilkan tepat `e49d7f1b…2a43`, build yang diukur. Dengan `-Version 0.3.0-phase3` hasilnya `75729b8c…7851`. Ukuran keduanya 19.539.456 byte. |
| Benchmark §9 | Dicocokkan dengan keluaran mentah sesi sebelumnya: idle, startup (diulang hitung: pertama 385 ms; 21 berikutnya median 225, P95 332, maks 397 ms), A/B dan beban sama persis |
| Tangkapan `docs/phase3/` | 19 berkas diperiksa: tanpa nama pengguna atau jalur profil (folder hasil `K:\Keepin`), gambar pratinjau pihak ketiga dipikselkan, render tester memakai data contoh |

**Koreksi yang dibuat**

- `scripts\build.ps1` masih memakai versi bawaan `0.2.0-phase2`, sehingga
  build yang diukur menampilkan "0.2.0-phase2" di Pengaturan dan kepala
  laporan (0.3.0-phase3 dengan hash `e49d7f1b…`) tidak dapat direproduksi.
  Diperbaiki di `758cc52` (`fix(build)`); artefak final kini build commit
  itu tanpa argumen, `a9f667b1…c93d`, dapat direproduksi dengan cache build
  dikosongkan. Kode aplikasi tidak berubah sejak `9549c0c`, sehingga
  benchmark dan uji jendela nyata tidak diulang.
- §8.1: jumlah uji ditulis lengkap (sebelumnya 202 terbaca sebagai total).
- §8.3: uji nyata sebelumnya berjalan pada kode `1a24157` (platform) dan
  sebelum itu (komponen, MP3), bukan `9549c0c` seperti tertulis; kini diulang
  di `9549c0c`.
- §9.2: beban saat seri startup yang tidak sah dan build pada A/B-nya
  dikoreksi sesuai log.
- §9.4: putaran beban yang tidak dipakai kini dicatat, termasuk puncak Keepin
  di atas 70 MB saat bekerja.

**Uji nyata ulang.** Folder komponen baru, sampel `_TESTS` yt-dlp, tanpa
login atau cookie. Putaran pertama di jaringan lambat (sekitar 28–41 kB/s)
memasang yt-dlp dari penerbit asli dalam 14 menit (tanda tangan, SHA-256 dan
versi cocok). Unduhan FFmpeg kemudian diputus server GitHub sekitar 73 dari
82,8 MB (`stream error … PROTOCOL_ERROR`) setelah sekitar 25 menit, lalu
jaringan diganti pemilik di tengah uji MP3 dan platform. Ketiganya
dilaporkan sebagai `offline`, tidak ada yang terpasang, yt-dlp tetap utuh dan
`staging\` kosong kembali. Unduhan komponen tidak dilanjutkan dari posisi
terakhir, tetapi dimulai lagi dari nol (§11). Putaran kedua di jaringan
cepat, 08.10–08.19 WIB, lulus semua:

- `TestRealComponents`: FFmpeg n9.1-7 dalam 35,6 detik (82.792.900 B,
  9 berkas termasuk `LICENSE.txt`, 161.904.611 B), Deno 2.9.9 dalam 15,4 detik
  (44.360.302 B, 101.419.296 B), yt-dlp dari putaran pertama di-hash ulang
  saat dipakai.
- `TestRealMP3`: 43 frame, 48 kHz, mono, 1,032 detik, 5.421 B, didekode FFmpeg
  sebagai `mp3 (mp3float)`.
- `TestRealPlatforms`: semua sampel §8.3 memberi ukuran, resolusi dan codec
  yang sama persis dengan tabelnya, semua hasil didekode penuh tanpa galat;
  pos 3 video dan pos X tanpa video ditolak sesuai harapan; batal pada
  262.144 dari 23.526.646 B tanpa sisa berkas. Media uji berada di folder
  sementara uji dan sudah terhapus.

## 0. Keputusan pemilik yang diterapkan

| Keputusan | Penerapan |
| --- | --- |
| Merge PR #4 setelah head commit tetap dan CI hijau | Head `57bfdbe` dan dua CI hijau diperiksa, lalu merge `055727a` dengan `--match-head-commit`. Branch Phase 3 dibuat dari `main` terbaru. |
| Pengecualian RAM peluncuran pertama sampai WPR Phase 5 | Dipertahankan. Tidak ada working-set trimming dan tidak ada perubahan kriptografi Go. Hasil di atas target tetap dilaporkan (§9). |
| Ulangi startup saat sistem tenang, catat beban CPU | §9.2. |
| FFmpeg: BtbN win64 LGPL shared, tag tanggal akhir bulan | `autobuild-2026-11-30-12-45`, `ffmpeg-n9.1-7-gb19b76de55-win64-lgpl-shared-9.1.zip` (82.792.900 byte). Repositori BtbN kini `FFmpeg-Builds/FFmpeg-Builds` (GitHub mengalihkan nama lama); manifes memakai nama kanonik. SHA-256 dicocokkan dengan `checksums.sha256` tag itu. Semua DLL yang dibutuhkan `ffmpeg.exe` dan `LICENSE.txt` dipasang; `ffplay`, `ffprobe`, dokumen, header dan pustaka statis tidak. Diunduh hanya saat MP3 diperlukan, tidak di-bundle. libmp3lame dibuktikan dengan uji integrasi (§8.3). |
| Versi komponen dipatok dalam manifes di EXE | `internal/components/manifest.json` tertanam di `Keepin.exe` (§4). Manifes daring bertanda tangan adalah Phase 5. |
| Sampel publik dari uji yt-dlp, tanpa login atau cookie | Dari `_TESTS` ekstraktor yt-dlp tag 2026.12.12 (§8.3). Media uji dihapus, tidak di-commit. |

## 1. Ringkasan

- TikTok, Instagram, Facebook dan X dibaca lewat yt-dlp; YouTube tetap lewat
  jalur Go native dan memakai yt-dlp hanya sebagai cadangan untuk kegagalan
  teknis jalur native, tidak pernah setelah penolakan (`source_refused`
  tetap).
- yt-dlp, FFmpeg dan Deno tidak ikut dalam paket. Masing-masing dipasang
  hanya setelah izin untuk komponen itu, dari versi yang disetujui manifes,
  dengan ukuran tampil lebih dulu, progres, verifikasi SHA-256 resmi (dan
  tanda tangan OpenPGP untuk yt-dlp), serta keputusan yang disimpan.
  Pengaturan menyediakan Pasang, Batal, Perbarui, Hapus dan Coba lagi.
- FFmpeg hanya untuk MP3 dan hanya membaca audio. Deno hanya bila cadangan
  YouTube menyatakan butuh runtime JavaScript dan tidak ada format video
  yang bisa dipakai tanpanya.
- Semua alat berjalan dalam Job Object sendiri; pembatalan atau keluarnya
  Keepin mengakhiri seluruh pohon proses.
- Kualitas tetap dari format nyata sumber, satu tombol Unduh dan antrean yang
  selalu terlihat dipertahankan. Shared core tetap bebas OS/UI dan lulus
  build Android ARM64.

## 2. Cakupan terhadap permintaan pemilik

| # | Permintaan | Status | Bukti |
| --- | --- | --- | --- |
| 1 | YouTube native Go sebagai jalur utama | Ya | `TestYouTubeRoutes`: jalur native tidak menjalankan alat; penolakan tidak mencoba rute lain; hanya kegagalan bertanda `Fallback` yang ke yt-dlp |
| 2 | TikTok, Instagram, Facebook, X lewat yt-dlp | Ya | §5, uji nyata §8.3 dan jendela nyata §8.4 |
| 3 | FFmpeg hanya untuk MP3 | Ya | `TestTikTokThroughYtDlp` (0 run FFmpeg untuk MP4/M4A), `TestMP3FeedsFFmpegAudioOnly` (masukan FFmpeg tanpa video), argumen yt-dlp `--fixup never` dan lokasi FFmpeg yang tidak ada |
| 4 | Deno hanya bila cadangan membutuhkan | Ya | `TestDenoOnlyWhenTheFallbackNeedsIt` |
| 5 | Kebijakan `source_refused` | Tetap | Tidak ada rotasi sesi; penolakan TikTok/IG dipetakan ke kode stabil tanpa rute lain |
| 6 | Komponen on-demand: ukuran, izin sekali per komponen, progres, SHA-256 resmi, simpan keputusan | Ya | §4, `internal/components` (22 uji, 8 uji mutasi) |
| 7 | Pengaturan: pasang, perbarui, hapus manual | Ya | `TestSettingsComponents`, tangkapan §7 |
| 8 | Kualitas aktual, satu Unduh, antrean terlihat | Ya | Uji Phase 2 tetap lulus; MP3 masuk sebagai format audio dan preferensi antrean |
| 9 | Astryx untuk UI/UX | Ya | §7 |
| 10 | Shared core untuk Android | Ya | `archtest` diperluas; build, vet dan kompilasi uji Android ARM64 lulus (lokal dan CI) |

## 3. Arsitektur

Paket baru:

| Paket | Lapisan | Isi |
| --- | --- | --- |
| `internal/components` | core | Manifes tertanam, verifikasi daftar checksum dan tanda tangan, transaksi pemasangan, keputusan, lease, penghapusan |
| `internal/tool` | core | `tool.Runner`: cara core menjalankan komponen lewat host; core tidak pernah memulai proses |
| `internal/platform/ytdlp` | core | Adapter yt-dlp: metadata (`-J`), seleksi format, probe, peta galat, unduhan satu format untuk TikTok |
| `internal/media/mp4probe` | core | Membaca `moov` MP4 jarak jauh lewat beberapa permintaan rentang |
| `internal/media/mp3check` | core | Verifikasi MP3 per frame dan durasi |
| `internal/hostexec` | adapter OS | `tool.Runner` Windows: proses dibuat tersuspensi, dimasukkan Job Object `KILL_ON_JOB_CLOSE`, baru dilanjutkan; lingkungan minimal |
| `internal/integration` | uji | Uji terhadap penerbit dan platform nyata, aktif hanya dengan `KEEPIN_INTEGRATION_DIR` |

`archtest` memastikan paket core tidak mengimpor `os/exec`, `x/sys/windows`,
`hostfs`, MyGo atau purego. Dependensi baru yang tertaut: ProtonMail
`go-crypto` v1.5.2 (sebelumnya sudah dependensi tidak langsung),
`cloudflare/circl` dan `golang.org/x/crypto`, semuanya BSD-3-Clause
(`THIRD_PARTY_NOTICES.md`).

## 4. Komponen

### 4.1 Manifes yang disetujui (tertanam di `Keepin.exe`)

| Komponen | Versi | Penerbit | Aset | Unduhan | Terpasang | Bukti resmi |
| --- | --- | --- | --- | --- | --- | --- |
| yt-dlp | 2026.12.12 | yt-dlp/yt-dlp | `yt-dlp.exe` | 23.676.803 B | 23.676.803 B (1 berkas) | `SHA2-256SUMS` + `SHA2-256SUMS.sig` (OpenPGP, kunci publik yt-dlp tertanam) |
| FFmpeg | n9.1-7-gb19b76de55 | FFmpeg-Builds/FFmpeg-Builds (BtbN) | `ffmpeg-n9.1-7-gb19b76de55-win64-lgpl-shared-9.1.zip` | 82.792.900 B | 161.904.611 B (9 berkas) | `checksums.sha256` tag `autobuild-2026-11-30-12-45` |
| Deno | 2.9.9 | denoland/deno | `deno-x86_64-pc-windows-msvc.zip` | 44.360.302 B | 101.419.296 B (1 berkas) | `deno-x86_64-pc-windows-msvc.zip.sha256sum` (format Get-FileHash) |

Total bila ketiganya terpasang: unduhan 150.830.005 B, terpasang
287.000.710 B, di luar `Keepin.exe`.

### 4.2 Transaksi pemasangan (PRD 9.2)

1. Daftar checksum resmi diambil lagi lewat HTTPS. Untuk yt-dlp, tanda
   tangannya diverifikasi dengan kunci penerbit yang tertanam. Nama aset
   harus muncul tepat sekali, dengan hash yang sama dengan manifes. Bila
   daftar hilang, tidak cocok atau tanda tangan gagal, paket tidak diunduh
   (`tool_integrity`).
2. Paket diunduh ke `staging\` dengan progres (empat kali per detik), batas
   ukuran tepat, pengalihan wajib HTTPS, dan penjaga macet 60 detik.
3. Ukuran dan SHA-256 paket dicek sebelum apa pun diekstrak atau dijalankan.
4. Hanya berkas yang terdaftar yang diekstrak (nama tidak aman, tautan,
   entri ganda atau berkas hilang menggagalkan seluruh ekstraksi). Setiap
   berkas terpasang di-hash.
5. Executable harus melaporkan versi yang disetujui. FFmpeg juga harus
   menyebut encoder `libmp3lame`.
6. Folder versi diaktifkan, lalu `components.json` ditulis atomik. Versi
   lama tetap dipakai sampai langkah ini. Kegagalan di langkah mana pun
   mempertahankan versi lama.
7. Satu transaksi melayani semua pekerjaan yang membutuhkan komponen.
   Batal menghapus yang sudah terunduh dan tidak memulai apa pun secara
   otomatis.

Keputusan (`granted`/`later`) disimpan per komponen dan penerbit di
`settings.json`. Keputusan untuk penerbit lain atau yang tidak terbaca
dianggap belum ada. Hapus menarik izin. Lease pertama setiap sesi meng-hash
ulang berkas terpasang; berkas yang berubah ditandai rusak dan tidak
dijalankan. Penghapusan menunggu proses yang memakai komponen.

## 5. Platform

| Platform | Jalur baca | Transfer | Temuan yang ditangani |
| --- | --- | --- | --- |
| YouTube | Go native (`visionos`) | Keepin | Cadangan yt-dlp hanya untuk kegagalan bertanda `Fallback` |
| TikTok | yt-dlp | yt-dlp, satu format | Server media TikTok menjawab 403 untuk Go (HTTP/1.1 dan HTTP/2) dan curl dengan header dan cookie yang sama, tetapi melayani klien yt-dlp. Format `audio` adalah lagu katalog, bukan suara video, sehingga tidak ditawarkan; M4A diambil dari video. Salinan bertanda air tidak ditawarkan. |
| Instagram | yt-dlp | Keepin | Format tanpa codec di-probe. Reel tanpa suara terdeteksi. Pos berisi beberapa video meminta tautan satu video. |
| Facebook | yt-dlp | Keepin | Berkas `hd`/`sd` tanpa codec di-probe: H.264 + HE-AAC. Planner kini menerima keluarga AAC (LC, HE, HEv2). VP9 DASH dan audio HE-AACv2 terpisah tidak ditawarkan sebagai MP4. |
| X | yt-dlp | Keepin | Format `http-*` di-probe; manifes HLS tidak dipakai |

Aturan umum: hanya berkas HTTPS biasa (MP4, M4A, WebM). Tautan pendek harus
mendarat di platform yang sama. Cookie dari yt-dlp hanya dikirim ke host
yang cocok dan hanya di memori. Siaran langsung dan media DRM ditolak.
Galat yt-dlp dipetakan ke kode stabil tanpa menyimpan baris mentahnya.
Bentuk tautan per platform diperiksa (`TestPostShapes`).

## 6. MP3

Opsi `Audio · MP3` memakai AAC terbaik (trek sendiri, atau suara dari
video), atau Opus. Lease FFmpeg diambil sebelum unduhan apa pun, sehingga
tidak ada data terunduh untuk konversi yang tidak bisa berjalan. Sumber MP4
dipisah secara native ke M4A dulu, jadi FFmpeg hanya membaca audio.
Argumennya: `-nostdin -n -map 0:a:0 -vn -sn -dn -map_metadata -1 -c:a
libmp3lame -q:a 2 -progress pipe:1`. Maksimal satu konversi berjalan
bersamaan, dengan tahap "Mengonversi ke MP3" dan progresnya. Hasil dicek
`mp3check` (frame Layer III utuh, satu format, durasi ±0,5 detik dari
sumber) sebelum disimpan.

## 7. UI dan Astryx

Rujukan Astryx 0.7.27 (`astryx search`, `astryx component Banner`,
`ProgressBar`, pola `ListItem`/`Item`):

| Area | Pola Astryx | Penerapan MyGo |
| --- | --- | --- |
| Permintaan komponen | `Banner` (tetap sampai ditindaklanjuti, status dinyatakan di teks, aksi di ujung) | Kartu dengan judul "Komponen untuk yt-dlp", lencana status, alasan, penerbit, versi, ukuran unduhan dan terpasang, catatan izin diingat, Nanti/Pasang |
| Pemasangan | `ProgressBar` (berlabel, nilai, tak tentu saat memeriksa) | "Mengunduh 8,2 MB dari 23,7 MB", lalu "Memeriksa berkas"; Batal; kegagalan dengan Coba lagi di tempat yang sama |
| Antrean | `Banner` per komponen | Satu permintaan per komponen untuk semua pekerjaan yang menunggu ("2 unduhan menunggu yt-dlp."); baris pekerjaan "Menunggu yt-dlp" dengan Tinjau |
| Pengaturan | `ListItem`/`Item` + `Badge` | Nama, kegunaan, status, penerbit, versi, ukuran; Pasang, Batal, Perbarui, Hapus (Hapus setelah selesai saat dipakai), Coba lagi |
| Format MP3 | `Badge` | "Dikonversi di komputer ini", lencana "Perlu FFmpeg" saat belum terpasang, ukuran sebagai "unduhan …" |

Setelah komponen siap, pencarian yang sama berlanjut tanpa menempel ulang
(PRD 4.1.3). Izin yang sudah diberikan memasang otomatis (PRD 9.2.3).
Perubahan tahap diumumkan ke pembaca layar.

Atas masukan pemilik (tombol Cari tampak menempel), dua penyebab
diperbaiki: setelah Cari ditekan, garis fokus 2 DIP kolom dan cincin fokus
tombol bertumpuk; kini garis kolom hanya tampil saat teksnya yang fokus,
dan tombol yang fokus memakai cincinnya sendiri. Kolom setinggi 60 DIP
dengan jarak 10 DIP di sekeliling tombol (tombol tetap 40 DIP), cukup
untuk cincin fokus di dalam tepi kolom (`a302b06`, `9549c0c`).

Tangkapan render (`docs/phase3/tester/`): `50-komponen-ytdlp-terang` (permintaan, ID), `51-komponen-mengunduh-terang`
(progres), `52-komponen-ytdlp-en` (EN), `53-komponen-gagal-gelap` (gagal
verifikasi, gelap, Coba lagi), `54-pengaturan-komponen-terang`,
`55-antrean-menunggu-komponen-terang` (satu permintaan per komponen),
`56-mp3-perlu-ffmpeg-terang`. Data contoh di render ini tiruan; versi,
penerbit dan ukuran komponen berasal dari manifes asli.

## 8. Pengujian

### 8.1 Otomatis

- gofmt bersih, `go mod verify` dan `go vet ./...` bersih, `go test
  -count=1 ./...` lulus: 206 fungsi uji di `internal/...` (140 di akhir
  Phase 2), 202 lulus dan 4 dilewati (tiga uji integrasi tanpa
  `KEEPIN_INTEGRATION_DIR`, render gelap tanpa `KEEPIN_SHOTS`), 0 gagal.
  Diulang pada 19 Desember 2026 di commit `9549c0c` (§V). CI GitHub
  Actions (gofmt, vet, test, build Windows, Android ARM64) hijau pada
  `580ed39`, commit terakhir yang di-push sebelum PR; hasil CI untuk
  commit sesudahnya tampil di PR Phase 3.
- Per paket baru atau yang berubah (lulus): `components` 22, `ui` 35 (+1 dilewati), `jobs` 26,
  `engine` 16, `settings` 10, `planner` 9, `platform/ytdlp` 9, `link` 8,
  `hostexec` 4, `media/mp4probe` 4, `media/mp3check` 2, `tool` 1.
- Penerbit uji lokal (HTTPS `httptest` dengan kunci OpenPGP buatan uji):
  daftar checksum hilang, tanda tangan dari kunci lain, daftar diubah, hash
  resmi berbeda dari manifes, satu byte paket diubah, paket terpotong,
  koneksi putus saat pembaruan (versi lama tetap jalan), pengalihan ke
  HTTP, unduhan macet, arsip dengan nama tidak aman atau berkas hilang,
  probe versi salah, 20 permintaan pasang bersamaan (satu unduhan), batal,
  berkas terpasang diubah (tidak dijalankan, Coba lagi memasang ulang),
  hapus saat dipakai.
- Kunci yt-dlp yang tertanam memverifikasi tanda tangan asli
  `SHA2-256SUMS` 2026.12.12 dan menolak daftar yang diubah satu bit. Hash
  ketiga manifes cocok dengan daftar checksum asli penerbitnya
  (`TestEmbeddedManifestAndRealPublisherFiles`).
- `hostexec`: cucu proses berakhir saat batal dan saat alat keluar lebih
  dulu; lingkungan alat tanpa variabel pengguna (`PYTHONPATH` dan
  lainnya), `PATH` hanya folder Windows; jalur relatif ditolak.

### 8.2 Uji mutasi

| Pertahanan yang dimatikan | Uji yang gagal |
| --- | --- |
| Verifikasi tanda tangan | `TestSignatureFromAnotherKey`, `TestSignedListAltered` |
| Hash paket | `TestOneByteChanged` |
| Hash resmi sama dengan manifes | `TestOfficialHashDiffersFromApproved` |
| Pemeriksaan nama arsip | `TestUnsafeArchive` |
| Cek berkas sebelum dijalankan | `TestTamperedInstallIsNeverRun` |
| Hapus menunggu pemakai | `TestRemoveWaitsForRuns` |
| Transaksi bersama | `TestOneTransactionForManyTasks` |
| Pengalihan ke HTTP | `TestRedirectMustStayHTTPS` |
| Kill-on-close Job Object | `TestNothingOutlivesTheTool` |
| Pemisahan audio sebelum FFmpeg | `TestMP3FeedsFFmpegAudioOnly` (+2) |
| Semua kegagalan YouTube ke cadangan | `TestLookupRefusals`, `TestYouTubeRoutes` |
| Lease sebelum unduhan | `TestMP3NeedsFFmpegBeforeAnyDownload` |
| Batas satu konversi | `TestOneConversionAtATime` (timeout) |
| Cek komponen saat tautan masuk | `TestBulkLines`, `TestLinesWaitForTheirComponent` |
| ToolReady melanjutkan pekerjaan | uji `jobs` (timeout) |

### 8.3 Uji nyata (`internal/integration`)

Dijalankan dengan `KEEPIN_INTEGRATION_DIR` pada 18 Desember 2026 (kode
`1a24157` untuk platform, sebelumnya untuk komponen dan MP3) dan diulang
pada 19 Desember 2026 di `9549c0c` dengan folder komponen baru (§V). Kedua
putaran memberi hasil yang sama; angka di bawah berlaku untuk keduanya
kecuali disebut lain.

**Pemasangan dari penerbit asli** (`TestRealComponents`): yt-dlp 2026.12.12
(23.676.803 B, tanda tangan dan SHA-256 cocok, `--version` = 2026.12.12),
FFmpeg n9.1-7 (82.792.900 B, 9 berkas termasuk `LICENSE.txt`, 161.904.611 B
terpasang, `-encoders` memuat `libmp3lame`), Deno 2.9.9 (44.360.302 B,
`deno 2.9.9`). Lulus.

**MP3 dengan FFmpeg asli** (`TestRealMP3`): AAC asli dari fixture repo
dipisah secara native lalu dikonversi; hasil 43 frame, 48 kHz, mono,
1,032 detik, 5.421 B; FFmpeg mendekodenya sebagai
`Audio: mp3 (mp3float), 48000 Hz, mono`. Lulus.

**Sampel platform** (`TestRealPlatforms`, sampel dari `_TESTS` ekstraktor
yt-dlp, tanpa login atau cookie):

| Platform | Sampel | Metadata dan pratinjau | Kualitas aktual | MP4 | M4A | MP3 | Hasil |
| --- | --- | --- | --- | --- | --- | --- | --- |
| TikTok | @patroxofficial/6742501081818877190 | 27 dtk, judul, 3 gambar | 576 × 1024 H.264/AAC | ✓ | ✓ | ✓ | Lulus, transfer lewat yt-dlp |
| TikTok | @pokemonlife22/7059698374567611694 | 6 dtk | 576 × 1024 H.264/AAC | ✓ 655.824 B, 5,867 dtk | ✓ 5,851 dtk | ✓ 5,878 dtk | Lulus; satu kali pratinjau diputus server gambar TikTok (platform) |
| Instagram | reel/CDUMkliABpa | 13,547 dtk, 12 gambar | 720 × 1280 H.264/AAC | ✓ 3.250.158 B | ✓ | ✓ | Lulus |
| Instagram | reel/Chunk8-jurw | 4,967 dtk | 480 × 854 H.264, **tanpa audio** | ✓ (dengan persetujuan) | — | — | Lulus: sumber tanpa suara terdeteksi lewat probe; M4A/MP3 tidak ditawarkan |
| Instagram | p/BQ0eAlwhDrw | — | — | — | — | — | Sesuai harapan: `unsupported`, pos berisi 3 video |
| Facebook | cnn/videos/10155529876156509 | 44,181 dtk | 400 × 400 H.264/AAC | ✓ 1.812.027 B | ✓ | ✓ | Lulus |
| Facebook | watch/?v=647537299265662 | 2 mnt 16 dtk | 720 × 1280 dan 224 × 400 H.264/**HE-AAC** | ✓ 23.477.800 B | ✓ | ✓ | Lulus setelah HE-AAC diterima |
| X | captainamerica/719944021058060289 | 3,17 dtk, 5 gambar | 1280 × 720, 640 × 360, 320 × 180 H.264/AAC | ✓ 537.663 B | ✓ | ✓ | Lulus |
| X | freethenipple/643211948184596480 | — | — | — | — | — | Sesuai harapan: `unavailable`, tidak ada video |

Setiap hasil didekode penuh oleh FFmpeg tanpa galat (bukti dapat diputar),
lalu dihapus. Pembatalan di tengah transfer (Facebook 23,5 MB, batal pada
131.072 B, dan 262.144 B pada putaran ulang) tidak meninggalkan berkas.

Sampel lain yang dicoba dan **gagal karena platform** (bukan bug Keepin):
TikTok @leenabhushan dan @moxypatch ("Your IP address is blocked from
accessing this post" → `source_refused`), `vm.tiktok.com/ZTR45GpSF`
(tautan pendek kini menuju beranda → `unsupported`), Facebook
radiokicksfm ("No video found … without being logged-in" → `restricted`),
X starwars (amplify HTTP 500 → `offline`).

**Temuan Keepin yang ditemukan dan diperbaiki oleh uji nyata** (sebelum
perbaikan dicatat sebagai bug aplikasi, bukan kegagalan platform):

| Temuan | Perbaikan |
| --- | --- |
| TikTok: semua transfer Keepin ditolak 403 (`source_refused`), padahal yt-dlp melayaninya | Format TikTok ditransfer oleh yt-dlp, satu format, tanpa merge, fixup atau FFmpeg (`1a24157`) |
| Facebook watch: `no_format` karena audio HE-AAC | Keluarga AAC diterima di MP4/M4A (`1a24157`) |
| Uji batal memakai sampel yang ditolak | Batal diuji pada sampel Facebook yang tersedia |

### 8.4 Jendela nyata (UI Automation)

Build `9549c0c` (`e49d7f1b…`, bertanda 0.2.0-phase2, §V), profil baru tanpa komponen, folder hasil pada drive
`subst K:` sementara (dihapus sesudahnya), hanya UI Automation dan tangkapan
jendela Keepin sendiri. Jaringan saat uji lambat (pemasangan yt-dlp
137 detik); uji sebelumnya pada build `a302b06` memberi hasil yang sama
dengan jaringan cepat (yt-dlp terpasang dan pencarian berlanjut dalam
7–23 detik).

| Langkah | Hasil |
| --- | --- |
| Tempel tautan TikTok tanpa yt-dlp | Permintaan "Komponen untuk yt-dlp" langsung tampil dengan alasan, penerbit `yt-dlp/yt-dlp`, versi 2026.12.12, 23,7 MB · Windows x64, ruang terpasang. Folder `bin\` belum ada (tidak ada unduhan sebelum izin). |
| Pasang yt-dlp | Progres di tempat, lalu pencarian yang sama berlanjut tanpa menempel ulang dan hasil TikTok (576p, 576 × 1024, H.264, 658 KB) tampil |
| Unduh MP4 TikTok | Tersimpan 655.824 B. Selama yt-dlp membaca halaman lagi, baris antrean tetap "Mengunduh · 0 B dari 658 KB" (§11) |
| Pilih Audio · MP3 tanpa FFmpeg | Baris menyebut "Dikonversi di komputer ini", "Perlu FFmpeg" dan "unduhan 658 KB"; nama aksesibel "Audio · MP3, Dikonversi di komputer ini · unduhan 658 KB" |
| Unduh MP3 | Pekerjaan "Menunggu FFmpeg · Audio · MP3" dengan Tinjau; Antrean menampilkan satu permintaan "1 unduhan menunggu FFmpeg." |
| Pasang FFmpeg dari antrean | Progres 82,8 MB, lalu pekerjaan berlanjut sendiri dan MP3 tersimpan (140.041 B) |
| Instagram reel, Facebook, X | Hasil dengan resolusi aktual (720p 720 × 1280; 400p 400 × 400; 720p/360p/180p), tersimpan 3.250.158 B, 1.812.027 B dan 537.663 B |
| Pengaturan | yt-dlp Siap, FFmpeg Siap, Deno Belum dipasang; `settings.json` hanya berisi izin yt-dlp dan FFmpeg beserta penerbitnya; `components.json` mencatat kedua versi |
| Proses anak | Tidak ada setelah setiap tugas dan saat Keepin ditutup |

Kelima hasil didekode penuh oleh FFmpeg yang terpasang tanpa galat (MP4
H.264 + AAC dengan durasi 3,18 / 44,33 / 5,87 / 13,50 detik, MP3 5,85
detik), lalu dihapus.

Tangkapan (`docs/phase3/window/`, gambar pratinjau pihak ketiga
dipikselkan): `p3-01` permintaan yt-dlp, `p3-02` memasang, `p3-03` hasil
TikTok, `p3-04` antrean saat yt-dlp membaca halaman, `p3-05` MP3 perlu
FFmpeg, `p3-06` antrean menunggu FFmpeg, `p3-07` memasang FFmpeg,
`p3-08` antrean selesai, `p3-10`–`p3-12` hasil Instagram, Facebook dan X,
`p3-20` komponen di Pengaturan.

Masalah harness yang ditemukan dan diperbaiki selama uji (bukan bug
aplikasi): kombo kualitas yang nonaktif saat memuat dianggap hasil; nama
lencana di dalam baris format tidak terbaca sebagai teks UIA terpisah;
satu pencarian tombol jatuh tepat saat area hasil digambar ulang.

## 9. Benchmark

Mesin yang sama dengan Phase 2 (Windows 11 26H2, Intel Core i3-1215U,
8 CPU logis, 150% DPI). Build bersih `9549c0c`, profil uji terpisah, tanpa
build atau tes Go bersamaan. Aplikasi lain milik pengguna tetap berjalan
dan bebannya dicatat; tidak ada yang ditutup.

### 9.1 Ukuran

| Artefak | Byte | Catatan |
| --- | --- | --- |
| `Keepin.exe` | 19.539.456 | Phase 2: 17.972.224. Tidak berisi yt-dlp, FFmpeg atau Deno |
| `keepin-engine.exe` | 9.284.096 | Alat uji Phase 1 |
| Komponen (opsional, di luar EXE) | unduhan 150.830.005, terpasang 287.000.710 | §4.1; hanya yang dipakai yang diunduh |

### 9.2 Startup (permintaan pemilik: ulang saat sistem tenang)

Diukur dari pembuatan proses sampai kolom tautan menerima teks lewat UI
Automation dan mengembalikannya (metode Codex), tanpa bergantung pada fokus
latar depan.

| Seri | Beban CPU sistem | Pertama | Median | P95 | Maks |
| --- | --- | --- | --- | --- | --- |
| Final `9549c0c`, 22 peluncuran dari `dist\` | median 14%, maks 23% | 385 ms | 225 ms | 332 ms | 397 ms |
| A/B berselang, Phase 2 `055727a` vs Phase 3 `9549c0c`, 10 pasang | median 10%, maks 72% | — | 275 vs 292 ms | 1.326 vs 816 ms | 1.326 vs 816 ms |

Seri pertama dengan metode Phase 2 (menunggu fokus papan ketik) **tidak
sah**: dari 21 peluncuran hanya 6 terukur (median 4,9 detik, P95 13,2 detik;
beban sebelum peluncuran median 31%, maks 48%, dan 41–73% pada lima sampel
sesaat sesudahnya). A/B dengan metode yang sama terhadap dua build Phase 2
(`975d2a8` dan `2b247a6`) juga hanya mengukur satu dari sepuluh peluncuran
tiap build (beban median 21%, maks 51%). Windows tidak memberi fokus latar
depan kepada jendela baru selama pengguna bekerja di aplikasi lain. Angka
itu dicatat di sini, tidak dipakai sebagai hasil, dan tidak menunjukkan
regresi: A/B yang sah di atas menunjukkan kedua build setara.

### 9.3 Idle

Tiga putaran, masing-masing 30 detik stabil lalu 60 sampel per detik,
profil baru, jendela terlihat, tanpa transfer. **Angka tabel ini dalam MiB**
walau tertulis MB (§R1.6); dalam MB desimal WS privat P95 adalah 49,30 /
49,73 / 49,42 MB. Angka Revisi 1 ada di §R1.5.

| Putaran | WS privat P95 | WS total P95 | Private Bytes P95 | CPU | Beban saat mulai |
| --- | --- | --- | --- | --- | --- |
| 1 (peluncuran pertama build ini, jalur `dist\` lama) | 47,02 MB | 88,88 MB | 116,84 MB | 0,000% | 24% |
| 2 | 47,43 MB | 89,37 MB | 117,83 MB | 0,000% | 9% |
| 3 | 47,13 MB | 86,87 MB | 117,57 MB | 0,000% | 9% |

Lonjakan peluncuran pertama dari **folder baru** (Phase 2: 79–86 MB,
temuan Codex `drbg.memory`) tetap pengecualian sementara sampai WPR Phase 5
dan tidak diinvestigasi lagi di Phase 3, sesuai keputusan pemilik. Tidak ada
working-set trimming.

### 9.4 Beban (PRD 12.2 butir 5)

Seluruh pohon proses Keepin (aplikasi dan setiap komponen yang dijalankannya)
diambil sampelnya setiap 250 ms di aplikasi nyata. yt-dlp dan FFmpeg
terpasang lewat aplikasi; CPU dihitung per proses sehingga proses anak yang
keluar di tengah fase tetap terhitung.

| Fase | Durasi | Puncak WS privat pohon | Rincian puncak | CPU rata-rata (8 CPU) |
| --- | --- | --- | --- | --- |
| Diam sebelum | 20 dtk | 50,5 MB | Keepin 50,5 | 0,0% |
| Pencarian TikTok (yt-dlp) | 13,1 dtk | 115,4 MB | Keepin 60,7, yt-dlp 53,0 | 1,4% |
| Unduhan TikTok lewat yt-dlp + penggabungan + cek | 14,3 dtk | 121,1 MB | Keepin 66,2, yt-dlp 54,3 | 1,3% |
| Pencarian Facebook (yt-dlp + probe) | 6,4 dtk | 115,3 MB | Keepin 63,6, yt-dlp 50,1 | 2,0% |
| MP3 2 mnt 16 dtk (unduh 4,5 MB, pisah audio, FFmpeg, cek) | 2,1 dtk | 76,0 MB | Keepin 68,4, FFmpeg ≥ 6,8 | 1,2% |
| Diam sesudah | 40 dtk | 68,6 MB | Keepin 68,6 | 0,0% |

- Tidak ada proses anak tersisa setelah setiap tugas (diperiksa juga di uji
  jendela nyata dan `hostexec`).
- Konversi MP3 selesai lebih cepat dari jarak sampel; puncak FFmpeg mungkin
  lebih tinggi daripada yang tercatat (dicatat sebagai batas bawah).
- Folder kerja `.keepin-*` dibersihkan; staging komponen kosong.
- Angka beban ini terpisah dari angka diam (PRD 12.2).
- Putaran beban sebelumnya tidak dipakai: jaringan lambat (unduhan TikTok
  180 detik), penanda harness gagal pada tiga fase sehingga fase tidak
  dapat dipisah, dan CPU dibagi 12, bukan 8 prosesor logis. Dicatat karena
  di putaran itu Keepin sendiri mencapai **71,7 MB** di antara tugas dan
  **76,3 MB** dalam jendela fase MP3 (600 detik, fase tidak terpisah), di
  atas 70 MB, lalu 67,4 MB setelah 40 detik diam. Target 70 MB berlaku untuk kondisi diam (§9.3);
  puncak RAM saat bekerja diserahkan untuk diukur ulang oleh Codex.

## 10. Belum diuji atau belum terukur

| Butir | Alasan | Usulan |
| --- | --- | --- |
| Narrator didengar langsung | Pohon UIA diuji, audio pembaca layar tidak | Uji manual |
| Windows 10 x64 | Tidak tersedia | Uji terpisah |
| Cold start setelah reboot | Tidak dilakukan reboot | Mesin acuan Codex |
| Profil 500 riwayat | Riwayat baru ada di Phase 4 | Phase 4 |
| Installer | Phase 5 | — |
| Pembaruan komponen ke versi hulu nyata | Manifes hanya berisi satu versi; jalur Perbarui diuji dengan penerbit uji lokal (`TestUpdateReplacesTheVersion`, `TestFailedUpdateKeepsTheOldVersion`) | Saat manifes berikutnya |
| Cadangan YouTube yang benar-benar memerlukan Deno | Jalur native berhasil untuk sampel; kebutuhan Deno diuji dengan keluaran yt-dlp tiruan; Deno nyata hanya dipasang dan diperiksa versinya | Saat YouTube berubah atau dengan sampel yang memicu cadangan |
| Galeri Android untuk hasil platform baru | Tidak ada perangkat | Bersama uji galeri Phase 1 yang masih terbuka |

## 11. Keterbatasan yang diketahui

- Transfer TikTok dikerjakan yt-dlp, bukan transfer Keepin, karena server
  media TikTok hanya melayani klien yt-dlp. Untuk TikTok, Keepin tidak
  memakai validasi rentang dan pembaruan URL miliknya; yt-dlp membaca
  halaman lagi untuk unduhan (satu permintaan halaman tambahan per
  pekerjaan) dan ukuran hasil dicocokkan dengan ukuran yang dinyatakan.
- Cadangan yt-dlp untuk YouTube dipakai saat pencarian. Kegagalan teknis
  yang baru muncul saat unduhan atau penggabungan tidak dialihkan.
- Versi komponen dibatasi manifes di EXE. Versi hulu yang lebih baru baru
  tersedia lewat pembaruan Keepin (manifes daring bertanda tangan di
  Phase 5). Tag BtbN yang dipatok punya masa simpan sekitar dua tahun.
- Unduhan komponen tidak dilanjutkan setelah koneksi putus; Coba lagi
  memulai dari nol. Di jaringan sekitar 40 kB/s, FFmpeg (82,8 MB) butuh
  sekitar 35 menit dan pernah diputus server GitHub di sekitar 73 MB (§V).
  **Keputusan pemilik (Revisi 1): dikerjakan di Phase 4**, dengan validasi
  `Range`, `Content-Range`, ukuran, identitas paket dan SHA-256 seluruh
  paket sebelum apa pun diekstrak. Codex mengusulkan juga mengaitkan berkas
  sementara ke versi, ukuran, hash dan validator sumber, memulai ulang
  dengan aman bila tidak cocok, dan membuang bagian parsial saat Batal.
- SHA-256 FFmpeg dan Deno hanya membuktikan kesesuaian dengan daftar
  checksum penerbit di tag yang sama. Hanya yt-dlp yang menandatangani
  daftarnya; keaslian penerbit lain bergantung pada HTTPS ke GitHub.
- Gambar pratinjau TikTok diambil dengan klien Go; server gambar TikTok
  kadang memutus koneksi. Pratinjau yang gagal tidak menahan hasil
  (PRD 5.3).
- Untuk TikTok, baris antrean tetap di 0 B selama yt-dlp membaca halaman
  sebelum mentransfer; di jaringan lambat ini bisa berlangsung beberapa
  menit tanpa tahap tersendiri. Usul: tahap "Menyiapkan sumber" untuk
  transfer lewat yt-dlp.
- Sesi YouTube tetap kadang ditolak (`source_refused`, catatan Phase 1);
  kebijakan tanpa rotasi tidak berubah.
- Antrean, riwayat dan pemulihan setelah ditutup tetap Phase 4. Pekerjaan
  yang menunggu komponen hilang bila Keepin ditutup.
- Sebagian sampel uji yt-dlp sudah tidak tersedia atau diblokir dari
  jaringan uji (§8.3); itu kegagalan platform, bukan bug Keepin.

## 12. Perbedaan terhadap PRD v1.3

- Format `audio` TikTok tidak ditawarkan karena berisi lagu katalog
  (PRD 6.1: "Hindari mengganti suaranya dengan lagu katalog"); M4A dan MP3
  diambil dari suara video itu sendiri.
- yt-dlp mentransfer format TikTok (satu format, tanpa merge atau FFmpeg).
  PRD 7.2 menyebut transfer lewat `net/http` Go; TikTok tidak melayani klien
  Go. Untuk platform lain transfer tetap milik Keepin.
- Folder data mendapat `cache\` (cache yt-dlp dan Deno) selain berkas di
  PRD 10.1, agar alat tidak memakai cache profil pengguna.
- AAC yang diterima diperluas ke HE-AAC v1/v2 di dalam MP4 (Facebook),
  di samping AAC-LC.
- `PRD.md` masih menyebut repositori lama `keepin-desktop` sekali dan
  redaksi per baris format pada 4.1 dan 5.3; dibiarkan untuk Codex.

## 13. Commit dan PR

Branch `feature/phase3-platforms` dari `main` `055727a` (merge PR #4):

```text
af5a4ca feat(tool): run optional components in their own Job Object
84d0738 feat(components): install yt-dlp, FFmpeg and Deno only as approved
c207e71 feat(link): accept TikTok, Instagram, Facebook and X links of one post
c65c6c3 feat(media): probe remote MP4s and check MP3 results
e6f452a feat(engine): read four platforms through yt-dlp and convert MP3
1a24157 fix(engine): let yt-dlp fetch TikTok media and accept HE-AAC
09a0190 feat(jobs): wait for missing components and keep decisions in settings
ed0e6d2 feat(ui): ask for each component, show its install, and list them in Settings
580ed39 ci: check the new shared-core packages for Android
d69f106 docs: describe Phase 3 in the README, architecture and notices
a302b06 fix(ui): give the link field's buttons even room from its edge
23ace62 fix(ui): name the MP3 option by its local conversion
9549c0c fix(ui): stop the Search button looking stuck to the link field's edge
758cc52 fix(build): stamp Phase 3 builds as 0.3.0-phase3
43ccda7 docs: report Phase 3 with its screenshots and final verification
```

Revisi 1 (review Codex atas PR #5):

```text
aeb651d fix(components): validate the record, save removals first and bound metadata downloads
b3286f7 fix(ui): install a consented component once for the jobs waiting for it
```

Revisi 2 (re-review Codex dan tiga review subagen):

```text
82ce253 fix(components): hold a newer record of any shape and require every release file
cb93aae fix(settings): recognise a newer settings.json of any shape
0c779e6 fix(components): one definition of the approved release, and replace it safely
a90c1f8 fix(fsutil): match the schema key as encoding/json does and read it exactly
e764dc0 fix(ui): go back to the saved settings when a newer file refuses a change
cd4077d fix(components): never run a replacement that could not come back whole
04dc243 fix(fsutil): read the schema version exactly in linear time
dec0965 fix(ui): name the approved source for the same version from another
edd45a9 fix(components): trust only the placed folder, and checks of the record in use
```

Ditambah commit dokumen laporan dan tangkapan layar ini. Build dari commit
dokumen itu hanya berbeda pada `vcs.revision`, sehingga SHA-256-nya berbeda
dari artefak di atas; ukurannya sama. PR dibuka ke `main` dan tidak di-merge
sebelum keputusan pemilik.

## 14. Catatan proses

- Tidak ada perubahan pada `PRD.md`, Keepin Web, backend atau VPS.
- Repo tetap PRIVATE; tidak ada GitHub Release; tidak ada force push.
- Tidak ada executable, media uji, cookie, token atau data pribadi di
  commit. Daftar checksum resmi dan tanda tangan yt-dlp disimpan sebagai
  testdata publik. Gambar pratinjau pihak ketiga di tangkapan jendela nyata
  dipikselkan.
