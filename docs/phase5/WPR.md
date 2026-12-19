# Investigasi RAM peluncuran pertama dengan WPR

PRD 12.1 mencatat pengecualian sementara: peluncuran pertama yang melebihi
70 MB dicatat terpisah dan diselidiki dengan WPR pada folder instalasi baru.
WPR memerlukan Administrator, jadi langkah ini dijalankan oleh pemilik.

## Langkah

1. Buka PowerShell **sebagai Administrator** di folder repositori.
2. Jalankan:

   ```powershell
   powershell -ExecutionPolicy Bypass -File scripts\wpr-first-launch.ps1 -Exe dist\Keepin.exe
   ```

3. Script menyalin `Keepin.exe` ke folder baru dengan profil baru, merekam
   peluncuran pertama dengan profil bawaan WPR (`GeneralProfile`,
   `VirtualAllocation`, `ReferenceSet`), mengambil 30 sampel working set
   privat, lalu membuka Keepin sekali lagi dari folder yang sama.
4. Hasilnya: `first.etl` dan `samples.txt` di `%TEMP%\keepin-wpr-<waktu>`.
   Berkas ETL memuat nama proses dan jalur di komputer ini. Simpan secara
   lokal; jangan di-commit atau diunggah.

## Yang tidak diubah

Script tidak mengubah pengaturan Windows. Tidak ada kunci registri heap
tracing, driver, atau layanan. Trace selalu dihentikan, termasuk saat
gagal. Tidak ada trimming working set, UPX, atau perubahan kriptografi Go.

## Analisis

Buka `first.etl` dengan Windows Performance Analyzer (gratis, dari
Microsoft Store atau Windows ADK). Bagian yang diperiksa:

- **Memory → VirtualAlloc Commit Lifetimes**, dikelompokkan per proses
  `Keepin.exe`.
- **Memory → Reference Set**, untuk melihat halaman yang disentuh pada 30
  detik pertama.

Binari Go tidak memiliki PDB. Karena itu, alamat dibandingkan dengan
`go tool nm` dari build yang sama, dan ukuran per wilayah dibandingkan
antara peluncuran pertama dan kedua. Bila pemilik menyetujui pemasangan
WPA, analisis dapat dilakukan bersama.
