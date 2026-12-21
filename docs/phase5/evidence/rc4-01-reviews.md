# RC4-01: fix, independent reviews and mutation checks

Codex review of 0.5.0-rc.4, finding RC4-01: after a cut component
download, a retry in the same Keepin session trusted the partial file's
modification time, because this session had opened it. A file put in its
place was gone on from (`Range: bytes=50000-`), refused by the checksum,
and removed.

## Reproduction (before any change)

`review_rc4_test.go` from Codex, added unchanged except gofmt, on
4863c0f (code = RC.4, ada817a): `TestRC4RetryInSameSession` failed 3/3
for both sizes, the same four errors as Codex's `final-rc4.log`. The
three other tests passed 3/3. See `rc4-01-reproduce-before.txt`.

## Fix

| Commit | Change |
| --- | --- |
| 80663a4 | `owned.Ledger.Closed(rel)`: a file's time proves it only while Keepin writes it. Each writer confirms the bytes it wrote before it closes the file, whatever ended the write (cut, Batal, refusal, error), then calls `Closed`. From then on, in the same session as after a restart, only those bytes prove the file. Component download, extraction, update download and `WriteFile`. `TestAlteredPartialIsRefusedAndDropped` expected the old behaviour and is split in two (below). |
| 93f07f6 | Review round 1: a fresh download that got no byte removes its empty file after closing it, while its time still proves it. A `Reserve` whose ledger save fails no longer leaves the time trusted. |
| f2e3771 | Review round 2: an extracted file that fails before its first byte is removed the same way. A failed `Reserve` save keeps the marker of a writer already at that file. **beta.1 code.** |
| a45e8d8 | Tests only: CI race-runner limits (see "CI" below). |

What stays as it was: a partial that still begins with the bytes Keepin
confirmed resumes from the stored offset with `If-Range`, in the same
session (`TestRC4IntactRetryInSameSession`,
`TestRetryAfterACutKeepsResuming`: two cuts, then the rest) and after a
restart (`TestCutDownloadGoesOnWhereItStopped`). The checksum check is
unchanged.

Changed test, stated plainly: `TestAlteredPartialIsRefusedAndDropped`
changed bytes of the partial on disk in the same session and expected
them to be resumed, refused and deleted. That was the RC4-01 behaviour.
Now:
- `TestAlteredPartialIsKeptAndStartedOver`: that partial is kept whole in
  `staging\kept` and the download starts from zero.
- `TestAlteredPartialIsRefusedAndDropped`: the whole SHA-256 still
  refuses altered bytes, now served by the host on resume.

## Independent reviews (fresh subagents, private read-only copies)

| Round | Code | HIGH | MEDIUM | LOW | NIT | Result |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 80663a4 | 0 | 1 | 2 | 3 | MEDIUM and LOW-1 fixed in 93f07f6 with tests that failed first; LOW-2 accepted (below) |
| 2 | 93f07f6 | 0 | 0 | 1 | 3 | LOW and two NITs fixed in f2e3771 with a test that failed first |

- **Round 1, MEDIUM:** Batal, or a cut right after the headers, before
  the first byte of a fresh download left an empty `.part` that nothing
  could prove once closed. In the same session it stayed, or a retry
  moved Keepin's own empty file into `staging\kept`. No data was at risk.
  Test: `TestEarlyEndLeavesNothingBehind`; the update side is
  `TestDownloadStoppedBeforeAnyByteLeavesNothing`.
- **Round 1, LOW-1:** a `Reserve` whose save failed left the time
  trusted. Test: `TestReserveNotSavedLeavesNoTimeProof`.
- **Round 1, LOW-2, accepted:** if `Sync` itself fails when a write
  stops before the first confirm, nothing is recorded. The file is then
  left alone, never removed: the safe side.
- **Round 1, NITs:**
  - A resume in the same session now reads the partial up to three times
    to prove it.
  - One Batal case never reaches the transfer, but other tests cover that
    path.
  - The `confirm` on a disk-full write is not tested.
- **Round 2, LOW:** an archive entry failing on its first read left an
  empty extracted file that the install's clean-up could not prove.
  Test: `TestExtractionFailingAtOnceLeavesNothing`.
- **Round 2, NITs:**
  - Fixed: a `Reserve` save failure no longer clears the marker of a
    running writer.
  - Fixed: the update test stops only once the file exists.
  - Not changed: on a failed save, the in-memory entry keeps the new
    fields. Nothing is falsely proven by that.

## Mutation checks (each part of the fix removed alone)

| Removed | Caught by |
| --- | --- |
| `Closed` does nothing | `TestRC4RetryInSameSession`, `TestClosedEndsTheTimeProof`, `TestClosedReplacementIsNotReserved`, `TestAfterACutInTheSameRun` |
| `Closed` in the component download | `TestRC4RetryInSameSession`, `TestAfterACutInTheSameRun` (Hapus, Nanti, Batal with a replaced file) |
| Confirm on every end of the component download | `TestCancelInstall`, `TestCancelRemovesThePartialDownload` |
| `Closed` and confirm on error in the update download | `TestStoppedDownloadIsProvenByContentInTheSameRun` |
| Confirm on error alone in the update download | `TestStoppedDownloadIsProvenByContentInTheSameRun` |
| Confirm on a failed extraction copy | `TestFailedExtractionIsProvenByContent` |
| `closed()` after extraction | `TestFailedExtractionIsProvenByContent` |
| `Closed` in `WriteFile` | `TestFailedWriteFileIsProvenByContent` |
| Removal of an empty fresh download (components) | `TestEarlyEndLeavesNothingBehind` |
| Removal of an empty update download | `TestDownloadStoppedBeforeAnyByteLeavesNothing` |
| `Reserve` clearing the marker when its save fails | `TestReserveNotSavedLeavesNoTimeProof` |
| Failed-extraction flag (`closed(false)` always) | `TestExtractionFailingAtOnceLeavesNothing` |

12 mutations, all caught. During the first mutation batch, the full
package run also showed that the first version of the fix left Keepin's
own small partial after an early Batal. That was fixed before the
commit, by confirming on every end of the transfer.

## Same-session flows Codex asked to check

`TestAfterACutInTheSameRun`: after a cut, in the same session, for each
of Hapus, Nanti and Batal-on-retry:
- With Keepin's intact partial: the partial and its record are gone, and
  no copy is kept.
- With a file put in its place: that file is still there, byte for byte.

## CI

- **80663a4:** both runs green.
- **93f07f6 and f2e3771:** one race-detector run each failed, in
  different tests: two `transaction never ended` (`settle`'s 10 s limit)
  and one setup install stopped by a 200 ms stall watchdog meant for the
  update under test. The other run of each commit passed both jobs, and
  vet/test/build passed every time.
- Locally the affected tests take as long on f2e3771 as on 4863c0f
  (5 runs each: for example 4.26 vs 4.44 s, 0.87 vs 0.93 s).
- The race job's components package grew from 57–95 s to 109–139 s with
  the new tests. In the failing run, the setup install alone took about
  5 s.
- a45e8d8 raises `settle`'s limit to 45 s (it only detects a hang) and
  applies the short watchdog only to the update under test. Tests only.
  Results are in `ci-runs.txt`.
