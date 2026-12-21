# B1-01: fix, independent reviews and mutation checks

Codex review of 0.5.0-beta.1, finding B1-01: a file that merely began
with the bytes Keepin had confirmed counted as Keepin's. A longer file
with the same start, put in place of a cut component partial, was
trimmed and gone on from, or removed by Hapus or Nanti. This happened in
the same session and after a restart.

## Reproduction (before any change)

`review_beta1_test.go` from Codex was added unchanged except for gofmt,
on de07477 (code = beta.1 f2e3771). All 5 scenarios failed 3/3 (15/15),
as in Codex's `beta-confirm.log`:

| Scenario | Confirmed | Replacement |
| --- | ---: | ---: |
| Retry | 1 B | 21 B |
| Retry | 50,000 B | 50,020 B |
| Retry after restart | 1 B | 21 B |
| Hapus | 1 B | 21 B |
| Nanti | 1 B | 21 B |

See `b1-01-reproduce-before.txt`.

## Fix

| Commit | Change |
| --- | --- |
| 595c615 | The confirmed size and SHA-256 prove a file only when the file holds exactly those bytes, in `Owns` and in `readProof` (which `Reserve` uses). This is the same rule as for sealed content. A file with bytes nobody confirmed is not Keepin's: it stays whole, and a download moves it into `staging\kept` and starts from nothing. A failed write is cut back to the confirmed bytes before they are recorded. |
| 8894dd4 | Review round 1: the component manager now stops on close as the download jobs do (`components.Manager.Shutdown`). The transfer confirms all it wrote and keeps its record, so the next start goes on from it. Batal still removes what was fetched. An install is refused once Keepin closes. |
| 9d59b81 | Review round 2: a package that passed its checksum stays when Keepin closes during the check (hash, extraction, probe). The jobs and the components stop at the same time on close. |
| afff8e6 | Review round 3: that package is kept only while it is still at its path. A plain executable (yt-dlp) has moved into the staging folder by then, so its record goes too. **beta.1 code.** |

What stays as it was:
- A cut download confirms everything it wrote when it stops, so it still
  goes on from the stored offset with `If-Range`. This holds in the same
  session, after a restart, after two cuts, and after closing Keepin.
- Batal and Hapus still remove Keepin's own partial download.
- A stop before the first byte leaves nothing behind.
- The whole SHA-256 and the publisher's signature are still checked.

What changes, stated plainly:
- Keepin ended by force between two confirms leaves bytes nobody
  confirmed. Examples: a crash, power loss, or ending the process in
  Task Manager. Confirms happen at 256 KiB, then every 4 MiB. The partial
  is then no longer gone on with: it is kept whole (moved to
  `staging\kept` at the next install), and the download starts over.
- The same applies to an update download or an extracted file stopped
  that way: they stay where they are.
- Nothing is removed that Keepin cannot prove whole.
- A normal close goes through `Shutdown` and is not affected.

Tests that expected the confirmed start to prove the rest are changed to
expect the opposite. These include closed_test.go:23 and
owned_test.go:221, which Codex named:
- `TestReplacementAfterAStopIsNotKeepins` and `TestClosedEndsTheTimeProof`
  ("confirmed, and an unconfirmed tail"): now not proven.
- `TestProofFollowsTheWrites`: the tail case now asserts that the file is
  kept whole and refused by `Reserve`.
- `TestWriterConfirmsEarly`: a stop exactly at the early confirm is
  proven; one more unconfirmed write is not.
- `TestDownloadConfirmsEarly`: the host stops at exactly 256 KiB, the
  first confirm.

## Independent reviews (fresh subagents, private read-only copies)

| Round | Code | HIGH | MEDIUM | LOW | NIT | Result |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 595c615 | 0 | 1 | 1 | 2 | MEDIUM fixed in 8894dd4 with a test; LOW accepted; NITs (comments) fixed |
| 2 | 8894dd4 | 0 | 1 | 1 | 3 | MEDIUM and LOW fixed in 9d59b81 with a test; NITs fixed or accepted |
| 3 | 9d59b81 | 0 | 0 | 1 | 2 | LOW fixed in afff8e6 with a test; NITs accepted |

- **Round 1, MEDIUM:** closing Keepin during a component download ended
  the transfer between two confirms, because only the jobs stopped on
  close. After 595c615 the next start could not prove the partial, so it
  set it aside and started over. Before, it went on. Test:
  `TestCloseKeepsTheDownloadToGoOn` (a 300 KiB stop, between confirms).
- **Round 1, LOW, accepted:** when `Sync`, the trim back or a ledger save
  fails, Keepin's own file holds more than was confirmed. It is then kept
  whole and the download starts over. This is safe and rare.
- **Round 1, NITs, fixed:** comments that said an early confirm proves a
  stop between confirms.
- **Round 2, MEDIUM:** closing during the check phase removed a complete,
  verified package, so the next start fetched it again. Test:
  `TestCloseWhileCheckingKeepsThePackage`.
- **Round 2, LOW:** components stopped before the jobs, sharing their
  5 s. Both now stop at once.
- **Round 2, NITs:**
  - Fixed: a test read without its lock.
  - Fixed: the `transact` comment.
  - Accepted: `Install` after `Shutdown` returns a plain error, which the
    closed UI never shows.
- **Round 3, LOW:** closing during a yt-dlp probe left the package's
  `.part.json` with no package until the next start removed it. Test:
  `TestCloseWhileCheckingAnExecutableLeavesNoRecord`.
- **Round 3, NITs, accepted:**
  - A failure of the check itself at the very moment of closing also
    keeps the verified package. The next start checks it again and drops
    it if it fails again.
  - The test's probe runner expects one probe.

## Mutation checks

| Removed | Caught by |
| --- | --- |
| `Owns` accepts a matching start again | `TestBeta1LongerReplacement`, `TestBeta1PreserveLongerAfterStop`, `TestReplacementAfterAStopIsNotKeepins`, `TestClosedEndsTheTimeProof`, `TestProofFollowsTheWrites`, `TestWriterConfirmsEarly` |
| `readProof` accepts a matching start again | `TestReplacementAfterAStopIsNotKeepins`, `TestClosedEndsTheTimeProof`, `TestProofFollowsTheWrites` |
| `Shutdown` cancels like Batal | `TestCloseKeepsTheDownloadToGoOn` (asked `""`, not the offset) |
| No full confirm on close | `TestCloseKeepsTheDownloadToGoOn` (asked `bytes=263869-`, not `307200`) |
| Verified package always dropped | `TestCloseWhileCheckingKeepsThePackage` |
| Verified package kept even when no longer at its path | `TestCloseWhileCheckingAnExecutableLeavesNoRecord` |

The trim back on a failed write has no test (a disk-full write).
