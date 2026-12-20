# RC.3: review independen ledger berkas Keepin

Ini tiga putaran review independen oleh subagen baru atas perbaikan
RC2-01 dan RC2-02. Setiap reviewer hanya membaca kode dan tidak mengubah
apa pun. Temuan diperbaiki dengan tes. Pada beberapa perbaikan, tes
diuji balik dengan mutasi: tes harus gagal bila perbaikannya dibuang.

## Putaran 1 — b9d7571 dan bbb02cb (perbaikan di 8663e38)

| # | Tingkat | Temuan | Tindak lanjut |
| --- | --- | --- | --- |
| 1 | Tinggi | Ledger rusak atau dari versi lebih baru menghalangi pemasangan | Ledger rusak disimpan sebagai `owned.json.damaged`, lalu dimulai ledger baru. Ledger versi lebih baru ditahan apa adanya; berkas yang dibuat sesi ini tetap terbukti. Tes: `TestDamagedLedgerStartsAnew`, `TestNewerLedgerHeldButSessionWorks`, `TestHeldLedgerStillInstalls` |
| 2 | Tinggi | Ledger baru disimpan setelah berkas dipindahkan | Entri tujuan disimpan sebelum `os.Rename`. Tes: `TestRenameSurvivesARestart` |
| 3 | Tinggi | Berkas era rc.2 di jalur tetap menghalangi pemasangan | Berkas yang tidak terbukti milik Keepin dipindahkan utuh ke `staging\kept`. Tes: `TestEarlierPartialDoesNotBlock` |
| 4 | Sedang | Unduhan pembaruan yang rusak menghalangi pembaruan | Berkas dipindahkan ke `staging\kept`, lalu diunduh lagi. Tes: `TestDamagedDownloadIsFetchedAgain` |
| 5 | Sedang | Cache yt-dlp dan Deno hilang di setiap run | Keputusan pemilik: lihat PHASE5_REPORT §7 |
| 6 | Rendah–sedang | `adopt(old)` terlewat bila komponen sedang dipakai | `adopt` kini dijalankan sebelum pemeriksaan pemakai |
| 7 | Rendah | `staging\kept` terus bertambah | Dilaporkan ke pemilik (§7) |
| 8 | Rendah | Pesan "sedang dipakai" muncul untuk galat lain | Galat dipetakan menurut jenisnya |
| 9 | Rendah | `Rename` tidak memeriksa link | `Rename` menolak link dan junction (`ErrLink`) |
| 10 | Rendah | `readPartial` hanya membuktikan catatan, bukan isi parsial | Catatan dan bita parsial kini sama-sama harus terbukti. Tes: `TestUnprovenPartialBytesAreNotUsed` |
| 11 | Rendah | Folder sementara tertinggal setelah Batal | Tanpa folder sementara, run tidak dijalankan; penghapusan dicoba sekali lagi. Tes: `TestNoRunWithoutItsTemporaryFolder` |
| 12 | Rendah | PRD 10.1 tidak menyebut `owned.json`, `updates`, `staging\kept` | Untuk Codex/pemilik: PRD tidak diubah |

## Putaran 2 — 8663e38 (perbaikan di f90308c)

Tidak ada temuan tinggi.

| # | Tingkat | Temuan | Tindak lanjut |
| --- | --- | --- | --- |
| 1 | Sedang | Nama berkas di `staging\kept` hanya waktu, sehingga dua berkas dalam satu tick bisa saling menimpa (rename di Windows menimpa). Tujuan juga tidak diperiksa terhadap junction | Nama kini waktu + 32 bit acak, dicek bebas sebelum dipakai, diserialkan dengan mutex. `staging\kept` diperiksa sebelum dan sesudah `MkdirAll`. Tes: `TestSetAsideNeverReplaces` (mutasi tertangkap), `TestSetAsideNeverThroughAJunction` |
| 2 | Rendah | Unduhan siap tidak pernah dimasukkan ke ledger | Dimasukkan bila hash cocok. Tes: `TestReadyDownloadIsEnteredAndGoesWhenStale` (mutasi tertangkap) |
| 3 | Rendah | Berkas Keepin sendiri yang sedang dipakai ikut dipindah ke `staging\kept` | Dilaporkan sebagai "sedang dipakai", tidak dipindah |
| 4 | Rendah | Galat link dilaporkan sebagai "sedang dipakai" | Dilaporkan sebagai link atau junction |
| 5 | Rendah | Kunci komponen ditahan lebih lama | Dicatat; jeda di UI diperkirakan di bawah 1 detik dan hanya terjadi saat pemasangan |
| 6 | Rendah | Setiap run yt-dlp bisa tertunda 1 detik | Percobaan ulang berjalan di latar belakang |
| 7 | Rendah (lama) | Entri terbuka mempercayai waktu berkas | Entri terbuka yang berkasnya tidak ada kini kedaluwarsa saat start. Tes: `TestOpenEntryWithoutAFileExpires` (mutasi tertangkap) |
| — | Celah tes | Pemeriksaan kosong di `TestDamagedLedgerStartsAnew` | Diperbaiki |

## Putaran 3 — f90308c (perbaikan di 493ddd2)

Tidak ada temuan tinggi maupun sedang.

| # | Tingkat | Temuan | Tindak lanjut |
| --- | --- | --- | --- |
| 1 | Rendah | `SetAside` melaporkan junction pada jalur sebagai galat biasa | Kini `ErrLink`; tes memeriksa `errors.Is(err, ErrLink)` |
| 2 | Rendah | Pointer nil bila checker tidak punya ledger | Diberi penjaga |
| 3 | Rendah | Unduhan siap di-hash dua kali setiap kali | Disegel hanya bila belum terbukti |
| 4 | Rendah | Saat start, Lstat dijalankan untuk setiap entri | Kini hanya untuk entri terbuka |
| 5 | Rendah | Folder run yang tertahan tidak dicoba ulang | Kini dicoba ulang |

## Uji e2e — 493ddd2 (perbaikan di d080e45)

Uji pembaruan nyata gagal 18/19. Unduhan yang sudah dipasang tetap
tertinggal di `updates\` karena dibuat sebelum ada ledger (era rc.2).
Ukurannya sekitar 20 MB per pembaruan. Kini checker memasukkan unduhan
siap yang tercatat ke ledger bila nama dan SHA-256 lengkapnya sama
dengan rilis bertanda tangan. Tes: `TestAppliedEarlierDownloadGoes`
(mutasi tertangkap). Hasil pada d080e45: 19/19.
