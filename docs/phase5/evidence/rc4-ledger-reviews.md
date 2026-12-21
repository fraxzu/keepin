# RC.4: RC3-01, RC3-02 and three independent review rounds

Codex review of RC.3: `Keepin-RC\0.5.0-rc.3\review-codex\` (REVIEW.md,
PROMPT-CLAUDE.md, review_rc3_test.go, isolated.py). The reviewers are
separate subagents with no part in the implementation. Each round was read
only; rounds 2 and 3 worked in a private `git archive` copy.

## Reproduction before the fix

| What | Code | Result | Evidence |
| --- | --- | --- | --- |
| `review_rc3_test.go` (Codex), `-count=3` | 04d9424 (= RC.3 code d080e45) | 3/3 FAIL: replacement lost at startup and uninstall; 4 look-alikes deleted at uninstall; 2 deleted by `StateFile.Load` | `rc3-reproduce-before.txt` |
| `isolated.py` (Codex) on the RC.3 EXE, startup ×3, remove ×3 | RC.3 `00584675…92c4` | same as Codex's `realstart.log` and `cli.log`: 2 files deleted at each start, 5 at each data removal | `rc3-exe-before.txt` |

## The fix (4fc2e37) and the review rounds

**RC3-01.** A file's modification time proves an open ledger entry only
while the Keepin that opened it runs (`opened`). After a stop, an open
entry is proven by content only:
- the content it replaces (`prevSize`/`prevSha256`), or
- the SHA-256 of the bytes Keepin confirmed writing (`partSize`/`partSha256`,
  recorded after each sync; `Ledger.Prove`, `Checkpoint`, `owned.Writer`).

**RC3-02.** `WriteAtomic` names its copy
`.<name>-<16 hex>-<SHA-256 of content>.tmp`, created exclusively.
`StateFile.Load`, the log and dataclean remove a copy only when its
content still has that hash (`fsutil.OwnTemp`). The settings store and
the log rewrite use the same writer.

### Round 1 (on 4fc2e37): 0 HIGH, 1 MEDIUM, 5 LOW

| Finding | Disposition | Commit |
| --- | --- | --- |
| MEDIUM: a hard stop during zip extraction left Keepin's files unproven in staging for good (RC.3 cleaned them by time) | each file sealed as it is extracted and synced | 608101a |
| LOW: a download stopped before its first 4 MB confirm stays unproven | first confirm at 256 KB, then every 4 MB | 608101a |
| LOW: two stops while rewriting a record turned it into a foreign file | an earlier run's open entry takes its current proven content as Prev | 608101a |
| LOW: Rename set the opened mark before the move and kept the source's | moved only after `os.Rename` succeeds | 608101a |
| LOW: test gaps (update confirm untested, link case, extraction stop) | tests added; the link case needs the symlink privilege and is skipped locally | 608101a |
| LOW (pre-existing): the selfupdate files beside the EXE, and the log's `keepin.log`/`keepin.1.log`, are handled by fixed name | not changed: Keepin's own fixed names, like `settings.json`; listed for Codex | — |

### Round 2 (on 608101a): 0 HIGH, 1 MEDIUM, 5 LOW

| Finding | Disposition | Commit |
| --- | --- | --- |
| MEDIUM: a stop in the middle of one large file (deno.exe, an FFmpeg DLL) still left that file unproven | extraction proves each file's bytes as it writes them (`owned.Writer`, 256 KB then 4 MB) | 9685934 |
| LOW: `TestHardStopDuringADownloadLeavesItProven` flaky (7/50); CI failed once on 608101a | the test host stalls the body; 30/30 after | 9685934 |
| LOW: Reserve proved and hashed in two reads (window for a replacement) | one read (`readProof`) proves and hashes | 9685934 |
| LOW: about four reads of a large partial on resume | one fewer (same change) | 9685934 |
| LOW: early confirm in component downloads and Rename's order untested | `TestDownloadConfirmsEarly`, `TestWriterConfirmsEarly` | 9685934 |
| LOW (pre-existing): install sealed whatever was on disk, not what was written | the install compares with the sums written; a change is refused | 9685934 |
| Found while testing: a reader holding `owned.json` made Keepin's atomic replace fail ("Access is denied") | `WriteAtomic` retries the move 3 times (50/100/200 ms) | 9685934 |
| Pre-existing, noted: the log's fixed files follow a `logs` junction | not changed; listed for Codex | — |

### Round 3 (on 9685934): 0 HIGH, 0 MEDIUM, 5 LOW

| Finding | Disposition | Commit |
| --- | --- | --- |
| LOW: a ledger save failing during extraction was reported as a damaged component | `owned.ErrNotRecorded` → StateWriteFailed | ada817a |
| LOW: the partial record's `WriteFile` move had no retry | `fsutil.Replace` used there too | ada817a |
| LOW: a save that fails for good (read-only `owned.json`) now waits about 350 ms each time | not changed: only on a broken setup; listed for Codex | — |
| LOW: no test for a staged file changed after extraction, nor for an earlier rewrite proven by its old content | `TestStagedFileChangedAfterExtractionIsRefused`, `TestEarlierRewriteProvenByOldContent` | ada817a |
| LOW: two tests leaked a file handle per retried move | fixed | ada817a |

## Mutation checks (each fix removed, the named tests must fail)

| Mutation | Fails |
| --- | --- |
| time proves after a stop again | `TestReviewRC3OpenReplacement` (startup, uninstall), `TestReplacementAfterAStopIsNotKeepins` (4 cases), `TestStopBetweenWriteAndSeal`, `TestReplacedPartialIsNeitherResumedNorTrimmed` (2), `TestCutDownloadGoesOnlyWhileItIsKeepins` |
| no proof from confirmed bytes | `TestCutDownloadGoesOnWhereItStopped`, `TestProofFollowsTheWrites`, `TestCutDownloadGoesOnlyWhileItIsKeepins`, `TestStopBetweenWriteAndSeal` |
| `StateFile.Load` removes by prefix again | `TestReviewRC3LoadLookalikes`, `TestOnlyAProvenCopyGoes`, `TestStateFileSurvivesAStopWhileSaving` |
| `OwnTemp` trusts the name | `TestOnlyAProvenCopyGoes`, `TestStateFileSurvivesAStopWhileSaving` |
| component download records no confirms | `TestCutDownloadGoesOnWhereItStopped` |
| extraction seals nothing / proves nothing | `TestExtractedFilesAreProvenAtOnce` |
| an earlier open entry keeps its stale Prev | `TestTwoStopsWhileRewriting` |
| update writer confirms nothing | `TestHardStopDuringADownloadLeavesItProven` |
| no early confirm (owned.Writer / components) | `TestWriterConfirmsEarly` / `TestDownloadConfirmsEarly` |
| Rename keeps the source's mark | `TestWriterConfirmsEarly` |
| `readProof` ignores confirmed bytes / old content | `TestCutDownloadGoesOnWhereItStopped`, `TestProofFollowsTheWrites` / `TestEarlierRewriteProvenByOldContent` |
| install ignores what was written | `TestStagedFileChangedAfterExtractionIsRefused` |

The reviewers repeated most of these in their private copies; round 3
found two surviving mutations, now covered (above).

## Behaviour after an upgrade from RC.3 (by design)

- RC.3's temporary copies (`.<name>-<random>`) cannot be proven: they stay.
- RC.3's open entries carry no confirmed bytes: after the upgrade their
  files are not proven; a partial download of RC.3 is set aside into
  `staging\kept\` rather than resumed. Owner decision: leave unproven old
  files.
