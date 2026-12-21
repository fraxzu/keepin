# Merilis Keepin Desktop

Panduan untuk pemilik. Seluruh jalur ini gratis: GitHub Releases di repositori
publik terpisah, kunci Ed25519 milik pemilik, manifes bertanda tangan dengan
ukuran dan SHA-256, dan installer Inno Setup. Authenticode tidak dipakai;
pengait penandatanganan tetap ada dan mati secara bawaan (PRD 9.4).

> Kunci privat hanya dibuat dan disimpan oleh pemilik, di luar repositori.
> Jangan pernah meng-commit, mengunggah, atau menempelkannya ke chat atau
> issue. `.gitignore` menolak `*.pem` sebagai pengaman tambahan.

## 1. Sekali saja: kunci pembaruan

Gunakan media offline, misalnya flashdisk yang terenkripsi BitLocker To Go:

```powershell
go run .\cmd\keepin-release keygen -out E:\keepin-keys
```

Alat ini menulis dua berkas dan tidak pernah menimpa berkas yang sudah ada:

| Berkas | Isi | Tempat |
| --- | --- | --- |
| `keepin-update-<id>.pem` | Kunci privat (PKCS #8) | Offline saja. Buat dua salinan di tempat berbeda. |
| `keepin-update-<id>.pub` | Kunci publik (base64) | Boleh disalin ke mana saja. Kunci ini dibawa setiap build. |

Saran: buat **dua** pasangan kunci, yaitu kunci utama dan kunci cadangan, lalu
simpan terpisah. Build membawa kedua kunci publik dengan ambang 1, jadi salah
satunya cukup untuk menandatangani. Jika satu kunci hilang, rilis berikutnya
masih dapat ditandatangani dengan kunci yang lain, lalu kunci yang hilang
dikeluarkan dari build. Jika semua kunci hilang, Keepin yang sudah terpasang
tidak bisa lagi menerima pembaruan otomatis. Pengguna harus memasang versi
baru secara manual.

## 2. Sekali saja: repositori rilis

Buat repositori publik terpisah khusus berkas rilis, misalnya
`<pemilik>/keepin-releases`, tanpa kode sumber. Repositori kode tetap PRIVATE.
Alamat manifes yang dibawa build adalah:

```text
https://github.com/<pemilik>/keepin-releases/releases/latest/download/manifest.json
```

GitHub mengalihkan alamat itu ke penyimpanan berkasnya melalui HTTPS. Keepin
hanya mengikuti pengalihan HTTPS.

## 3. Setiap rilis

Mulai dari checkout yang bersih. Hash build bergantung pada commit dan status
`modified`.

```powershell
# 1. Build dengan kanal pembaruan. Hanya kunci publik yang dimasukkan di sini.
.\scripts\build.ps1 -Version 0.5.0 `
  -UpdateURL https://github.com/<pemilik>/keepin-releases/releases/latest/download/manifest.json `
  -UpdateKeys "<publik-utama>,<publik-cadangan>"

# 2. Installer per pengguna (Inno Setup 6.3 atau lebih baru, gratis; diuji
#    dengan 6.7.4 dari jrsoftware.org): dist\Keepin-Setup-0.5.0.exe
ISCC.exe /DAppVersion=0.5.0 /DFileVersion=0.5.0.0 installer\keepin.iss

# 2b. ZIP portable: Keepin.exe beserta lisensi dan pemberitahuan pihak ketiga.
Compress-Archive -Path dist\Keepin.exe, LICENSE-MIT, LICENSE-GPL, THIRD_PARTY_NOTICES.md `
  -DestinationPath dist\Keepin-0.5.0-portable.zip -CompressionLevel Optimal

# 3. Manifes bertanda tangan, dari ukuran dan SHA-256 Keepin.exe.
#    Alat menanyakan versi build itu (-keepin-probe) dan memeriksa hasilnya
#    seperti Keepin sebelum menulis berkas.
.\dist\keepin-release.exe sign -key E:\keepin-keys\keepin-update-<id>.pem `
  -app dist\Keepin.exe -version 0.5.0 `
  -url https://github.com/<pemilik>/keepin-releases/releases/download/v0.5.0/Keepin.exe `
  -notes https://github.com/<pemilik>/keepin-releases/releases/tag/v0.5.0 `
  -out dist\manifest.json

# 4. Periksa sekali lagi dengan kunci publik.
.\dist\keepin-release.exe verify -manifest dist\manifest.json `
  -keys "<publik-utama>,<publik-cadangan>" -app dist\Keepin.exe
```

Lalu buat rilis `v0.5.0` di repositori rilis. Unggah `Keepin.exe`,
`Keepin-Setup-0.5.0.exe`, ZIP portable dan `SHA256SUMS` lebih dulu,
`manifest.json` paling akhir, lalu tandai
rilis sebagai *latest*. Cantumkan versi, ukuran, SHA-256, platform (Windows 10/11
x64), lokasi data (`%LOCALAPPDATA%\Keepin`) dan komponen opsional (yt-dlp,
FFmpeg, Deno) di halaman rilis (PRD 9.4).

Aturan manifes:

- `-version` harus sama dengan `-Version` build. Keepin menjalankan berkas baru
  dengan `-keepin-probe` dan menolaknya bila versinya tidak cocok.
- Nomor urut (`-serial`) bawaannya adalah waktu Unix dan harus selalu naik.
  Manifes dengan nomor lebih rendah dari yang pernah diterima akan ditolak.
- Masa berlaku bawaan adalah 90 hari (`-expires 2160h`). Tandatangani ulang
  sebelum kedaluwarsa, meskipun tidak ada versi baru. Manifes yang kedaluwarsa
  hanya membuat pembaruan berhenti ditawarkan.
- Versi yang lebih lama tidak pernah ditawarkan atau dipasang.

## 4. Yang dilakukan Keepin

1. Keepin memeriksa paling sering sekali sehari selama aplikasi terbuka, atau
   saat pengguna menekan **Periksa sekarang**.
2. Keepin mengunduh pembaruan, lalu memeriksa ukuran dan SHA-256 terhadap
   manifes bertanda tangan.
3. Saat Keepin ditutup dan antrean sudah disimpan, berkas baru diuji jalan,
   lalu ditukar. `Keepin.exe.prev` disimpan sebagai salinan valid terakhir.
4. Versi baru yang gagal terbuka dua kali dikembalikan otomatis ke versi
   sebelumnya, lalu tidak ditawarkan lagi. Windows tidak pernah dimulai ulang.

Mekanisme ini sama untuk installer dan EXE mandiri, karena keduanya hanya
mengganti berkas di samping `Keepin.exe`.

Pembaruan hanya dipasang bila antrean tidak menyisakan unduhan yang belum
selesai, dan tidak dipasang saat Windows logout atau shutdown. Bila folder
Keepin tidak bisa ditulis atau versi baru gagal diuji, Settings menampilkan
alasannya. Menjalankan installer versi lama akan mengganti versi yang lebih
baru, karena itu tindakan pengguna sendiri. Di halaman unduhan, selalu
tautkan installer terbaru.

## 5. SmartScreen

Tanpa Authenticode, Windows menampilkan **"Windows protected your PC"** untuk
unduhan baru. Ini wajar untuk aplikasi gratis tanpa sertifikat berbayar. Di
halaman unduhan, jelaskan bahwa pengguna dapat memilih **More info → Run
anyway**, dan bahwa keaslian berkas bisa dicek dengan SHA-256 yang tercantum.
Jangan menyuruh pengguna mematikan SmartScreen atau perlindungan Windows
(PRD 9.4). Pembaruan otomatis tidak melewati SmartScreen, karena Keepin
memverifikasi tanda tangan manifesnya sendiri.

Penandatanganan kode bersifat opsional dan mati secara bawaan:

- EXE: `scripts\build.ps1 -SignCommand '<perintah> "{file}"'`, atau variabel
  lingkungan `KEEPIN_SIGN_COMMAND`. Hash diambil setelah penandatanganan.
- Installer: `ISCC.exe /DSignTool=keepin "/Skeepin=<perintah> $f" ...`

SignPath Foundation menyediakan sertifikat gratis hanya untuk proyek
open-source dengan repositori publik dan build CI. Selama kode Keepin PRIVATE,
jalur itu belum memenuhi syarat.

## 6. Installer dan uninstall

- Installer per pengguna, tanpa hak administrator, ke
  `%LOCALAPPDATA%\Programs\Keepin`. Data tetap di `%LOCALAPPDATA%\Keepin`.
- Bila Keepin sedang terbuka, setup menutupnya seperti pengguna menutup
  jendela (antrean tersimpan), lalu menunggu prosesnya berakhir. Bila
  Keepin bertanya karena ada unduhan berjalan, setup berhenti dengan pesan.
  Restart Manager tidak dipakai karena aplikasi MyGo tidak menjawabnya.
- Uninstall mempertahankan data secara bawaan. Bila pengguna memilih
  **Yes** pada pertanyaan data (bawaan **No**), `Keepin.exe
  -keepin-remove-data` hanya menghapus berkas yang terbukti milik Keepin:
  - berkas keadaan bernama tetap, serta salinan sementaranya yang isinya
    masih cocok dengan hash pada namanya;
  - berkas yang tercatat di ledger `owned.json` dan isinya terbukti
    (ukuran dan SHA-256, atau bagian unduhan yang sudah dikonfirmasi);
  - berkas komponen yang tercatat di `components.json` dengan hash yang
    cocok.

  Berkas lain tetap ada, apa pun nama, jenis, atau foldernya, termasuk di
  `staging\`, `bin\` dan `cache\`. Uninstall senyap tidak menghapus data
  kecuali diberi `/KeepinRemoveData=yes`.
  `/KeepinData=<folder>` mengarahkan ke profil lain untuk pengujian.
- Uninstall meminta Keepin ditutup dulu. Uninstall senyap berhenti bila
  Keepin masih berjalan.
