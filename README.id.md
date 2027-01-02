<p align="center"><a href="README.md">English</a> · <strong>Bahasa Indonesia</strong> · <a href="README.es.md">Español</a> · <a href="README.ru.md">Русский</a> · <a href="README.hi.md">हिन्दी</a> · <a href="README.pt-BR.md">Português (Brasil)</a> · <a href="README.zh-CN.md">简体中文</a></p>

<div align="center">

<img src="docs/images/keepin-mark.svg" alt="Keepin" width="96" height="96" />

# Keepin

### Simpan video dan audio dari web, di komputer atau HP-mu sendiri.

Pengunduh native yang ringan untuk Windows dan Android. Tempel tautan dari YouTube, TikTok, Instagram, Facebook, X, atau tujuh situs lain, pilih kualitasnya, dan dapatkan file yang bisa diputar di mana saja. Tanpa akun, tanpa iklan, tanpa telemetri.

[![CI](https://github.com/fraxzu/keepin/actions/workflows/ci.yml/badge.svg)](https://github.com/fraxzu/keepin/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/fraxzu/keepin?include_prereleases&label=release)](https://github.com/fraxzu/keepin/releases)
[![Downloads](https://img.shields.io/github/downloads/fraxzu/keepin/total)](https://github.com/fraxzu/keepin/releases)
[![Go](https://img.shields.io/github/go-mod/go-version/fraxzu/keepin)](go.mod)
[![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Android-0078D4)](#download)
[![License: MIT or GPL-3.0](https://img.shields.io/badge/license-MIT%20or%20GPL--3.0-blue)](#license)

[**Unduh**](#download) · [**Fitur**](#features) · [**Android**](#android) · [**Privasi**](#privacy) · [**Catatan perubahan (Inggris)**](CHANGELOG.md)

<br />

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/download-dark.png" />
  <img src="docs/images/download-light.png" alt="Layar Unduh Keepin di Windows" width="880" />
</picture>

</div>

> [!NOTE]
> Ini terjemahan ringkas dari [README berbahasa Inggris](README.md). Jika ada perbedaan, yang terbaru adalah versi bahasa Inggris.

Baca [masalah yang diketahui](README.md#known-issues) (Inggris) sebelum memasang.

<a id="features"></a>

## Fitur

- **Dua belas platform:** YouTube, TikTok, Instagram, Facebook, X, Threads, Pinterest, Douyin, Bilibili, Bstation, Shopee Video, dan RedNote. [Rinciannya dalam bahasa Inggris](README.md#platforms).
- **Pos berisi foto:** slide dan pos foto TikTok, Instagram, Douyin, dan RedNote disimpan sebagai foto, semuanya atau yang kamu pilih saja.
- **Potong bagian:** simpan hanya dari menit ke menit yang kamu mau, tanpa enkode ulang.
- **Pemutar sendiri:** tonton hasil unduhan di dalam Keepin, dan banyak video sebelum disimpan.
- **Lihat dulu sebelum menyimpan:** setiap tautan menampilkan kualitas yang benar-benar tersedia, hingga 4K, beserta ukurannya.
- **File yang bisa diputar di mana saja:** video YouTube disimpan sebagai MP4 tanpa enkode ulang.
- **Audio** sebagai M4A, WebM/Opus, atau MP3 (di Windows, MP3 memerlukan FFmpeg yang opsional).
- **Antrean** dengan jeda, lanjut, dan coba lagi. Unduhan yang terhenti dilanjutkan dari data yang sudah tersimpan.
- **Riwayat** dengan pencarian dan filter platform.
- **Tampilan sesukamu:** tujuh belas tema, warna sendiri, dan latar, termasuk dari fotomu.
- **Jaringan:** proxy (HTTP, HTTPS, SOCKS), hanya IPv4 atau IPv6, dan DNS over HTTPS.
- **Kecil dan native:** satu program Go dengan [MyGo](https://github.com/egoist/mygo), tanpa mesin peramban di dalamnya.
- Aplikasinya tersedia dalam tujuh belas bahasa, termasuk Indonesia dan Inggris, dengan tema terang dan gelap.

<a id="download"></a>

## Unduh

Semua paket ada di [halaman rilis](https://github.com/fraxzu/keepin/releases). Di Windows 10 atau 11 (64-bit), ekstrak ZIP portable lalu jalankan `Keepin.exe`, atau pakai installernya. Saat pertama dibuka, Keepin meminta izin mengunduh yt-dlp. Paketnya belum ditandatangani dengan Authenticode, jadi Windows bisa menampilkan peringatan: [periksa SHA-256](README.md#verify-your-download) terlebih dahulu.

## Android

Aplikasi Android memerlukan Android 8 atau lebih baru di HP ARM64. Unduhan berjalan di latar belakang, tautan dari aplikasi lain bisa dikirim ke Keepin lewat menu Bagikan, dan hasilnya bisa disalin ke galeri atau Musik (Android 10 ke atas). Untuk memasang, buka APK di HP lalu izinkan peramban atau pengelola file memasang aplikasi. Sudah diuji di satu HP dengan Android 15 dan, untuk sebagian besar, di emulator Android 9; Android 8 serta 10 sampai 14 belum diuji.

## Linux (beta)

Mulai 0.6.0 ada Keepin untuk Linux x64 dan ARM64 dengan GTK 4.14 atau lebih baru, misalnya Ubuntu 24.04, Debian 13, atau Fedora 40. Paketnya `.deb`, `.rpm`, `PKGBUILD` untuk Arch, dan arsip dengan `install.sh`. Keepin memberi tahu kalau ada versi baru, lalu kamu memasangnya sendiri dari halaman rilis. [Cara memasang (Inggris)](README.md#linux-beta).

<a id="privacy"></a>

## Privasi

Tidak ada akun, iklan, analitik, atau telemetri. Riwayat dan diagnostik tetap di perangkatmu. Aplikasi Android mencari video TikTok lewat tikwm.com, jadi layanan itu menerima tautan TikTok yang kamu cari.

## Penggunaan yang bertanggung jawab

Unduh hanya media yang berhak kamu simpan, dan ikuti ketentuan setiap platform.

<a id="license"></a>

## Kontribusi dan lisensi

Kontribusi diterima dengan senang hati: baca [CONTRIBUTING.md](CONTRIBUTING.md) (Inggris). Keepin berlisensi [MIT](LICENSE-MIT) **atau** [GPL-3.0](LICENSE-GPL), sesuai pilihanmu.
