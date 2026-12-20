# Laporan serah terima Phase 5 — Keepin Desktop (distribusi, release candidate)

```text
Keepin Desktop · Phase 5 · 0.5.0-rc.4 · 21 Desember 2026 · acuan PRD v1.4.1
Keputusan        Diserahkan untuk review akhir Codex. Belum di-merge (PR #8).
                 Kandidat terakhir sebelum beta; feature freeze.
                 BUKAN rilis publik: tanpa Authenticode, kanal rilis belum dibuat,
                 WPR belum dijalankan (perlu Administrator).
Repositori       github.com/fraxzu/keepin (PRIVATE), branch feature/phase5-prep;
                 main 06d6a53 (PR #7 sudah di-merge dan diintegrasikan, bbb02cb)
Artefak RC.4     build FINAL dari commit bersih ada817a (vcs.modified=false),
                 scripts\build.ps1 -Version 0.5.0-rc.4, tanpa kanal rilis
                 Keepin.exe                      20.616.704 B   f59167c8f03b4e6334211199b604a9a60d3e6317e898722a01cbe2d0d23bb940
                 Keepin-Setup-0.5.0-rc.4.exe      8.076.043 B   8326d373ee3791c8856642e4baed5a9217814454cd67b0bb129125b7e6e692b3
                 Keepin-0.5.0-rc.4-portable.zip   8.242.748 B   eb64e38a94be3c4e4acfc33aeea7a35008a0ab5995689422388611a13e5a04c8
                 test-signing/manifest.json                     e08ca5e5c4b7e5a0033bb54532af75d96248989245dcd327acec61d201cfc355
                 (lokal, tidak di-commit; manifes contoh ditandatangani kunci UJI yang sudah dihapus)
                 Commit setelah ada817a hanya dokumen dan bukti; kode artefak = ada817a.
Digantikan       RC.3 (d080e45) karena RC3-01/RC3-02; rc.2 (64d99dc); rc.1 (298f922)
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

## 2. Ukuran (artefak RC.4)

| Ukuran | Hasil | Target | Status |
| --- | --- | --- | --- |
| `Keepin.exe` | **20,62 MB** (RC.3: 20,59) | ideal < 30, wajib < 50 | Lulus ideal |
| Installer (terukur, Inno Setup 6.7.4, LZMA2) | **8,08 MB** | ideal < 20, wajib < 30 | Lulus ideal |
| ZIP portable (EXE, lisensi, pemberitahuan) | **8,24 MB** | — | — |
| Unduhan wajib yt-dlp 2026.12.12 | **23,68 MB** | — | — |
| Instalasi dasar: folder aplikasi 25,15 MB (terukur pada installer RC.4: EXE, lisensi, uninstaller 4,45 MB) + yt-dlp 23,68 MB | **48,83 MB** | — | terukur |
| Instalasi dasar portable (berkas ZIP terurai + yt-dlp) | **44,36 MB** | — | terhitung dari berkas |
| Dengan semua komponen (+ FFmpeg 161,90 MB terpasang, unduhan 82,79 MB; + Deno 101,42 MB terpasang, unduhan 44,36 MB) | **312,15 MB** | — | terukur per komponen |
| Salinan rollback `Keepin.exe.prev` | **≈ 20,62 MB** (ukuran EXE sebelumnya) | — | terukur di uji pembaruan |
| Puncak saat pembaruan (unduhan + `.new` sebelum swap) | **≈ +41,23 MB** sementara; unduhan dihapus setelah terpasang (kini juga unduhan dari rc.2, §4) | — | terhitung |
| Cache yt-dlp dan Deno | **0 B** di profil: sejak RC.3 tiap run memakai folder sementara sendiri di `%TEMP%` yang dihapus setelah run (§7) | — | terukur |
| `owned.json` (ledger berkas Keepin) | < 2 KB pada uji (satu entri per berkas yang dibuat Keepin; unduhan yang berjalan menambah ukuran dan hash bagian yang terkonfirmasi) | — | terukur |
| `staging\kept\` | 0 B kecuali ada berkas yang tidak bisa dibuktikan milik Keepin di jalur yang Keepin perlukan; tidak dihapus otomatis (§7) | — | — |
| `settings.json`, `queue.json`, `components.json`, `logs\` | < 1 KB masing-masing pada uji; log maks 5 MB (PRD 10.1) | — | terukur |

Pembanding milik pemilik, MixMusic v0.5.14 x64: EXE 77,52 MB, installer
21,13 MB, ZIP 28,13 MB.

## 3. Performa (artefak RC.4, mesin pengembang)

Saat RC.4 diukur, **layar Windows sedang terkunci** (`LogonUI.exe` dan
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
| Integrasi PR #7 | Konflik `model.go` dan `tools_test.go` diselesaikan dengan mempertahankan kedua perilaku dan kedua tes; Deno siap memicu cari ulang tepat sekali dan tidak melewati gerbang yt-dlp (`TestDenoReadyDoesNotBypassTheGate`) | bbb02cb |

## 5. Pengujian

Build **simulasi** adalah build uji dari commit yang sama dengan versi
`-test`/`-e2e` dan kanal uji. Build **final** adalah artefak RC.4 di
atas. Semua uji distribusi diulang dari ada817a setelah perbaikan
terakhir.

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
- Benchmark RC.4 berjalan saat layar terkunci (§3); metrik "menerima teks"
  dan jalur persiapan perlu diulang.

## 6. Yang belum terpenuhi untuk rilis publik

- **Authenticode:** tidak ada, sesuai keputusan pemilik (tanpa biaya).
  SmartScreen akan memperingatkan. Pengait penandatanganan tersedia dan
  mati secara bawaan.
- **Kanal rilis:** repositori rilis publik dan kunci produksi belum ada.
  RC dibangun tanpa kanal, jadi RC tidak memeriksa pembaruan.
- **RAM peluncuran pertama:** 76,03 MB dari folder baru (RC.4), di atas 70 MB.
  Investigasi WPR memerlukan Administrator. Prosedurnya ada di
  `docs/phase5/WPR.md` dan `scripts/wpr-first-launch.ps1`, menunggu
  persetujuan pemilik.
- **Belum diuji:** Windows 10, akun standar terpisah, unduhan nyata dari
  halaman rilis, dan Narrator didengar langsung.
- **Belum diukur ulang untuk RC.4:** waktu buka sampai kolom menerima
  teks dan jalur persiapan, karena layar terkunci saat pengukuran (§3).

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
