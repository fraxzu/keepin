# Laporan investigasi Android 0.2.5

22 Desember 2026. Untuk pemilik proyek dan reviewer berikutnya. Yang
diselidiki: mengapa Keepin Android sering mendapat "YouTube meminta
verifikasi bahwa kamu bukan bot", sedangkan Windows lebih sering berhasil.

## Kesimpulan

- **Pemicu keputusan YouTube belum diketahui.** Tidak ada bug Keepin yang
  terbukti menyebabkan `LOGIN_REQUIRED`, dan 0.2.5 tidak menjamin YouTube
  akan menerima pemeriksaan.
- Penolakan terjadi tanpa MyGo dan tanpa kode aplikasi Android. Engine Go
  yang sama, dijalankan langsung di HP, juga ditolak.
- Lima cacat Keepin terbukti lewat tes. Tiga membuat Keepin bertanya ke
  YouTube lebih sering dari yang perlu, satu membuat pemeriksaan macet
  70 detik setelah koneksi mati diam-diam. Semuanya diperbaiki.

## Percobaan pembanding, pukul 13.40 WIB

Film Creative Commons Sintel (Blender), engine yang sama, detik yang sama,
masing-masing satu kali dan tidak diulang setelah ditolak.

| | Windows | HP, engine tanpa aplikasi |
| --- | --- | --- |
| Sesi pengunjung | baru | baru |
| HTTP, TLS, jalur | HTTP/2 200, TLS 1.3, IPv4 | HTTP/2 200, TLS 1.3, IPv4 |
| DNS | 8 IPv4, 0 IPv6 | 8 IPv4, 8 IPv6 |
| IP publik | sama | sama |
| Jawaban player | `OK` | `LOGIN_REQUIRED` |

Satu pasangan tidak membuktikan bahwa HP selalu ditolak. Windows juga
ditolak pukul 13.07 untuk video yang diterimanya pukul 12.57. Pukul 14.48,
video Sintel yang sama diterima di HP lewat Keepin 0.2.5, dengan proses baru
dan VPN aktif. Sesi, waktu dan jalur jaringan berubah bersamaan, jadi hasil itu
tidak menunjukkan mana yang berpengaruh dan bukan bukti bahwa 0.2.5
menghilangkan penolakan.

## Hipotesis

| Hipotesis | Cara uji | Hasil | Keyakinan |
| --- | --- | --- | --- |
| MyGo atau kode Android pemicunya | Engine sebagai program biasa di HP | Tetap ditolak. Tidak diperlukan untuk memunculkan gejala | Tinggi |
| Permintaan HP berbeda dari Windows | Server perekam lokal: ClientHello, SETTINGS HTTP/2, header, isi | Sama. Urutan header diacak Go pada setiap eksekusi | Tinggi |
| IP publik berbeda | Dua layanan cek IP, empat permintaan per perangkat | Sama | Tinggi |
| IPv6 atau DNS pemicunya | Kode sumber Go dan jalur koneksi | Go di Android meminta semua alamat, Windows tidak. Koneksi tetap IPv4 | Tinggi bahwa bukan pemicu |
| VPN di HP | `dumpsys connectivity` | VPN aktif sejak 13.34 tanpa rute default. Panel mencatat Wi-Fi saat penolakan 13.09 | Sedang bahwa bukan pemicu |
| Activity dibuat ulang memutus kolom tautan | Kode sumber MyGo | View hidup di proses, bukan di Activity | Tinggi bahwa bukan masalah |
| Penilaian sesi, laju, atau reputasi IP oleh YouTube | Tidak bisa diuji dari klien | Cocok dengan data. Maintainer yt-dlp menyebut ketiganya | Belum terbukti |
| Beda tumpukan TCP Android dan Windows dinilai server | Tidak diuji | Tidak akan disamarkan, karena itu berarti menghindari pemeriksaan | Belum terbukti |

Sesi yang ditolak tetap dipakai sampai proses berakhir atau enam jam. Proses
Android bisa hidup lama, sedangkan setiap perintah CLI Windows memulai sesi
baru. Ini bisa membuat Android tampak lebih sering gagal. Mengganti sesi
setelah penolakan dilarang PRD 6.1, jadi perilaku ini tidak diubah.

## Cacat yang diperbaiki

| Cacat | Bukti sebelum | Sesudah |
| --- | --- | --- |
| Koneksi HTTP/2 yang mati diam-diam dipakai semua percobaan ulang | Macet 70 detik lalu "offline", padahal koneksi baru berfungsi | Koneksi diuji dan diganti. Setelah HP tidur, mulai dari koneksi baru |
| URL video dan audio diperbarui sendiri-sendiri | 2 permintaan player | 1 |
| Hasil cek dibuang setelah 2 menit, setelah tiap unduhan, dan saat Android melaporkan jaringan yang sama | Pengguna harus cek ulang | Berlaku sampai 1 jam selama URL masih berlaku, tidak dibuang oleh laporan jaringan |
| Unduhan yang menunggu jaringan baru mencoba lagi sampai 2 menit kemudian | Hanya memakai jadwal | Lanjut saat internet terdeteksi, dengan jarak minimal 15 detik |
| Menunggu akhir jawaban terbaca sebagai pembatalan | Data tersimpan bisa terhapus | Dianggap jaringan putus, data tetap |

Panel diagnostik juga dilipat setelah cek berhasil, karena mendorong tombol
"Unduh video" ke bawah layar. Panel tetap terbuka bila cek gagal.

Review independen juga menemukan satu celah di perbaikan itu sendiri sebelum
dibangun: trek kedua bisa mengulang permintaan yang baru saja ditolak. Kini
penolakan disimpan untuk kedua trek dan ada tesnya.

Go dinaikkan dari 1.27.4 ke 1.27.5. `govulncheck` menemukan empat kerentanan
di `net/http` dan `encoding/json` yang terjangkau dari kode Keepin.

## Autentikasi dan jalur resmi

- [YouTube Data API](https://developers.google.com/youtube/v3/docs/videos)
  tidak punya metode untuk mengunduh video, juga untuk video sendiri. OAuth
  tidak mengubahnya, jadi login Google tidak menyelesaikan masalah ini.
- Untuk unggahan sendiri tersedia
  [YouTube Studio dan Google Takeout](https://support.google.com/youtube/answer/56100).
  Penggunaan offline yang diizinkan ada di aplikasi YouTube dengan Premium.
- [Kebijakan API](https://developers.google.com/youtube/terms/developer-policies)
  melarang mengunduh atau menyimpan konten tanpa persetujuan tertulis serta
  memakai API yang tidak terdokumentasi. Ini risiko tingkat pemilik yang
  perlu diputuskan sebelum beta publik.

## Dependensi

| Komponen | Keputusan |
| --- | --- |
| Go 1.27.5 | Dipakai, karena perbaikan keamanan yang terjangkau |
| MyGo v1.0.0-beta.14 | Ditunda. Menambah TalkBack dan teks Bagikan, tetapi tidak memperbaiki masalah ini. Uji di branch terpisah |
| Pustaka baru | Tidak ada |

[MixMusic](https://github.com/fzn0x/mixmusic), NewPipe, Seal dan YTDLnis
berlisensi GPL-3.0. Hanya gagasannya yang dibandingkan, tanpa menyalin kode.

## Log Xiaomi

Aplikasi lain [melaporkan](https://github.com/yhdmgf/AiVerse/issues/466)
kesalahan cast `miuix.toolbar` yang sama. Kolom EditText sejak 0.2.4
menghindarinya. Untuk catatan `windowConfiguration`, Translate dan Classify,
tidak ditemukan pernyataan resmi Xiaomi. Riwayat keluar aplikasi di HP tidak
mencatat crash atau ANR sejak dipasang.

## Hasil uji 0.2.5

"Server lokal" berarti aplikasi uji terpisah (`id.my.keepin.qa`) dengan kode
yang sama, tetapi bertanya ke server YouTube tiruan di komputer.

| Uji | Windows | Emulator API 36, server lokal | HP Android 15 |
| --- | --- | --- | --- |
| Tes Go semua paket | PASS (1) | NOT TESTED | PASS (2) |
| `go vet`, race detector, `govulncheck` | PASS (3) | – | – |
| Cek YouTube asli | PASS 13.40, FAIL 13.07 | NOT TESTED | PASS 14.48, FAIL 13.40 (4) |
| Unduh dari YouTube asli | NOT TESTED | NOT TESTED | PASS, 48,9 MB di latar belakang |
| 360p, 480p, 720p, 1080p | – | PASS 360p dan 480p | PASS 480p, 720p, 1080p (server lokal) |
| M4A | – | PASS | NOT TESTED |
| Jeda dan lanjut dari data tersimpan | PASS (tes) | PASS | PASS (server lokal) |
| Layar mati | – | NOT TESTED | PASS, 40 detik, sambil mengisi daya |
| Proses dimatikan, lalu lanjut | PASS (tes) | PASS | NOT TESTED di 0.2.5 |
| Jaringan putus, lanjut sendiri | PASS (tes) | PASS, 11 detik setelah tersambung | NOT TESTED |
| URL kedaluwarsa | PASS (tes) | PASS, satu permintaan player | NOT TESTED |
| Verifikasi manusia di tengah unduhan | PASS (tes) | PASS, tidak diulang, data tetap | BLOCKED, tidak bisa dipicu |
| Penyimpanan penuh | PASS (tes) | PASS | NOT TESTED |
| Dua antrean, batal, hapus | PASS (tes) | PASS, tanpa sisa berkas | NOT TESTED di 0.2.5 |
| Galeri, Putar, Bagikan | – | PASS | PASS di 0.2.0 |
| Target Bagikan dan notifikasi | – | PASS | PASS |
| Pasang di atas 0.2.4 | – | – | PASS, antrean dan berkas utuh |
| Android 8–14, data seluler | – | – | BLOCKED, tidak ada perangkat |

1. Paket `components` gagal sekali karena batas waktu saat komputer sibuk
   membangun APK. Tiga tes yang gagal lulus saat diulang sendiri. Paket itu
   tidak bergantung pada kode yang diubah.
2. Paket transfer, jobs, engine dan youtube, sebagai biner ARM64 dengan Go
   1.27.4, sebelum perbaikan dari review.
3. Race detector pada engine, jobs, transfer, youtube, keepin-mobile dan
   phone. `govulncheck` dengan Go 1.27.5: 0 kerentanan terjangkau.
4. FAIL pukul 13.40 berasal dari engine tanpa aplikasi.

## APK

`dist/android/keepin-0.2.5.apk`, 18.508.232 byte, versionCode 205, ARM64,
minSdk 26, targetSdk 36. SHA-256
`643deca149e20d6ac30410fa7d8de6281f0a0e28a545000a32b6f451a255b288`.
Tanda tangan v2 dengan sertifikat debug yang sama dengan 0.2.4, zipalign 16 KB
lulus. Dibangun sebelum perubahan terakhir di-commit, jadi metadata Go
menyebut `9bfdf53` modified. Hanya untuk pengujian.

## Yang tersisa

- YouTube masih bisa menolak kapan saja, di kedua platform.
- Titik lanjut dicatat per potongan 2 MB. Setelah proses mati, paling banyak
  satu potongan per trek diunduh ulang, walau angka "tersimpan" di layar
  sudah menghitungnya.
- Bila satu video punya banyak format, "Unduh video" tetap perlu digulir.
- Saat menunggu jaringan, foreground service dan wake lock tetap aktif, paling
  lama enam jam.
- Baris koneksi menulis "VPN" selama VPN menyala, juga bila VPN itu hanya
  membawa sebagian lalu lintas. Saat diuji, rute internet HP tetap Wi-Fi.
