# Laporan serah terima Phase 5 — Keepin Desktop (distribusi, release candidate)

```text
Keepin Desktop · Phase 5 · 0.5.0-beta.1 · 21 Desember 2026 · acuan PRD v1.4.1
Keputusan        Diserahkan untuk review terarah Codex (B1-01). Belum di-merge (PR #8).
                 Feature freeze: sejak RC.4 hanya perbaikan RC4-01 dan B1-01.
                 BUKAN rilis publik: tanpa Authenticode, kanal rilis belum dibuat,
                 WPR belum dijalankan (perlu Administrator), tidak dipublikasikan.
Repositori       github.com/fraxzu/keepin (PRIVATE), branch feature/phase5-prep;
                 main 06d6a53 (PR #7 sudah di-merge dan diintegrasikan, bbb02cb)
Artefak beta.1   build FINAL ulang dari commit bersih afff8e6 (vcs.modified=false),
                 scripts\build.ps1 -Version 0.5.0-beta.1, tanpa kanal rilis;
                 installer /DFileVersion=0.5.0.5 (naik dari 0.5.0.4 milik RC.4)
                 Keepin.exe                        20.625.408 B   1c5061777ebdb5b4fa5a557daafd1aad29d064f0cf9c51110b461bf42488cc9f
                 Keepin-Setup-0.5.0-beta.1.exe      8.078.295 B   3deffdaff98391a0c2ff8c07e2cbfa99521673583982ab330ac50ef6991cd25c
                 Keepin-0.5.0-beta.1-portable.zip   8.244.630 B   7ffed93f5974236aa5068c3a03f44efa3c3b74f948c01d53652489e1766673ba
                 test-signing/manifest.json                       238d65110b488336c2f11b2e77e0a7c8bda3f5a2e591a596c3ad71d97f3fa132
                 (lokal, tidak di-commit; manifes contoh ditandatangani kunci UJI yang sudah dihapus)
                 Commit setelah afff8e6 hanya dokumen dan bukti; kode artefak = afff8e6.
Digantikan       beta.1 pertama (f2e3771, EXE 2574ef9a…) karena B1-01; RC.4 (ada817a)
                 karena RC4-01; RC.3 (d080e45); rc.2 (64d99dc); rc.1 (298f922)
MB desimal (1 MB = 1.000.000 byte), PRD 12.1.
```

## 1. Ringkasan

Phase 5 menyiapkan distribusi gratis sesuai keputusan pemilik dan PRD
v1.4 (sejak RC.4: v1.4.1, yang memperjelas §10.1 tentang penyimpanan dan
perlindungan berkas):

- pembaruan bertanda tangan Ed25519;
- pemasangan saat Keepin ditutup, dengan rollback otomatis;
- installer per pengguna (Inno Setup) dan ZIP portable;
- diagnostik lokal;
- alat rilis luring;
- yt-dlp wajib untuk pencarian dan unduhan (PRD v1.4).

Authenticode berbayar tidak dipakai. Kunci produksi dibuat dan disimpan
oleh pemilik; Claude hanya memakai kunci uji sementara yang langsung
dihapus.

Alur kerja tetap: Opus mengimplementasikan, subagen reviewer terpisah
meninjau, lalu temuan diperbaiki dengan tes dan uji mutasi. Bukti teks
disimpan untuk audit Codex.

## 2. Ukuran (artefak beta.1)

| Ukuran | Hasil | Target | Status |
| --- | --- | --- | --- |
| `Keepin.exe` | **20,63 MB** (20.625.408 B; RC.4: 20.616.704) | ideal < 30, wajib < 50 | Lulus ideal |
| Installer (terukur, Inno Setup 6.7.4, LZMA2) | **8,08 MB** | ideal < 20, wajib < 30 | Lulus ideal |
| ZIP portable (EXE, lisensi, pemberitahuan) | **8,24 MB** | — | — |
| Unduhan wajib yt-dlp 2026.12.12 | **23,68 MB** | — | — |
| Instalasi dasar: folder aplikasi 25,16 MB (terukur pada RC.4: 25,15 MB, ditambah 8.704 B EXE beta.1) + yt-dlp 23,68 MB | **48,84 MB** | — | terhitung dari ukuran RC.4 yang terukur |
| Instalasi dasar portable (berkas ZIP terurai 20,69 MB + yt-dlp) | **44,37 MB** | — | terhitung dari berkas |
| Dengan semua komponen (+ FFmpeg 161,90 MB terpasang, unduhan 82,79 MB; + Deno 101,42 MB terpasang, unduhan 44,36 MB) | **312,15 MB** | — | terukur per komponen |
| Salinan rollback `Keepin.exe.prev` | **≈ 20,62 MB** (ukuran EXE sebelumnya) | — | terukur di uji pembaruan |
| Puncak saat pembaruan (unduhan + `.new` sebelum swap) | **≈ +41,23 MB** sementara; unduhan dihapus setelah terpasang (kini juga unduhan dari rc.2, §4) | — | terhitung |
| Cache yt-dlp dan Deno | **0 B** di profil: sejak RC.3 tiap run memakai folder sementara sendiri di `%TEMP%` yang dihapus setelah run (§7) | — | terukur |
| `owned.json` (ledger berkas Keepin) | < 2 KB pada uji (satu entri per berkas yang dibuat Keepin; unduhan yang berjalan menambah ukuran dan hash bagian yang terkonfirmasi) | — | terukur |
| `staging\kept\` | 0 B kecuali ada berkas yang tidak bisa dibuktikan milik Keepin di jalur yang Keepin perlukan; tidak dihapus otomatis (§7) | — | — |
| `settings.json`, `queue.json`, `components.json`, `logs\` | < 1 KB masing-masing pada uji; log maks 5 MB (PRD 10.1) | — | terukur |

Pembanding milik pemilik, MixMusic v0.5.14 x64: EXE 77,52 MB, installer
21,13 MB, ZIP 28,13 MB.

## 3. Performa

**beta.1:** pemilik menyatakan seluruh benchmark utama sudah diverifikasi
Codex (RC.4, lalu beta.1 pertama: kolom menerima teks median 264, P95
314 ms; Pasang & Lanjutkan median 282, P95 378 ms; RAM yt-dlp siap
58,85 MB; CPU idle 0,032 %; peluncuran pertama P95 80,15 MB), jadi
beta.1 yang dibangun ulang tidak diukur ulang. B1-01 hanya mengubah
pembuktian berkas dan penghentian komponen saat Keepin ditutup. Perbaikan RC4-01 hanya
mengubah penulis berkas (unduhan komponen, ekstraksi, unduhan pembaruan,
`WriteFile`) dan tidak menyentuh jalur start. Angka Codex untuk RC.4
(`review-codex/REVIEW.md` RC.4):

| Ukuran (Codex, RC.4) | Median | P95 | Target |
| --- | ---: | ---: | --- |
| Kolom menerima teks, peluncuran berturut-turut, CPU sistem 84–97 % | 542 ms | 671 ms | wajib P95 < 1.000 |
| Kolom menerima teks, jeda 450 ms setelah proses berhenti | 234 ms | 249 ms | ideal P95 < 500 |
| Tombol Pasang & Lanjutkan aktif, profil baru | 253 ms | 323 ms | ideal < 500 |
| RAM privat P95, peluncuran pertama, layar persiapan | 79,91 MB | | pengecualian sementara, menunggu WPR |
| RAM privat, yt-dlp siap | 58,89 MB | | < 70 MB |
| CPU idle | 0,00 % | | < 1 % |

Pengukuran Claude sendiri untuk RC.4, di bawah, tetap dicatat.

Saat RC.4 diukur oleh Claude, **layar Windows sedang terkunci** (`LogonUI.exe` dan
`LockApp.exe` berjalan). Pada desktop terkunci, UI Automation tidak bisa
mengetik ke kolom: `SetValue` pada kolom tautan kembali setelah sekitar
2.020 ms dengan nilai kosong, untuk RC.3 dan RC.4 sama saja, juga setelah
jendela didiamkan 5 detik. Karena itu metrik waktu buka yang biasa ("sampai
kolom menerima teks", metode Codex) tidak bisa diukur sekarang. Angka
~4,3 detik di bukti adalah waktu tunggu itu, bukan Keepin. Sebagai gantinya
diukur metrik yang lebih awal: sampai kolom tautan ada dan aktif.

| Ukuran | Hasil | Target | Status |
| --- | --- | --- | --- |
| Waktu buka sampai kolom tautan ada dan aktif, yt-dlp siap, A/B bergantian 2 × 15 pasang setelah pemanasan (urutan dibalik pada putaran kedua) | RC.4 median **313** dan **283 ms** (P95 367 dan 303); RC.3 median 286 dan 283 ms (P95 330 dan 330) | — | Setara RC.3; tidak ada regresi |
| Waktu buka sampai kolom **menerima teks** (metrik Codex) | **belum terukur untuk RC.4** (layar terkunci). RC.3 kemarin: median 304, P95 358 ms | ideal P95 < 500, wajib < 1.000 | Perlu diulang dengan layar tidak terkunci |
| Jalur persiapan, profil baru, sampai **Pasang & Lanjutkan** aktif, 10 kali | median 672, P95 1.120 ms **saat layar terkunci** (RC.3 kemarin, tidak terkunci: 256/415) | ideal < 500 | Tidak sebanding; perlu diulang |
| RAM privat idle, yt-dlp siap, 4 run | **58,18–59,11 MB** | < 70 MB | Lulus |
| CPU idle | **0 %** pada 4 run | < 1 % | Lulus |
| Peluncuran PERTAMA dari folder baru | **76,03 MB** (RC.3: 79,84 MB) | pengecualian sementara | Melampaui 70 MB, dicatat terpisah (§6) |

Satu start yang dilacak: jendela muncul 477–487 ms, kolom tautan aktif
558–577 ms. Bukti: `evidence/bench-rc4.txt`; sebelumnya `bench-rc3.txt`,
`bench-rc2.txt`, `bench-rc1.txt`.

## 4. Yang dikerjakan

| Bagian | Isi | Commit |
| --- | --- | --- |
| Manifes bertanda tangan | Ed25519 dengan ambang, masa berlaku, nomor urut naik, tanpa versi lebih lama, HTTPS saja, ukuran dan SHA-256, salinan valid terakhir | 0369912, ed85584 |
| Pemeriksa pembaruan | Paling sering sekali sehari, Periksa sekarang, progres, kegagalan terlihat, tanpa jaringan bila build tanpa kanal | e3bc729, b855c90, 7bec49f |
| Diagnostik lokal | Kode, platform, tahap, versi; tanpa tautan, judul atau jalur; batas 5 MB atau 7 hari; pratinjau dan ekspor | 0449e1f, ae2cc1f |
| Alat rilis luring | `keepin-release keygen`, `sign` (menanyakan versi build), `verify`, `keys`; `build.ps1` menolak kunci yang tidak terbaca | 717701b, 51f17f0 |
| Pasang saat ditutup dan rollback | Probe versi, salin, dua rename; `.prev` disimpan; hitung start; rollback setelah dua start gagal; rilis gagal ditolak; hanya rilis kanal sendiri yang dipasang; menunggu antrean selesai | 8b427ae, 51f17f0 |
| yt-dlp wajib (PRD v1.4) | Layar *Siapkan Keepin untuk mengunduh*, Nanti diingat, gerbang di UI dan antrean (YouTube native termasuk), cek hash lokal saat mulai, banner, Wajib, Perbarui/Perbaiki/Hapus | 32330ac |
| Installer per pengguna | Inno Setup, tanpa admin, menutup Keepin seperti pengguna, uninstall menghapus hanya data yang dikelola Keepin | e2dc5aa, 22478ca, 21bac35, 298f922 |
| Dokumentasi | README, ARCHITECTURE, RELEASING, THIRD_PARTY_NOTICES (lisensi Inno Setup), prosedur WPR | 069dd14 |
| PRD v1.4 | Dari Codex, apa adanya, commit terpisah | c00fd4d |
| RC2-01, RC2-02 (review Codex rc.2) | Ledger `owned.json` (`internal/owned`): Keepin hanya menghapus berkas yang ia buktikan miliknya (tercatat, tanpa link/junction di jalan, isi sama). Sweep saat start, upgrade, Hapus dan clean-up uninstall tidak menghapus apa pun selain itu; folder dihapus hanya bila kosong. Berkas yang tak terbukti di jalur yang Keepin perlukan dipindah utuh ke `staging\kept\`. Cache yt-dlp/Deno per run di `%TEMP%` | b9d7571, 8663e38, f90308c, 493ddd2, d080e45 |
| PRD v1.4.1 | Dari Codex, apa adanya, commit terpisah | ffa374b |
| RC3-01 (review Codex RC.3) | Waktu modifikasi membuktikan entri terbuka hanya selama Keepin yang membukanya masih berjalan. Setelah berhenti, hanya isi yang membuktikan: isi lama yang tersegel, atau SHA-256 bagian yang sudah dikonfirmasi (dicatat setelah setiap sync unduhan, ekstraksi dan `WriteFile`). Unduhan sebagian yang diganti tidak dilanjutkan, dipotong atau dihapus; ia dipindah utuh ke `staging\kept\` | 4fc2e37, 608101a, 9685934, ada817a |
| RC3-02 (review Codex RC.3) | Salinan sementara diberi nama `.<nama>-<acak>-<SHA-256 isi>.tmp` dan dibuat eksklusif. Saat `Load`, pembersihan log dan uninstall, salinan hanya dihapus bila isinya cocok dengan hash di namanya; nama yang mirip saja tidak pernah dihapus. Settings dan penulisan ulang log memakai penulis yang sama | 4fc2e37, 608101a |
| Ketahanan | Pemindahan atomik dicoba ulang 3 kali (50/100/200 ms) bila program lain memegang berkas sebentar; installer menolak berkas staging yang berubah setelah ditulis | 9685934, ada817a |
| B1-01 (review Codex beta.1) | Byte yang dikonfirmasi membuktikan berkas hanya bila berkas berisi tepat byte itu (ukuran dan SHA-256 sama); awal yang cocok tidak membuktikan sisanya. Berkas dengan byte yang tak terkonfirmasi dibiarkan utuh; unduhan memindahkannya ke `staging\kept\` dan mulai dari nol. Saat Keepin ditutup, pengelola komponen berhenti seperti antrean unduhan (`Shutdown`): unduhan mengonfirmasi semua byte dan dilanjutkan pada start berikutnya; paket yang sudah lolos checksum tetap disimpan bila penutupan terjadi saat pemeriksaan. Penulisan yang gagal dipotong kembali ke byte terkonfirmasi | 595c615, 8894dd4, 9d59b81, afff8e6 |
| RC4-01 (review Codex RC.4) | Waktu modifikasi membuktikan berkas hanya selama Keepin menulisnya. Setiap penulis mengonfirmasi byte yang ditulis sebelum menutup berkas, apa pun yang menghentikannya (putus, Batal, penolakan), lalu `Closed`: sejak itu, juga di sesi yang sama, hanya isi yang membuktikan. Coba lagi, Batal, Nanti dan Hapus memeriksa isi dulu; berkas yang berbeda dipindah utuh ke `staging\kept\` dan unduhan mulai dari nol sampai Ready. Unduhan sebagian milik Keepin tetap dilanjutkan dari offset yang benar. Berkas baru yang belum mendapat byte apa pun dihapus selagi waktunya masih membuktikannya | 80663a4, 93f07f6, f2e3771 |
| Integrasi PR #7 | Konflik `model.go` dan `tools_test.go` diselesaikan dengan mempertahankan kedua perilaku dan kedua tes; Deno siap memicu cari ulang tepat sekali dan tidak melewati gerbang yt-dlp (`TestDenoReadyDoesNotBypassTheGate`) | bbb02cb |

## 5. Pengujian

Build **simulasi** adalah build uji dari commit yang sama dengan versi
`-test`/`-e2e` dan kanal uji. Build **final** adalah artefak beta.1 di
atas. Semua uji distribusi diulang dari f2e3771.

### beta.1 dibangun ulang (B1-01)

| Uji | Build | Hasil | Bukti |
| --- | --- | --- | --- |
| Reproduksi B1-01 dengan `review_beta1_test.go` Codex sebelum perbaikan | kode de07477 (= kode beta.1 f2e3771) | 5 skenario gagal 3/3 (15/15), sama dengan log Codex | `evidence/b1-01-reproduce-before.txt` |
| Perintah REVIEW.md Codex, ditambah tes penutupan dan konfirmasi awal, ×3 | kode afff8e6 | 14/14 lulus 3/3, termasuk resume setelah putus (sesi yang sama, restart, dua kali putus, Keepin ditutup) | `evidence/b1-01-reproduce-after.txt` |
| Regresi RC.2 dan RC.3 Codex, ×3 | kode afff8e6 | 5/5 lulus 3/3 | `evidence/b1-checks.txt` |
| Seluruh suite (28 paket + 92 tes komponen), vet | kode afff8e6 | lulus | `evidence/b1-checks.txt` |
| Android ARM64 shared core | kode afff8e6 | 29 paket build dan vet; 21/21 binari tes tertaut | `evidence/b1-checks.txt` |
| CI (vet/test/build, race) | 595c615 … afff8e6 | lihat `ci-runs.txt` | `evidence/ci-runs.txt` |
| Review independen, 3 putaran | kode | Putaran 1: 0 tinggi, 1 sedang (Keepin ditutup saat unduhan komponen kehilangan resume). Putaran 2: 0 tinggi, 1 sedang (Keepin ditutup saat pemeriksaan membuang paket terverifikasi). Putaran 3: 0 tinggi/sedang, 1 rendah. Semua diperbaiki dengan tes; satu rendah diterima (Sync gagal: berkas dibiarkan utuh) | `evidence/b1-01-reviews.md` |
| Uji mutasi | kode | 6 mutasi, semua tertangkap | `evidence/b1-01-reviews.md` |
| `isolated.py` Codex (beta.1) dan kontrol positif | **final beta.1 (afff8e6)** | start ×3 dan hapus data ×3: tidak ada berkas pengguna terhapus; semua berkas Keepin yang terbukti terhapus | `evidence/exe-isolated-beta1-afff8e6.txt` |
| Installer terisolasi, skrip lengkap (19 berkas pengguna) | simulasi afff8e6 | **56/56** | `evidence/installer-tests-sim-afff8e6.txt` |
| Installer FINAL: upgrade dari 0.4.9-test ke `Keepin-Setup-0.5.0-beta.1.exe` | **final beta.1 (afff8e6)** | **55/55** | `evidence/installer-tests-final-beta1-afff8e6.txt` |
| Pembaruan dan rollback nyata | simulasi afff8e6 | **19/19** | `evidence/e2e-apply-afff8e6.txt` |
| U24–U26 nyata (UI Automation, profil terisolasi) | **final beta.1 (afff8e6)** | **37/37** | `evidence/e2e-u24-u26-beta1-afff8e6.txt` |

Build 9d59b81 (sebelum putaran 3) juga lulus 56/56, 55/55, 19/19, 37/37
dan `isolated.py`; digantikan afff8e6 (`evidence/b1-checks.txt`).

### beta.1 pertama (RC4-01, f2e3771)

| Uji | Build | Hasil | Bukti |
| --- | --- | --- | --- |
| Reproduksi RC4-01 dengan `review_rc4_test.go` Codex sebelum perbaikan | kode 4863c0f (= kode RC.4) | `TestRC4RetryInSameSession` 3/3 gagal (kedua ukuran), sama dengan log Codex; tiga tes lain lulus | `evidence/rc4-01-reproduce-before.txt` |
| Empat tes REVIEW.md, ×3 | kode f2e3771 | 4/4 lulus 3/3, termasuk resume yang benar di sesi yang sama | `evidence/rc4-01-reproduce-after.txt` |
| Regresi RC.2 dan RC.3 Codex, ×3 | kode f2e3771 | 5/5 lulus 3/3 | `evidence/beta1-checks.txt` |
| Hapus, Nanti, Batal setelah putus di sesi yang sama; resume setelah dua kali putus; berhenti sebelum byte pertama | kode f2e3771 | lulus | `evidence/rc4-01-reviews.md` |
| Seluruh suite (28 paket + 87 tes komponen), vet | kode f2e3771 | lulus | `evidence/beta1-checks.txt` |
| Android ARM64 shared core | kode f2e3771 | 29 paket build dan vet; 21/21 binari tes tertaut | `evidence/beta1-checks.txt` |
| CI (vet/test/build, race) | 80663a4 … a45e8d8 | lihat `ci-runs.txt`: dua run race gagal karena batas waktu tes pada runner yang lambat; diperbaiki di tes (a45e8d8) | `evidence/ci-runs.txt` |
| Review independen, 2 putaran | kode | Putaran 1: 0 tinggi, 1 sedang, 2 rendah. Putaran 2: 0 tinggi/sedang, 1 rendah. Semua diperbaiki dengan tes yang gagal dulu, kecuali satu rendah yang diterima (Sync gagal: berkas dibiarkan, tidak dihapus) | `evidence/rc4-01-reviews.md` |
| Uji mutasi | kode | 12 mutasi, semua tertangkap | `evidence/rc4-01-reviews.md` |
| `isolated.py` Codex (RC.4) dan kontrol positif | **final beta.1** | start ×3 dan hapus data ×3: tidak ada berkas pengguna terhapus; semua berkas Keepin yang terbukti terhapus | `evidence/exe-isolated-beta1-f2e3771.txt` |
| Installer terisolasi, skrip lengkap (19 berkas pengguna) | simulasi f2e3771 | **56/56** | `evidence/installer-tests-sim-f2e3771.txt` |
| Installer FINAL: upgrade dari 0.4.9-test ke `Keepin-Setup-0.5.0-beta.1.exe` | **final beta.1** | **55/55** | `evidence/installer-tests-final-beta1-f2e3771.txt` |
| Pembaruan dan rollback nyata | simulasi f2e3771 | **19/19** | `evidence/e2e-apply-f2e3771.txt` |
| U24–U26 nyata (UI Automation, profil terisolasi) | **final beta.1** | **37/37** | `evidence/e2e-u24-u26-beta1-f2e3771.txt` |

### RC.4

| Uji | Build | Hasil | Bukti |
| --- | --- | --- | --- |
| Reproduksi RC3-01/RC3-02 dengan tes Codex sebelum perbaikan | kode 04d9424 (= kode RC.3) | 3/3 gagal: pengganti hilang saat start dan uninstall, 4 berkas mirip terhapus saat uninstall, 2 terhapus oleh `Load` | `evidence/rc3-reproduce-before.txt` |
| `isolated.py` Codex pada EXE RC.3 | **final RC.3** | sama dengan log Codex: 2 berkas terhapus setiap start, 5 setiap hapus data | `evidence/rc3-exe-before-after.txt` |
| Tes Codex RC.3 dan RC.2 setelah perbaikan | kode ada817a | 3/3 lulus | `evidence/rc3-reproduce-after.txt` |
| `isolated.py` Codex dan kontrol positif (`isolated_control.py`) | **final RC.4** | start ×3 dan hapus data ×3: tidak ada berkas pengguna yang terhapus; berkas Keepin yang terbukti (salinan sementara, unduhan yang terkonfirmasi, salinan log) terhapus | `evidence/exe-isolated-rc4.txt` |
| Seluruh tes unit/integrasi luring, gofmt, vet | ada817a | Lulus (lokal dan CI) | `evidence/ci-runs.txt` |
| Race detector (CI, Windows) | ada817a | Lulus pada 2 run | `evidence/ci-runs.txt` |
| Android ARM64 shared core | ada817a | 29 paket build dan vet; 21/21 binari tes tertaut (lokal dan CI) | `evidence/ci-runs.txt` |
| Installer terisolasi, skrip lengkap: pasang bersih, upgrade, pasang ulang, setup saat Keepin berjalan, pembaruan dan rollback di folder terpasang, 19 berkas pengguna (termasuk 5 nama mirip berkas sementara dan unduhan sebagian yang diganti di balik entri ledger terbuka), salinan sementara Keepin yang harus hilang saat start, yt-dlp nyata, sweep, Hapus yt-dlp lewat UI, tiga jalur uninstall | simulasi ada817a | **56/56**; berkas pengguna identik byte setelah setiap langkah | `evidence/installer-tests-sim-ada817a.txt` |
| Installer FINAL: upgrade dari 0.4.9-test ke `Keepin-Setup-0.5.0-rc.4.exe`, langkah yang sama, build tanpa kanal tidak memasang apa pun | **final RC.4** | **55/55**; berkas pengguna identik byte | `evidence/installer-tests-final-rc4.txt` |
| Pembaruan dan rollback nyata | simulasi ada817a | **19/19** | `evidence/e2e-apply-ada817a.txt` |
| U24–U26 nyata (UI Automation, profil terisolasi) | **final RC.4** | **37/37** | `evidence/e2e-u24-u26-rc4.txt` |
| Review independen, 3 putaran | kode | Putaran 1: 1 sedang, 5 rendah. Putaran 2: 1 sedang, 5 rendah. Putaran 3: 0 tinggi/sedang, 5 rendah. Semua diperbaiki dengan tes, kecuali tiga yang dicatat untuk Codex (§7) | `evidence/rc4-ledger-reviews.md` |
| Uji mutasi | kode | Setiap perbaikan RC.4 punya tes yang gagal bila perbaikannya dibuang (12 kelompok mutasi) | `evidence/rc4-ledger-reviews.md` |

Dicatat apa adanya:
- Satu run CI pada 608101a gagal di `TestHardStopDuringADownloadLeavesItProven`.
  Tes itu tidak stabil (reviewer mengukur 7/50): sisa body sering sudah
  di-buffer sebelum dibatalkan. Ditulis ulang di 9685934 dengan host yang
  menahan body; 30/30 lokal sesudahnya, CI hijau.
- Saat menulis tes konfirmasi awal, pembacaan `owned.json` berulang oleh
  tes membuat penggantian atomik Keepin gagal ("Access is denied"). Itu
  memperlihatkan risiko nyata (pemindai yang memegang berkas sebentar),
  dan karenanya pemindahan atomik kini dicoba ulang.
- Benchmark RC.4 Claude berjalan saat layar terkunci (§3); Codex
  kemudian mengukur metrik "menerima teks" dan jalur persiapan (§3).
- beta.1: satu tes lama diubah karena mengharapkan perilaku RC4-01
  (`TestAlteredPartialIsRefusedAndDropped`, rinciannya di
  `rc4-01-reviews.md`).
- beta.1 dibangun ulang (B1-01): lima tes lama yang menganggap awal
  terkonfirmasi membuktikan sisa berkas diubah (rinciannya di
  `b1-01-reviews.md`). Konsekuensi yang diterima: Keepin yang berhenti
  paksa di antara dua konfirmasi (crash, listrik padam, diakhiri lewat
  Task Manager) tidak lagi melanjutkan unduhan itu; berkasnya dibiarkan
  utuh dan unduhan mulai dari nol. Menutup Keepin secara normal tidak
  terdampak.
- Versi: menurut SemVer `0.5.0-beta.1` < `0.5.0-rc.4` ("beta" < "rc").
  Pemeriksa pembaruan tidak akan menawarkan beta.1 kepada RC. Ini tidak
  berpengaruh karena RC dibangun tanpa kanal. Installer memakai
  `ignoreversion` dan tidak menolak penurunan versi.

## 6. Yang belum terpenuhi untuk rilis publik

- **Authenticode:** tidak ada, sesuai keputusan pemilik (tanpa biaya).
  SmartScreen akan memperingatkan. Pengait penandatanganan tersedia dan
  mati secara bawaan.
- **Kanal rilis:** repositori rilis publik dan kunci produksi belum ada.
  RC dibangun tanpa kanal, jadi RC tidak memeriksa pembaruan.
- **RAM peluncuran pertama:** 76,03 MB dari folder baru (RC.4, Claude);
  Codex: P95 79,91 MB. Di atas 70 MB.
  Investigasi WPR memerlukan Administrator. Prosedurnya ada di
  `docs/phase5/WPR.md` dan `scripts/wpr-first-launch.ps1`, menunggu
  persetujuan pemilik.
- **Belum diuji:** Windows 10, akun standar terpisah, unduhan nyata dari
  halaman rilis, dan Narrator didengar langsung.
- **Tidak diukur ulang untuk beta.1:** benchmark sudah diverifikasi
  Codex pada RC.4 (§3).

## 7. Keputusan untuk pemilik dan risiko yang dicatat

- **Keputusan pemilik untuk RC.4 (21 Desember 2026):**
  1. Cache sementara per run untuk yt-dlp dan Deno dipertahankan.
  2. Cache lama yang kepemilikannya tidak terbukti dibiarkan, termasuk
     saat uninstall. Ini juga berlaku untuk salinan sementara format RC.3
     (`.<nama>-<acak>`) dan unduhan sebagian RC.3 tanpa bukti bagian
     terkonfirmasi: setelah upgrade keduanya tidak terbukti, jadi
     dibiarkan atau dipindah utuh ke `staging\kept\`.
  3. UI untuk `staging\kept\` ditunda.
  4. WPR menyusul.
  5. Feature freeze: RC.4 hanya memuat perbaikan.
- **Keputusan pemilik untuk beta.1 setelah review B1-01 (21 Desember
  2026):** perbaiki B1-01 saja; kecocokan sebagian bukan bukti
  kepemilikan seluruh berkas; pertahankan resume unduhan asli; tanpa
  fitur, perubahan UI, perubahan PRD atau benchmark ulang; build beta.1
  disiapkan ulang; tidak di-merge dan tidak dipublikasikan sebelum
  persetujuan.
- **Keputusan pemilik untuk beta.1 (21 Desember 2026):** perbaiki RC4-01
  saja; benchmark utama sudah diverifikasi Codex; tidak ada fitur atau
  perubahan desain; build v0.5.0-beta.1; tidak di-merge dan tidak
  dipublikasikan sebelum persetujuan.
- **Untuk Codex (dari review independen, tidak diubah):**
  - `keepin.log` dan `keepin.1.log` dirotasi dan dipangkas berdasarkan
    nama tetap dan waktu, dan folder `logs` tidak diperiksa sebagai
    junction. Ini berkas Keepin bernama tetap, setara `settings.json`;
    perilakunya sudah ada sebelum RC.3.
  - Selfupdate menangani `Keepin.exe.new`, `.prev` dan `.bad` di samping
    EXE berdasarkan nama tetap; juga sudah ada sebelum RC.3.
  - Bila `owned.json` tidak pernah bisa ditulis (misalnya read-only),
    setiap simpan yang gagal kini menunggu sekitar 350 ms karena dicoba
    ulang. Hanya pada pengaturan yang rusak.
- **Risiko tersisa:**
  - Bila `owned.json` terkunci lama oleh program lain saat Keepin mulai
    (misalnya pemindaian antivirus lebih dari sekitar 600 ms), ledger
    ditahan untuk sesi itu (penyimpanan kini dicoba ulang, tetapi
    pembacaan yang gagal tetap menahan ledger). Berkas yang dibuat pada sesi itu tidak bisa
    dibuktikan setelah restart, lalu dipindah ke `staging\kept\`.
    Tidak ada yang terhapus.
  - Selama yt-dlp diperbarui (Perbarui), pencarian ikut terkunci, dan
    refresh tautan lewat yt-dlp gagal sampai pembaruan selesai.
  - MyGo tidak menanggapi Restart Manager. Bila aplikasi lain memakai
    Restart Manager terhadap Keepin, jendela bisa tertutup tanpa proses
    berakhir (teramati sekali). Perlu dilaporkan ke MyGo.
  - Uninstall menjalankan `Keepin.exe -keepin-remove-data`. Build tanpa
    flag ini tidak pernah dipasang oleh installer ini.
- **Diperbaiki sebelumnya (RC.3, d080e45):** RC2-01/RC2-02, ledger
  `owned.json`, `staging\kept\`, cache per run, integrasi PR #7.
- **Diperbaiki sebelumnya (rc.2, 64d99dc):** setup tidak lagi mencari
  Keepin dari judul jendela; tanpa pengelola komponen gerbang tetap
  terkunci; UI tidak kehilangan perubahan status komponen; Batal
  dicatat sebagai Nanti.
