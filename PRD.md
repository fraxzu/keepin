# Keepin Desktop untuk Windows

**Dokumen kebutuhan produk (PRD) · v1.4.1 · 21 Desember 2026**

| Atribut | Keputusan |
| --- | --- |
| Produk | Keepin Desktop, aplikasi Windows pendamping [keepin.my.id](https://keepin.my.id/) |
| Status | Acuan pengembangan Phase 1–5. Implementasi dan kelulusan setiap fase perlu dibuktikan terpisah. |
| Sasaran awal | Windows x64, distribusi `Keepin.exe` dan installer per pengguna |
| Klarifikasi v1.4.1 | §10.1 merinci penyimpanan dan perlindungan berkas untuk pengujian U18. |
| Keputusan v1.4 | yt-dlp wajib untuk pencarian dan unduhan di kelima platform. Pengguna dapat menunda pemasangan dan tetap mengakses data lokal. Target ukuran dan waktu buka mengikuti K07. |
| Keputusan v1.3 | Tampilkan resolusi MP4 yang tersedia untuk video aktif. Ganti label generik “Tertinggi” dengan angka resolusi setelah format diketahui. |
| Keputusan v1.2 | Pemilik menetapkan Go + MyGo native untuk UI Windows. |
| Penanggung jawab | Pemilik proyek memutuskan lingkup dan rilis. Claude (Opus) mengerjakan implementasi. Codex meninjau secara independen. |
| Kanal rilis yang direncanakan | `keepin.my.id/desktop` dan GitHub Releases |

**Janji produk** — Tempel satu tautan, lihat apa yang akan disimpan, lalu pilih kualitas. Tempel beberapa tautan sekaligus, dan Keepin langsung mengantrekannya dengan kualitas bawaan. Pengguna tetap bisa memasukkan tautan berikutnya sambil melihat unduhan yang sedang berjalan.

**Cara membaca dokumen ini** — Keputusan pemilik di bagian 1 berlaku untuk seluruh fase. Nilai yang diberi label *usulan* adalah titik awal untuk implementasi dan pengujian. Semua contoh judul, ukuran media, dan progres pada rancangan layar bersifat ilustratif.

## Isi

1. [Keputusan produk dan tanggung jawab](#1-keputusan-produk-dan-tanggung-jawab)
2. [Pengguna dan ukuran keberhasilan](#2-pengguna-dan-ukuran-keberhasilan)
3. [Cakupan dan prioritas](#3-cakupan-dan-prioritas)
4. [Alur pengguna](#4-alur-pengguna)
5. [Rancangan UI dan UX](#5-rancangan-ui-dan-ux)
6. [Aturan media dan kualitas](#6-aturan-media-dan-kualitas)
7. [Arsitektur dan stack teknis](#7-arsitektur-dan-stack-teknis)
8. [Antrean dan pemulihan](#8-antrean-dan-pemulihan)
9. [Komponen dan pembaruan](#9-komponen-dan-pembaruan)
10. [Data lokal dan privasi](#10-data-lokal-dan-privasi)
11. [Pesan dan penanganan kegagalan](#11-pesan-dan-penanganan-kegagalan)
12. [Performa dan metode benchmark](#12-performa-dan-metode-benchmark)
13. [Tahap pengembangan dan review](#13-tahap-pengembangan-dan-review)
14. [Uji penerimaan dan rilis](#14-uji-penerimaan-dan-rilis)
15. [Risiko dan keputusan terbuka](#15-risiko-dan-keputusan-terbuka)

## 1. Keputusan produk dan tanggung jawab

### 1.1 Keputusan pemilik

| ID | Ketentuan yang harus dipenuhi |
| --- | --- |
| K01 | Satu tautan mendapat pratinjau. Beberapa tautan, satu per baris, otomatis masuk antrean dengan kualitas bawaan. Antrean tetap terlihat dari layar utama. |
| K02 | yt-dlp wajib terpasang dan terverifikasi sebelum pencarian atau unduhan, termasuk YouTube. Tawarkan pemasangan saat pembukaan pertama. FFmpeg dan Deno opsional. Tampilkan ukuran dan minta izin terpisah sekali per komponen. Tampilkan progres, verifikasi asal dan SHA-256, serta ingat pilihan. Pengaturan menyediakan Pasang, Perbarui, Perbaiki dan Hapus. |
| K03 | Gunakan [skill resmi Astryx by Meta](https://astryx.atmeta.com/docs/cli-skill-places) untuk merancang dan meninjau UI. Terapkan pola desainnya secara native dengan Go dan MyGo (`github.com/egoist/mygo/ui`), tanpa WebView atau Electron. Media diambil dan diproses pada komputer pengguna. |
| K04 | Jalur utama YouTube memakai player API dari Go dengan profil klien `visionos`. yt-dlp menjadi cadangan YouTube dan jalur utama TikTok, Instagram, Facebook, serta X. |
| K05 | Go dan `mp4ff` menggabungkan video dan audio menjadi MP4 progresif dengan durasi benar dan `moov` di depan. FFmpeg khusus MP3. Deno khusus jalur cadangan yt-dlp yang membutuhkannya. |
| K06 | Riwayat dan pengaturan menggunakan JSON dengan penulisan atomik. Tidak ada SQLite. |
| K07 | Target ideal dan batas wajib berturut-turut untuk EXE < 30 dan < 50 MB, installer < 20 dan < 30 MB, serta waktu buka P95 < 500 ms dan < 1 detik. RAM privat saat diam < 70 MB dan CPU saat diam < 1%. Lihat [metode ukur](#12-performa-dan-metode-benchmark). |
| K08 | Urutan pengerjaan mengikuti Phase 1 hingga 5. Setiap fase diserahkan untuk review kode dan pengukuran ulang sebelum dinyatakan lulus. |

### 1.2 Pembagian kerja

| Pihak | Wewenang dan hasil kerja |
| --- | --- |
| Pemilik proyek | Menyetujui perubahan produk, pengecualian target, sumber distribusi, dan keputusan rilis. |
| Claude (Opus) | Memegang seluruh implementasi dari Phase 1 hingga rilis, termasuk engine, UI MyGo, antrean, riwayat, pembaruan otomatis, installer, signing, pengujian dan perbaikan temuan. |
| Codex | Menulis hanya `PRD.md` di folder Desktop. Setelah tiap fase selesai, membaca kode, mengulang benchmark secara independen dan melaporkan temuan kepada pemilik. Seluruh salinan kerja dan artefak review berada di luar folder proyek. Tidak membuat, mengubah, atau menghapus kode Desktop. |

### 1.3 Batas dengan Keepin Web

Keepin Desktop mengunduh media langsung dari platform sumber tanpa bergantung pada layanan Keepin Web. Riwayat unduhan tetap tersimpan di komputer pengguna. Koneksi internet diperlukan untuk mengakses platform dan mengunduh komponen yang disetujui pengguna.

Konfigurasi dan operasional Keepin Web berada di luar lingkup proyek Desktop.

## 2. Pengguna dan ukuran keberhasilan

Pengguna utama ialah orang yang sudah memiliki tautan ke video atau audio yang boleh mereka simpan. Di PC, mereka sering berpindah antara peramban, obrolan, File Explorer, dan folder kerja. Mereka ingin mengetahui kualitas, ukuran berkas, tujuan simpan, dan apakah proses benar-benar selesai.

| Situasi | Hasil yang dicari | Bukti keberhasilan |
| --- | --- | --- |
| Satu video dari obrolan | Mengenali isi sebelum menyimpan | Judul, durasi, format dan tujuan cukup jelas untuk memilih dalam satu layar. |
| Daftar materi milik sendiri | Menempel beberapa tautan tanpa memilih format satu per satu | Semua baris valid tercatat berurutan. Baris bermasalah dapat diperbaiki tanpa mengulang daftar. |
| Koneksi terbatas | Mengetahui biaya data sebelum memasang alat tambahan | Ukuran terlihat sebelum izin dan komponen yang tidak diperlukan tidak diunduh. |
| Memindahkan video ke ponsel | Memutar, menggeser posisi, dan melihat durasi di galeri | MP4 memiliki audio yang sesuai dan durasinya terbaca di Windows serta galeri Android yang diuji. |
| Laptop terputus dari jaringan | Mengetahui pekerjaan mana yang aman dilanjutkan | Progres tidak hilang tanpa penjelasan. Hasil akhir tidak rusak atau menimpa berkas lama. |

**Ukuran keberhasilan produk yang diusulkan untuk uji beta**

- Sedikitnya 9 dari 10 peserta baru berhasil menyimpan video pertama dan menemukan berkas tanpa dibantu. Catat kegagalan akibat UI secara terpisah dari penolakan platform.
- Pada kumpulan uji yang dibekukan sebelum pengujian, sedikitnya 90% tautan yang memenuhi syarat per platform menghasilkan berkas valid. Gunakan minimal 10 contoh berizin per platform. Laporkan pembilang, penyebut, kegagalan akses, jalur utama dan cadangan, serta tanggal uji.
- Dalam pengujian antrean, 100% baris nonkosong mempunyai hasil yang dapat ditelusuri. Tidak ada penimpaan berkas, hasil senyap akibat salah gabung, atau pemasangan komponen tanpa izin.
- Lima target performa pada bagian 12 diuji dengan build rilis. Angka dikumpulkan dari pengujian lokal dan sesi beta sukarela. Aplikasi tidak mengirim telemetri penggunaan.

## 3. Cakupan dan prioritas

**P0** wajib untuk v1. **P1** merupakan penyempurnaan setelah alur wajib stabil. Dukungan platform berlaku untuk konten yang dapat diakses tanpa login dan diizinkan untuk diunduh. Tautan publik saja tidak membuktikan izin penggunaan. Ikuti ketentuan tiap layanan, termasuk [ketentuan YouTube](https://www.youtube.com/static?template=terms).

| ID | Prioritas | Kebutuhan | Fase siap diuji |
| --- | --- | --- | --- |
| F01 | P0 | Terima tautan tunggal atau teks berbagi, kenali platform, tampilkan pratinjau, kualitas dan ukuran jika tersedia. | 1–3 |
| F02 | P0 | Simpan video MP4 bersuara dan audio yang tersedia, termasuk MP3 sesuai permintaan. | 1–3 |
| F03 | P0 | Pilih folder, beri nama yang aman, cegah penimpaan, dan sorot berkas di Explorer. | 2 |
| F04 | P0 | UI MyGo mengikuti [panduan Astryx untuk Keepin](#59-penerapan-skill-astryx-di-mygo), mendukung bahasa Indonesia dan Inggris, tema sistem, terang dan gelap, serta alur lengkap dengan papan ketik. | 2 |
| F05 | P0 | Dukung YouTube, TikTok, Instagram, Facebook dan X lewat jalur yang disepakati. | 3 |
| F06 | P0 | Siapkan yt-dlp pada pembukaan pertama, kendalikan akses ke pencarian dan unduhan, serta kelola izin, versi, progres, perbaikan dan ruang penyimpanan tiap komponen. | 3 dan 5 |
| F07 | P0 | Antrekan otomatis daftar multibaris, tampilkan progres, jeda jika didukung, lanjutkan, ulangi, dan batalkan per item. | 4 |
| F08 | P0 | Simpan antrean yang bisa dipulihkan, riwayat lokal yang bisa dihapus, dan preferensi pengguna. | 4 |
| F09 | P0 | Sediakan EXE mandiri, installer, pembaruan otomatis terverifikasi, pemulihan versi, dan penandatanganan rilis. | 5 |
| F10 | P1 | Ubah urutan dengan seret, batasi kecepatan, pilih beberapa pekerjaan, dan notifikasi Windows opsional. | Setelah v1 |

**Di luar v1** — Akun Keepin, sinkronisasi awan, pembacaan clipboard di latar, login platform, impor cookie, konten privat atau berproteksi, siaran langsung, unduh satu kanal atau playlist, pengubahan resolusi video, serta aplikasi macOS, Linux, dan seluler. Satu baris mewakili satu media. Postingan berisi beberapa video meminta tautan video yang spesifik.

## 4. Alur pengguna

### 4.1 Satu tautan cepat

1. Saat membuka Keepin, periksa kesiapan yt-dlp secara lokal sesuai bagian 4.3. Jika sudah siap, fokus langsung pada **Tempel tautan** dan tampilkan folder tujuan. Tidak perlu akun.
2. Tekan `Ctrl+V` atau **Tempel**. Baca clipboard hanya atas tindakan pengguna. Kenali platform secara lokal. Jika yt-dlp siap, cari informasi setelah tempel, atau lewat **Cari** dan `Enter` untuk teks ketikan. Jika belum siap, simpan input tanpa menghubungi platform.
3. Jika perlu alat tambahan, tampilkan permintaan izin pada area hasil. Setelah pemasangan terverifikasi, pencarian yang sama berlanjut tanpa perlu menempel ulang.
4. Periksa judul, durasi dan gambar. Pilih tab **Video** atau **Audio**, lalu pilih kualitas melalui daftar atau baris format. Ubah folder bila perlu. Satu tombol **Unduh** di dekat pemilih kualitas membuat satu pekerjaan.
5. Ringkasan di bawah langsung memperlihatkan pekerjaan baru. Kolom siap dipakai kembali. Cegah klik ganda membuat pekerjaan kedua untuk pilihan yang sama. Memilih tautan lain tidak membatalkan unduhan aktif.
6. Setelah verifikasi berkas berhasil, tampilkan **Selesai** dan **Buka folder**. File Explorer menyorot hasil. Keepin tidak memutar media otomatis.

### 4.2 Banyak tautan dalam sekali tempel

Gunakan teks clipboard asli sebelum kontrol input satu baris meratakan karakter baris baru. Pisah `CRLF` dan `LF`, bersihkan spasi, abaikan baris kosong, lalu hitung baris yang memuat tautan. Pilih alur massal jika sedikitnya dua baris memuat URL, termasuk URL yang platformnya tidak didukung. Satu tautan dengan keterangan beberapa baris tetap mengikuti alur tunggal. Dalam alur massal, tandai baris nonkosong tanpa URL agar bisa diperbaiki.

| Isi tempelan | Respons |
| --- | --- |
| Satu tautan dikenal | Mulai pratinjau. Tunggu pengguna memilih format. |
| Dua atau lebih tautan pada baris berbeda | Secara otomatis buat satu pekerjaan per baris valid dalam urutan asli. Terapkan salinan kualitas dan folder bawaan saat ditempel. Mulai tanpa dialog konfirmasi massal. |
| Baris campuran | Masukkan semua tautan valid. Tampilkan baris bermasalah beserta nomor asli dan alasan. Sediakan **Perbaiki** dan **Abaikan**. |
| Tautan identik dengan pekerjaan yang belum selesai | Tetap buat baris. Tandai **Duplikat** dan tawarkan **Unduh lagi** atau **Lewati** agar bandwidth tidak terpakai dua kali tanpa sengaja. |
| Beberapa URL dalam satu baris | Tandai baris tersebut dengan **Pisahkan tautan, satu per baris**. Baris lain tetap diproses. |
| Komponen belum siap | Antrekan item valid. Seluruh platform menunggu yt-dlp. Untuk FFmpeg atau Deno, hanya item yang memerlukannya yang menunggu. Tampilkan satu permintaan per komponen. |

**Contoh penerimaan** — Lima baris berisi satu video YouTube, dua video TikTok berbeda, satu baris kosong dan satu domain tidak didukung. Pengguna melihat *3 masuk antrean · 1 perlu diperiksa*. Jika yt-dlp belum ada, ketiga item menunggu satu pemasangan bersama. Setelah verifikasi berhasil, jalankan item yang siap sesuai batas paralel. YouTube tetap memakai Go terlebih dahulu.

**Aturan tambahan yang diusulkan** — Kualitas awal ialah MP4 bersuara hingga 1080p. Tampilkan preferensi aktif di layar utama dan berikan akses untuk mengubahnya sebelum menempel daftar. Seseorang yang memilih 720p di Pengaturan mendapat batas 720p untuk tempelan berikutnya. Mengubah preferensi tidak mengubah pekerjaan yang sudah masuk. Daftar panjang diproses bertahap agar layar tetap responsif. Sediakan **Batalkan kelompok ini** untuk menghentikan item yang belum selesai tanpa menghapus hasil yang sudah disimpan.

### 4.3 Komponen pertama

**yt-dlp wajib untuk pencarian dan unduhan.** Tidak perlu menjalankan proses yt-dlp untuk memeriksa instalasi saat membuka aplikasi. Periksa versi, berkas dan integritasnya secara lokal sebelum membuka akses. Selama pemeriksaan, tampilkan status yang jelas. Jangan menjalankan proses komponen saat diam.

1. Pada profil baru, tampilkan [layar persiapan](#56-contoh-permintaan-pemasangan) dengan pilihan bahasa, **Pasang & Lanjutkan** dan **Nanti**. Unduh hanya setelah ada persetujuan. Satu persetujuan mencakup satu komponen dari penerbit yang disetujui.
2. **Nanti** mengingat penundaan. Pengaturan, Riwayat, daftar antrean, serta berkas yang sudah diunduh tetap dapat diakses. Pengguna dapat menempel tautan dan melihat status *Menunggu yt-dlp* dengan aksi **Pasang**. Jangan menampilkan permintaan berulang saat aplikasi dibuka kembali.
3. Selama yt-dlp belum siap, tahan pencarian metadata, pratinjau jaringan, transfer baru, coba lagi dan kelanjutan transfer di semua jalur UI dan antrean. Berlaku juga untuk YouTube native, hasil lama dan antrean yang dipulihkan. Tidak ada pilihan “Pakai YouTube dulu” atau “Lanjut 360p”.
4. Setelah pemasangan atau perbaikan terverifikasi, lanjutkan tepat sekali hanya permintaan aktif yang menunggu komponen tersebut. Pakai tautan terbaru. Jangan memulai pekerjaan yang dibatalkan, dijeda atau masih memerlukan persetujuan lain. Untuk pemulihan setelah keluar, ikuti bagian 4.4.
5. Bila gagal, tawarkan **Coba lagi** dan **Nanti**. Bila dibatalkan, hentikan transaksi bersama dan pertahankan input. Tanpa versi valid, fitur tetap terkunci sampai komponen siap. Jika pembaruan gagal dan versi sebelumnya tetap valid, pertahankan versi tersebut.

**Komponen opsional**

Pengguna yang memilih MP3 melihat alasan FFmpeg diperlukan, nama penerbit paket, versi, ukuran unduhan, dan ruang terpasang jika diketahui. **Pasang** meneruskan tugas setelah verifikasi. **Nanti** mengembalikan pilihan format atau menahan item terkait. Persetujuan untuk FFmpeg tidak memberi izin untuk yt-dlp atau Deno.

Jika dua komponen dibutuhkan, tampilkan rincian dan keputusan terpisah untuk masing-masing. Minta komponen kedua hanya bila masih dibutuhkan. Lihat [aturan izin dan pemasangan](#9-komponen-dan-pembaruan).

### 4.4 Koneksi putus atau aplikasi ditutup

- Ketika jaringan putus, tampilkan posisi terakhir dan alasan menunggu. Saat jaringan kembali, lanjutkan hanya jika sumber dan posisi byte masih cocok.
- Jika pengguna menutup jendela saat ada pekerjaan, tawarkan **Tetap di sini** atau **Simpan antrean dan keluar**. Jelaskan pekerjaan yang perlu dimulai ulang. Pilihan aman mendapat fokus awal.
- Saat dibuka kembali, tampilkan jumlah pekerjaan tertunda dengan aksi **Lanjutkan** dan **Lihat antrean**. Tunggu tindakan pengguna sebelum memakai bandwidth lagi. Jeda yang dipilih pengguna tetap dihormati.
- Jika aplikasi sebelumnya berhenti mendadak, periksa berkas sementara dan berkas akhir sebelum menjadwalkan ulang. Satu pekerjaan tidak boleh menghasilkan dua salinan akibat pemulihan.

## 5. Rancangan UI dan UX

**Acuan untuk Opus dan reviewer** — Sebelum mengerjakan layar baru atau mengubah interaksi, gunakan [skill Astryx](#59-penerapan-skill-astryx-di-mygo). Ikuti struktur layar di bawah dan pertahankan identitas visual Keepin Web.

### 5.1 Struktur jendela

Arah visual mengikuti Keepin Web. Kolom tempel tetap menjadi pusat perhatian. Navigasi samping berisi **Unduh**, **Antrean**, **Riwayat**, dan **Pengaturan**. Gunakan bilah judul Windows, tombol jendela standar, dan dialog pemilihan folder bawaan. Tidak ada panel promosi atau angka statistik dekoratif.

Layar **Unduh** terdiri dari kolom tautan yang menetap di atas, area hasil yang dapat digulir, dan ringkasan antrean yang menetap di bawah. Dalam keadaan kosong, ringkasan tetap mengajarkan cara menempel banyak tautan. Pada layar **Antrean**, daftar lengkap menggantikan ringkasan.

### 5.2 Layar awal

Contoh berikut menunjukkan keadaan siap setelah verifikasi yt-dlp. Untuk profil baru, lihat bagian 5.6.

```text
┌────────────────────────────────────────────────────────────────────────────┐
│ Keepin                                                             ─  □  × │
├────────────────────────────────────────────────────────────────────────────┤
│   Unduh       │  Unduh dari tautan                                         │
│   Antrean     │                                                            │
│   Riwayat     │  ( Tempel tautan di sini             [Tempel] [Cari] )     │
│               │                                                            │
│               │  YouTube    TikTok    Instagram    Facebook    X           │
│               │                                                            │
│               │  Satu tautan untuk memilih kualitas.                       │
│               │  Tempel beberapa tautan, satu per baris, untuk antrean.    │
│               │                                                            │
│               │  Simpan ke   Unduhan › Keepin                   [Ubah]     │
│   Pengaturan  │  Kualitas antrean   MP4 · hingga 1080p          [Ubah]     │
├────────────────────────────────────────────────────────────────────────────┤
│   Antrean kosong                                      [Lihat antrean]      │
└────────────────────────────────────────────────────────────────────────────┘
```

Pengguna melihat folder dan kualitas bawaan sebelum menempel. Keterangan platform bersifat informatif. Saat platform dikenali, label yang cocok ikut disorot. Bila pencarian memerlukan waktu, tampilkan kerangka hasil dengan aksi **Batal**. Mengubah input membatalkan pencarian lama. Respons terlambat tidak boleh menggantikan hasil yang lebih baru.

### 5.3 Hasil dan antrean yang selalu terlihat

```text
┌────────────────────────────────────────────────────────────────────────────────────┐
│ Keepin                                                                  ─  □  ×    │
├────────────────────────────────────────────────────────────────────────────────────┤
│   Unduh       │  ( YouTube   youtu.be/…                  [Hapus] [Tempel] [Cari] ) │
│   Antrean  3  │  Kualitas  [MP4 · 1080p ▾]        H.264 · 30 fps · ≈124 MB [Unduh] │
│   Riwayat     │  ┌──────────────┐  Pagi di Pasar Beringharjo                       │
│               │  │   Gambar     │  YouTube · 04:32                                 │
│               │  │   pratinjau  │  Unduhan › Keepin                         [Ubah] │
│               │  └──────────────┘                                                  │
│               │                                                                    │
│               │  [Video]   Audio                                                   │
│               │  MP4 · 1080p    1920 × 1080    H.264       ≈124 MB     [Terpilih]  │
│               │  MP4 · 720p     1280 × 720     H.264        ≈68 MB        [Pilih]  │
│   Pengaturan  │  MP4 · 360p     640 × 360      H.264        ≈24 MB        [Pilih]  │
├────────────────────────────────────────────────────────────────────────────────────┤
│   Antrean · 1 aktif · 2 menunggu                              [Lihat antrean]      │
│   Jalan sore.mp4   ━━━━━━━━━━━─────────  55%   3,2 MB/dtk    00:18    [Jeda]       │
└────────────────────────────────────────────────────────────────────────────────────┘
```

- Pertahankan gambar dalam rasio asli dengan ruang netral di sisi yang kosong. Judul maksimal dua baris. Sediakan judul utuh melalui fokus, arah penunjuk, dan pembaca layar. Gagal memuat gambar tidak memblokir hasil.
- Urutkan format video dari resolusi terbesar. Tampilkan kelas resolusi, dimensi, wadah, codec, estimasi ukuran dan **Pilih** atau **Terpilih**. Pilihan baris dan pemilih kualitas saling mengikuti. Memilih baris tidak memulai transfer. Pertahankan satu tombol **Unduh** yang bisa dijangkau pada jendela sempit.
- Saat pratinjau aktif, tampilkan resolusi aktual pada pilihan MP4 untuk video itu. Jika ada pemilih kualitas di konteks ini, gunakan daftar format yang sama dengan baris pratinjau. Hindari entri ganda saat pilihan otomatis dan batas kualitas mengarah ke format yang sama. Mengganti atau menghapus tautan segera mengosongkan hasil sebelumnya.
- Jika ukuran belum diketahui, tampilkan **Ukuran belum diketahui**. Saat mengunduh gunakan jumlah data yang telah diterima tanpa persen atau sisa waktu palsu.
- Area bawah menampilkan satu pekerjaan aktif, jumlah menunggu, jumlah yang perlu tindakan, dan akses satu klik ke antrean lengkap. Masalah yang membutuhkan keputusan harus tetap terlihat ketika hasil digulir.

### 5.4 Antrean lengkap

```text
┌────────────────────────────────────────────────────────────────────────────┐
│ Antrean                 [Semua]  Aktif  Perlu tindakan  Selesai            │
├────────────────────────────────────────────────────────────────────────────┤
│ Jalan sore.mp4         Mengunduh · 55% · 3,2 MB/dtk        [Jeda] [Batal]  │
│ Teh hangat.mp4         Menunggu yt-dlp                    [Tinjau] [Batal] │
│ Kelas keramik.mp4      Menunggu giliran                           [Batal]  │
│ Suasana kota.m4a       Selesai                              [Buka folder]  │
├────────────────────────────────────────────────────────────────────────────┤
│ Tempelan terakhir      3 masuk antrean · 1 perlu diperiksa   [Lihat baris] │
└────────────────────────────────────────────────────────────────────────────┘
```

Pertahankan urutan baris saat progres berubah. Setiap baris memuat judul atau nama sementara, tahap, kualitas, tujuan, serta tindakan yang memang tersedia. **Detail** membuka nama lengkap, ukuran, alasan kegagalan dan aksi pemulihan. Saat pekerjaan selesai, jangan menggeser fokus ke baris lain. Setelah baris dihapus, fokus berpindah ke tetangga terdekat.

### 5.5 Riwayat dan Pengaturan

**Riwayat** mengelompokkan hasil berhasil per tanggal dengan pencarian judul dan penyaring platform. Tampilkan format, ukuran, waktu selesai dan **Buka folder**. Jika berkas dipindahkan, tampilkan **Berkas tidak ditemukan** dan **Hapus catatan**. **Bersihkan riwayat** menyatakan jumlah catatan dan menjelaskan bahwa media tetap ada. Saat kosong gunakan *Unduhan yang selesai akan muncul di sini*.

**Pengaturan** menyimpan preferensi ketika diubah. Tampilkan kesalahan simpan dan kembalikan tampilan ke nilai yang benar-benar tersimpan bila penulisan gagal.

| Kelompok | Kontrol | Bawaan yang diusulkan |
| --- | --- | --- |
| Unduhan | Folder, kualitas antrean, jumlah pekerjaan aktif | Folder Unduhan Windows dalam subfolder `Keepin`, MP4 hingga 1080p, 2 pekerjaan |
| Tampilan | Sistem, Terang, Gelap. Daftar bahasa: Indonesia, Inggris, Spanyol, Rusia, Hindi, Portugis (Brasil) dan Tionghoa Sederhana, masing-masing dengan namanya sendiri. Teks yang belum diterjemahkan tampil dalam bahasa Inggris. Nuansa warna: Keepin, Laut, Hutan, Senja, Anggrek. **Ikuti gambar video**. Jenis huruf: Figtree, Nunito, Lora, Atkinson Hyperlegible, JetBrains Mono, Comic Neue atau font perangkat. Di Windows, tata letak Antrean dan Riwayat: Tenang, Ringkas, Galeri | Ikuti tema sistem, Indonesia, nuansa Keepin, ikuti gambar mati, Figtree, Tenang |
| Komponen | Beri yt-dlp label **Wajib**. Tampilkan ukuran, penerbit, versi terpasang dan tersedia, izin, progres, Pasang, Perbarui, Perbaiki dan Hapus sesuai keadaan. | Profil baru menunggu persetujuan yt-dlp. FFmpeg dan Deno opsional. |
| Privasi | Simpan riwayat, hapus riwayat, tinjau data sementara | Riwayat lokal aktif, tanpa telemetri |
| Pembaruan | Periksa sekarang, pembaruan otomatis, catatan rilis, versi aplikasi | Periksa setiap kali dibuka, pasang saat aman |
| Tentang | Versi, lisensi, sumber paket, bantuan, ketentuan penggunaan | Bisa membaca versi dan lisensi secara luring |

### 5.6 Contoh permintaan pemasangan

```text
┌──────────────────────────────────────────────────────────────────┐
│ Siapkan Keepin untuk mengunduh                                   │
├──────────────────────────────────────────────────────────────────┤
│ Keepin memerlukan yt-dlp untuk mendukung berbagai platform dan   │
│ menyediakan pilihan kualitas video yang lebih lengkap.           │
│ Penerbit paket   yt-dlp/yt-dlp                  Versi 2026.12.12 │
│ Unduhan          23,7 MB                        Windows x64      │
│ Ruang terpasang  23,7 MB                        Wajib            │
│ Cukup pasang sekali. Kelola komponennya di Pengaturan.           │
├──────────────────────────────────────────────────────────────────┤
│                                [Nanti]  [Pasang & Lanjutkan]     │
└──────────────────────────────────────────────────────────────────┘
```

Ukuran dan versi di atas hanya contoh. Ambil angka aktual dari manifes yang disetujui. Tampilkan daftar bahasa seperti di Pengaturan serta identitas penerbit. Sesudah persetujuan, tampilkan *Mengunduh 8,2 dari 23,7 MB* → *Memeriksa berkas* → *Siap*, persentase saat total diketahui dan aksi **Batal**. Sampaikan perubahan kepada pembaca layar. Saat gagal, pertahankan pesan dan aksi pemulihan di tempat yang sama.

### 5.7 Spesifikasi visual

Rujukan identitas adalah `DESIGN.md`, `web/styles.css`, dan `web/index.html` di proyek Keepin Web. Logo berupa panah unduh dalam persegi membulat. Tampilan bawaan bergaya monokrom hangat, dengan kontrol membulat, garis tipis, dan warna pastel untuk status. Font bawaannya Figtree lokal beserta lisensinya, dengan cadangan Segoe UI untuk karakter yang belum tercakup.

Pengguna dapat mengganti tampilan bawaan itu, di Windows dan Android:

- **Nuansa** — selain monokrom Keepin ada Laut, Hutan, Senja dan Anggrek, masing-masing terang dan gelap (`internal/ui/theme.go`). Warna status sama di semua nuansa.
- **Ikuti gambar video** — bawaan mati. Palet mengambil warna utama gambar video yang dibuka, atau yang sedang diunduh (`internal/pictures/hue.go`, `internal/ui/accent.go`). Gambar abu-abu atau tanpa gambar memakai nuansa pilihan. Warna dari gambar tidak disimpan.
- **Jenis huruf** — Figtree, Nunito, Lora, Atkinson Hyperlegible, JetBrains Mono, Comic Neue atau font perangkat (`internal/ui/fonts.go`), semua font bawaan berlisensi SIL OFL. Di Android, `internal/varfont` mengambil tiap ketebalan dari font variabel.

Di Android, pilihan format berupa ubin berukuran sama dalam baris yang rata. Tabel berikut adalah warna nuansa Keepin.

| Peran | Terang | Gelap |
| --- | --- | --- |
| Latar | `#FFFFFF` | `#121211` |
| Panel navigasi | `#F4F3F1` | `#1A1918` |
| Permukaan hasil | `#FFFFFF` | `#222120` |
| Teks utama | `#15110C` | `#EDE8DF` |
| Teks sekunder | `#5F5A53` | `#A8A29A` |
| Tombol utama dan teksnya | `#15110C` / `#FFFFFF` | `#E6E3DD` / `#15110C` |
| Teks status berhasil | `#1E6B32` | `#9FDDAE` |
| Teks peringatan | `#7A5A06` | `#F0D481` |
| Teks kesalahan | `#B3261E` | `#FF9A90` |

**Ukuran awal yang diusulkan** — Jendela 960 × 680 dp, lebar navigasi 184 dp, jarak konten 24 dp, ritme 4 dan 8 dp. Judul 26 sp semitebal, subjudul 18 sp, isi 15 sp dan metadata 13 sp. Angka progres menggunakan lebar tetap. Kontrol minimal 40 dp, sudut area hasil 20 dp dan gambar 14 dp. Tombol dan kolom tautan berbentuk kapsul.

Di bawah 820 dp, navigasi beralih menjadi baris tab berlabel. Di bawah 640 dp, letakkan aksi input pada baris kedua dan bungkus metadata format. Ringkasan antrean menjadi satu baris berisi status, jumlah, penanda kebutuhan tindakan dan **Lihat**. Konten tengah dapat digulir independen. Uji pada 560 × 420 dp hingga layar lebar serta skala Windows 100%, 125%, 150% dan 200%. Jangan memaksa jendela melampaui area kerja layar.

### 5.8 Papan ketik dan aksesibilitas

| Tombol | Perilaku |
| --- | --- |
| `Ctrl+L` | Buka layar Unduh dan pilih isi kolom tautan. |
| `Ctrl+V` | Tempel dalam kolom yang fokus. Tidak ada pintasan global di luar aplikasi. |
| `Enter` atau `Spasi` | Jalankan kontrol yang fokus. `Enter` di kolom tautan memulai pencarian tunggal. |
| `Tab` dan `Shift+Tab` | Ikuti urutan visual dan pertahankan fokus yang jelas. Tombol panah berpindah pilihan dalam kelompok tab. |
| `Ctrl+J` / `Ctrl+H` / `Ctrl+,` | Buka Antrean, Riwayat, atau Pengaturan. |
| `Esc` | Tutup panel sementara atau hentikan pencarian pratinjau. Tidak membatalkan unduhan aktif. |

Setiap kontrol memiliki nama, peran, status dan indikator fokus 2 dp. Sediakan teks untuk setiap ikon atau warna status. Targetkan kontras 4,5 banding 1 untuk teks biasa dan 3 banding 1 untuk elemen interaktif penting, mengacu pada [WCAG 2.2](https://www.w3.org/TR/WCAG22/). Gunakan transisi singkat 150–200 ms saat status berubah dan hormati pilihan animasi Windows. Tidak ada animasi berulang saat diam.

Uji alur dari tempel sampai **Buka folder** dengan Narrator. Umumkan perubahan tahap dan kegagalan, hindari membaca setiap perubahan byte. Periksa nama, peran, nilai dan status kontrol MyGo melalui [Windows UI Automation](https://learn.microsoft.com/en-us/windows/win32/winauto/entry-uiauto-win32) sejak Phase 2. Catat celah dan kebutuhan integrasi native jika kontrol belum terbaca.

### 5.9 Penerapan skill Astryx di MyGo

Gunakan [Astryx by Meta](https://astryx.atmeta.com/) untuk memilih pola tata letak, perilaku komponen, dan umpan balik. Acuan revisi ini ialah skill `astryx` dengan CLI dan Core **0.7.27**. Astryx memakai React dan StyleX. Keepin menggambar semua kontrol di MyGo. Node.js, paket Astryx, React, dan StyleX hanya relevan di lingkungan referensi desain dan tidak masuk ke EXE, installer, atau daftar komponen pengguna.

**Alur kerja Opus sejak Phase 2**

1. Baca [panduan skill resmi](https://astryx.atmeta.com/docs/cli-skill-places) dan `SKILL.md` Astryx di lingkungan desain. Gunakan CLI di luar folder kode Desktop. Untuk layar baru, jalankan `astryx build "<tujuan layar>"` untuk melihat pilihan templat. Untuk perubahan kecil, mulai dengan `astryx search "<kebutuhan>"`.
2. Baca pola yang dipilih melalui `astryx template shell-side-nav --type page` dan rincian komponennya melalui `astryx component <Nama>`. Untuk layar utama, gunakan navigasi samping dan satu area kerja agar tautan, hasil, dan antrean tetap dalam satu jendela.
3. Petakan warna, ukuran, jarak dan tipografi ke tema MyGo bersama sesuai bagian 5.7. Kontrol membaca nilai berdasarkan peran seperti teks utama, aksi utama, fokus, peringatan dan galat. Saat tema berubah, pilihan format, fokus, posisi gulir dan pekerjaan aktif tetap utuh.
4. Cocokkan implementasi dengan tabel berikut. Bila pola web perlu diadaptasi untuk Windows, jelaskan alasannya saat serah terima. Pertahankan perilaku Windows untuk bilah judul, dialog folder, papan ketik dan Narrator.

| Area Keepin | Rujukan [komponen Astryx](https://astryx.atmeta.com/components) | Perilaku yang diperiksa di MyGo |
| --- | --- | --- |
| Jendela dan navigasi | `shell-side-nav`, `AppShell`, `SideNav`, `Layout` | Navigasi menandai layar aktif. Area hasil bergulir sendiri. Ringkasan antrean menempati bagian bawah yang tetap terlihat. |
| Tempel tautan | `InputGroup`, `Badge`, `Button` | Nama platform, kolom, Tempel dan Cari terbaca sebagai satu kelompok. Kesalahan muncul dekat kolom. Tempelan multibaris tetap diproses utuh. |
| Pilihan media | `Selector`, `TabList`, `Tab`, `List`, `Button` | Pemilih preferensi menyimpan nilai yang stabil saat bahasa berubah. Video dan Audio berpindah dengan tombol panah. Nama aksesibel tombol Unduh menyertakan format dan resolusi video atau jenis audio. |
| Transfer dan pemasangan | `ProgressBar`, `Badge` | Tampilkan tahap, nilai dan aksi yang tersedia. Jika total belum diketahui, tampilkan aktivitas serta byte diterima tanpa persen rekaan. |
| Izin dan pemulihan | `Banner`, `Button` | Pesan tetap terlihat di bagian terkait sampai ditindaklanjuti. Nama komponen, ukuran dan pilihan pengguna harus terbaca sebelum pemasangan. |

**Bukti review** — Ikuti [panduan evaluasi Astryx](https://astryx.atmeta.com/docs/is-my-code-good) untuk mengaitkan setiap temuan dengan bukti. Opus menyerahkan versi referensi, pola yang dipakai, tangkapan layar terang dan gelap pada lebar normal serta sempit, dan hasil uji papan ketik. Codex memeriksa perilaku pada build MyGo yang sama, termasuk status kosong, fokus, aktif, menunggu, gagal dan selesai. Laporkan selisih beserta dampaknya kepada pemilik.

## 6. Aturan media dan kualitas

### 6.1 Platform dan jalur pemrosesan

| Platform | Bentuk tautan sasaran | Jalur utama | Ketentuan |
| --- | --- | --- | --- |
| YouTube | `youtube.com`, `youtu.be`, Shorts, tautan video di domain seluler atau musik | Go → player API, klien `visionos` | yt-dlp dipakai sebagai cadangan bila jalur Go tidak kompatibel YouTube meminta verifikasi bot, atau server medianya menolak unduhan (satu kali per unduhan). Deno hanya jika cadangan membutuhkan runtime JavaScript. |
| TikTok | `tiktok.com` termasuk `vm` dan `vt` | yt-dlp; Android: tikwm.com | Di Android, bila tikwm.com menolak, membatasi atau tidak melayani, yt-dlp bertanya sekali langsung ke TikTok. Ambil audio dari video yang dipilih. Hindari mengganti suaranya dengan lagu katalog. |
| Instagram | `instagram.com`, Reel, pos satu video, dan pos foto | yt-dlp | Hentikan jika diperlukan login, atau pos berisi video tetapi tidak satu video yang dapat diidentifikasi. |
| Facebook | `facebook.com` dan `fb.watch` | yt-dlp | Tangani tautan pendek. Jika dimensi tidak diketahui, gunakan label sumber yang tersedia. |
| X | `x.com` dan `twitter.com` | yt-dlp | Dukung pos satu video. Suara mengikuti video yang dipilih. |
| Douyin | `v.douyin.com`, `douyin.com/video/`, `?modal_id=` | Go → halaman bagikan | Halaman tanpa data mengakhiri pencarian. |
| Bilibili | `bilibili.com/video/`, `b23.tv` | Go → halaman dan layanan pemutar | Tanpa masuk, paling tinggi 480p. Jangan meminta uji coba kualitas untuk pengguna yang masuk. |
| Bstation | `bilibili.tv/video/`, `/play/`, `bili.im` | Go → layanan pemutar | Ukuran yang terkunci dilewati. |
| Threads | `threads.com` dan `threads.net` | Go → halaman pos | Hanya video pos itu sendiri, bukan pos yang dikutip atau terkait. |
| Pinterest | `pinterest.*` dan `pin.it` | Go → layanan pin | Hanya video yang diunggah ke Pinterest. |
| Shopee Video | `sv.shopee.*/share-video/` dan `*.shp.ee` | Go → halaman bagikan | Simpan apa adanya, termasuk tanda air. Tautan produk ditolak. |
| RedNote | `xiaohongshu.com`, `rednote.com`, `xhslink.com` | Go → halaman ponsel | Eksperimental. Simpan berkas yang diputar halamannya, termasuk tanda air. |

Terima URL HTTP atau HTTPS yang mengarah ke domain yang dikenali dan gunakan HTTPS saat mengaksesnya. Periksa batas nama domain, bentuk tautan dan setiap pengalihan tautan pendek. Pisahkan alamat halaman platform dari alamat media sementara yang diberikan pengambil metadata. Tolak tautan berisi kredensial, port tak lazim, berkas lokal, domain tiruan, dan alamat jaringan privat. Jangan gunakan pengambil generik untuk domain lain.

Referensi [alur audio MixMusic](https://github.com/fzn0x/mixmusic/blob/main/docs/streams.md) menjelaskan pilihan profil `visionos`. Ketersediaan video, resolusi, audio, dan durasi keluaran Keepin perlu dibuktikan di Phase 1. Jalur cadangan dipakai bila format atau respons teknis tidak dapat diproses, atau bila YouTube meminta verifikasi bot (`source_refused` dengan `VerifyHuman`), atau bila server media YouTube tetap menolak unduhan setelah tautannya diperbarui (403/410, keputusan pemilik 26 Desember 2026), satu kali per unduhan, tanpa akun dan cookie. Jika diperlukan login, video privat atau dibatasi usia, ada penolakan 401/403 lain, atau media berproteksi, hentikan pekerjaan terkait dan jelaskan alasannya. Jika jalur cadangan juga ditolak, berhenti dan jelaskan.

### 6.2 Memilih format

| Keluaran | Aturan |
| --- | --- |
| MP4 bersuara | Prioritaskan H.264 dan AAC yang kompatibel. Pada dimensi dan mutu setara utamakan satu berkas berisi video dan suara. Jika terpisah, gabungkan di Go tanpa enkode ulang video. |
| M4A | Pakai trek AAC yang sesuai. Jika perlu, pisahkan audio dari MP4 secara native. |
| Opus | Tawarkan hanya jika sumber dan wadah keluaran dapat disimpan secara valid. Tampilkan ekstensi sebenarnya, misalnya `.webm` untuk WebM berisi Opus. |
| MP3 | Konversi audio lokal menggunakan FFmpeg setelah izin. Tampilkan bahwa konversi memakai CPU dan bisa membutuhkan waktu. |
| Format lain | Jangan mengganti ekstensi untuk menyamarkan codec. Nyatakan alasan tidak tersedia dan tampilkan pilihan kompatibel. |

- Tentukan kelas kualitas dari sisi pendek. Video `1080 × 1920` dan `1920 × 1080` sama-sama 1080p. Video yang dipotong lebih lebar dari 16:9 memakai kelas 16:9 dengan panjang yang sama, seperti YouTube: `3840 × 1646` adalah 2160p (4K). Di UI tampilkan dimensi asli, orientasi dan codec bila relevan. Tampilkan 1440p atau 4K hanya jika tersedia dan kompatibel.
- **Preferensi antrean** — Sebelum ada video dan di Pengaturan, tampilkan **MP4 · Otomatis** (EN **MP4 · Auto**) untuk nilai tersimpan `best`. Jelaskan “Pilih resolusi MP4 terbesar yang tersedia untuk setiap video.” Pertahankan pilihan hingga 1080p, hingga 720p, hingga 480p, M4A, Opus dan MP3 sesuai fase. Bawaan awal tetap hingga 1080p.
- **Resolusi per video** — Setelah metadata tersedia, ambil kelas dan dimensi dari format yang benar-benar bisa diunduh. Misalnya, untuk video dengan opsi 2160p, 1080p dan 720p, mode otomatis menghasilkan **MP4 · 2160p**, sedangkan batas 1080p menghasilkan **MP4 · 1080p**. Jika video berikutnya hanya mencapai 720p, keduanya menghasilkan **MP4 · 720p**. Terapkan aturan ini secara terpisah pada tiap item antrean. Pertahankan preferensi global saat menampilkan hasil pilihan.
- **Batas dan ketidaktersediaan** — Pilih resolusi terbesar yang memenuhi batas. Bila semua opsi melebihi batas atau resolusi belum dapat dipastikan, minta pilihan tanpa menebak angka. Jika MP4 tidak tersedia, jangan tawarkan opsi MP4 untuk video tersebut. Untuk format audio yang tidak tersedia, jangan mengubahnya diam-diam.
- Tampilkan satu opsi utama per kelas kualitas. Utamakan kesesuaian, keberadaan audio, codec yang dapat diputar, lalu bitrate. Bila sumber memang tanpa suara, beri label **Tanpa audio** dan tunggu konfirmasi. Video yang kehilangan audio saat penggabungan dianggap gagal.
- Gunakan panjang berkas sumber jika diketahui. Untuk unduhan terpisah jumlahkan kedua trek. Bila hanya bitrate tersedia, estimasi byte dari `bitrate_bit_per_detik × durasi_detik ÷ 8`. Tandai estimasi dengan `≈`. Bedakan ukuran unduhan, ukuran hasil konversi dan kebutuhan ruang kerja.

### 6.3 Kontrak MP4 yang wajib lulus

Pemilik melaporkan galeri Android pernah menampilkan durasi `0:00` untuk hasil Keepin Web. Semua jalur Desktop yang menghasilkan `.mp4` tunduk pada pemeriksaan berikut, termasuk sumber satu berkas dan hasil pengambil cadangan.

1. Hasil akhir berupa **MP4 progresif dengan faststart**. Urutan utama `ftyp → moov → mdat`. Tidak ada fragmen `moof` dalam keluaran. Berkas masukan terfragmentasi harus disusun ulang sebelum dipublikasikan.
2. Pertahankan skala waktu setiap trek. Hitung durasi dari sampel, perhitungkan waktu mulai dan daftar penyuntingan bila ada. Isi `mvhd`, `tkhd` dan `mdhd` dalam satuan masing-masing. Pastikan tabel sampel dan offset `stco` atau `co64` tetap benar setelah `moov` dipindah ke depan.
3. Proses data media secara bertahap agar video panjang tidak harus dimuat seluruhnya ke RAM. Periksa struktur dan keberadaan trek setelah penulisan. Tulis berkas akhir hanya setelah validasi lulus.
4. **Toleransi uji yang diusulkan** — Durasi positif dan selisih maksimum 0,5 detik dari acuan yang diketahui untuk sampel uji berdurasi minimal 2 detik. Untuk klip lebih pendek pakai toleransi satu bingkai. Uji sinkronisasi bibir dan suara pada awal, tengah, serta akhir dengan sampel penanda audio-visual. Target selisih paling besar 100 ms.
5. Buka hasil di pemutar Windows, pindahkan salinan ke Android, lalu cek durasi di galeri, pemutaran dan perpindahan posisi. Catat perangkat, versi sistem dan aplikasi galeri. Tidak ada kelulusan uji galeri hanya berdasarkan hasil parser.

[mp4ff](https://github.com/Eyevinn/mp4ff) mendukung MP4 progresif dan terfragmentasi. Perilaku penggabungan, pemetaan waktu dan kompatibilitas merupakan tanggung jawab engine Keepin. Bila mux native gagal, tawarkan format yang didukung. Jangan memasang FFmpeg untuk memperbaiki video.

## 7. Arsitektur dan stack teknis

### 7.1 Aliran data lokal

```text
Tempel → Baca baris → Kenali platform
  ├─ Satu tautan  → Cek yt-dlp → Metadata → Pratinjau → Pilihan pengguna → Antrean
  └─ Banyak baris → Antrean dengan preferensi bawaan → Cek yt-dlp → Metadata per item

Pekerjaan siap → Pilih sumber dan format → Cek ruang → Transfer lokal
  ├─ Video MP4 atau audio M4A → Go + mp4ff
  ├─ Audio kompatibel         → Simpan langsung
  └─ Konversi MP3             → FFmpeg

Semua jalur → Validasi → Tetapkan nama akhir → Catat jika diizinkan
            → Tampilkan Selesai dan Buka folder
```

Pemeriksaan yt-dlp berlaku di lapisan aplikasi dan penjadwal sebelum pencarian serta transfer, termasuk pekerjaan dari hasil tersimpan. Engine YouTube tetap mengambil metadata dari Go melalui `visionos`. Jika jalur native sudah memadai, jangan memulai proses yt-dlp. Gunakan yt-dlp untuk cadangan sesuai bagian 6.1 dan sebagai pengambil utama di empat platform lain. Pemeriksaan komponen opsional berlaku tepat sebelum tahap yang membutuhkannya.

| Lapisan | Pilihan | Tanggung jawab |
| --- | --- | --- |
| Bahasa dan UI | Go, UI native [MyGo](https://github.com/egoist/mygo), font lokal (bawaan Figtree) | Jendela, input, daftar virtual, aksesibilitas dan status. Gambar ulang hanya saat diperlukan. |
| Integrasi Windows | API Windows melalui Go, misalnya `golang.org/x/sys/windows` | Folder sistem, dialog, Explorer, penutupan proses anak, penyimpanan per pengguna. |
| Platform | Adapter YouTube native dan adapter [yt-dlp](https://github.com/yt-dlp/yt-dlp) | Baca metadata, saring pilihan, nyatakan alasan tidak tersedia dan kebutuhan komponen. |
| Transfer | `net/http`, `context`, aliran byte Go | Batas waktu, pembatalan, transfer bertahap, jeda dan lanjut bila didukung. |
| Media | `github.com/Eyevinn/mp4ff`, FFmpeg opsional untuk MP3 | Susun MP4, validasi trek, ekstrak AAC, konversi MP3. |
| Penjadwalan | Goroutine, kanal peristiwa dan batas konkurensi | Antrean, pengelompokan tempelan, giliran proses, kendali pengguna. |
| Persistensi | `encoding/json` dan penggantian berkas atomik | Preferensi, izin komponen, pekerjaan tertunda, riwayat dan versi skema. |
| Distribusi | GitHub Releases, SHA-256, manifes bertanda tangan, Authenticode | Rilis, verifikasi, pemulihan versi dan installer per pengguna. Kandidat installer adalah NSIS. |

**Batas dependensi MyGo** — Tempatkan komponen dan pengelolaan tampilan MyGo pada lapisan UI sejak Phase 2. Pertahankan engine, pemilihan format, transfer, dan penggabungan media sebagai paket Go yang dapat diuji tanpa framework UI. Gunakan `engine.Storage` untuk integrasi penyimpanan per platform. Pertahankan uji batas impor agar core tetap dapat dikompilasi untuk Android ARM64.

### 7.2 Batas modul yang disarankan

| Modul | Masukan dan keluaran | Aturan penting |
| --- | --- | --- |
| `ui` | Aksi pengguna dan tampilan status | Tidak menunggu jaringan, konversi, atau I/O disk di jalur penggambaran. |
| `platform` | Tautan → identitas media, judul, durasi, opsi dan lokasi sumber sementara | Satu bentuk hasil untuk semua platform. Pisahkan lokasi sementara dari data yang boleh disimpan. |
| `planner` | Opsi + preferensi → format terpilih, estimasi ruang, langkah dan komponen | Keputusan format dapat diuji tanpa jaringan. |
| `queue` | Pekerjaan → urutan, status, progres dan perintah batal | Satu pemilik perubahan status. Abaikan peristiwa dari percobaan lama. |
| `transfer` dan `media` | Sumber → berkas sementara → hasil tervalidasi | Pekerjaan yang gagal tidak menerbitkan berkas parsial. |
| `components` dan `update` | Izin + metadata rilis → versi terverifikasi | Satu pemasangan per komponen. Pembaruan tidak mengganggu versi aktif. |
| `store` dan `windows` | Model lokal → JSON, berkas dan integrasi OS | Seluruh mutasi disk melalui jalur yang bisa dipulihkan. |

Jalankan alat eksternal melalui [`os/exec`](https://pkg.go.dev/os/exec) dengan jalur absolut terverifikasi dan argumen terpisah. Abaikan konfigurasi global serta pengaya eksternal yang dapat mengubah perilaku. Kendalikan proses turunan melalui [Windows Job Objects](https://learn.microsoft.com/en-us/windows/win32/procthread/job-objects). Jangan izinkan yt-dlp memulai konversi atau penggabungan video dengan FFmpeg. Tidak ada layanan HTTP lokal atau Python yang perlu dipasang pengguna.

## 8. Antrean dan pemulihan

### 8.1 Siklus pekerjaan

| Status | Yang dilihat pengguna | Transisi yang diizinkan |
| --- | --- | --- |
| Diterima | Nomor baris, platform, kualitas bawaan | Cari informasi atau tunggu komponen. |
| Mencari informasi | Judul sementara dan tombol batal | Siap, perlu tindakan, tunggu komponen, gagal atau batal. |
| Menunggu komponen | Nama komponen dan **Tinjau** | Kembali ke langkah semula setelah siap, atau batal. Tidak memakai slot transfer. |
| Perlu tindakan | Alasan dan aksi spesifik | Pilih format, perbaiki tujuan, setujui duplikat, mulai ulang, lewati atau batal. |
| Siap | Menunggu giliran | Mulai sesuai urutan, atau batal. |
| Mengunduh | Byte, kecepatan, dan progres jika diketahui | Jeda, tunggu jaringan, proses media, verifikasi, gagal atau batal. |
| Dijeda / Menunggu jaringan | Posisi tersimpan dan sebab berhenti | Lanjutkan jika aman, minta mulai ulang, atau batal. |
| Menggabungkan / Mengonversi | Tahap lokal dan progres jika terukur | Verifikasi, gagal atau batal. Jeda tidak tersedia pada tahap ini. |
| Memeriksa hasil | Validasi durasi, trek dan berkas | Selesai atau gagal. Nonaktifkan pembatalan saat menetapkan berkas akhir. |
| Selesai | Nama akhir dan **Buka folder** | Catat sekali di riwayat jika diaktifkan. |
| Gagal | Penjelasan dan tindakan pemulihan | **Coba lagi** memakai ID sama dan nomor percobaan baru. **Hapus dari antrean** membuang data sementara milik pekerjaan. |
| Dibatalkan / Dilewati | Status akhir yang jelas | Bersihkan berkas sementara terkait. Hasil pekerjaan lain tetap utuh. |

**Penjadwalan yang diusulkan** — Urutan masuk berlaku di antara pekerjaan siap. Dua transfer bersamaan secara bawaan, dapat diatur 1–4, maksimal satu proses konversi MP3. Pencarian metadata dibatasi dua pekerjaan paralel. Satu baris yang menunggu keputusan tidak menahan yang lain. Untuk satu video dengan dua trek, hitung progres dari total byte yang diterima dibagi total ukuran kedua trek. Jika salah satu ukuran belum diketahui, tampilkan jumlah byte dan tahap saja. Batasi pembaruan progres UI hingga empat kali per detik per pekerjaan dan segera kirim perubahan status.

Pembatalan menghentikan permintaan jaringan, penulis berkas, dan proses anak milik pekerjaan itu. Membatalkan satu pekerjaan yang menunggu pemasangan bersama tidak menghentikan pemasangan bagi pekerjaan lain. Bersihkan hanya berkas sementara yang dilacak secara eksplisit.

### 8.2 Lanjutkan dengan aman

1. Saat transfer dapat dilanjutkan, catat per trek identitas media, format, panjang, penanda versi sumber yang kuat dan jumlah byte yang benar-benar tersimpan. Pastikan catatan tidak mendahului data yang berhasil ditulis.
2. Saat melanjutkan, periksa panjang berkas lokal dan identitas representasi. Jika URL sementara kedaluwarsa, cari ulang metadata sekali melalui tautan halaman yang sah dan pastikan format masih sama.
3. Untuk transfer HTTP bertahap, gunakan validasi rentang menurut [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html#section-14). Hanya tambahkan byte bila respons `206`, posisi `Content-Range`, total dan penanda sumber sesuai. Respons `200`, `416`, perubahan isi, atau identitas yang tidak dapat dipastikan tidak boleh langsung disambung.
4. Bila tidak aman, tawarkan **Unduh dari awal** dengan alasan dan estimasi biaya data. Jangan membuang berkas parsial sebelum keputusan pengguna. Untuk sumber tanpa dukungan jeda, sembunyikan aksi **Jeda** dan jelaskan batasnya di Detail.
5. Bila aplikasi berhenti saat penggabungan, ulangi penggabungan dari trek lengkap yang terverifikasi. Hindari mengunduh ulang trek yang masih sah. Sesudah kegagalan finalisasi, cocokkan hasil dengan catatan pekerjaan sebelum memutuskan untuk mencoba lagi.

**Pemulihan otomatis yang diusulkan** — Ulangi gangguan jaringan sementara maksimal dua kali dengan jeda 2 dan 8 detik. Hormati `Retry-After` bila ada, hentikan percobaan ketika pengguna membatalkan, dan jangan mengulang otomatis penolakan akses atau kesalahan integritas. Kegagalan satu platform tidak menghentikan platform lain.

## 9. Komponen dan pembaruan

### 9.1 Inventaris dan sumber verifikasi

EXE, ZIP portable dan installer tidak menyertakan ketiga komponen. Saat pembukaan pertama, tawarkan pemasangan yt-dlp sesuai bagian 4.3. Pengguna harus menyetujuinya sebelum unduhan pertama. FFmpeg dan Deno hanya diunduh atas kebutuhan yang disetujui atau lewat **Pasang** di Pengaturan.

| Komponen | Kapan diperlukan | Bukti integritas yang diterima |
| --- | --- | --- |
| yt-dlp | **Wajib** untuk pencarian dan unduhan di semua platform. Prosesnya berjalan untuk empat platform selain YouTube dan cadangan YouTube. | `yt-dlp.exe` Windows x64 dari [rilis proyek](https://github.com/yt-dlp/yt-dlp/releases). Cocokkan nama dan SHA-256 dengan `SHA2-256SUMS` pada tag yang sama. Verifikasi tanda tangan resmi daftar hash memakai kunci penerbit yang disetujui. |
| FFmpeg | Hanya ketika pengguna memilih MP3 | [FFmpeg](https://ffmpeg.org/download.html) menyediakan sumber dan merujuk penyedia build Windows. Pilih satu penerbit yang disetujui pemilik. Wajib ada SHA-256 resmi untuk arsip persis pada rilis penerbit itu. Jangan pasang bila tidak tersedia. |
| Deno | Hanya jika cadangan yt-dlp untuk YouTube memerlukan runtime JavaScript menurut [dokumentasi EJS](https://github.com/yt-dlp/yt-dlp/wiki/EJS) | Arsip Windows x64 dan `.sha256sum` yang sesuai dari [rilis Deno](https://github.com/denoland/deno/releases). |

**Aturan sumber** — Tetapkan identitas repositori, tag, sistem operasi, arsitektur, nama aset, ukuran dalam byte dan hash. Ambil metadata dari rilis resmi melalui HTTPS. Cantumkan informasi tersebut dalam manifes Keepin bertanda tangan untuk membatasi versi yang disetujui. SHA-256 memeriksa kesesuaian berkas. Keaslian penerbit memerlukan verifikasi sumber dan tanda tangan tersendiri.

### 9.2 Izin dan transaksi pemasangan

1. Periksa versi terpasang dan izin tersimpan per komponen. Bila diperlukan, ambil metadata ukuran terlebih dahulu. Jika ukuran atau checksum resmi belum tersedia, nonaktifkan **Pasang** dan tampilkan **Coba lagi**. Hindari mengunduh paket penuh untuk mengetahui ukurannya.
2. Tampilkan tujuan, nama, versi, penerbit, ukuran unduhan, dan ruang yang diperlukan bila diketahui. **Pasang** memberi izin hanya untuk komponen itu. **Nanti** menunda dan mengingat pilihan sehingga tidak muncul permintaan berulang. Pengguna dapat membuka kembali lewat **Tinjau** atau Pengaturan.
3. Simpan izin terpisah dari status pemasangan. Pertahankan izin setelah gangguan jaringan atau aplikasi ditutup. Satukan semua kebutuhan yang menunggu yt-dlp dalam satu transaksi. Hormati **Nanti**, **Batal**, jeda dan penghapusan. Kegagalan atau pembatalan tidak memicu percobaan ulang otomatis untuk transaksi yang sama.
4. Unduh ke lokasi sementara khusus versi. Tampilkan jumlah byte, persen, dan **Batal**. Periksa ukuran dan SHA-256 sebelum menjalankan atau mengekstrak apa pun. Tolak unduhan terpotong, nama tidak cocok, hash hilang atau berbeda.
5. Pada paket arsip, ekstrak hanya berkas yang diperlukan ke folder baru. Tolak jalur keluar folder dan tautan berkas. Periksa identitas versi dan simpan hash biner terpasang. Aktifkan versi baru setelah pemeriksaan berhasil. Jika gagal, jangan jalankan paket dan pertahankan versi lama yang valid.
6. Beri tahu semua pekerjaan yang menunggu dan lanjutkan dari tahap yang tertahan. Jika pengguna membatalkan pemasangan, kembalikan pekerjaan ke status menunggu tanpa memulai unduhan ulang otomatis.

### 9.3 Kendali di Pengaturan

| Keadaan | Aksi pengguna | Hasil yang diharapkan |
| --- | --- | --- |
| Belum dipasang atau ditunda | **Pasang** | Tampilkan ukuran dan persetujuan komponen yang dipilih. |
| Sedang diunduh | **Batal** | Hentikan transaksi bersama setelah menjelaskan jumlah pekerjaan yang terdampak. |
| Terpasang | **Perbarui** | Tampilkan versi tujuan, ukuran dan progres. Terapkan pemeriksaan yang sama seperti pemasangan pertama. |
| Terpasang, tidak dipakai | **Hapus** | Hapus versi komponen yang dikelola Keepin, cabut izin otomatisnya, dan biarkan media pengguna tetap utuh. |
| Sedang dipakai | **Hapus setelah selesai** | Cegah pekerjaan baru memakai komponen tersebut. Tunggu pemakai aktif selesai. |
| Rusak atau gagal verifikasi | **Perbaiki**, **Coba lagi** atau **Hapus** | Jangan jalankan berkas rusak. Pemulihan hanya melalui sumber yang disetujui. |

Menghapus komponen mencabut izin pemasangan otomatis. Pemasangan ulang dan perubahan penerbit memerlukan persetujuan baru. Saat yt-dlp dihapus atau dijadwalkan untuk dihapus, tahan semua pencarian dan transfer baru, termasuk YouTube. Selesaikan pemakaian aktif dengan aman. Tampilkan label **Wajib**, dampak penghapusan dan cara memasang kembali. Riwayat dan Pengaturan tetap dapat digunakan.

### 9.4 Pembaruan Keepin dan distribusi

- Jalur YouTube native ikut versi `Keepin.exe`. Perbaikan pengambil metadata didistribusikan sebagai rilis aplikasi yang dapat diverifikasi. Komponen memiliki versi sendiri dan dapat diperbarui secara terpisah.
- **Usulan perilaku awal** — Pemeriksaan di latar setiap kali aplikasi dibuka dan setiap jam selama terbuka, berjarak minimal 5 menit, tanpa menghalangi startup (keputusan pemilik, 26 Desember 2026; sebelumnya sekali per 24 jam). Unduhan pembaruan yang gagal diulang setelah satu jam, dua kali, lalu paling sering sekali sehari. Sediakan **Periksa sekarang** dan saklar pembaruan otomatis. Pembaruan komponen hanya berlaku untuk yang diizinkan dan terpasang. Tampilkan ukuran dan progresnya.
- Verifikasi tanda tangan manifes, masa berlaku, versi tujuan, ukuran, hash dan identitas penerbit. Tolak versi lebih lama yang ditawarkan jaringan. Pertahankan salinan valid terakhir untuk pemulihan lokal terkontrol. Rujukan prinsip pembaruan aman tersedia di [The Update Framework](https://theupdateframework.io/docs/overview/).
- Tunggu antrean dan proses aktif selesai sebelum mengganti biner. Simpan keadaan, terapkan saat keluar atau mulai ulang, periksa startup berikutnya dan pulihkan versi valid bila gagal. Jangan memaksa mulai ulang Windows.
- Sediakan EXE mandiri, ZIP portable dan installer per pengguna. Jelaskan lokasi data, versi, ukuran, checksum, penerbit, unduhan wajib yt-dlp dan biaya komponen opsional di halaman unduh.
- Saat uninstall, pertahankan data pengguna secara bawaan. Bila pengguna menyetujui pembersihan, hapus hanya data yang terbukti dikelola Keepin. Pertahankan berkas lain, termasuk media yang disimpan di dalam folder profil atau subfoldernya. Jangan menghapus seluruh pohon profil berdasarkan nama direktori saja.
- Tanda tangani EXE dan installer dengan Authenticode serta stempel waktu. Uji dari unduhan nyata pada akun standar. [Microsoft SmartScreen](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/smartscreen-reputation) masih dapat menampilkan peringatan untuk rilis baru yang bertanda tangan. Jangan menyuruh pengguna mematikan perlindungan Windows.

## 10. Data lokal dan privasi

### 10.1 Lokasi dan masa simpan data

```text
%LOCALAPPDATA%\Keepin\
    settings.json       Preferensi dan izin per komponen
    history.json        Hasil berhasil yang masih disimpan
    queue.json          Pekerjaan belum selesai dan titik pemulihan
    window.json         Ukuran dan letak jendela terakhir
    pictures\           Gambar kecil video di antrean dan riwayat
    components.json     Versi, penerbit, nama aset dan hash terverifikasi
    bin\                Komponen terpasang per versi
    owned.json          Catatan berkas yang dikelola Keepin
    staging\            Paket komponen sementara dan unduhan parsial
    staging\kept\       Berkas yang disisihkan utuh saat terjadi benturan nama
    updates\            Manifes, status dan paket pembaruan aplikasi
    logs\               Diagnostik lokal terbatas

<Folder Unduhan Windows>\Keepin\
    .keepin-<id>\       Trek dan hasil sementara milik satu pekerjaan
    Judul video.mp4     Hasil yang sudah lulus validasi
```

Gunakan lokasi folder Unduhan yang diberikan Windows, termasuk bila pengguna memindahkannya. Folder yang dipilih pengguna menggantikan lokasi bawaan untuk pekerjaan baru. Buat ruang sementara di volume yang sama dengan tujuan. Jangan menulis data ke samping EXE yang mungkin berada di folder hanya-baca.

| Berkas | Isi minimum | Masa simpan |
| --- | --- | --- |
| `settings.json` | Versi skema, bahasa, tema, nuansa, ikuti gambar video, jenis huruf, tata letak, folder, preferensi kualitas, batas aktif, riwayat, pembaruan, izin masing-masing alat | Sampai diubah pengguna atau data aplikasi dihapus. |
| `history.json` | ID pekerjaan, judul, platform, format, ukuran, jalur akhir dan waktu selesai | Usulan 500 hasil terakhir. Bersihkan per entri atau seluruhnya. Mematikan riwayat menghentikan pencatatan baru. |
| `queue.json` | ID, kelompok tempelan, nomor baris, identitas media, tautan publik minimum untuk pemulihan, opsi, tujuan, percobaan, status dan posisi tiap trek | Sampai pekerjaan selesai atau dibuang. Data pemulihan dijelaskan terpisah dari riwayat. |
| `window.json` | Versi skema, ukuran dan letak normal jendela, dan apakah jendela dimaksimalkan | Ditulis saat jendela ditutup bila berubah. Digeser ke dalam layar bila perlu, diabaikan bila rusak atau tidak lagi muat. |
| `pictures\` | Gambar JPEG paling panjang 640 piksel, dinamai menurut ID pekerjaan. Tanpa alamat atau judul. | Dihapus saat pekerjaan atau entri riwayatnya dihapus. Tidak diambil ulang dari jaringan sebelum pengguna melanjutkan pekerjaan. Di Windows, video di riwayat yang belum punya gambar mendapatkannya dari berkas yang tersimpan, tanpa jaringan. |
| `components.json` | Nama, versi, penerbit, ukuran, jalur relatif, hash dan status pemasangan | Sampai dihapus atau diganti. Izin tetap dikelola melalui pengaturan. |
| `owned.json` | Versi skema, jalur relatif dan status penulisan. Untuk berkas selesai, simpan ukuran dan SHA-256. | Perbarui secara atomik. Hapus catatan saat berkas keluar dari pengelolaan Keepin. Saat pengguna memilih hapus data, proses catatan ini terakhir. |
| `staging\` | Paket komponen, bagian yang dapat dilanjutkan dan catatan pemulihan | Simpan selama diperlukan untuk pemasangan atau pemulihan. Bersihkan hanya bagian yang terbukti milik Keepin. |
| `staging\kept\` | Berkas yang sudah ada di jalur yang perlu ditulis dan tidak dapat dipastikan milik Keepin | Pertahankan isinya tanpa batas waktu, termasuk saat upgrade dan uninstall. Pengguna menentukan sendiri kapan berkas dipindah atau dihapus. |
| `updates\` | Status pemeriksaan, manifes, status penerapan dan paket pembaruan | Simpan selama dibutuhkan. Bersihkan paket yang telah diterapkan atau kedaluwarsa bila kepemilikannya terverifikasi. Pertahankan salinan pemulihan sesuai §9.4. |

**Perlindungan berkas (F09, U18).** Saat membuka aplikasi, memasang atau menghapus komponen, memperbarui, melakukan rollback dan mencopot aplikasi, pertahankan semua berkas yang kepemilikannya meragukan. Aturan ini berlaku juga saat pengguna memilih hapus data. Nama, ekstensi, folder dan waktu modifikasi saja tidak membuktikan kepemilikan. Untuk berkas selesai yang tercatat, cocokkan ukuran dan SHA-256. Untuk unduhan yang terputus, pastikan berkas masih sama sebelum melanjutkan, menimpa atau menghapusnya. Uji dengan berkas pengganti di jalur yang sama dan berkas pribadi yang namanya mirip berkas sementara.

Jika jalur tulis terhalang, sisihkan berkas yang tidak dikenal secara utuh ke nama unik di `staging\kept\` tanpa menimpa tujuan. Jika pemindahan aman tidak memungkinkan, hentikan penulisan dan pertahankan berkas asal. Jangan ikuti symlink atau junction. Hapus hanya direktori kosong yang dikelola aplikasi.

**Cache alat bantu.** Gunakan folder sementara terpisah di `%TEMP%` untuk setiap eksekusi yt-dlp dan Deno. Bersihkan folder kerja tersebut saat eksekusi selesai. Pertahankan isi cache lama dalam profil jika kepemilikannya tidak bisa diverifikasi, termasuk saat uninstall.

### 10.2 Konsistensi berkas

- Gunakan satu penulis untuk tiap data bersama dan satu instans yang mengendalikan antrean per profil. Tulis JSON baru ke berkas sementara di direktori yang sama, sinkronkan, tutup, baca ulang untuk validasi, lalu ganti secara atomik melalui operasi Windows yang sesuai. Uji pembuatan pertama dan penggantian terpisah.
- Pertimbangkan [ReplaceFileW](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-replacefilew) dengan cadangan untuk berkas lama. [Dokumentasi Go](https://pkg.go.dev/os#Rename) menjelaskan bahwa `os.Rename` sendiri tidak menjamin atomisitas pada platform non-Unix. Uji penghentian paksa sebelum, saat dan setelah penggantian. Setelah pemulihan harus terbaca satu versi lengkap.
- Setiap JSON memiliki `schemaVersion`. Migrasi menyimpan salinan valid terakhir, memeriksa hasil dan tidak menimpa versi yang lebih baru dari kemampuan aplikasi. Jika data rusak, tawarkan pemulihan. Jangan menganggap izin tersimpan bernilai setuju jika tidak terbaca.
- Selesaikan satu pekerjaan dengan menyimpan hasil tervalidasi, mencatat riwayat sekali berdasarkan ID bila diaktifkan, lalu membersihkan catatan pemulihan. Saat startup, cocokkan berkas akhir, ID dan status terakhir untuk menyelesaikan transaksi yang terputus.
- Nama keluaran mengikuti judul yang dibersihkan sesuai [aturan nama berkas Windows](https://learn.microsoft.com/en-us/windows/win32/fileio/naming-a-file). Tangani Unicode, nama perangkat khusus, karakter ilegal, spasi atau titik di akhir, dan jalur terlalu panjang. Gunakan `platform-id` bila judul kosong. Pesan nama secara eksklusif. Jika sudah ada, coba `Judul (2).mp4` dan seterusnya.
- Periksa ruang untuk sumber, hasil dan cadangan kerja sebelum transfer. Jika ukuran belum diketahui, cek berkala saat menulis. Ketika ruang habis, hentikan penulisan, pertahankan bagian yang aman, dan tawarkan pemilihan folder baru atau percobaan ulang.

### 10.3 Privasi dan transparansi

Clipboard hanya dibaca setelah tindakan pengguna. Tidak ada analitik, pemindaian riwayat peramban, pengambilan sesi, atau pengunggahan media ke Keepin. Permintaan ke platform, CDN, dan penyedia komponen menggunakan koneksi pengguna. Jelaskan hal ini di Pengaturan dan halaman distribusi.

Simpan URL media sementara dan header permintaan hanya di memori. Jangan masukkan URL bertanda tangan, token, cookie, isi clipboard mentah, judul, jalur pribadi atau keluaran mentah alat ke log. Diagnostik cukup memuat kode kesalahan, platform, tahap, versi dan waktu proses. Usulan batas log lokal 5 MB atau 7 hari, mana yang tercapai lebih dahulu. Ekspor diagnostik memerlukan tindakan pengguna dan pratinjau isi.

Pembersihan riwayat juga membersihkan salinan cadangan riwayat. Saat menghapus aplikasi, jelaskan data yang bisa ikut dibersihkan. Uninstaller tidak menghapus media pengguna.

## 11. Pesan dan penanganan kegagalan

Kode stabil dipakai untuk pengujian dan diagnostik. Pengguna melihat kalimat singkat di tempat kesalahan terjadi. Pertahankan input dan pekerjaan lain. Sediakan padanan bahasa Inggris bagi seluruh teks antarmuka.

| Kode | Pesan Indonesia | Aksi |
| --- | --- | --- |
| `invalid_link` | Tautan di baris 3 belum lengkap. | Perbaiki |
| `unsupported` | Platform ini belum didukung. | Lihat platform |
| `restricted` | Video ini memerlukan izin akses. | Buka halaman sumber |
| `unavailable` | Video tidak tersedia atau sudah dihapus. | Periksa tautan |
| `rate_limited` | Platform meminta kita menunggu. | Tampilkan waktu coba jika diketahui |
| `no_format` | Kualitas yang dipilih tidak tersedia. | Pilih kualitas lain |
| `tool_required` | Dua unduhan menunggu yt-dlp. | Tinjau |
| `tool_integrity` | Berkas komponen gagal diverifikasi dan tidak dipasang. | Coba lagi |
| `offline` | Koneksi terputus. Progres terakhir disimpan. | Lanjutkan jika titik pemulihan valid |
| `restart_needed` | Sumber berubah. Unduhan perlu dimulai dari awal. | Unduh dari awal |
| `disk_full` | Ruang kosong tidak cukup untuk menyimpan hasil. | Ubah folder |
| `folder_denied` | Keepin tidak bisa menulis ke folder ini. | Pilih folder lain |
| `media_invalid` | Durasi atau trek hasil belum sesuai. Berkas belum disimpan. | Coba lagi atau pilih format |
| `state_write_failed` | Perubahan belum tersimpan. | Coba simpan lagi |
| `update_failed` | Pembaruan gagal. Versi sebelumnya tetap aktif. | Lihat detail |

Gunakan kalimat tentang progres tersimpan atau versi lama hanya jika kondisinya benar. Jika penyebab tidak diketahui, tampilkan tahap yang gagal dan kode ringkas. Jangan menyimpulkan bahwa tautan privat hanya dari kegagalan jaringan.

## 12. Performa dan metode benchmark

### 12.1 Batas yang disepakati

Untuk perbandingan yang konsisten, gunakan MB desimal, yakni 1 MB = 1.000.000 byte. Simpan nilai mentah sebelum pembulatan. Nilai yang tepat sama dengan batas belum memenuhi target.

| Metrik | Target pemilik | Cara penilaian yang diusulkan |
| --- | --- | --- |
| Ukuran `Keepin.exe` | Ideal **< 30 MB**, wajib **< 50 MB** | Jumlah byte EXE rilis, termasuk aset tertanam dan tanda tangan bila tersedia. |
| Ukuran installer | Ideal **< 20 MB**, wajib **< 30 MB** | Ukur installer aktual yang diberikan kepada pengguna. Laporkan ZIP secara terpisah. |
| RAM privat saat diam | **< 70 MB** | P95 jumlah `Working Set - Private` aplikasi dan proses anak miliknya. Laporkan juga total working set dan private bytes secara terpisah. |
| Waktu buka | Ideal **< 500 ms**, wajib **< 1.000 ms** | Ukur P95 hingga kolom tautan menerima input saat yt-dlp siap. Pada profil baru ukur terpisah hingga tombol **Pasang & Lanjutkan** bisa diaktifkan. Waktu mengunduh komponen dilaporkan terpisah. |
| CPU saat diam | **< 1%** | Rata-rata waktu CPU seluruh proses milik Keepin dibagi waktu pengamatan dan jumlah prosesor logis, lalu dikali 100. |

**Pengecualian sementara** — Catat setiap peluncuran pertama yang melebihi 70 MB secara terpisah. Saat Phase 5, selidiki dengan WPR pada folder instalasi baru dan saat pembaruan. Jangan memangkas working set demi hasil benchmark. Pengecualian pengembangan tidak mengubah target rilis.

**Acuan awal MyGo** — Dalam review Phase 1 pada Windows x64, Codex mengompilasi contoh judul dan kolom tautan menggunakan Go 1.27.4 dan MyGo v1.0.0-beta.13. Ukuran EXE contoh sebesar 12.911.616 byte. Setelah fungsi pencarian metadata, pratinjau dan unduhan engine ditautkan, ukurannya menjadi 16.483.328 byte. Pengujian ini hanya mengukur ukuran biner. Ukur ulang `Keepin.exe` dengan interaksi UI dan aset nyata di Phase 2, lalu ukur installer serta kedua artefak bertanda tangan di Phase 5.

### 12.2 Prosedur review independen

1. Catat fase, revisi atau hash sumber, SHA-256 artefak, versi Go, versi MyGo jika UI sudah ditautkan, parameter build, versi Windows, CPU, RAM, GPU, skala tampilan dan mode daya. Gunakan mesin acuan yang sama untuk tren antar fase.
2. Tinjau perubahan kode dan instruksi build terlebih dahulu. Ambil salinan sumber yang diserahkan ke lokasi sementara di luar proyek. Bangun ulang dalam mode rilis tanpa debug. Isolasi profil uji, data dan hasil. Bandingkan ukuran build sendiri dengan artefak yang diserahkan, jelaskan pengaruh signing.
3. Gunakan jendela terlihat dan aktif. Ukur dari luar proses sejak peluncuran. Catat pembukaan pertama setelah boot secara terpisah. Uji 20 pembukaan ulang dengan yt-dlp siap dan verifikasi input. Ukur jalur persiapan dengan profil baru terisolasi tanpa memulai unduhan. Laporkan jumlah sampel, median, P95 dan maksimum per jalur. Tandai hasil satu kali sebagai pengamatan tunggal. Proses sebelumnya harus sudah berhenti.
4. Setelah stabil 30 detik, ambil sampel setiap detik selama 60 detik. Ulangi tiga kali dengan jendela terbuka, tanpa interaksi, jaringan aktif, dan tanpa transfer. Uji profil baru dan profil berisi 500 catatan. Laporkan hasil setiap skenario. Hitung P95 dengan peringkat terdekat ke atas.
5. Ukur terpisah kondisi setelah satu unduhan, dua transfer, penggabungan video panjang dan konversi MP3. Catat puncak RAM, CPU, ruang sementara, waktu dan apakah proses anak keluar setelah selesai. Laporkan angka uji beban terpisah dari angka saat diam.
6. Gunakan MB desimal (1 MB = 1.000.000 byte). Laporkan EXE, installer, ZIP portable, unduhan wajib yt-dlp, ukuran dasar terpasang termasuk yt-dlp, serta total dengan FFmpeg dan Deno. Rinci cache dan salinan rollback `.prev` terpisah. Bedakan nilai terukur dan estimasi. Ideal adalah sasaran optimasi. Batas wajib menentukan penerimaan.
7. Ulangi EXE, RAM privat dan startup **pada setiap fase**. Jika Phase 1 hanya berisi engine, ukur waktu siap engine dan RAM proses yang bisa diam bila tersedia. Tandai ukuran yang belum bisa diuji sebagai **Belum terukur** beserta alasannya. Jangan menyamakan waktu CLI dengan startup UI atau ZIP dengan installer.

## 13. Tahap pengembangan dan review

### 13.1 Urutan dan syarat penyerahan

| Fase | Hasil kerja Claude (Opus) | Bukti yang harus tersedia untuk review |
| --- | --- | --- |
| **Phase 1 · Engine YouTube** | Pengambil Go `visionos`, daftar kualitas, transfer, audio dan mux native MP4. | Jalur utama diuji dengan komponen opsional tidak terpasang. Contoh video horizontal, Shorts vertikal, audio, sumber satu berkas dan trek terpisah. Bukti struktur MP4, durasi, pemutaran dan uji galeri. Laporkan kegagalan jalur utama secara terpisah. |
| **Phase 2 · UI MyGo** | Gunakan skill Astryx sesuai bagian 5.9 untuk layar utama, pratinjau, pilihan kualitas, tujuan, status pekerjaan aktif, tema dan bahasa. | Sertakan bukti penerapan pola Astryx. Alur satu tautan selesai dengan papan ketik. Ringkasan selalu tampak. Uji ukuran jendela, DPI, fokus, Narrator dan startup interaktif. Laporkan ukuran EXE yang sudah memuat engine dan aset UI. Tandai fungsi antrean yang menunggu Phase 4. |
| **Phase 3 · Lima platform** | Empat platform tambahan, yt-dlp cadangan YouTube, pengelola komponen, Deno kondisional dan MP3. | Sampel tiap platform, persetujuan terpisah, pemasangan manual, penolakan, pemulihan unduhan paket dan simulasi hash salah. Verifikasi FFmpeg tidak pernah berjalan untuk video. |
| **Phase 4 · Antrean, riwayat dan resume** | Deteksi tempelan multibaris, antrean persisten, pembatalan, pengulangan, pemulihan setelah putus dan riwayat. | Uji daftar campuran, pemasangan bersama, sumber berubah, disk penuh, tutup paksa, JSON atomik, pembersihan dan pemulihan tanpa duplikasi. |
| **Phase 5 · Distribusi** | Pembaruan otomatis aplikasi dan komponen, installer, signing, pemulihan versi dan materi rilis. | Uji instalasi bersih, upgrade dan uninstall pada profil standar. Verifikasi tanda tangan, checksum, pembaruan gagal, lisensi, seluruh uji P0 dan kelima target performa. |

### 13.2 Alur serah terima

1. **Opus menyatakan fase selesai** dengan menyebutkan revisi atau daftar berkas, cara membangun ulang, artefak rilis, hasil uji, angka benchmark, serta batasan yang diketahui. Jika belum memakai Git, gunakan salinan bertanggal dan hash artefak sebagai identitas.
2. **Codex meninjau** setelah menerima penanda selesai. Baca kode tanpa mengubah proyek, periksa pemenuhan kebutuhan dan risiko regresi, jalankan uji pada salinan terisolasi, lalu ulangi pengukuran bagian 12. Jangan mengambil angka Opus sebagai pengganti hasil uji independen.
3. **Codex melapor kepada pemilik** melalui percakapan. Dahulukan temuan yang berisiko merusak hasil, membocorkan data atau menghalangi alur utama. Sertakan lokasi berkas dan baris, cara reproduksi, hasil nyata, hasil yang diharapkan, dampak dan saran. Tidak ada patch atau berkas laporan tambahan di folder Desktop.
4. **Opus memperbaiki** dan menyerahkan revisi. Codex mengulang bagian yang gagal, memeriksa regresi dan memperbarui status dengan bukti. Pemilik memutuskan penerimaan dan pengecualian.

**Format laporan singkat per fase**

```text
Keepin Desktop · Phase <n> · <revisi> · <tanggal>
Keputusan        Lulus / Perlu perbaikan / Belum dapat diverifikasi
Cakupan          <berkas, artefak, lingkungan, pengujian yang dijalankan>
Temuan utama     <tingkat, lokasi, dampak, reproduksi, harapan, saran>
Metrik           Target    Opus    Review independen    Selisih    Status
EXE
RAM privat
Startup
CPU idle
Installer
Belum diuji      <alasan dan bukti yang masih kurang>
Tindak lanjut    <penanggung jawab dan syarat uji ulang>
```

Temuan kritis mencakup kehilangan data, eksekusi paket tanpa verifikasi dan pelanggaran izin. Temuan tinggi mencakup hasil rusak, kegagalan alur utama dan pelanggaran target wajib pada tahap penerimaannya. Keduanya menahan kelulusan tahap terkait. Bukti wajib yang belum tersedia diberi status **Belum dapat diverifikasi**.

## 14. Uji penerimaan dan rilis

### 14.1 Matriks skenario wajib

Kasus deterministik memakai berkas contoh lokal dan layanan simulasi. Uji platform nyata dilakukan terpisah dengan media yang diizinkan. Rekam versi alat dan waktu pengujian agar perubahan platform dapat dibedakan dari perubahan kode.

| ID | Skenario | Hasil yang harus terlihat |
| --- | --- | --- |
| U01 · F01 | Tempel satu URL dengan teks berbagi dan baris kosong. | Satu pencarian, pratinjau tepat, belum ada transfer media. |
| U02 · F01 | Ganti tautan A dengan B saat A belum selesai. | Hasil A tidak menimpa B. Tautan asing tidak menjalankan alat eksternal. |
| U03 · F02 | Dengan yt-dlp terpasang dan terverifikasi, uji YouTube native tanpa FFmpeg dan Deno. Jalankan pula tes engine Go terisolasi tanpa alat. | Aplikasi menghasilkan format dan media valid tanpa menjalankan proses yt-dlp ketika jalur native cukup. Tes engine tidak menonaktifkan prasyarat aplikasi. |
| U04 · F02 | Gabungkan H.264 dan AAC terpisah, klip vertikal, sumber terfragmentasi, serta video berdurasi panjang. | MP4 progresif, `moov` di depan, trek dan durasi benar, suara sinkron dan perpindahan posisi berhasil. Galeri Android menampilkan durasi benar untuk sampel 30 detik dan 4 menit. |
| U05 · F02 | Pilih M4A, Opus dan MP3 pada media yang sesuai. | Wadah cocok, audio yang benar dapat diputar. Hanya MP3 yang menjalankan FFmpeg. |
| U06 · F03 | Simpan dua judul sama secara bersamaan, lalu uji judul Unicode, `CON`, folder ditolak dan disk penuh. | Nama aman dan unik. Tidak ada penimpaan, keluaran parsial atau pesan sukses palsu. |
| U07 · F04 | Uji dua bahasa, tema sistem, terang, gelap, DPI tinggi, jendela sempit dan Narrator. | Semua aksi dapat dicapai. Teks tetap terbaca, fokus terjaga, dan ringkasan antrean terlihat. |
| U08 · F05 | Uji sampel kelima platform, termasuk URL pendek, tautan privat, hilang, dan playlist. | Rute sesuai matriks. Penolakan akses menghentikan tugas terkait serta menjelaskan penyebab yang diketahui, kecuali verifikasi bot YouTube dan penolakan server medianya yang boleh memakai cadangan (U09). |
| U09 · F05 | Simulasikan respons teknis YouTube yang tidak kompatibel, lalu kebutuhan runtime pada jalur cadangan. Ulangi dengan `source_refused`. | Cadangan memakai yt-dlp yang telah diverifikasi, hanya saat jalur utama tidak kompatibel atau terkena `source_refused` dengan `VerifyHuman`. `source_refused` lain menghentikan pekerjaan. Deno diminta hanya ketika dibutuhkan. |
| U10 · F06 | Tolak pemasangan, buka ulang, lalu setujui di Pengaturan. Jalankan beberapa tugas dengan kebutuhan sama. | Keputusan diingat, ukuran terlihat sebelum pemasangan, satu transaksi dan satu progres bersama. |
| U11 · F06 | Hilangkan checksum, ubah satu byte arsip, atau putuskan jaringan saat memperbarui. | Paket tidak diaktifkan atau dijalankan. Versi sebelumnya yang valid tetap dapat digunakan. |
| U12 · F06 | Pasang, perbarui dan hapus masing-masing komponen. | Operasi terpisah. Penghapusan menunggu proses aktif dan tidak memicu instalasi ulang diam-diam. |
| U13 · F07 | Tempel 100 URL uji dalam sekali tempel, lalu daftar campuran dengan duplikat dan baris salah. | Setiap baris valid mendapat pekerjaan tanpa dialog format. Kualitas dan urutan konsisten, baris bermasalah teridentifikasi, UI tetap menerima input. |
| U14 · F07 | Jeda satu item, batalkan item kedua, dan buat item ketiga menunggu komponen. | Pekerjaan lain yang siap berjalan dan tidak ada proses tertinggal setelah pembatalan. |
| U15 · F07 | Simulasikan `206` cocok, `206` salah posisi, `200`, `416` dan representasi berbeda. | Hanya rentang valid yang dilanjutkan. Bandingkan hash hasil dengan berkas contoh utuh. |
| U16 · F08 | Hentikan proses saat menyimpan JSON, menggabungkan, dan tepat sesudah menetapkan nama akhir. | JSON lama atau baru tetap lengkap, antrean dapat dipulihkan, satu hasil dan paling banyak satu catatan riwayat per ID. |
| U17 · F08 | Hapus riwayat, matikan pencatatan, pindahkan media, mulai ulang aplikasi. | Media tetap aman, riwayat lama tidak kembali, dan tidak ada catatan baru saat nonaktif. |
| U18 · F09 | Uji EXE mandiri, install, upgrade, rollback dan uninstall terisolasi dengan serta tanpa pilihan hapus data. Letakkan berkas uji milik pengguna di luar dan di dalam profil. | Versi valid dapat dipulihkan. Semua media dan berkas yang bukan milik aplikasi bertahan. Tidak ada layanan latar tertinggal. |
| U19 · K03 | Blokir domain Keepin pada lingkungan simulasi, sediakan komponen yang dibutuhkan, lalu unduh sampel berizin. | Pencarian dan penyimpanan berhasil tanpa backend media Keepin. Periksa tujuan jaringan dan log. |
| U20 · K07 | Ulangi protokol bagian 12 pada artefak rilis bertanda tangan. | Lima metrik memenuhi batas. Laporkan semua nilai mentah, kondisi dan selisih terhadap fase sebelumnya. |
| U21 · K03 / F04 | Bandingkan setiap layar yang sudah tersedia dengan pemetaan Astryx di bagian 5.9. Ganti tema dan perkecil jendela saat transfer. Periksa isi paket. | Fokus dan progres tetap terjaga. Ringkasan terlihat, setiap tindakan dapat dikenali, dan build Windows memakai UI native MyGo tanpa WebView, Electron, atau paket Astryx. |
| U22 · F01 / F04 | Pilih Otomatis. Buka sumber 3840 × 2160, lalu 1280 × 720 dan Shorts 1080 × 1920. Ulangi dalam bahasa Inggris dan periksa nama aksesibel. | Pilihan aktual berubah menjadi MP4 · 2160p, MP4 · 720p dan MP4 · 1080p. Dimensi dan format unduhan cocok. Tidak ada label Tertinggi/Highest, opsi fiktif, duplikasi atau angka dari video sebelumnya. |
| U23 · K01 / F01 | Tempel bersama video 2160p yang juga menyediakan 1080p dan video 720p. Ulangi dengan batas 1080p. Uji juga tautan tanpa MP4. | Dalam mode otomatis item menampilkan 2160p dan 720p. Dengan batas, item menampilkan 1080p dan 720p. Preferensi tidak berubah sendiri. Sumber tanpa MP4 tidak menampilkan resolusi MP4 rekaan. |
| U24 · K02 / F06 | Profil baru tanpa yt-dlp. Pilih **Nanti**, buka ulang, tempel tautan YouTube tunggal lalu daftar campuran. Uji juga input keyboard dan antrean tersimpan. | Tidak ada pencarian media lewat jaringan, transfer media, unduhan komponen tanpa izin atau proses yt-dlp. Riwayat dan Pengaturan bisa dibuka. Input aktif dan item antrean menunggu tanpa hilang atau digandakan. |
| U25 · K02 / F06 | Pilih **Pasang & Lanjutkan**. Simulasikan gagal, batal, tanda tangan salah lalu sukses. Ulangi dengan yt-dlp rusak dan setelah **Hapus**. | Tidak ada jalur khusus YouTube saat yt-dlp belum siap. Verifikasi sukses melanjutkan permintaan aktif tepat sekali. Penghapusan menutup akses dan mencabut izin. Tidak ada instalasi ulang diam-diam. |
| U26 · K02 / K07 | Mulai ulang dengan yt-dlp valid, biarkan diam dan periksa proses anak. Uji juga versi yang disimpan tetapi berkasnya hilang. | Profil siap tidak mengulang persiapan atau menjalankan yt-dlp saat diam. Berkas hilang memicu pemulihan sebelum aplikasi mengizinkan pencarian atau transfer. |

### 14.2 Daftar periksa rilis publik

- [ ] Pemilik menerima hasil review tiap fase dan menyetujui dukungan versi Windows yang sudah diuji.
- [ ] Kebutuhan P0 dan skenario wajib lulus. Hasil uji galeri Android mencantumkan perangkat dan versi. Tidak ada temuan kritis atau tinggi yang masih terbuka.
- [ ] Semua metrik diukur ulang terhadap artefak rilis. Setiap selisih build independen dan build distribusi dapat dijelaskan.
- [ ] Paket, checksum resmi, identitas penerbit, mekanisme pembaruan dan pemulihan versi sudah diuji. Tidak ada kunci privat atau data pengujian dalam distribusi.
- [ ] Tinjau ketentuan platform, lisensi font, library dan biner yang disalurkan, termasuk [ketentuan build FFmpeg](https://ffmpeg.org/legal.html). Sertakan pemberitahuan lisensi sesuai artefak yang benar-benar digunakan.
- [ ] Halaman `keepin.my.id/desktop` menjelaskan versi, penerbit, SHA-256, ukuran awal, kebutuhan unduh yt-dlp sebelum pemakaian, biaya data opsional, batas format, penyimpanan lokal, cara memperbarui dan cara menghapus aplikasi.
- [ ] Uji rilis terbatas pada akun Windows standar. Pastikan gangguan satu platform tidak memutus antrean lain atau menyebabkan kehilangan berkas.

## 15. Risiko dan keputusan terbuka

| Risiko | Tindakan dan pemilik |
| --- | --- |
| Respons player API berubah atau tidak menyediakan video yang sesuai | Opus memantau hasil uji Phase 1, menjaga adapter terpisah, dan menyediakan cadangan sesuai izin. Laporkan rasio keberhasilan jalur utama dan cadangan terpisah. |
| MP4 tampak valid di satu pemutar tetapi gagal di galeri lain | Opus menyimpan sampel regresi. Codex memeriksa struktur dan mengulang uji perangkat bila tersedia. Tandai pengujian yang belum dilakukan. |
| Penggunaan memori UI MyGo atau cache gambar melampaui batas memori | Opus membatasi dimensi gambar, jumlah gambar dalam memori dan frekuensi penggambaran ulang. Codex membandingkan profil kosong dan berisi. |
| Penyedia paket mengubah aset atau berhenti menyediakan checksum | Hentikan pemasangan versi tersebut. Pemilik menyetujui penerbit pengganti sebelum distribusi. |
| Data lokal tidak dapat dipulihkan setelah pembaruan | Opus menguji migrasi dua arah atau pemulihan cadangan sebelum rilis. Pertahankan hasil media terpisah dari data transaksi. |

**Keputusan yang masih perlu dikunci sebelum rilis**

| Batas keputusan | Hal yang perlu dipastikan | Usulan awal |
| --- | --- | --- |
| Sebelum uji Phase 2 | Versi minimum Windows, mesin acuan dan cakupan perangkat Android | Windows 11 x64 sebagai acuan utama. Uji Windows 10 x64 terpisah sebelum menyatakan dukungan. Pilih sedikitnya dua galeri Android berbeda. |
| Sebelum uji Phase 3 | Penerbit paket FFmpeg Windows dan kelengkapan SHA-256 | Pilih build tetap yang dirujuk proyek FFmpeg, mendukung MP3 dan memenuhi kewajiban distribusi. |
| Sebelum uji Phase 4 | Kualitas awal, batas paralel dan retensi riwayat | MP4 hingga 1080p, dua transfer dan 500 catatan lokal. |
| Sebelum uji Phase 5 | Identitas penerbit, repositori distribusi, pengelolaan kunci, installer dan kanal pembaruan | Installer per pengguna, kanal stabil, rilis terbatas sebelum dibuka untuk umum. |

Perubahan pada keputusan K01–K08 memerlukan persetujuan pemilik. Catat tanggal, alasan, dampak pada alur pengguna dan pengujian yang perlu diulang ketika keputusan berubah.
