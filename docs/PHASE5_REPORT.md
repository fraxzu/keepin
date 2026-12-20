# Laporan serah terima Phase 5 — Keepin Desktop (distribusi, release candidate)

```text
Keepin Desktop · Phase 5 · 0.5.0-rc.3 · 20 Desember 2026 · acuan PRD v1.4
Keputusan        Diserahkan untuk review akhir Codex. Belum di-merge (PR #8).
                 BUKAN rilis publik: tanpa Authenticode, kanal rilis belum dibuat,
                 WPR belum dijalankan (perlu Administrator).
Repositori       github.com/fraxzu/keepin (PRIVATE), branch feature/phase5-prep;
                 main 06d6a53 (PR #7 sudah di-merge dan diintegrasikan, bbb02cb)
Artefak RC.3     build FINAL dari commit bersih d080e45 (vcs.modified=false),
                 scripts\build.ps1 -Version 0.5.0-rc.3, tanpa kanal rilis
                 Keepin.exe                      20.589.568 B   00584675a516ef03e984120f1ccd70f76afcdc6a42d1bf11dbbe97d8df6d92c4
                 Keepin-Setup-0.5.0-rc.3.exe      8.067.010 B   2641244838b04eb7f5796d76bd5464a23003b1ae0d47ee84c3c39d8605879f76
                 Keepin-0.5.0-rc.3-portable.zip   8.228.744 B   e1c9a1b968ed0cf35ad78d0cc8d37e9e8ad1e8e28d787bdc78d6f1d877b6aa7d
                 test-signing/manifest.json                     07fa317a0f32facff3e9a312303e814f68cadfb0b1484b91268d289a80253aa8
                 (lokal, tidak di-commit; manifes contoh ditandatangani kunci UJI yang sudah dihapus)
                 Commit setelah d080e45 hanya dokumen dan bukti; kode artefak = d080e45.
Digantikan       rc.2 (64d99dc) karena RC2-01/RC2-02; rc.1 (298f922)
MB desimal (1 MB = 1.000.000 byte), PRD 12.1.
```

## 1. Ringkasan

Phase 5 menyiapkan distribusi gratis sesuai keputusan pemilik dan PRD v1.4:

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

## 2. Ukuran (artefak RC.3)

| Ukuran | Hasil | Target | Status |
| --- | --- | --- | --- |
| `Keepin.exe` | **20,59 MB** | ideal < 30, wajib < 50 | Lulus ideal |
| Installer (terukur, Inno Setup 6.7.4, LZMA2) | **8,07 MB** | ideal < 20, wajib < 30 | Lulus ideal |
| ZIP portable (EXE, lisensi, pemberitahuan) | **8,23 MB** | — | — |
| Unduhan wajib yt-dlp 2026.12.12 | **23,68 MB** | — | — |
| Instalasi dasar: folder aplikasi 25,12 MB (terukur pada installer RC.3: EXE, lisensi, uninstaller 4,45 MB) + yt-dlp 23,68 MB | **48,80 MB** | — | terukur |
| Instalasi dasar portable (berkas ZIP terurai + yt-dlp) | **44,33 MB** | — | terhitung dari berkas |
| Dengan semua komponen (+ FFmpeg 161,90 MB terpasang, unduhan 82,79 MB; + Deno 101,42 MB terpasang, unduhan 44,36 MB) | **312,12 MB** | — | terukur per komponen |
| Salinan rollback `Keepin.exe.prev` | **≈ 20,59 MB** (ukuran EXE sebelumnya) | — | terukur di uji pembaruan |
| Puncak saat pembaruan (unduhan + `.new` sebelum swap) | **≈ +41,18 MB** sementara; unduhan dihapus setelah terpasang (kini juga unduhan dari rc.2, §4) | — | terhitung |
| Cache yt-dlp dan Deno | **0 B** di profil: sejak RC.3 tiap run memakai folder sementara sendiri di `%TEMP%` yang dihapus setelah run (§7) | — | terukur |
| `owned.json` (ledger berkas Keepin) | < 2 KB pada uji (satu entri per berkas yang dibuat Keepin) | — | terukur |
| `staging\kept\` | 0 B kecuali ada berkas yang tidak bisa dibuktikan milik Keepin di jalur yang Keepin perlukan; tidak dihapus otomatis (§7) | — | — |
| `settings.json`, `queue.json`, `components.json`, `logs\` | < 1 KB masing-masing pada uji; log maks 5 MB (PRD 10.1) | — | terukur |

Pembanding milik pemilik, MixMusic v0.5.14 x64: EXE 77,52 MB, installer
21,13 MB, ZIP 28,13 MB.

## 3. Performa (artefak RC.3, mesin pengembang)

| Ukuran | Hasil | Target | Status |
| --- | --- | --- | --- |
| Waktu buka, yt-dlp siap, 20 kali (beban sistem median 14 %, maks 29 %) | median **304 ms**, P95 **358 ms**, maks 383 ms | ideal P95 < 500, wajib < 1.000 | Lulus ideal |
| A/B bergantian 15 pasang, rc.2 vs RC.3 (beban median 15 %) | rc.2 median 313 ms (P95 699); RC.3 median **307 ms** (P95 457) | — | Tidak ada regresi dari ledger |
| Jalur persiapan, profil baru, sampai **Pasang & Lanjutkan** aktif, 10 kali | median **256 ms**, P95 **415 ms**, maks 415 ms | ideal < 500 | Lulus ideal |
| RAM privat idle, yt-dlp siap, 4 run | **58,63–58,77 MB** | < 70 MB | Lulus |
| CPU idle | **0 %** pada 4 run | < 1 % | Lulus |
| Peluncuran PERTAMA dari folder baru | **79,84 MB** (rc.2: 80,43 MB) | pengecualian sementara | Melampaui 70 MB, dicatat terpisah (§6) |

Waktu buka RC.3 lebih tinggi daripada rc.2 pagi tadi (233/286 ms). A/B
bergantian pada kondisi yang sama menunjukkan rc.2 dan RC.3 setara
(313 vs 307 ms median), jadi bedanya keadaan mesin, bukan kode. Codex
sebelumnya mengukur P95 580 ms pada beban 86–93 %. Bukti:
`evidence/bench-rc3.txt`; sebelumnya `bench-rc2.txt`, `bench-rc1.txt`,
`bench-ab-*.txt`.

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
| Integrasi PR #7 | Konflik `model.go` dan `tools_test.go` diselesaikan dengan mempertahankan kedua perilaku dan kedua tes; Deno siap memicu cari ulang tepat sekali dan tidak melewati gerbang yt-dlp (`TestDenoReadyDoesNotBypassTheGate`) | bbb02cb |

## 5. Pengujian

Build **simulasi** adalah build uji dari commit yang sama dengan versi
`-test`/`-e2e` dan kanal uji. Build **final** adalah artefak RC.3 di
atas. Semua uji distribusi diulang dari d080e45 setelah perbaikan
terakhir.

| Uji | Build | Hasil | Bukti |
| --- | --- | --- | --- |
| Reproduksi RC2-01/RC2-02 dengan tes Codex sebelum perbaikan | kode 0d2ebbe (sebelum b9d7571) | 3/3 gagal: media pengguna terhapus di staging, bin dan cache | `evidence/rc2-reproduce-before.txt` |
| Tes Codex setelah perbaikan, beserta kontrolnya | kode | 3/3 lulus | `evidence/rc2-reproduce-after.txt` |
| Seluruh tes unit/integrasi luring, gofmt, vet | d080e45 | Lulus (lokal dan CI) | `evidence/ci-runs.txt` |
| Race detector (CI, Windows) | d080e45 | Lulus pada 2 run | `evidence/ci-runs.txt` |
| Android ARM64 shared core | d080e45 | 29 paket build dan vet; 21/21 binari tes tertaut (lokal dan CI) | `evidence/ci-runs.txt` |
| Installer terisolasi, skrip lengkap: pasang bersih, upgrade, pasang ulang, setup saat Keepin berjalan, pembaruan dan rollback di folder terpasang, 13 berkas pengguna (profil, staging, bin, cache, updates, luar profil, folder aplikasi), yt-dlp nyata, sweep saat start, Hapus yt-dlp lewat UI, uninstall senyap dengan/tanpa hapus data, uninstall interaktif | simulasi d080e45 | **55/55**; berkas pengguna identik byte setelah setiap langkah | `evidence/installer-tests-sim-d080e45.txt` |
| Installer FINAL: upgrade dari 0.4.9-test ke `Keepin-Setup-0.5.0-rc.3.exe`, pasang ulang, setup saat berjalan, build tanpa kanal tidak memasang apa pun, berkas pengguna, sweep, Hapus, tiga jalur uninstall | **final RC.3** | **54/54**; berkas pengguna identik byte | `evidence/installer-tests-final-rc3.txt` |
| Pembaruan dan rollback nyata | simulasi d080e45 | **19/19**, termasuk unduhan yang sudah dipasang terhapus | `evidence/e2e-apply-d080e45.txt` |
| U24–U26 nyata (UI Automation, profil terisolasi) | **final RC.3** | **37/37** | `evidence/e2e-u24-u26-rc3.txt` |
| Review independen ledger, 3 putaran | kode | Putaran 1: 3 tinggi, 2 sedang. Putaran 2: 1 sedang. Putaran 3: 5 rendah. Semua diperbaiki dengan tes, kecuali yang diserahkan ke pemilik (§7) | `evidence/rc3-ledger-reviews.md` |
| Uji mutasi | kode | Setiap perbaikan RC.3 utama punya tes yang gagal bila perbaikannya dibuang | `evidence/rc3-ledger-reviews.md` |

Dicatat apa adanya:
- Uji e2e pembaruan pada 493ddd2 menemukan bug nyata (18/19, §4). Bug
  itu diperbaiki di d080e45.
- Run e2e pertama pada d080e45 gagal di dua tempat:
  - Langkah 0 uji pembaruan: build tanpa kanal diberi versi
    `0.5.0-nochannel`. Menurut semver, versi itu lebih baru daripada
    tawaran `0.5.0-e2e.2`, sehingga unduhan yang ditanam dengan benar
    dihapus sebagai basi. Build diberi versi `0.5.0-e2e.0`, dan langkah
    itu kini menguji kasus yang lebih ketat: tawaran yang memang lebih
    baru.
  - U25 "Batal saat memasang": tombol Batal tidak ditemukan tepat
    waktu, dan Keepin uji tertinggal berjalan. Proses itu ditutup lewat
    PID-nya, dan pengulangan lulus 37/37.
- Satu run CI pada 8663e38 gagal di `TestHistoryScreen`. Tes itu tidak
  menunggu pemeriksaan berkas hilang yang berjalan di luar thread
  jendela. Tesnya diperbaiki di f90308c.

## 6. Yang belum terpenuhi untuk rilis publik

- **Authenticode:** tidak ada, sesuai keputusan pemilik (tanpa biaya).
  SmartScreen akan memperingatkan. Pengait penandatanganan tersedia dan
  mati secara bawaan.
- **Kanal rilis:** repositori rilis publik dan kunci produksi belum ada.
  RC dibangun tanpa kanal, jadi RC tidak memeriksa pembaruan.
- **RAM peluncuran pertama:** 79,84 MB dari folder baru (RC.3), di atas 70 MB.
  Investigasi WPR memerlukan Administrator. Prosedurnya ada di
  `docs/phase5/WPR.md` dan `scripts/wpr-first-launch.ps1`, menunggu
  persetujuan pemilik.
- **Belum diuji:** Windows 10, akun standar terpisah, unduhan nyata dari
  halaman rilis, dan Narrator didengar langsung.

## 7. Keputusan untuk pemilik dan risiko yang dicatat

- **Keputusan yang diminta:**
  1. *Cache per run:* yt-dlp dan Deno tidak lagi menyimpan cache di
     profil. Setiap run memakai folder sementara yang dihapus sesudahnya,
     jadi tidak ada berkas cache yang bisa tercampur dengan berkas
     pengguna. Akibatnya, setiap pencarian cadangan YouTube lewat yt-dlp
     memuat ulang data pemutar, dan Deno mengompilasi ulang. Pilihan
     lain: cache tetap di profil yang dicatat di ledger.
  2. *`staging\kept\`:* berkas yang tidak bisa dibuktikan milik Keepin
     tetapi menempati jalur yang Keepin perlukan dipindah utuh ke sini
     dan tidak pernah dihapus otomatis, termasuk saat uninstall. Folder
     ini belum ditampilkan di UI. Pilihannya: tampilkan di Pengaturan
     dengan *Buka folder*, atau biarkan.
  3. *PRD 10.1* belum menyebut `owned.json`, `updates\` dan
     `staging\kept\`. PRD milik Codex dan tidak diubah di sini.
  4. *Sisa dari rc.1/rc.2:* berkas cache lama di `cache\` dan berkas
     staging buatan versi sebelum ada ledger tidak bisa dibuktikan,
     jadi tetap ada setelah uninstall dengan hapus data. Ini sesuai
     aturan RC2-01 (lebih baik tertinggal daripada menghapus milik
     pengguna).
- **Risiko tersisa:**
  - Bila `owned.json` terkunci lama oleh program lain saat Keepin mulai
    (misalnya pemindaian antivirus lebih dari sekitar 600 ms), ledger
    ditahan untuk sesi itu. Berkas yang dibuat pada sesi itu tidak bisa
    dibuktikan setelah restart, lalu dipindah ke `staging\kept\`.
    Tidak ada yang terhapus.
  - Selama yt-dlp diperbarui (Perbarui), pencarian ikut terkunci, dan
    refresh tautan lewat yt-dlp gagal sampai pembaruan selesai.
  - MyGo tidak menanggapi Restart Manager. Bila aplikasi lain memakai
    Restart Manager terhadap Keepin, jendela bisa tertutup tanpa proses
    berakhir (teramati sekali). Perlu dilaporkan ke MyGo.
  - Uninstall menjalankan `Keepin.exe -keepin-remove-data`. Build tanpa
    flag ini tidak pernah dipasang oleh installer ini.
- **Diperbaiki sebelumnya (rc.2, 64d99dc):** setup tidak lagi mencari
  Keepin dari judul jendela; tanpa pengelola komponen gerbang tetap
  terkunci; UI tidak kehilangan perubahan status komponen; Batal
  dicatat sebagai Nanti.
