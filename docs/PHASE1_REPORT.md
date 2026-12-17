# Laporan serah terima Phase 1 — Keepin Desktop (Revisi 1)

```text
Keepin Desktop · Phase 1 · Revisi 1 (0.1.0-phase1) · 17 Desember 2026 · acuan PRD v1.2
Keputusan        Diajukan untuk independent re-review GPT Codex (keputusan lulus ada pada pemilik)
Cakupan          Perbaikan 4 temuan review Phase 1 + source_refused dan penyelarasan PRD 6.1,
                 uji regresi Codex terintegrasi, uji ulang nyata, benchmark ulang, Android ARM64
Artefak          dist\keepin-engine.exe · 8.917.504 byte
                 SHA-256 598ade73350802012b6c6e6ea7598e5f255b1cb02ec0463810a2ace1714605d7
Artefak lama     98ae6cea…2b02 (8.908.800 byte, serah terima awal) — digantikan
Metrik           Target (v1.2)  Opus (engine CLI tanpa UI)                    Status
EXE              < 25 MB        keepin-engine.exe 8,92 MB (bukan Keepin.exe)  Belum terukur untuk Keepin.exe (UI Phase 2)
RAM privat idle  < 70 MB        1,58–1,63 MB (P95 WS-Private)                 Belum terukur untuk aplikasi UI
Startup          < 1 dtk        engine siap: median 35,6–47,4 ms              Belum terukur untuk startup UI
CPU idle         < 1%           ≤ 0,0028% (≤ 15,6 ms CPU per ~71 dtk)          Belum terukur untuk aplikasi UI
Installer        < 15 MB        —                                             Belum terukur (Phase 5)
Belum diuji      Galeri Android, sinkron bibir perseptual, Narrator, pemutaran AV1/WebM (§12)
Tindak lanjut    Re-review Codex; tambahan kode source_refused ke tabel PRD 11 (wewenang Codex)
```

Semua angka diukur di mesin acuan, kecuali yang diberi label **estimasi**.

**Mesin acuan.** Intel Core i3-1215U (6 inti / 8 logis), RAM 19,7 GB, Windows 11 Pro build 26300, GPU Intel UHD (31.0.101.4032) + NVIDIA GeForce MX550 (32.0.16.1692), power plan Balanced, layar 1280×720 logis pada skala 150%. Go 1.27.4 windows/amd64, build `CGO_ENABLED=0 -trimpath -ldflags "-s -w"`.

---

## 0. Tanggapan atas review independen GPT Codex

Paket bukti Codex (`keepin-review-phase1.zip`) dibaca dan diekstrak di luar proyek. Keempat uji reproduksinya **gagal pada artefak lama** (sesuai `review.log`), dan setelah perbaikan **lulus 3/3** dengan `go test -count=3 -run '^TestReview' ./internal/transfer ./internal/engine` pada salinan terpisah. Satu-satunya adaptasi: `Check` kini juga mengembalikan validator (`if _, err := newDL(srv).Check(…)`). Versi yang lebih ketat dari uji tersebut kini ada di proyek (`internal/transfer/review_test.go`, `internal/engine/review_test.go`).

| # | Temuan | Akar masalah | Perbaikan | Lokasi | Bukti |
| --- | --- | --- | --- | --- | --- |
| FIX 1 · HIGH | Sumber muxed dengan video 4 dtk dan audio 0,998 dtk dipublikasikan | Engine hanya memberi acuan durasi audio dari stream *audio saja*. Audio dari sumber satu berkas tidak punya acuan, sehingga tidak diperiksa | `expectFor` memberi **setiap trek yang diharapkan** sebuah acuan: durasi stream yang memuat trek itu (termasuk sumber muxed), atau durasi media bila tidak ada. `mp4check` juga menolak memeriksa trek tanpa acuan: trek itu memakai acuan trek lainnya | `internal/engine/engine.go:294`, `internal/media/mp4check/check.go:401` | `TestRunRejectsShortAudioInMuxedSource`: `media_invalid … audio track lasts 998ms, expected 4s (±500ms)` dan folder tujuan kosong. Ditambah `TestExpectForGivesEveryTrackAReference` dan `TestTrackWithoutReference` |
| FIX 2 · HIGH | Strong ETag berubah di tengah transfer, dua representasi tergabung | Transfer hanya memeriksa posisi dan total `Content-Range`, tidak memeriksa validator server | Validator (`ETag`, `Last-Modified`) dari preflight, atau dari respons pertama, **wajib sama** pada setiap respons, termasuk setelah URL diperbarui. Validator yang berubah, hilang, atau baru muncul belakangan menghasilkan `restart_needed` **sebelum byte ditulis** | `internal/transfer/transfer.go:60`, `:306` | `TestFetchRejectsChangedETag`: berkas hanya berisi 1.000 byte representasi pertama, tanpa byte `B`. `TestFetchValidatorRules`: 7 kasus |
| FIX 3 · MEDIUM | Preflight menerima posisi salah, body kosong, `200` panjang salah | `Check` hanya memeriksa kode status | `206` harus tepat `pos-pos/size` dengan body tepat 1 byte. `200` hanya diterima bila `Content-Length` sama dengan ukuran (body tidak dibaca). Selain itu: `restart_needed` | `internal/transfer/transfer.go:417` | `TestCheckIsStrict`: 6 mode ditolak, respons benar mengembalikan validator |
| FIX 4 · MEDIUM | `Retry-After: 180` dipangkas menjadi 60 dtk | `min(..., MaxRetryAfter)` | Waktu tunggu server **tidak pernah dipangkas**. Bila ≤ 60 dtk, ditunggu penuh. Bila lebih lama, transfer berhenti dengan `rate_limited` dan `RetryAfter` utuh untuk ditampilkan dan dijadwalkan penanggil (antrean Phase 4). CLI menampilkan *coba lagi setelah N detik* | `internal/transfer/transfer.go:201` | `TestRetryAfterNotShortened` (`rate_limited`, `RetryAfter=180`, tidak ada tunggu < 180 dtk); `TestRetryAfterWaitedInPlace` (30 dtk ditunggu penuh) |
| YouTube · `source_refused` | Penolakan sesi memakai `restricted` dan menawarkan cadangan | — | Kode baru **`source_refused`**. ID: *"Sumber menolak mengirim media ini ke Keepin. Berkas belum disimpan."* EN: *"The source refused to send this media to Keepin. The file was not saved."* Dipakai untuk 403 media server (preflight maupun transfer), 401/403 player API, dan verifikasi bot. **Tanpa tanda cadangan** | `internal/apperr/apperr.go:19`, `internal/engine/engine.go:389`, `internal/transfer/transfer.go:195` | `TestRunRenewsRefusedURL`, `TestPlayerHTTPRefusal`, uji nyata §7 |
| YouTube · PRD 6.1 | `youtube.go` ±109 mengulang permintaan sekali saat *bot check* | Pengulangan dengan visitor ID baru dianggap setara memulai sesi | **Pengulangan dihapus.** Login, umur, verifikasi bot, privat/negara/anggota, `UNPLAYABLE`, dan `ERROR` semuanya berhenti **tanpa pengulangan dan tanpa cadangan**. Tanda cadangan kini **hanya** untuk ketidakcocokan teknis: jawaban tak terbaca atau terlalu besar, status yang tidak dikenal, HTTP 4xx lain dari player API, stream yang butuh tanda tangan, tidak ada stream untuk klien ini, video lain dalam jawaban, dan mux yang tidak didukung. Media terenkripsi (DRM) dipisah (`mp4mux.ErrProtected` → `restricted`, tanpa cadangan). Tidak ada rotasi visitor ID | `internal/platform/youtube/youtube.go:113`, `:138`, `:423` | `TestRefusalsStopWithoutRetry`: 6 status, satu permintaan player, tanpa cadangan; status tak dikenal → cadangan |

**Perbaikan tambahan yang ditemukan saat uji ulang nyata.** Satu pencarian nyata gagal karena *TLS handshake timeout* ke `www.youtube.com`. PRD 8.2 meminta gangguan jaringan sementara diulang dua kali (2 dan 8 dtk), tetapi aturan itu sebelumnya hanya berlaku untuk transfer. Kini pencarian metadata juga mengulang **hanya kegagalan jaringan** (timeout, koneksi putus). Jawaban apa pun, termasuk penolakan, tidak diulang (`youtube.go:394`). Bukti: `TestNetworkFailureRetried` (2 putus → berhasil dengan jeda 2 dan 8 dtk; 3 putus → `offline`).

## 1. Ringkasan implementasi

1. **Pengenalan tautan** (`internal/link`). Mendukung `watch`, `youtu.be`, Shorts, `m.`, `music.`, `embed`, `youtube-nocookie`, dan teks berbagi. Ditolak: kredensial, port tak lazim, berkas lokal, domain tiruan, IP privat, dan playlist. Empat platform lain → `tool_required` (Phase 3).
2. **Metadata native Go** (`internal/platform/youtube`). Player API dengan klien `VISIONOS`, tanpa login dan tanpa cookie, mengikuti pendekatan yang didokumentasikan MixMusic (kodenya tidak disalin). Visitor ID hanya disimpan di memori dan **tidak dirotasi**. Stream yang dibuang: yang butuh tanda tangan/`n`, DRM, DRC, OTF/live, surround, dan host selain `*.googlevideo.com` HTTPS. Kegagalan jaringan diulang 2× (2/8 dtk). Penolakan tidak diulang (§0).
3. **Pemilihan format** (`internal/planner`). Kelas kualitas dari sisi pendek, satu opsi per kelas; H.264 diutamakan; AV1 hanya di atas kelas H.264 tertinggi. Mendukung **Tertinggi**, ukuran `≈`, dan **Ukuran belum diketahui**. Batas resolusi tidak dilampaui dan format audio tidak diganti diam-diam.
4. **Transfer** (`internal/transfer`):
   - Range ≈ 60 dtk media (512 KiB–10 MiB).
   - Hanya `206` yang cocok posisi, total, dan **validator** yang ditambahkan.
   - `200` di tengah, `416`, ukuran atau validator berubah → `restart_needed`.
   - Retry 2× (2/8 dtk). `Retry-After` dihormati utuh; bila lebih dari 60 dtk → `rate_limited` + `RetryAfter`.
   - URL diperbarui **sekali**.
   - Preflight 1 byte ketat di akhir tiap stream.
   - Pembatalan lewat `context`.
5. **Mux native** (`internal/media/mp4mux`). DASH terfragmentasi atau MP4 progresif (satu atau beberapa berkas) → MP4 progresif `ftyp → moov → mdat` tanpa fragmen dan tanpa enkode ulang. Timescale dipertahankan, tabel sampel dibangun ulang (`co64` bila perlu), durasi nyata di `mvhd/tkhd/mdhd`, edit list dan selisih awal antartrek dipetakan, salinan bertahap dengan buffer 1 MiB. Media terenkripsi → `ErrProtected`.
6. **Validasi sebelum publikasi** (`mp4check`, `webm`). Kontrak PRD 6.3 termasuk **acuan durasi untuk setiap trek**.
7. **Pipeline** (`internal/engine`):
   - Folder kerja `.keepin-<id>` di volume tujuan.
   - Cek ruang.
   - Preflight + validator.
   - Unduh paralel.
   - Mux.
   - Validasi.
   - Publikasi lewat `engine.Storage`: klaim nama eksklusif `Judul (2).mp4` + `MoveFileEx`.
   - Gagal atau batal → folder kerja dihapus, **tanpa berkas akhir**.
8. **CLI uji** (`cmd/keepin-engine`): `info`, `download`, `check`, `mux`, `idle`, `version`; `KEEPIN_TRACE=1` mencetak status per range tanpa URL.

## 2. Struktur folder dan berkas

```text
keepin-desktop/
  PRD.md (milik Codex, tidak diubah)  README.md  ARCHITECTURE.md  CONTRIBUTING.md
  THIRD_PARTY_NOTICES.md  LICENSE-MIT  LICENSE-GPL  .gitignore  go.mod  go.sum
  scripts/build.ps1                  build rilis + ukuran + SHA-256
  docs/PHASE1_REPORT.md              laporan ini
  cmd/keepin-engine/                 host CLI (main.go, proc_windows.go, proc_other.go)
  internal/apperr/                   kode galat stabil + pesan id/en               (core)
  internal/link/                     pengenalan tautan                             (core)
  internal/platform/ + youtube/      bentuk hasil bersama, klien visionos          (core)
  internal/planner/                  kelas kualitas, pilihan opsi                  (core)
  internal/transfer/                 Range, preflight, validator, retry            (core)
  internal/media/mp4mux|mp4check|webm|mp4test/  mux, validator, fixture           (core)
  internal/fsutil/                   nama aman, klaim tanpa menimpa                (core)
  internal/engine/                   pipeline, antarmuka Storage                   (core)
  internal/hostfs/                   penyimpanan desktop (build constraint)        (adapter OS)
  internal/archtest/                 penjaga batas core
```

Tidak ada credential, cookie, kunci, konfigurasi server, atau media di repositori.

## 3. Dependensi dan lisensi

| Komponen | Versi | Lisensi | Status |
| --- | --- | --- | --- |
| Pustaka standar Go | 1.27.4 | BSD-3-Clause | Ditautkan |
| github.com/Eyevinn/mp4ff | v0.65.0 | MIT | Ditautkan |
| golang.org/x/sys | v0.51.0 | BSD-3-Clause | Ditautkan (adapter Windows) |
| github.com/go-test/deep | v1.1.0 | MIT | Hanya uji mp4ff |

`go version -m` memastikan hanya 2 modul yang ditautkan, dengan `CGO_ENABLED=0`. Semuanya kompatibel dengan `MIT OR GPL-3.0-only`. MyGo (MIT, keputusan pemilik untuk UI) belum ditautkan dan akan masuk di Phase 2 hanya pada lapisan UI/host.

## 4. Cara build dan menjalankan

```powershell
cd keepin-desktop
powershell -File scripts\build.ps1        # dist\keepin-engine.exe + ukuran + SHA-256
go vet ./... ; go test ./...               # 64 uji + 12 subtes, offline
dist\keepin-engine.exe info "https://youtu.be/aqz-KE-bpKQ" --thumb pratinjau.jpg
dist\keepin-engine.exe download "https://youtu.be/aqz-KE-bpKQ" --quality 1080 --out D:\Uji
dist\keepin-engine.exe check "D:\Uji\berkas.mp4" --video --audio --duration 634.6
dist\keepin-engine.exe idle --seconds 90
```

Build reproducible: membangun ulang menghasilkan SHA-256 yang sama.

## 5. Lokasi dan identitas executable

| Berkas | Byte | SHA-256 |
| --- | --- | --- |
| `dist\keepin-engine.exe` (di folder proyek) | 8.917.504 | `598ade73350802012b6c6e6ea7598e5f255b1cb02ec0463810a2ace1714605d7` |

Ini executable uji engine (CLI), **bukan** `Keepin.exe`. Acuan ukuran MyGo + engine dari Codex (16.483.328 B) dicatat di §15.

## 6. Hasil pengujian otomatis

- `go test -count=1 -v ./...`: **64 uji tingkat atas + 12 subtes lulus, 0 gagal, 0 dilewati.**
- `go vet ./...` dan `gofmt -l .` bersih.
- Uji regresi Codex asli: **4/4 lulus × 3 pengulangan.**

Uji baru di revisi ini:

| Uji | Temuan |
| --- | --- |
| `TestRunRejectsShortAudioInMuxedSource`, `TestExpectForGivesEveryTrackAReference`, `TestTrackWithoutReference` | FIX 1 |
| `TestFetchRejectsChangedETag`, `TestFetchValidatorRules` (7 subtes) | FIX 2 |
| `TestCheckIsStrict` | FIX 3 |
| `TestRetryAfterNotShortened`, `TestRetryAfterWaitedInPlace` | FIX 4 |
| `TestRefusalsStopWithoutRetry`, `TestPlayerHTTPRefusal`, `TestRunRenewsRefusedURL` (diperbarui) | source_refused, PRD 6.1 |
| `TestNetworkFailureRetried` | PRD 8.2 untuk pencarian |

Cakupan lama tetap berlaku:
- Tautan (11 bentuk, 15 penolakan).
- Mux sampel demi sampel byte-identik dengan waktu presentasi ±0,6 ms (DASH terpisah, satu berkas, `moov` di akhir, audio saja, `co64`, flag gaya YouTube, awal audio 0,5 dtk, trek hilang, input terpotong, batal).
- Heap mux 300 MB **6,7 MB**.
- Validator menolak terfragmentasi, `moov` setelah `mdat`, terpotong, durasi 0 (gejala 0:00), dan trek hilang.
- Nama berkas Windows.
- Pipeline penuh, batal tanpa sisa, `archtest`.

## 7. Uji nyata YouTube (build final `598ade73…`)

Media berizin: **Big Buck Bunny** (Blender Foundation, CC BY 3.0), **Agent 327: Operation Barbershop** (Blender Studio, CC BY), dan Short **"Blending on-the-go"** dari kanal resmi Blender. Tanpa yt-dlp, FFmpeg, atau Deno. RAM disampling dari luar proses (~600 ms).

| Uji | Hasil | Ukuran / waktu | Durasi Keepin = Windows | Puncak WS-Private |
| --- | --- | --- | --- | --- |
| BBB 1080p60 H.264+AAC, horizontal | Percobaan 1: **`source_refused` saat preflight**, 0 byte media. Percobaan 2: lulus | 292.404.184 B · 39,2 dtk | 634,625 dtk | 19,67 MB (WS total 33,6 MB; private bytes 65,4 MB) |
| Short **vertikal** 1080×1920 60fps | Lulus | 23.804.137 B · 3,9 dtk | 32,438 dtk | 7,63 MB |
| Short → M4A | Lulus | 525.496 B | 32,438 dtk | 3,59 MB |
| Short → Opus `.webm` | Lulus | 515.811 B | 32,401 dtk | 3,62 MB |
| Agent 327 720p (1280×536), 3:51 | Lulus | 14.147.775 B · 2,4 dtk | 231,549 dtk | 14,42 MB |
| Agent 327 AV1 2048×858 | Lulus | 42.038.778 B · 6,0 dtk | 231,549 dtk | 7,42 MB |
| Batal di tengah BBB (6 dtk, setelah 14 range) | Exit 130, folder **kosong**, tidak ada proses tersisa | — | — | 6,98 MB |
| Keandalan 10× Agent 327 M4A | **7/10 lulus**, 3/10 `source_refused` saat preflight (0 byte media, tanpa tanda cadangan, tanpa sisa) | — | 231,549 dtk | — |

**Validator di lalu lintas nyata.** Server media YouTube **tidak mengirim ETag**, tetapi mengirim **`Last-Modified` yang konsisten per representasi** (diperiksa langsung; trek dub Agent 327 punya `Last-Modified` berbeda). Aturan validator aktif tanpa satu pun `restart_needed` palsu: 0 dari 60 range `206` + 10 preflight `206` pada set utama di atas (dihitung dari log trace).

**Pembaca media Windows** (tanpa kode Keepin):
- Shell property handler membaca durasi dan dimensi yang benar untuk semua berkas.
- **Pemutaran + seek** (Media Foundation via WPF, volume 0) ke tengah dan ke 5 dtk sebelum akhir lulus untuk BBB, Short vertikal, Agent 327 720p, dan M4A.
- AV1 dan WebM tidak dapat diputar oleh WPF meski ekstensinya terpasang, sehingga statusnya **Belum dapat diverifikasi** (§12).

**Rasio jalur utama, dicatat terpisah (PRD 13.1).**

| Build | Hasil |
| --- | --- |
| Serah terima awal | Keandalan 6/10 |
| Build antara | 8/10 |
| Final | 7/10 |
| **Total keandalan** | **21/30 (70%)** |

Pada set utama build final ada 1 penolakan dari 7 pekerjaan. Semua penolakan terdeteksi saat preflight, dengan 0 byte media.

## 8. Benchmark (PRD 12.2 butir 7, engine tanpa UI, build final)

| Metrik | Hasil mentah | Metode |
| --- | --- | --- |
| Ukuran EXE engine | 8.917.504 B | `scripts/build.ps1` |
| RAM privat idle | P95 WS-Private 1.576.960 / 1.634.304 / 1.576.960 B. P95 WS total 8,05–8,11 MB. P95 private bytes 46,7–47,0 MB | 3 putaran; stabil 30 dtk, sampel tiap detik selama 60 dtk; jendela tersembunyi; jaringan aktif; tanpa transfer |
| CPU idle | 0 / 15,6 / 15,6 ms CPU dalam 74,1 / 71,0 / 71,4 dtk → **0 / 0,0028 / 0,0027%** dari 8 prosesor logis | `TotalProcessorTime`, resolusi ~15,6 ms |
| Waktu siap engine (21 peluncuran, eksternal) | Putaran A: median 47,4, P95 71,5, maks 178,4 ms. Putaran B: median **35,6**, P95 **53,2**, maks 79,0 ms. Internal B: 34,0 / 51,3 ms | Putaran A menunjukkan tren naik saat beban latar mesin ~21% (terukur). Keduanya dilaporkan |
| RAM puncak unduh + mux | 19,67 MB WS-Private (BBB 292 MB); saat unduh saja ~7 MB | Sampling eksternal |
| Proses anak | 0 di semua uji | `Win32_Process` |

**Belum terukur**:
- `Keepin.exe`, startup interaktif, dan RAM/CPU aplikasi UI: Phase 2.
- Installer: Phase 5.
- Peluncuran setelah reboot: mesin tidak di-reboot.
- Profil 500 catatan: Phase 4.

RAM idle engine kecil karena Windows memangkas working set proses tersembunyi yang idle, sehingga tidak mewakili aplikasi UI.

## 9. Kriteria Phase 1

| Kriteria | Status |
| --- | --- |
| Jalur native tanpa yt-dlp, FFmpeg, Deno | Lulus (`max_children=0`) |
| Video horizontal dan vertikal | Lulus |
| Resolusi mengikuti sumber | Lulus |
| Audio dan video sinkron | Lulus pada tingkat timestamp per sampel dan awal trek +0,000 dtk; **perseptual belum** |
| Durasi benar | Lulus (Keepin, Windows Shell, Media Foundation); kini **setiap trek** diperiksa terhadap acuan |
| Seeking | Lulus (H.264/AAC, Media Foundation); AV1 belum dapat diverifikasi |
| Tanpa bug 0:00 di galeri Android | **Belum dapat diverifikasi** (tidak ada perangkat); penyebab struktural ditangani dan diuji |
| Tidak memuat seluruh video ke RAM | Lulus |
| Tidak ada proses anak tertinggal setelah batal | Lulus |
| Berkas gagal tidak dianggap sukses | Lulus, termasuk kasus audio terpotong dari review |

## 10. Keterbatasan yang diketahui

1. **Penolakan sesi oleh YouTube** (§11): 30% pada uji keandalan.
2. **Tidak ada format satu berkas dari klien visionOS.** Jalur itu diuji dengan fixture sintetis (termasuk kasus review).
3. VP9 tidak ditawarkan; AV1 MP4 hanya di atas kelas H.264 tertinggi.
4. Timescale film 1000 (pembulatan edit ±0,5 ms).
5. Kelas sinemaskop: 1920×804 masuk kelas 804, sesuai aturan sisi pendek PRD. Label UI diputuskan di Phase 2.
6. **PRD 8.2 butir 4** ("jangan membuang berkas parsial sebelum keputusan pengguna") belum dipenuhi. Pekerjaan gagal di Phase 1 menghapus folder kerjanya, karena antrean, persistensi, dan **Unduh dari awal** baru ada di Phase 4.
7. Belum ada log berkas. Diagnostik hanya `KEEPIN_TRACE=1` (stderr), yang memuat `lastModified` sumber tetapi tidak memuat URL atau token.
8. Uji nyata terbatas pada 3 video dan 30 repetisi keandalan, belum setara uji beta PRD.

## 11. Penolakan sesi YouTube (diperbarui)

**Gejala dan data.** Sebagian sesi visionOS dilayani ±1 menit pertama media, lalu 403. Pembaruan URL dalam sesi yang sama tidak menolong (0/12). Probe 1 byte di akhir stream memprediksi penolakan 12/12 kali. Pola ini cocok dengan penerapan *proof-of-origin token* oleh YouTube; dugaan ini belum dapat dipastikan.

**Penanganan sesuai arahan review dan PRD 6.1:**
1. Preflight ketat.
2. Pembaruan URL sekali (kasus kedaluwarsa, PRD 8.2).
3. Bila tetap ditolak: **`source_refused`, berhenti, tanpa tanda cadangan, tanpa rotasi visitor ID**, dan 0 byte media.

Keberhasilan jalur utama pada uji keandalan adalah 21/30. Untuk target ≥ 90% per platform, keputusan berikut ada pada pemilik dan Codex: apakah penolakan eksplisit seperti ini tetap tanpa cadangan (seperti sekarang), atau diperlakukan lain di Phase 3. Tidak ada perubahan perilaku tanpa persetujuan.

## 12. Belum berhasil atau belum dapat diuji

| Hal | Status | Alasan |
| --- | --- | --- |
| Galeri Android (30 dtk dan 4 menit) | **Belum dapat diverifikasi** | Tidak ada perangkat; berkas uji siap |
| Sinkron bibir perseptual | **Belum dapat diverifikasi** | FFmpeg audit (scratchpad) diblokir mode auto dan tidak dijalankan; diganti bukti timestamp per sampel |
| Pemutaran AV1 dan WebM | Belum dapat diverifikasi | WPF MediaPlayer tidak memutarnya; perlu cek manual di Media Player |
| Narrator / UIA | Phase 2 (MyGo) | Belum ada UI |
| Sumber nyata satu berkas | Tidak tersedia dari visionOS | — |
| Disk penuh dan folder ditolak nyata | Sebagian | Pemetaan galat dan cek ruang ada; belum diuji pada volume penuh |
| Server nyata yang mengirim ETag berubah | Sebagian | YouTube tidak mengirim ETag; aturan ETag dibuktikan dengan httptest, aturan `Last-Modified` aktif di lalu lintas nyata |
| Biner Android dijalankan | Belum dapat diverifikasi | Hanya kompilasi dan link |

## 13. Perbedaan terhadap PRD v1.2

| PRD | Implementasi | Alasan |
| --- | --- | --- |
| 12 / 13.1: `Keepin.exe` | `keepin-engine.exe` (CLI) | Phase 1 engine; UI di Phase 2 |
| 11: tabel kode | Ditambah **`source_refused`** (ID/EN) | Arahan pemilik dan review; mohon Codex menambahkannya ke tabel PRD 11 |
| 8.2: URL kedaluwarsa dicari ulang sekali | Sekali, ditambah preflight 1 byte ketat sebelum transfer | Mendeteksi penolakan tanpa membuang data |
| 8.2: hormati `Retry-After` | Ditunggu penuh bila ≤ 60 dtk; bila lebih lama, dikembalikan utuh sebagai `rate_limited` + `RetryAfter` | Pekerjaan tidak menahan slot selama menit-menit menunggu; antrean (Phase 4) menjadwalkan ulang |
| 8.2 butir 4: simpan parsial sampai pengguna memutuskan | Folder kerja dihapus saat gagal | Butuh antrean dan persistensi (Phase 4) |
| 8.1: ukuran transfer | Range ≈ 60 dtk media | Range besar lebih sering ditolak (data §11 serah terima awal) |
| 6.2: 1440p/4K bila kompatibel | AV1 MP4 di atas kelas H.264 tertinggi; VP9 tidak | Kompatibilitas; VP9 butuh mux WebM |
| 7.2: `store`, `queue`, `components`, `update`, Job Objects | Belum ada | Phase 3–5; Phase 1 tanpa proses anak |
| 10.1: `logs\` | Tidak ada log berkas | Hanya trace opsional |

Perbedaan "bot check diulang sekali" dari serah terima awal **sudah dihapus**.

## 14. Kesiapan lintas platform

- Shared core (pure Go) terpisah dari adapter OS (`internal/hostfs`) dan host. Penyimpanan lewat `engine.Storage`. `internal/archtest` melarang import OS, `os/exec`, cgo, Gio, **MyGo**, dan purego di core, serta berkas core yang dipilih per OS. Sesuai PRD v1.2 §7.1, MyGo hanya akan menjadi dependensi lapisan UI/host.
- **Diverifikasi ulang pada kode final** (`CGO_ENABLED=0`, tanpa NDK):
  - `GOOS=android GOARCH=arm64 go build ./internal/...` dan `go vet`: lulus.
  - 10/10 biner uji core ter-link sebagai ELF aarch64 PIE.
  - linux/arm64, darwin/arm64, windows/arm64: build lulus.
  - Belum dijalankan di perangkat.
- Potensi masalah Android (estimasi, rincian di `ARCHITECTURE.md`):
  - Tidak ada alat eksternal (W^X), sehingga empat platform lain dan MP3 butuh pendekatan lain.
  - Scoped storage / MediaStore lewat `Storage.Publish`.
  - Foreground service untuk unduhan panjang.
  - Data seluler berbayar; DNS dan sertifikat diverifikasi sesuai mode build.
  - Penolakan sesi YouTube berlaku sama.
  - APK MyGo butuh SDK + NDK + JDK 17 (cgo).

## 15. Framework UI (keputusan pemilik: MyGo native UI)

Keputusan sudah final; perbandingan tidak dilanjutkan. Catatan acuan untuk Phase 2:
- **Ukuran acuan Codex:** MyGo beta.13 minimal 12.911.616 B; dengan engine Keepin ditautkan **16.483.328 B**, di bawah target baru < 25 MB. Ini bukan aplikasi final.
- **Pengukuran Opus** (jendela minimal MyGo, tanpa engine, protokol pendek): jendela muncul median 123,6 ms; P95 WS-Private idle 41–44 MB; CPU idle 0%.
- MyGo memiliki implementasi UI Automation (`internal/windows/surface_access.go`). **Narrator akan diuji nyata di Phase 2** sesuai arahan.
- Lisensi MyGo MIT (+ purego Apache-2.0), kompatibel dengan `MIT OR GPL-3.0-only`.
- Laporan benchmark historis Gio vs MyGo dari serah terima awal dipertahankan utuh di [`docs/ui-framework-evaluation.md`](ui-framework-evaluation.md).
- Phase 2 belum dimulai.

## 16. Catatan proses

- `PRD.md`, Keepin Web, backend, VPS, dan produksi tidak disentuh. Tidak ada publikasi GitHub.
- Paket bukti Codex, salinan uji regresi, probe, skrip benchmark, referensi MixMusic dan MyGo, serta hasil unduhan uji berada di scratchpad sesi, di luar proyek.
- Hash berkas hasil (MP4) berbeda antarunduhan karena `mvhd/tkhd/mdhd` memuat waktu pembuatan. Isi media dan struktur sama.
