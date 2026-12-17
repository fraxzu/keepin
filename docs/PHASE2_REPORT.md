# Laporan serah terima Phase 2 — Keepin Desktop (UI MyGo)

```text
Keepin Desktop · Phase 2 · Revisi 2 · 0.2.0-phase2 · 18 Desember 2026 · acuan PRD v1.3
Keputusan        Diajukan untuk review terarah GPT Codex; PR #4 belum di-merge (keputusan pemilik).
                 Phase 3 belum dimulai.
Repositori       github.com/fraxzu/keepin (PRIVATE; dahulu keepin-desktop), branch feature/phase2-mygo-ui, PR #4
Artefak          dist\Keepin.exe · 17.972.224 byte (17,97 MB) · build bersih commit f8ba4b2
                 SHA-256 c7465cc2c68afb7dfbf0fd164331a8aeabf063b3105d9fd101217f68a8b9e556
                 (Revisi 1, 2b247a6: 17.970.688 byte, SHA-256 8bce45d6…2a29, identik di mesin Codex)
Metrik           Target   Hasil                                                          Status
EXE              < 25 MB  17,97 MB                                                       Lulus
Startup          < 1 dtk  f8ba4b2: median 212 ms, P95 255 ms, maks 276 ms (beban 19%)    Lulus
                          2b247a6 sistem tenang: median 179 ms, P95 209 ms               Lulus di sistem tenang
                          2b247a6 sistem dibebani aplikasi lain: P95 1.096 / 1.275 ms     MELAMPAUI saat beban (§0.5)
RAM privat idle  < 70 MB  peluncuran berikutnya: f8ba4b2 46,84 / 46,99 MB; 2b247a6 46,9–47,3  Lulus
                          peluncuran PERTAMA build f8ba4b2 (jalur dist lama): 79,14 MB    MELAMPAUI (§R2.4)
                          peluncuran PERTAMA dari folder baru (2b247a6): 83,3–86,3 MB    MELAMPAUI (§0.4)
                          setelah satu unduhan (2b247a6): 66,4 MB
                          Keputusan pemilik: pengecualian pengembangan sementara; WPR di Phase 5
CPU idle         < 1%     0–0,016%                                                       Lulus
Installer        < 15 MB  —                                                              Belum terukur (Phase 5)
Belum diuji      Narrator didengar langsung, Windows 10, P2-02 dengan video YouTube nyata tanpa
                 suara, U23 di jendela nyata, cold start setelah reboot (§10)
```

## R2. Revisi 2 — tanggapan atas re-review Codex (P2-R1-01)

Re-review Codex atas `ad49e6c` menyatakan P2-01 dan P2-02 selesai, desain
satu Unduh diterima, U22 dan U23 lulus, serta build dan SHA-256 identik.
Revisi ini terbatas pada satu temuan tambahan; tidak ada desain ulang UI.

### R2.1 Reproduksi sebelum perbaikan

Tes dari paket bukti Codex disalin ke repo, lalu dijalankan pada `ad49e6c`
sebelum kode diubah (`go test -count=3`):

| Tes Codex | Sebelum perbaikan | Sesudah `f8ba4b2` |
| --- | --- | --- |
| `TestReviewCancelThenRetry/single-silent` | GAGAL 3/3: `failed` `no_format`, "confirm to save it without audio" | Lulus 3/3 |
| `TestReviewCancelThenRetry/bulk-silent` | GAGAL 3/3: sama | Lulus 3/3 |
| `TestReviewCancelThenRetry/bulk-above-cap` | GAGAL 3/3: `failed` `no_format`, "option has no streams" | Lulus 3/3 |
| `TestReviewSilentRetryUI` (Unduh → Batal → Antrean → Coba lagi) | GAGAL 3/3: `no_format`, 0 permintaan media | Lulus 3/3: persetujuan diminta lagi, lalu satu berkas |
| `TestReviewSilentEndToEnd` | Lulus | Lulus 3/3 |

Penyebab: `Retry` selalu menyetel `Waiting`. Pekerjaan yang dibatalkan
saat menunggu keputusan masih menyimpan metadata, sehingga penjadwal
langsung mengirimnya ke transfer tanpa pilihan format atau persetujuan.
Pengaman engine menolaknya, jadi tidak ada berkas tanpa audio yang
tersimpan, tetapi pengguna kehilangan keputusannya dan melihat galat.

### R2.2 Perbaikan (`f8ba4b2`)

- `Retry` dan `Confirm` memakai satu langkah, `resumeLocked`, yang
  mengembalikan pekerjaan ke keputusan yang masih diperlukan dengan urutan
  saat pertama ditanyakan: Duplikat, lalu pilihan format (`NeedsAction`,
  `no_format`, daftar format semula, tanpa membaca tautan lagi), lalu
  persetujuan tanpa audio (`Silent`). Tanpa keputusan tertunda, pekerjaan
  menunggu giliran seperti sebelumnya.
- Tidak ada persetujuan otomatis. Persetujuan yang sudah diberikan pengguna
  berlaku hanya untuk pekerjaan dan opsi itu (`quietOK`); bila transfernya
  gagal karena jaringan lalu dicoba lagi, persetujuan itu tidak ditanyakan
  dua kali. Opsi tanpa audio lain tetap ditanyakan. Pengaman engine
  (`AllowNoAudio`) tidak diubah.
- Duplikat yang dilewati: `Retry` memeriksa ulang duplikat dengan aturan
  saat antre (pilihan, folder dan video yang sama untuk satu tautan; tautan
  yang sama untuk tempel massal). Selama pekerjaan pertama belum selesai,
  pertanyaan "Unduh lagi / Lewati" muncul lagi tanpa pencarian atau
  transfer. Setelah pekerjaan pertama selesai, ia tidak lagi duplikat,
  sama seperti saat ditempel pertama kali. Pekerjaan yang dibatalkan lalu
  diantrekan ulang tidak berjalan dua kali karena `Retry` pekerjaan lama.
- Selama pertanyaan Duplikat terbuka, format tidak dapat dipilih, baik di
  pengelola (`Choose` menolak) maupun di antrean (pemilih kualitas baru
  tampil setelah "Unduh lagi"). `Confirm` lalu meminta format bila perlu,
  bukan langsung mengunduh.
- Retry jaringan biasa tetap bekerja: pekerjaan dengan format valid
  berjalan lagi dengan ID sama dan nomor percobaan bertambah
  (`TestCancelWaitingAndRunning`); pencarian yang gagal membaca tautan lagi
  dan keputusan berikutnya ditanyakan seperti percobaan pertama.

### R2.3 Uji regresi permanen

| Tes | Isi |
| --- | --- |
| `TestReviewCancelThenRetry`, `TestReviewSilentEndToEnd`, `TestReviewSilentRetryUI` | Tes Codex, dengan kepala berkas yang menyebut asalnya |
| `TestRetryAsksSilentConsentAgain` | Tunggal dan massal: Batal → Coba lagi meminta persetujuan lagi, nol transfer sebelum setuju, tepat satu transfer dengan `AllowNoAudio` sesudahnya |
| `TestRetryKeepsGivenConsent` | Persetujuan lalu gagal jaringan → Coba lagi berjalan tanpa bertanya ulang |
| `TestRetryAsksFormatAgain` | Di atas batas 480p: Batal → Coba lagi menawarkan 3 format yang sama tanpa pencarian ulang; pilihan diunduh sekali |
| `TestRetrySkippedDuplicate` | Duplikat yang dilewati bertanya lagi selama pekerjaan pertama berjalan; format tidak bisa dipilih; setelah pekerjaan pertama selesai berjalan normal |
| `TestRetryOfChoiceQueuedAgain` | Pilihan dibatalkan, diantrekan ulang, lalu `Retry` yang lama → Duplikat; Confirm menjalankannya |
| `TestConfirmThenFormat` | Duplikat yang juga perlu format: Choose ditolak, Confirm → pilihan format, nol transfer |
| `TestRetryAfterFailedLookup` | Pencarian gagal → Coba lagi membaca tautan lagi lalu meminta persetujuan |
| `TestDuplicateAsksBeforeFormat` (UI) | Antrean menyembunyikan "Pilih kualitas" selama "Unduh lagi / Lewati" tampil |

Uji mutasi (kode dikembalikan sesudahnya): `Retry` lama (selalu Waiting)
menggagalkan 7 tes; tanpa pemeriksaan duplikat 3 tes; `Confirm` lama 1
tes; tanpa penahanan tanpa-suara 3 tes (termasuk tes UI Codex); tanpa
pilihan format 2 tes; tanpa penolakan `Choose` saat Duplikat 1 tes; tanpa
syarat tampil di antrean 1 tes.

Seluruh pemeriksaan pada `f8ba4b2`: gofmt bersih, `go vet ./...` bersih,
`go test -count=1 ./...` lulus, 139 fungsi uji di `internal/...` (128 +
11 baru: `internal/jobs` 22, `internal/ui` 29), nol gagal. Android ARM64:
build, vet dan kompilasi tes core lulus. Uji di jendela nyata tidak
diulang untuk revisi ini: alur Batal → Coba lagi pada video tanpa suara
dan tempel massal di atas batas memerlukan sumber YouTube nyata tanpa
suara atau clipboard pengguna; alurnya dijalankan lewat MyGo Tester, jobs,
engine, transfer HTTP localhost, mux dan disk nyata (tes Codex). Render
hasilnya: `docs/phase2/tester/47-coba-lagi-tanpa-suara-terang.png`.

### R2.4 Benchmark build `f8ba4b2`

Build bersih (`vcs.modified=false`) dari `scripts/build.ps1`, dijalankan dari
`dist\Keepin.exe` (jalur yang sudah dipakai build sebelumnya), profil kosong
terpisah tiap putaran, tanpa build atau tes Go bersamaan. Aplikasi pengguna
lain tetap berjalan; beban CPU sistem dicatat.

| Seri | Hasil | Beban sistem |
| --- | --- | --- |
| Idle putaran 1 (peluncuran pertama build ini) | WS privat P95 **79,14 MB** (MELAMPAUI), WS total 129,29 MB, Private Bytes 117,43 MB, CPU 0,016% | 15% saat mulai |
| Idle putaran 2 | 46,84 MB, WS total 88,30 MB, CPU 0,014% | 37% |
| Idle putaran 3 | 46,99 MB, WS total 88,52 MB, CPU 0,003% | 43% |
| Startup sampai kolom tautan menerima teks (UIA), 20 hangat | median 212 ms, P95 255 ms, maks 276 ms; peluncuran pertama seri 256 ms | median 19%, maks 42% |

Koreksi atas §0.4: di sana saya menyimpulkan lonjakan terjadi per jalur
(bukan per isi berkas), karena build baru di jalur lama pada Revisi 1
tercatat 47,05 MB. Kali ini build baru di jalur lama yang sama justru
79,14 MB pada peluncuran pertama. Jadi pemicunya belum dapat dipastikan
per jalur saja. Ini sejalan dengan temuan Codex: selisihnya berada di
simbol statis Go `crypto/internal/fips140/drbg.memory` (33.554.432 byte
di `.data`), yang 33,55 MB privat-resident pada peluncuran pertama dan
0 MB pada peluncuran kedua dan ketiga (total 83,10 / 49,71 / 49,22 MB).
Pemicu dari sisi Windows belum terkonfirmasi, dan temuan itu tidak
membuktikan FIPS sedang digunakan.

Keputusan pemilik: opsi 2. Lonjakan ini diterima sementara sebagai
pengecualian pengembangan, target RAM privat idle tetap < 70 MB, dan
investigasinya dilakukan dengan WPR di Phase 5 bersama uji installer
(hasil folder baru dan lama dicatat terpisah). Saya tidak memangkas
working set dan tidak mengubah implementasi kriptografi Go. Tidak ada
investigasi RAM lanjutan di Phase 2.

### R2.5 Lain-lain

- Kebijakan `source_refused` tidak berubah (tanpa rotasi sesi otomatis).
  Revisi ini tidak menjalankan pencarian YouTube nyata, jadi statistik
  penolakan §0.6 tetap yang terakhir.
- Tidak ada perubahan pada `PRD.md`, Keepin Web, backend atau VPS.
- Seluruh temuan benchmark Revisi 1 di §0.4–§0.5 dipertahankan.

## 0. Revisi 1 — tanggapan atas review Codex (PR #4)

### 0.1 Integrasi sesuai keputusan pemilik

- PR #3 di-merge ke `main` sebagai `6f51443` (head `8244139` sama dengan
  yang ditinjau Codex, CI hijau).
- `main` digabung ke branch PR #4 (`d126361`). Satu konflik di
  `scripts/build.ps1`: dipertahankan versi PR #4, yang membangun
  `Keepin.exe` dan `keepin-engine.exe` dan sudah memuat pemeriksaan
  `vcs.revision`/`vcs.modified` dari PR #3 (isi PR #3 tercakup seluruhnya).
  Perubahan transfer dan laporan Phase 1 dari PR #3 masuk tanpa konflik.
  Seluruh tes lulus dan CI hijau pada hasil gabungan.
- `PRD.md` v1.3 buatan Codex di-commit apa adanya sebagai `f4bc26e`
  (SHA-256 berkas `8ece7d5e…4297`, sama dengan yang ditinjau Codex).
- `keepin-engine.exe` kini 8.925.696 byte karena perubahan transfer PR #3.

### 0.2 Reproduksi temuan sebelum perbaikan

Tiga tes dari paket bukti Codex disalin ke jalur yang sama dan dijalankan
sesuai README (`-count=3`):

| Tes | Sebelum perbaikan | Sesudah |
| --- | --- | --- |
| `TestAuditAudioTab` (P2-01) | GAGAL 3/3: tab Audio, pilihan `MP4 · 1080p`, Unduh mengantre `v1080-h264` | Lulus 3/3 |
| `TestAuditSilent` (P2-02) | GAGAL 3/3: tunggal dan massal berakhir `failed/no_format` | Lulus 3/3 |
| `TestCodexU23ThroughUI` | Lulus (4 subtes) | Lulus |

Ketiganya disimpan permanen sebagai `internal/ui/review_p2_tab_test.go`,
`internal/ui/review_p2_bulk_test.go` dan `internal/jobs/review_p2_silent_test.go`
(target klik tes tab disesuaikan dengan nama tombol akhir, sesuai README).

### 0.3 Perbaikan

**P2-01 (Tinggi) — `a82730c`.** Pilihan kini selalu milik tab yang tampak.
Pindah ke Audio memilih audio preferensi atau audio pertama yang tersedia;
kembali ke Video memulihkan pilihan video terakhir yang valid (atau
preferensi yang berlaku untuk video itu); tiap tab mengingat pilihannya;
dropdown dan tab saling mengikuti; tab tanpa format membuat Unduh nonaktif
dengan alasan ("Media ini tidak punya format audio yang bisa disimpan.").
Pindah tab tidak pernah memulai transfer.

**Revisi UI/UX pemilik — `a82730c`, `2b247a6`.** Mengacu Astryx
(`RadioList` untuk pilihan tunggal yang tampak semua, `Selector` untuk
dropdown) dan tetap MyGo native:

- Satu tombol **Unduh** utama di bagian pemilih kualitas, berdampingan dengan
  dropdown resolusi aktual dan detail pilihan aktif (dimensi, codec, FPS,
  ukuran). Bagian ini berada di bawah kolom tautan, di luar area gulir,
  sehingga tetap tampak saat daftar format digulir, juga di jendela sempit
  (temuan uji jendela nyata, `2b247a6`).
- Baris format menjadi satu grup radio (`RadioGroup`/`RadioBase`): satu
  hentian Tab, panah, Spasi atau klik memilih; teks **Pilih**/**Terpilih**
  (EN Choose/Selected); baris terpilih bertint halus dengan tepi 3:1.
  Memilih tidak mengunduh.
- Nama aksesibel: baris "MP4 · 1080p, 1920 × 1080, H.264 · 292 MB" (radio,
  checked), tombol "Unduh MP4 · 1080p, 1920 × 1080, H.264".

**P2-02 (Sedang) — `70ba060`, `a82730c`.** Video tanpa suara menunggu di
**Perlu tindakan** sebelum transfer apa pun: pada `AddChosen`, setelah
pencarian massal, dan saat dipilih untuk item yang meminta pilihan.
`AllowNoAudio(id)` adalah persetujuan untuk item dan format itu saja; hanya
pekerjaan tersebut yang menjalankan engine dengan `AllowNoAudio=true`.
Pengaman engine tetap. Di layar hasil tertulis "Sumber ini tanpa suara.
Setelah Unduh, setujui penyimpanan tanpa audio di antrean."; di antrean
tersedia **Simpan tanpa audio** dan **Batal**. Ringkasan antrean kini
menampilkan pekerjaan yang menunggu keputusan lebih dahulu (PRD 5.3).

**Uji regresi baru.**

| Tes | Isi |
| --- | --- |
| `TestTabsAndChoiceStayInStep` | Video→Audio dengan panah (audio terpilih, tanpa transfer), klik baris tidak mengunduh, Audio→Video memulihkan, tiap tab mengingat pilihan, entri audio di dropdown memindah tab, Unduh memakai pilihan tab aktif |
| `TestTabWithoutFormatTurnsDownloadOff` | Tab tanpa format: Unduh nonaktif dan alasan, ID dan EN |
| `TestSilentConsentThroughUI` | Manajer jobs nyata: peringatan sebelum Unduh, tanpa transfer sebelum persetujuan, setuju → satu run dengan `AllowNoAudio`, Batal → tanpa run |
| `TestSilentVideoWaitsForConsent`, `TestSilentChosenWaitsForConsent` | Massal: dua item hening menunggu, item bersuara jalan terus, hanya yang disetujui mendapat `AllowNoAudio`, Batal tanpa transfer; `AddChosen` dan `Choose` juga menunggu |
| Kontras | Teks, teks redup, tepi dan cincin fokus pada baris terpilih (≥ 4,5 / 3 : 1) |

Uji mutasi: mematikan `syncPick` membuat `TestTabsAndChoiceStayInStep` dan
`TestAuditAudioTab` gagal; mematikan penahanan hening membuat kedua tes
jobs gagal; melepas aksi "Simpan tanpa audio" membuat
`TestSilentConsentThroughUI` gagal.

**Jendela nyata (UIA, build `2b247a6`, 150%).** Shorts 1080p, preferensi
hingga 1080p, ID terang, ID gelap, EN, dan jendela sempit 600 × 520 DIP:

| Langkah | Dropdown · baris terpilih · tombol Unduh |
| --- | --- |
| Hasil (tab Video) | `MP4 · 1080p` · baris 1080p · "Unduh MP4 · 1080p, 1080 × 1920, H.264" |
| Pilih tab Audio | `Audio · M4A` · baris M4A · "Unduh Audio · M4A, AAC" |
| Pilih baris Opus | `Audio · Opus` · baris Opus · "Unduh Audio · Opus, Opus" |
| Kembali ke tab Video | `MP4 · 1080p` (dipulihkan) |
| Pilih baris 720p | `MP4 · 720p` · antrean tetap kosong (memilih tidak mengunduh) |
| Unduh di tab Audio (ID terang) | Berkas `.m4a` 525.496 byte |

Hasil sama di keempat varian. P2-02 belum diuji dengan video YouTube nyata
tanpa suara (tidak ada sumber nyata yang pasti); tercakup oleh uji dengan
manajer jobs nyata.

### 0.4 Investigasi lonjakan RAM pada proses pertama

Codex mencatat P95 82,83 MB pada putaran pertama. Hasil penyelidikan:

| Percobaan | WS-Private P95 |
| --- | --- |
| Salinan EXE di folder yang belum pernah dijalankan, peluncuran 1 / 2 / 3 | 84,0 / 47,8 / 47,2 MB |
| Sama, peluncuran pertama setelah menunggu 120 dtk sesudah salinan | 83,9–85,3 MB, bertahan ±210 dtk, lalu 78,4 MB |
| Ulangan lain, peluncuran pertama (build biasa) | 84,1 MB; 83,3 MB; 86,3 MB |
| Hard link ke `dist\Keepin.exe` (berkas yang sama, sudah sering dijalankan) di jalur baru | 85,4 MB, lalu 47,5 MB |
| Build baru di jalur lama `dist\Keepin.exe` (final, putaran 1) | 47,05 MB |
| Build non-PIE (`-buildmode=exe`, tanpa ASLR) di jalur baru | 83,3–83,8 MB, lalu 47,7 MB |

- Bukan heap Go: `GODEBUG=gctrace=1` menunjukkan heap hidup 2–4 MB (goal
  4 MB) pada peluncuran dingin maupun hangat.
- Bukan cache shader: cache Intel (`LocalLow\Intel\ShaderCache`) memang
  ditulis pada peluncuran pertama build baru, tetapi build baru di jalur
  lama tetap 47 MB.
- Bukan relokasi ASLR: build non-PIE sama.
- Atribusi halaman (VirtualQueryEx + QueryWorkingSetEx, hanya membaca):
  pada peluncuran dingin, halaman image `Keepin.exe` sendiri 49,5 MB
  resident, **32,5 MB di antaranya privat**; pada peluncuran hangat 8,9 MB
  resident, 0,5 MB privat. Heap privat lain sama (48,5 vs 49,1 MB).
- Kesimpulan: Windows menjadikan ±32 MB halaman image Keepin privat pada
  peluncuran **pertama dari sebuah jalur** (bukan per isi berkas). Mekanisme
  Windows yang tepat (mis. penanganan program pertama kali per jalur) belum
  teridentifikasi tanpa profiler (WPR/VMMap). Peluncuran berikutnya dari
  jalur yang sama, termasuk pembaruan di tempat, kembali ±47 MB.
- Dampak: peluncuran pertama setelah dipasang ke folder baru melampaui
  target 70 MB. Hasil ini tidak dihilangkan. Opsi untuk keputusan
  pemilik/Codex: (a) terima sebagai satu kali per lokasi pasang dan
  laporkan terpisah; (b) selidiki dengan WPR di Phase 5 bersama installer;
  (c) memangkas working set setelah startup hanya mengubah angka, tidak
  saya terapkan.

### 0.5 Benchmark final dan beban sistem

Build bersih `2b247a6`, tanpa proses build atau tes Go bersamaan. Aplikasi
lain milik pengguna tetap berjalan dan bebannya berubah (tidak saya tutup).
Semua seri dilaporkan, termasuk yang melampaui target:

| Seri | Beban CPU sistem | Startup median / P95 / maks |
| --- | --- | --- |
| Final A | tidak dicatat per peluncuran; ±34% beberapa menit sesudahnya | 782 / **1.096** / 1.213 ms (pertama 922 ms) |
| Ulangan B | median 22%, maks 64% | 545 / **1.275** / 1.400 ms (pertama 3.149 ms) |
| A/B bergantian `975d2a8` vs `2b247a6` | median 12% | 193 / 214 / 223 ms vs 183 / 200 / 266 ms |
| Final C (sistem tenang) | median 12%, maks 54% | **179 / 209 / 219 ms** (pertama 182 ms) |

Uji A/B bergantian menunjukkan tidak ada regresi startup dari revisi ini;
lonjakan mengikuti beban sistem. Codex mengukur 779–844 ms pada kondisi
beban serupa. Startup < 1 dtk lulus pada sistem tenang dan **melampaui pada
P95 saat sistem sibuk**.

Diam, seri C (4 putaran, 30 dtk menetap + 60 sampel): WS-Private P95 47,06 /
47,01 / 46,94 / 46,91 MB; WS total ±88,5 MB; private bytes ±117 MB; CPU 0 ms.
Seri A: 47,05 / 47,13 / 47,31 / 54,91 MB.

Satu unduhan (Shorts 1080p, 23.804.137 byte): 5,8 dtk pada ±4,1 MB/dtk,
WS-Private sebelum/puncak 66,2/66,3 MB, CPU 328 ms (0,71%), tidak ada sisa
berkas atau proses anak, diam sesudahnya 66,4 MB. Buka folder membuka
Explorer pada folder tujuan (5,6 dtk saat sistem sibuk).

### 0.6 Statistik penolakan YouTube (terpisah dari performa)

Kebijakan tetap: `source_refused` tanpa jalur cadangan dan tanpa rotasi
sesi; harness memulai proses baru setelah penolakan, aplikasi tidak.

| Kumpulan uji Revisi 1 | Pencarian video nyata | Ditolak |
| --- | --- | --- |
| P2-01 jendela nyata, build `a82730c` (4 varian) | 9 | 5 |
| P2-01 jendela nyata, build `2b247a6` (4 varian) | 9 | 5 |
| U22 jendela nyata, ID dan EN | 8 | 2 |
| Unduhan benchmark dan tangkapan layar | 4 | 0 |
| **Jumlah** | **30** | **12 (40%)** |

Satu putaran U22 dikeluarkan dari statistik karena kesalahan harness
(menunggu elemen `List` yang sudah menjadi grup radio). Penolakan terjadi
berkelompok (hingga 5 berturut-turut) lalu hilang.

## 1. Ringkasan

Phase 2 menambahkan `Keepin.exe`, aplikasi Windows yang digambar MyGo
v1.0.0-beta.13 di GPU (Direct3D 11) di atas engine Phase 1, tanpa WebView.
Alur utama memakai engine sungguhan: tempel satu tautan YouTube, lihat
thumbnail dan metadata, pilih kualitas video atau audio, simpan ke folder
pilihan, pantau progres, kecepatan dan sisa waktu di ringkasan antrean yang
selalu tampak, batalkan, coba lagi, lalu buka folder hasil di Explorer.

Bagian yang tidak bergantung pada MyGo masuk core bersama agar Android dapat
memakainya kembali: `internal/jobs` (antrean), `internal/settings`
(pengaturan atomik), `internal/i18n` (bahasa Indonesia dan Inggris) dan
`internal/link` (baris tempel massal). MyGo hanya dipakai `internal/ui` dan
host `cmd/keepin`. `internal/archtest` menjaga batas ini, dan CI tetap
mengompilasi core untuk Android ARM64.

Revisi UX pemilik (PRD v1.3, kualitas video dinamis) diterapkan sebelum
finalisasi (§1.1); benchmark final diulang pada commit sesudahnya.

Uji di jendela nyata (UI Automation, layar 150%) menemukan sepuluh masalah
yang tidak terlihat di renderer uji. Semuanya sudah diperbaiki dalam sembilan
commit, dengan uji regresi bila dapat diuji tanpa jendela (§8).

## 1.1 Revisi UX pemilik: kualitas video dinamis (PRD v1.3)

PRD v1.3 dari Codex dibaca dari working tree (berkas tidak saya ubah atau
commit). Perubahan yang diterapkan, commit `33bc90d` dan `975d2a8`:

| Permintaan | Penerapan |
| --- | --- |
| Hapus "MP4 · Tertinggi" dan "Highest" | Lencana dan label dihapus; `planner.Option.Highest` dihapus dari core; preferensi `Highest` menjadi `Auto` dengan nilai simpan tetap `best` (pengaturan lama tetap terbaca) |
| Sebelum metadata: MP4 · Otomatis / MP4 · Auto | Pilihan preferensi di layar Unduh dan Pengaturan, dengan penjelasan "Pilih resolusi MP4 terbesar yang tersedia untuk setiap video."; saat mencari, kerangka hasil menampilkan preferensi itu (nonaktif) |
| Setelah metadata: resolusi nyata | Dropdown **Kualitas** di hasil berisi format yang benar-benar bisa diunduh video itu, satu per kelas, terbesar dahulu: `MP4 · 2160p (4K)`, `MP4 · 1440p`, …, lalu `Audio · M4A`, `Audio · Opus`; tombol Unduh di sampingnya |
| Tanpa hardcode, tanpa upscale, tanpa duplikat | Daftar berasal dari `planner.Options` (aliran MP4 yang tersedia, satu opsi per kelas); dropdown dan baris memakai daftar yang sama |
| Detail format | Baris: kelas, dimensi asli, codec, FPS, ukuran (atau "Ukuran belum diketahui"), lencana Vertikal/Tanpa audio |
| Shorts: sisi pendek | 1080 × 1920 → `MP4 · 1080p` (sudah aturan core sejak Phase 1, kini teruji di UI) |
| Bulk: Otomatis per video, batas dipertahankan | `jobs` memakai `planner.Choose` per item; baris antrean menampilkan kualitas hasil tiap item ("Menunggu giliran · MP4 · 2160p (4K)"); preferensi tidak pernah diubah oleh pilihan di hasil |
| URL berubah | Mengubah teks tautan langsung mengosongkan hasil, resolusi dan thumbnail lama; jawaban lama diabaikan lewat nomor generasi |
| Native MyGo, Astryx, ID/EN, aksesibilitas | `ui.SelectNamed` (nilai stabil, nama sesuai bahasa; pola Selector Astryx), nama aksesibel tombol menyertakan format, resolusi, dimensi dan codec: "Unduh MP4 · 2160p (4K), 3840 × 2160, AV1" (nama sejak Revisi 1; sebelumnya "Unduh kualitas terpilih, …") |

Bila semua format melebihi batas (misalnya batas 480p untuk video 720p ke
atas), dropdown menampilkan **Pilih kualitas** dan tombol Unduh nonaktif
sampai pengguna memilih; tidak ada angka tebakan.

**Uji regresi (U22, U23).**

- `planner`: `TestDynamicClasses` (3840 × 2160 → kelas 2160/1080/720,
  Auto 2160, batas 1080 → 1080; 1280 × 720 → 720 untuk keduanya; Short →
  1080 dengan dimensi asli; sumber tanpa MP4 → tidak ada opsi video,
  `no_format`), `TestClassLabel`.
- `jobs`: `TestBulkResolvesEachVideo` (U23: Auto → 2160p dan 720p; batas
  1080p → 1080p dan 720p; tanpa MP4 → minta pilihan di antara format nyata).
- `ui`: `TestDynamicQualityU22` (urutan 4K → 720p → Short dengan Auto; hasil
  lama hilang saat tautan berubah; jawaban terlambat untuk tautan lama tidak
  menimpa; tidak ada Tertinggi; tidak ada entri ganda; preferensi tetap
  Otomatis), `TestDynamicQualityU22English` (nama aksesibel bahasa Inggris),
  `TestLimitAboveAllAsksToChoose`, `TestQueueShowsEachItemsQuality`.
- Uji mutasi: mematikan pembersihan saat tautan berubah atau pemeriksaan
  generasi membuat `TestDynamicQualityU22` gagal.

**Uji jendela nyata (UI Automation, build `975d2a8`, layar 150%, data
YouTube nyata, preferensi Otomatis).**

| Tautan | Saat mencari | Dropdown setelah metadata | Isi dropdown |
| --- | --- | --- | --- |
| Big Buck Bunny (4K) | MP4 · Otomatis (nonaktif) | **MP4 · 2160p (4K)** | 2160p (4K), 1440p, 1080p, 720p, 480p, 360p, 240p, 144p, Audio · M4A, Audio · Opus |
| "Me at the zoo" (sumber 240p) | MP4 · Otomatis (nonaktif) | **MP4 · 240p** (320 × 240, 15 fps) | 240p, 144p, Audio · M4A, Audio · Opus |
| Shorts 1080 × 1920 | MP4 · Otomatis (nonaktif) | **MP4 · 1080p** (1080 × 1920, Vertikal) | 1080p, 720p, 480p, 360p, 240p, 144p, Audio · M4A, Audio · Opus |

- Setiap kali tautan diganti, dropdown hasil lama sudah tidak ada sebelum
  pencarian baru. Teks "Tertinggi"/"Highest" tidak muncul di pohon UIA.
- Bahasa Inggris: `MP4 · Auto` dengan opsi `MP4 · up to 1080p`, …;
  tombol Unduh bernama "Download MP4 · 2160p (4K), 3840 × 2160, AV1" dan
  "Download MP4 · 1080p, 1080 × 1920, H.264" (diulang pada build `2b247a6`
  dengan hasil sama).
- Sumber 1280 × 720 dari PRD U22 diganti sumber nyata 240p di jendela
  nyata; kasus 720p diuji di `ui.Tester` dan `planner`.
- U23 di jendela nyata **tidak dijalankan**: kolom satu baris tidak menerima
  jeda baris lewat UIA, sehingga tempel massal butuh clipboard; clipboard
  pengguna saat uji berisi data selain teks, jadi skrip berhenti tanpa
  menyentuhnya. U23 tercakup oleh uji `jobs` (planner asli) dan `ui`
  (jalur tempel asli `OnPaste` di `ui.Tester`).
- Selama uji, sesi YouTube menolak 3 dari 4 pencarian berturut-turut dalam
  satu putaran bahasa Inggris (`source_refused`, ditampilkan benar); proses
  baru berhasil. Kebijakan tetap: tanpa rotasi visitor, tanpa jalur lain.

## 2. Cakupan terhadap permintaan pemilik

| Butir | Status | Bukti |
| --- | --- | --- |
| Unduh cepat satu tautan | Selesai | `TestSingleLinkFlow`, `TestSingleLinkByKeyboard`; jendela nyata: MP4 1080p 23.804.137 byte dan M4A 525.496 byte lewat UIA (§5.2) |
| Thumbnail dan metadata | Selesai | Thumbnail diperkecil ke 640 px (`DecodeBitmapScaled`), judul, platform, durasi, kanal; `window/02-hasil-terang.png` |
| Pilihan format dan kualitas | Selesai | Tab Video/Audio, baris per opsi dengan ukuran, lencana Tertinggi/Vertikal/Tanpa audio; opsi preferensi menjadi tombol utama |
| Lokasi simpan | Selesai | Dialog folder MyGo dan uji tulis sebelum dipakai; nama aman dan tanpa penimpaan dari engine |
| Ringkasan antrean tetap | Selesai | Panel bawah di layar Unduh, Riwayat dan Pengaturan; layar Antrean menampilkan daftar penuh |
| Progres, kecepatan, ETA | Selesai | EWMA kecepatan, ETA hanya bila total diketahui, bilah tak tentu bila total belum diketahui |
| Batal responsif | Selesai | `Cancel` per pekerjaan, `CancelGroup` untuk satu tempel massal, Esc membatalkan pencarian; uji `jobs` |
| Status kosong, memuat, galat, sukses, coba lagi | Selesai | Semua tampil di `docs/phase2/tester/` dan sebagian di `docs/phase2/window/` |
| Tema sistem, terang, gelap | Selesai | Termasuk bilah judul Windows (§8) |
| Indonesia dan Inggris | Selesai | `internal/i18n`, angka "8,2 MB"/"8.2 MB"; jendela nyata `21-…27-…-inggris.png` |
| Navigasi keyboard | Selesai | Ctrl+L, Ctrl+J, Ctrl+H, Ctrl+, dan Esc; urutan Tab teruji; alur satu tautan hanya dengan keyboard teruji |
| Skala DPI | Selesai | Semua tangkapan jendela nyata pada 150% (144 DPI); tata letak sempit di bawah 820 dan 640 DIP |
| Aksesibilitas, Narrator, UIA | Sebagian | UIA diuji nyata (§5). Narrator belum didengar langsung (§10) |
| Tata letak responsif | Selesai | Lebar ≥ 820: navigasi samping; lebih sempit: tab atas; < 640: tombol aksi ke baris kedua; minimum jendela 560 × 420 |
| Tempel banyak tautan | Selesai sesuai PRD | Baris diberi nomor, YouTube masuk antrean, platform lain menunggu yt-dlp (Phase 3), duplikat minta konfirmasi |
| Fungsi Phase 4 | Ditandai | Penyimpanan antrean, riwayat, jeda dan notifikasi diberi catatan di layar terkait |

## 3. Arsitektur dan batas MyGo

```text
cmd/keepin          host Windows: jendela, ikon, satu instans, dialog folder,
                    konfirmasi tutup, tampilan bilah judul
internal/ui         layar MyGo, tema, Figtree, ikon (satu-satunya pemakai MyGo)
internal/jobs       antrean: maks 4 aktif, 2 pencarian, cuplikan 250 ms        (core)
internal/settings   JSON berversi, tulis atomik, file rusak → bawaan + pesan    (core)
internal/i18n       teks dan format angka ID/EN                                (core)
internal/link       pemisahan baris tempel massal                              (core)
internal/hostfs     folder data, Replace, Buka folder di Explorer               (adapter)
```

- `internal/ui` menerima engine, manajer antrean, penyimpan pengaturan dan
  fungsi host melalui `ui.Deps`, sehingga diuji dengan tiruan di `ui.Tester`
  tanpa jendela.
- Pemeriksaan Android ARM64 di CI: `go build` dan `go vet` untuk semua paket
  `internal/...` kecuali `internal/ui` (MyGo butuh cgo di Android lewat
  purego), plus tautan biner uji paket core.
- Kebijakan `source_refused` dan penolakan akses tidak diubah. Engine dan
  arsitektur transfer tidak diubah di Phase 2.

## 4. Penerapan Astryx (PRD 5.9)

Lingkungan desain terpisah di luar repo memakai `@astryxdesign/cli@0.7.27`
dan Core 0.7.27 beserta skill resmi `astryx-project`. Rujukan komponen
diambil dengan `npx astryx component <Nama>`. Implementasinya ditulis ulang
secara native di MyGo; tidak ada kode React atau CSS Astryx di aplikasi.

| Pola Astryx | Penerapan di Keepin |
| --- | --- |
| AppShell + SideNav (`shell-side-nav`) | Navigasi samping 184 DIP, item terpilih `AccessSelected`; menjadi tab atas di jendela sempit |
| InputGroup | Kolom tautan dengan lencana platform, Hapus, Tempel, Cari dalam satu pil; dikelompokkan dan diberi nama |
| TabList | Video/Audio, panah kiri/kanan, teks 4,5:1 |
| List (baris, bukan kartu) | Opsi format dan antrean berupa baris dengan garis rambut |
| ProgressBar | Tak tentu bila total belum diketahui; nilai bila total ada |
| Banner | Galat pencarian, gagal simpan, pengaturan tidak terbaca (peran alert) |
| Badge | Hanya status/kategori, warna pastel; status berulang memakai StatusDot + teks |
| SegmentedControl | Filter antrean, pekerjaan aktif, tema, bahasa: lintasan berwarna, pil terpilih bertepi 3:1 dan label tebal |
| Spasi 4 DIP | Semua jarak kelipatan 4 |

Identitas Keepin dipertahankan: Figtree (Regular, Medium, SemiBold),
monokrom hangat, kontrol pil, garis rambut, lencana pastel, terang dan gelap.
Animasi memakai bawaan MyGo; token gerak Astryx belum diterapkan terpisah.

## 5. Aksesibilitas

### 5.1 Pohon UI Automation di jendela nyata

Diperiksa dengan `System.Windows.Automation` (pohon yang dibaca Narrator) pada
`Keepin.exe` build bersih, profil terpisah, layar 150%.

- Saat dibuka, fokus keyboard ada di `Edit 'Tempel tautan'` [Invoke, Value,
  Text] setelah 226–744 ms.
- `Group 'Navigasi utama'` berisi `Button 'Unduh' | 'Antrean' | 'Riwayat' |
  'Pengaturan'` [Invoke]; wilayah utama bernama sesuai layar
  (`Group 'Unduh'`, dst.).
- `ComboBox 'Kualitas antrean'` [Value, ExpandCollapse].
- Hasil (Revisi 1): `Group 'Kualitas'` berisi `ComboBox 'Kualitas untuk
  video ini'` [Value, ExpandCollapse] bernilai misalnya `MP4 · 1080p` dan
  satu `Button 'Unduh MP4 · 1080p, 1080 × 1920, H.264'` [Invoke];
  `Image 'Gambar pratinjau'`; `Tab 'Jenis unduhan'` dengan `TabItem 'Video'
  | 'Audio'` [SelectionItem]; grup radio `Format Video` berisi
  `RadioButton 'MP4 · 1080p, 1080 × 1920, H.264 · 23,8 MB'`
  [SelectionItem, terpilih/tidak].
- `Button 'Cari'` tidak aktif saat kolom kosong (pola Invoke hilang, benar).
- Selesai: `Group '<nama berkas>'` dengan teks `Selesai` dan
  `Button 'Buka folder <nama berkas>'`.
- Pengumuman perubahan tahap tampil sebagai teks wilayah langsung, misalnya
  `Selesai: <judul>`; byte tidak diumumkan (`TestAnnouncesStageChangesNotBytes`).
- Galat: banner peran alert dengan pesan dan kode, tombol `Coba lagi`.
- `WindowPattern.Close` saat pekerjaan berjalan menahan penutupan dan membuka
  dialog konfirmasi; fokus awal pada pilihan aman "Tetap di sini"
  (`TestCloseWhileRunningAsks`).

### 5.2 Alur nyata lewat UIA

| Alur | Hasil |
| --- | --- |
| Tempel → Cari → tab Audio → `Unduh AAC .m4a` | Selesai ±4 dtk; `Blending on-the-go #b3d #ipad.m4a` 525.496 byte |
| Tempel → Cari → Unduh 1080p | Selesai; MP4 23.804.137 byte (build akhir: 7 dtk pada ±4,3 MB/dtk dan 22 dtk pada ±1,1 MB/dtk; build lebih awal: 34 dtk dan 476 dtk) |
| Tempel → Cari dengan preferensi Otomatis | Lihat §1.1 (U22) |
| ID tidak ada (`watch?v=aaaaaaaaaaa`) | Banner `Video tidak tersedia atau sudah dihapus.` · `Kode: unavailable` |
| Sesi YouTube menolak (terjadi sendiri saat uji) | Banner `Sumber menolak mengirim media ini ke Keepin. Berkas belum disimpan.` · `Kode: source_refused` · `Coba lagi`; tidak ada jalur cadangan, sesuai kebijakan |
| Navigasi ke Antrean dan Pengaturan | Berhasil; filter dan kontrol pengaturan terbaca |
| Tutup jendela | Keluar dengan kode 0; dengan pekerjaan aktif ditahan dialog |

### 5.3 Keyboard (uji otomatis)

- Urutan Tab layar awal: kolom tautan → Tempel → Ubah folder → Kualitas
  antrean → Lihat antrean → Unduh → Antrean → Riwayat → Pengaturan → kembali ke
  kolom tautan; Shift+Tab mundur; tanpa jebakan fokus.
- Ctrl+V di kolom tautan langsung mencari; Tab sampai ke tombol Unduh di
  samping dropdown kualitas; Enter mengunduh (`TestSingleLinkByKeyboard`).
- Ctrl+L kembali ke kolom tautan dari layar lain; Ctrl+J, Ctrl+H, Ctrl+,
  berpindah layar; Esc membatalkan pencarian dan jawaban terlambat diabaikan.
- Indikator fokus 2 DIP; petunjuk pintasan tampil saat fokus keyboard di
  samping navigasi.

### 5.4 Kontras (WCAG 2.2, `TestContrast`)

Teks ≥ 4,5:1, tepi kontrol dan indikator status ≥ 3:1, terang/gelap:

| Pasangan | Terang | Gelap |
| --- | --- | --- |
| Teks pada latar | 18,79 | 15,36 |
| Teks redup pada latar / navigasi / hover | 6,83 / 6,16 / 5,95 | 7,41 / 6,94 / 5,80 |
| Teks tombol utama | 18,79 | 14,67 |
| Sukses / peringatan / galat / info pada pastelnya | 5,67 / 5,61 / 5,38 / 8,72 | 8,64 / 8,94 / 7,25 / 8,52 |
| Tepi kontrol pada latar / permukaan / navigasi | 3,65 / 3,65 / 3,29 | 4,05 / 3,47 / 3,79 |
| Cincin fokus pada latar | 18,79 | 14,64 |
| Isi progres pada lintasan | 14,82 | 9,23 |
| Label segmen pada lintasannya | 16,08 | 12,03 |
| Tepi segmen terpilih pada lintasan | 3,12 | 3,17 |

## 6. Tangkapan layar

Tangkapan **jendela nyata** diambil dengan `PrintWindow` pada jendela Keepin
saja (tanpa desktop), dipotong ke bingkai tampak, layar 150%. Folder simpan
dipetakan sementara ke drive `K:` agar jalur pribadi tidak tampil. Thumbnail
video pihak ketiga dipikselkan sebelum masuk repo.

`docs/phase2/window/` (build `2b247a6`, kecuali `14`):

| Berkas | Keadaan |
| --- | --- |
| `01-awal-terang`, `11-awal-gelap`, `21-awal-inggris` | Kosong (awal) |
| `02-hasil-terang`, `12-hasil-gelap`, `22-hasil-inggris` | Hasil: bagian kualitas dengan satu Unduh, baris Pilih/Terpilih |
| `05-galat-terang`, `15-galat-gelap`, `25-galat-inggris` | Galat (`unavailable`) dan Coba lagi |
| `14-source-refused-gelap` | Penolakan sesi YouTube nyata (`source_refused`, build sebelumnya, tampilan banner tidak berubah) |
| `06-antrean-terang` | Antrean dengan kualitas tiap item |
| `07-pengaturan-terang`, `17-pengaturan-gelap`, `27-pengaturan-inggris` | Pengaturan |
| `31…38-u22-*`, `41…43-u22-*-inggris` | U22: Otomatis sebelum metadata, dropdown preferensi, hasil dan dropdown 4K, 240p, Shorts |
| `51…55-p21-*` | P2-01: Video, tab Audio, pilih 720p, dropdown terbuka, selesai audio |
| `61…64-*-gelap`, `71…74-*-inggris`, `81…84-*-sempit` | P2-01 dalam tema gelap, bahasa Inggris dan jendela sempit |

Tangkapan dropdown memakai komposit jendela milik proses Keepin saja
(jendela utama dan pop-up, masing-masing `PrintWindow`). Thumbnail video
dipikselkan otomatis (kotak 360 × 202 px dicari pada tiap tangkapan) dan
diperiksa visual.

`docs/phase2/tester/` berisi render `ui.Tester` (960 × 680 atau 600 × 520,
skala 1) dengan data tiruan, untuk keadaan yang sulit ditangkap di jaringan
nyata: memuat, tempel massal dengan baris bermasalah, antrean campuran
(mengunduh, menunggu yt-dlp, gagal `source_refused`, selesai, total tak
diketahui), tata letak sempit, dialog tutup, terang dan gelap, dan
persetujuan video tanpa suara (`46-tanpa-suara-terang`), dan sejak
Revisi 2 persetujuan yang diminta lagi setelah Batal lalu Coba lagi
(`47-coba-lagi-tanpa-suara-terang`, dari `TestReviewSilentRetryUI`).

## 7. Benchmark

Angka final Revisi 1 ada di §0.4–§0.5. Bagian ini menyimpan pengukuran
sebelum Revisi 1 sebagai riwayat.

Mesin: Windows 11 Pro 10.0.26300, Intel Core i3-1215U (6 inti, 8 utas),
RAM 19,7 GB, Intel UHD Graphics + NVIDIA GeForce MX550, skema daya Balanced,
listrik AC, layar 1920 × 1080 pada 150%. Go 1.27.4, MyGo v1.0.0-beta.13,
`-trimpath -ldflags "-s -w -H windowsgui"`, `CGO_ENABLED=0`. Profil
pengaturan terpisah lewat `KEEPIN_DATA_DIR`. Skrip ukur ada di luar repo.

### 7.1 Ukuran

| Artefak | Byte | Catatan |
| --- | --- | --- |
| `Keepin.exe` (Revisi 1, `2b247a6`) | 17.970.688 | Engine + MyGo + Figtree tiga ketebalan |
| `Keepin.exe` (sebelum Revisi 1, `975d2a8`) | 17.926.656 | Acuan Codex 16.483.328 byte sebelum layar dan font |
| `keepin-engine.exe` (Revisi 1) | 8.925.696 | Bertambah karena perubahan transfer PR #3 |

### 7.2 Startup interaktif

Dari `Start-Process` sampai UIA melaporkan `Edit 'Tempel tautan'` milik
proses itu berfokus dan `SetValue`/baca ulang berhasil. Satu putaran awal
(cache berkas sudah hangat dari build, jadi bukan cold start) dan 20
putaran hangat.

Build final `975d2a8`:

| Putaran | Median | P95 | Maks |
| --- | --- | --- | --- |
| Pertama (`Start-Process` → kolom siap) | 315 ms | — | — |
| 20 hangat: sampai kolom tautan berfokus | 169 ms | 248 ms | — |
| 20 hangat: sampai teks diterima dan dibaca ulang | **198 ms** | **277 ms** | 287 ms |

Ukuran sebelumnya pada mesin yang sama, untuk melihat sebarannya (beban
mesin berubah antarputaran): `7c2b8c3` median 339 / P95 491 ms; `3db3444`
515 / 575 ms; `87c91d2` 375 / 460 ms. Semua < 1 dtk.

### 7.3 Diam (PRD 12.2 butir 4)

Jendela terbuka dan tampak, 30 dtk menetap, lalu 60 sampel per detik; 3
putaran. Tidak ada proses anak.

| Putaran (build `975d2a8`) | WS-Private P95 | Working set total P95 | Private bytes P95 | CPU dalam 60 dtk |
| --- | --- | --- | --- | --- |
| 1 | 49,3 MB | 92,9 MB | 123,5 MB | 140,6 ms (0,023%) |
| 2 | 49,5 MB | 93,2 MB | 123,0 MB | 140,6 ms (0,024%) |
| 3 | 49,0 MB | 92,2 MB | 122,8 MB | 0 ms (0%) |

Private bytes memuat komit driver GPU (D3D11); target PRD memakai
WS-Private. Resolusi `TotalProcessorTime` ±15,6 ms, sehingga 0 ms berarti
kurang dari satu tick. Build sebelumnya: `3db3444` 49,2–49,7 MB,
`87c91d2` 50,0–59,9 MB.

### 7.4 Satu unduhan (PRD 12.2 butir 5)

UIA hanya memulai unduhan; selama unduhan skrip hanya membaca penghitung
(tanpa menelusuri pohon UIA). Selesai = berkas akhir muncul. Build
`975d2a8`, Shorts 1080p (`MP4 · 1080p`, 1080 × 1920, H.264 + AAC).

| Ukuran | Hasil |
| --- | --- |
| Waktu unduh | 22,2 dtk, rata-rata 1.073 KB/dtk (jaringan pengguna) |
| Berkas | 23.804.137 byte, MP4 progresif |
| WS-Private sebelum / puncak / P95 | 66,6 / 66,6 / 63,1 MB (pratinjau thumbnail sudah dimuat) |
| CPU proses selama unduh | 500 ms (0,28% dari 8 CPU logis) |
| Ruang di folder tujuan, puncak | 23.804.137 byte (folder kerja tersembunyi ikut dihitung) |
| Sisa di folder selain hasil | tidak ada |
| Proses anak | tidak ada |
| Diam 30 + 60 dtk setelahnya | WS-Private P95 64,7 MB, CPU 0 ms |

Pencarian pertama ditolak sesi YouTube (`source_refused`); proses baru
berhasil. Pengulangan sebelumnya (`3db3444`, sampel dengan penelusuran
pohon UIA): puncak 75,1 MB pada unduhan 34 dtk, 113,0 MB pada unduhan
476 dtk di jaringan ±100 KB/dtk.

## 8. Temuan uji jendela nyata dan perbaikannya

| Commit | Temuan | Perbaikan dan uji |
| --- | --- | --- |
| `215a5e8` | `settings.json` ber-BOM (Notepad, PowerShell) dianggap rusak | BOM UTF-8 diterima; `TestByteOrderMark` |
| `0052e2e` | Pengaturan tak terbaca tampil sebagai "Perubahan belum tersimpan"; spinner tanpa nama | Pesan sendiri "Pengaturan tidak terbaca…"; spinner berlabel; `TestLoadErrorMessage`, `TestAccessibilityTree` |
| `a540284` | Wilayah utama tanpa nama di UIA | Diberi nama layar aktif |
| `7c2b8c3` | "Buka folder" menyebut judul sumber (spasi ganda), bukan nama berkas | Nama berkas di disk; `TestJobNameUsesSavedFile` |
| `b2e61f2` | Petunjuk Ctrl+J menutupi item navigasi di atasnya | Petunjuk di samping bilah navigasi |
| `cc144eb` | Bilah judul Windows tetap terang pada tema gelap | Host menyetel tampilan aplikasi sebelum frame pertama dan setiap perubahan; `TestAppearanceFollowsTheme` |
| `3db3444` | Segmen terpilih nyaris tak terlihat (putih di atas putih) | Pola SegmentedControl Astryx; pasangan kontras baru |
| `3a5dc7d` | Tombol format tetap "Masuk antrean" setelah selesai | Label mengikuti pekerjaan yang belum selesai; uji gagal pada kode lama |
| `87c91d2` | Banner galat (peran alert) tanpa nama di UIA saat `source_refused` | Alert dinamai pesannya; `TestLookupError` gagal pada kode lama |
| `2b247a6` | Jendela sempit: memilih baris bawah menggulir dropdown dan Unduh keluar layar | Bagian kualitas dipindah ke luar area gulir |
| `a82730c` | Item yang menunggu keputusan tidak tampil di ringkasan antrean | Ringkasan menampilkan item Perlu tindakan lebih dahulu; `TestSilentConsentThroughUI` |

## 9. Uji otomatis

- `go vet ./...`, gofmt bersih, `go test -count=1 ./...` lulus.
  Di `internal/...`: 128 fungsi uji lulus, 1 dilewati (render gelap hanya
  dengan `KEEPIN_SHOTS`). Tes Codex `TestAudit*` lulus 3/3.
- `internal/ui`: 22 uji termasuk alur satu tautan (klik dan keyboard), Esc,
  galat, tempel massal, antrean dan ringkasan, pengumuman, pengaturan dan
  bahasa, tata letak sempit, dialog tutup, pohon aksesibilitas, kontras,
  Tab, tampilan bilah judul, dan U22 (ID/EN), batas di atas semua format,
  kualitas per item antrean.
- Revisi 2 (`f8ba4b2`): 139 fungsi uji lulus di `internal/...`;
  `internal/ui` 29 dan `internal/jobs` 22, termasuk tes Codex P2-R1-01 dan
  regresi Retry (§R2.3).
- Revisi 1: `internal/ui` 27 fungsi uji (termasuk P2-01, P2-02 dan tes review
  Codex), `internal/jobs` 14 (termasuk U23 dan P2-02), `internal/planner` 8,
  `internal/settings` 7, `internal/link` 7, `internal/i18n` 2.
- Android ARM64: build dan vet core lulus; `internal/ui` dikecualikan (cgo).

## 10. Belum diuji atau belum terukur

| Butir | Alasan | Usulan |
| --- | --- | --- |
| Narrator didengar langsung | Tidak ada verifikasi audio di lingkungan ini; yang diuji ialah pohon UIA yang dibaca Narrator | Uji manual pemilik atau Codex: alur tempel sampai Buka folder dengan Narrator |
| Windows 10 x64 | Tidak tersedia | Uji terpisah sebelum menyatakan dukungan (PRD bagian 16) |
| Keyboard fisik di jendela nyata | Saya tidak mengirim ketukan ke sesi pengguna; keyboard diuji di `ui.Tester` dan kontrol diuji lewat UIA | Uji manual singkat |
| Buka folder memilih berkas di Explorer | Jendela Explorer folder tujuan terbuka 1,65 dtk setelah tombol (UIA); berkas yang terpilih tidak dapat dibaca lewat UIA | Periksa visual manual |
| Installer < 15 MB | Phase 5 | — |
| Cold start setelah reboot | Tidak dilakukan reboot | Ukur di mesin acuan Codex |
| P2-02 dengan video YouTube nyata tanpa suara | Tidak ada sumber nyata yang pasti | Uji dengan tautan pilihan pemilik/Codex |
| Mekanisme Windows di balik RAM peluncuran pertama | Butuh WPR; lokasi selisih ditemukan Codex di `drbg.memory` | Keputusan pemilik: WPR di Phase 5 bersama installer (§R2.4) |
| Batal → Coba lagi di jendela nyata | Butuh video YouTube nyata tanpa suara atau clipboard pengguna | Diuji lewat MyGo Tester dan engine nyata (§R2.3) |

Catatan Phase 1 (diterima bersyarat) yang masih terbuka dan tidak disentuh
Phase 2: uji galeri Android, pemutaran AV1/WebM, sinkron A/V perseptual.

## 11. Keterbatasan yang diketahui

- Teks bawaan kontrol MyGo (menu konteks kolom teks, misalnya Cut/Copy/Paste)
  tetap berbahasa Inggris; MyGo hanya memiliki lokal ja dan zh.
- Antrean dan riwayat belum disimpan saat aplikasi ditutup (Phase 4). Layar
  Riwayat berupa keadaan kosong dengan catatan Phase 4.
- Jeda belum ada; tombolnya disembunyikan sampai Phase 4.
- TikTok, Instagram, Facebook dan X dikenali dan masuk antrean sebagai
  "Menunggu yt-dlp" (Phase 3).
- Belum ada notifikasi Windows dan ikon baki (di luar cakupan Phase 2).
- Jaringan saat uji berubah-ubah (±100 KB/dtk sampai ±4,3 MB/dtk); angka
  waktu unduh tidak mewakili kecepatan engine.
- Peluncuran pertama dari folder baru: WS-Private ±84 MB (> 70 MB), lalu
  ±47 MB (§0.4); peluncuran pertama build baru di jalur lama juga bisa
  79 MB (§R2.4). Diterima sementara sebagai pengecualian pengembangan. Startup P95 > 1 dtk saat sistem sibuk (§0.5).
- Sesi YouTube sering menolak selama uji (`source_refused`, sesuai catatan
  Phase 1); "Coba lagi" di proses yang sama tetap ditolak karena visitor
  tidak dirotasi (kebijakan). Keputusan tingkat keberhasilan ada pada
  pemilik/Codex untuk Phase 3.
- Bagian kualitas di luar area gulir mengambil tinggi di jendela sempit
  (600 × 520 DIP): daftar format tetap dapat digulir.
- Ukuran sampel RAM saat unduh dipengaruhi pembacaan UIA bila skrip menelusuri
  pohon; angka §7.4 diambil tanpa penelusuran.

## 12. Perbedaan terhadap PRD v1.3

- Tidak ada perubahan perilaku inti. Kebijakan `source_refused` tetap.
- Startup diukur sampai kolom tautan menerima teks lewat UIA, bukan sampai
  frame pertama; ini definisi "interaktif" yang lebih ketat.
- Token gerak Astryx belum diterapkan terpisah (memakai animasi MyGo).
- U22 di jendela nyata memakai sumber 240p nyata sebagai pengganti sumber
  1280 × 720; U23 di jendela nyata belum dijalankan (alasan di §1.1).
- `PRD.md` v1.3 buatan Codex di-commit apa adanya di `f4bc26e` (Revisi 1,
  atas izin pemilik); isinya tidak saya ubah. Menurut re-review Codex,
  bagian 4.1 dan 5.3 masih memakai redaksi lama per baris format; Codex
  akan menyelaraskannya dengan satu Unduh, Pilih/Terpilih, sinkron tab dan
  persetujuan tanpa suara pada revisi PRD berikutnya.

## 13. Commit dan PR

Branch `feature/phase2-mygo-ui` dari `main` `62c6ebf`:

```text
acde7ac feat(link): split pasted text into numbered lines for bulk pastes
4ff8bca feat(i18n): add the Indonesian and English interface catalog
d11a6df feat(settings): add an atomic settings store
b7f6912 feat(jobs): add the download job manager
0aa0afc feat(hostfs): add the data folder and selecting results in Explorer
18e49c2 feat(ui): add Keepin's MyGo theme, Figtree and icons
282510e feat(ui): add the interface model
e461f69 feat(ui): add the shell and the download, queue, history and settings screens
f5dc4e5 test(ui): drive the views without a window
44f9444 feat(app): add the Keepin desktop host
e43bc1a ci: build Keepin.exe and keep the Android check to the shared core
df08c03 build: build Keepin.exe and give tests their own profile
215a5e8 fix(settings): accept a UTF-8 byte order mark
0052e2e fix(ui): own message for unreadable settings, labelled spinners
a540284 fix(ui): name the main region after the current screen
7c2b8c3 fix(ui): name a saved job by its file on disk
b2e61f2 fix(ui): show side-bar tooltips beside the bar
cc144eb fix(ui): give the title bar the theme setting
3db3444 fix(ui): make the chosen segment stand out
3a5dc7d fix(ui): offer the download again once its job ends
7fac359 test(ui): cover Tab traversal, Shift+Tab and Ctrl+L
4d8338e test(ui): complete the single-link flow by keyboard alone
819eb83 test(ui): check the close dialog focuses the safe choice
87c91d2 fix(ui): name alert banners by their message
33bc90d feat(ui): show each video's real MP4 resolutions (PRD v1.3)
975d2a8 test(jobs): resolve each bulk item on its own (PRD U23)
```

PR: https://github.com/fraxzu/keepin/pull/4 (commit dokumen
`eb74a4a`, `c5cbc6a`, `91b9ec1`, `5d66eaf` menyusul daftar di atas).

Revisi 1 (termasuk isi PR #3 yang masuk lewat penggabungan `main`):

```text
c067299 test(transfer): reproduce range answers that do not end cleanly
808d0c7 fix(transfer): require range answers to end cleanly and roll back otherwise
0bf669c docs: state the scope of the Phase 1 reliability figures
8244139 build: print the embedded commit and warn about modified-tree builds
6f51443 fix: merge Phase 1 review R2 follow-ups (#3)
f4bc26e docs(prd): update the PRD to v1.3
d126361 chore: merge main (Phase 1 follow-ups, #3) into Phase 2
70ba060 fix(jobs): ask before saving a video without sound (review P2-02)
a82730c fix(ui): one Download for the chosen format, in step with the tab (review P2-01, P2-02)
2b247a6 fix(ui): keep the quality and Download in view while formats scroll
ad49e6c docs: update the Phase 2 report and screenshots for Revision 1
```

Revisi 2:

```text
f8ba4b2 fix(jobs): ask a pending decision again on Retry (review P2-R1-01)
```

Konflik `scripts/build.ps1` dengan PR #3 sudah diselesaikan di
`d126361` (§0.1).

## 14. Catatan proses

- Tidak ada perubahan pada `PRD.md`, Keepin Web, backend atau VPS.
- Repo tetap PRIVATE; tidak ada GitHub Release; tidak ada force push.
- Tidak ada executable, media unduhan, token atau data pribadi di commit.
  Tangkapan layar hanya jendela Keepin; data contoh di render uji adalah
  tiruan.
- Phase 3 belum dimulai; menunggu review Codex.
