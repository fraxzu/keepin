# Laporan serah terima Phase 5 — Keepin Desktop (distribusi, release candidate)

```text
Keepin Desktop · Phase 5 · 0.5.0-rc.1 · 20 Desember 2026 · acuan PRD v1.4
Keputusan        Diserahkan kepada pemilik untuk persetujuan merge. Belum di-merge.
                 BUKAN rilis publik: tanpa Authenticode, kanal rilis belum dibuat,
                 WPR belum dijalankan (perlu Administrator).
Repositori       github.com/fraxzu/keepin (PRIVATE), branch feature/phase5-prep dari main fa0cac6
Artefak RC       build bersih commit 298f922, scripts\build.ps1 -Version 0.5.0-rc.1, tanpa kanal rilis
                 Keepin.exe                      20.483.584 B   caf37bc83ae33781397bc915749d0336d59de3aa1e637d02bcec98ba26908e94
                 Keepin-Setup-0.5.0-rc.1.exe      8.036.748 B   3b67b1968a1d40a9297bd7920596570e8cce7ce7d1027e8969198fd37a94aee7
                 Keepin-0.5.0-rc.1-portable.zip   8.186.134 B   f4506f9f26cf1676dc0befc4fce38887931781c08e116087103b518ee5b7f67e
                 (lokal, tidak di-commit; manifes contoh ditandatangani kunci UJI yang sudah dihapus)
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

## 2. Ukuran (artefak RC)

| Ukuran | Hasil | Target | Status |
| --- | --- | --- | --- |
| `Keepin.exe` | **20,48 MB** | ideal < 30, wajib < 50 | Lulus ideal |
| Installer (terukur, Inno Setup 6.7.4, LZMA2) | **8,04 MB** | ideal < 20, wajib < 30 | Lulus ideal |
| ZIP portable (EXE, lisensi, pemberitahuan) | **8,19 MB** | — | — |
| Unduhan wajib yt-dlp 2026.12.12 | **23,68 MB** | — | — |
| Instalasi dasar: folder aplikasi 25,02 MB (EXE, lisensi, uninstaller 4,45 MB) + yt-dlp 23,68 MB | **48,69 MB** | — | terukur |
| Instalasi dasar portable (berkas ZIP terurai + yt-dlp) | **44,23 MB** | — | terhitung dari berkas |
| Dengan semua komponen (+ FFmpeg 161,90 MB terpasang, unduhan 82,79 MB; + Deno 101,42 MB terpasang, unduhan 44,36 MB) | **312,02 MB** | — | terukur per komponen |
| Salinan rollback `Keepin.exe.prev` | **≈ 20,48 MB** (ukuran EXE sebelumnya) | — | terukur di uji pembaruan |
| Puncak saat pembaruan (unduhan + `.new` sebelum swap) | **≈ +40,97 MB** sementara, unduhan dihapus setelah terpasang | — | terhitung |
| Cache yt-dlp (`cache\`) | **0 B** terukur pada uji nyata (jalur native cukup); bila cadangan YouTube berjalan, yt-dlp menyimpan JSON fungsi pemutar, **estimasi < 1 MB** | — | estimasi |
| `settings.json`, `queue.json`, `components.json`, `logs\` | < 1 KB masing-masing pada uji; log maks 5 MB (PRD 10.1) | — | terukur |

Pembanding milik pemilik, MixMusic v0.5.14 x64: EXE 77,52 MB, installer
21,13 MB, ZIP 28,13 MB.

## 3. Performa (artefak RC, mesin pengembang)

| Ukuran | Hasil | Target | Status |
| --- | --- | --- | --- |
| Waktu buka, yt-dlp siap, 20 kali (A/B dengan build sebelumnya, beban sistem median 8 %, maks 46 %) | RC: median **353 ms**, P95 **515 ms**, maks 582 ms. Build lama pada kondisi sama: 333 / 533 / 565 ms | ideal P95 < 500, wajib < 1.000 | Lulus wajib; P95 lewat ideal 15 ms saat ada lonjakan beban |
| Waktu buka sesi sebelumnya (build 68042fa, beban median 10 %) | median 328 ms, P95 344 ms | | rujukan |
| Jalur persiapan, profil baru, sampai **Pasang & Lanjutkan** aktif, 10 kali | median **287 ms**, P95 **439 ms**, maks 439 ms | ideal < 500 | Lulus ideal |
| RAM privat idle, yt-dlp siap, 4 run | **58,66–59,32 MB**. Build lama pada kondisi sama: 58,90–58,99 MB. Pagi hari pada mesin yang sama: 49,7–50,5 MB | < 70 MB | Lulus |
| CPU idle | **0–0,0112 %** | < 1 % | Lulus |
| Peluncuran PERTAMA dari folder baru | **80,23 MB** (build lama 92,72 MB pada run pertamanya) | pengecualian sementara | Melampaui 70 MB, dicatat terpisah (§6) |

Kenaikan RAM idle sekitar 9 MB antara pagi dan sore terjadi juga pada
build lama dalam A/B bergantian. Itu keadaan mesin, bukan perubahan kode.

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

## 5. Pengujian

| Uji | Hasil | Bukti |
| --- | --- | --- |
| Seluruh tes unit/integrasi luring, gofmt, vet | Lulus | lokal dan CI |
| Race detector (CI, Windows) | Lulus pada setiap push branch ini | `evidence/ci-runs.txt` |
| Android ARM64 shared core | 28 paket build dan vet; 20 binari tes tertaut | lokal dan CI |
| U24–U26 nyata (Keepin.exe, UI Automation, profil terisolasi) | **38/38**: Nanti diingat, tanpa koneksi atau proses yt-dlp saat terkunci; Batal; pemasangan terverifikasi melanjutkan pencarian tepat sekali; Hapus mencabut izin dan mengunci lagi; idle 60 detik tanpa proses anak; berkas hilang meminta Perbaiki | `evidence/e2e-u24-u26.log` |
| Pembaruan dan rollback nyata (build kanal uji) | **19/19**: build tanpa kanal tidak memasang apa pun; dipasang saat ditutup; ditandai sehat; rollback | `evidence/e2e-apply-51f17f0.log` |
| Installer terisolasi (U18) | **58/58**: pasang bersih, upgrade, pasang ulang, setup saat Keepin berjalan, pembaruan dan rollback di folder terpasang, uninstall senyap dengan dan tanpa hapus data, uninstall interaktif *Yes*, berkas pengguna di dalam dan luar profil, tanpa sisa proses, entri atau shortcut; profil asli tidak pernah dibuat | `evidence/installer-tests.log` |
| Manifes contoh bertanda tangan kunci uji | Ditandatangani dan diverifikasi; klien 0.4.0 menerimanya | folder RC `test-signing/` |
| Uji mutasi | Setiap perbaikan hasil review punya tes yang gagal bila perbaikannya dibuang | log mutasi di scratchpad |
| Review independen | Pembaruan dan alat rilis: 16 temuan, semua bug diperbaiki. Onboarding 68042fa: 9 temuan, diperbaiki. Gerbang v1.4, dataclean dan installer: lihat §7 | `evidence/*.md` |

## 6. Yang belum terpenuhi untuk rilis publik

- **Authenticode:** tidak ada, sesuai keputusan pemilik (tanpa biaya).
  SmartScreen akan memperingatkan. Pengait penandatanganan tersedia dan
  mati secara bawaan.
- **Kanal rilis:** repositori rilis publik dan kunci produksi belum ada.
  RC dibangun tanpa kanal, jadi RC tidak memeriksa pembaruan.
- **RAM peluncuran pertama:** 80,23 MB dari folder baru, di atas 70 MB.
  Investigasi WPR memerlukan Administrator. Prosedurnya ada di
  `docs/phase5/WPR.md` dan `scripts/wpr-first-launch.ps1`, menunggu
  persetujuan pemilik.
- **Belum diuji:** Windows 10, akun standar terpisah, unduhan nyata dari
  halaman rilis, dan Narrator didengar langsung.

## 7. Temuan dan risiko yang dicatat

- MyGo tidak menanggapi Restart Manager. Setup kini menutup Keepin lewat
  `WM_CLOSE` dan menunggu prosesnya. Bila aplikasi lain memakai Restart
  Manager terhadap Keepin, jendela bisa tertutup tanpa proses berakhir
  (teramati sekali). Perlu dilaporkan ke MyGo.
- Bila pengelola komponen gagal dibuat (misalnya data folder tidak ada),
  gerbang yt-dlp tidak aktif, karena tanpa pengelola yt-dlp juga tidak
  bisa dipasang.
- Hasil review independen atas commit 32330ac, 22478ca, 21bac35 dan
  298f922 ditambahkan di bawah setelah selesai.
