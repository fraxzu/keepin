# Independent review of phase5-prep 717701b..e2dc5aa (fresh subagent, 2026-12-19)
Findings (fixed in 51f17f0 unless noted):
1 BUG no-channel/other-key build applied update.json download -> ReadyToApply (On + signed kept manifest == Available). FIXED
2 probe errors refused permanently -> only clean wrong-version answer refuses; session-ending skip. FIXED
3 second Apply from old image wiped Installed record -> early return; undo restores record. FIXED
4 failed rollback -> Healthy -> retry unless ErrNoExe/NotExist. FIXED
5 save errors ignored -> uncountable start rolls back; Installed+Running==From+.bad settled. FIXED
6 health gaps -> Begin before fonts; clean-exit healthy only after window; timer via win.Update. FIXED
7 no Keepin.exe between renames -> documented (microseconds); copy fallback on failed undo. PARTIAL (documented)
8 sign didn't check -version vs exe -> sign probes the build. FIXED
9 build.ps1 weak key check -> keepin-release keys, build stops. FIXED
10 apply.json not tied to an exe -> Record.Exe, EqualFold. FIXED
11 applied after confirmed quit with unfinished jobs -> wait for queue done (PRD 9.4). FIXED
12 silent never-applies -> writable check before probe; failure note in Settings. FIXED
13 tests: probe timeout added; UI/main wiring tests still missing (covered by real e2e). PARTIAL
14 rollback launch vs dying instance (WaitFor 15 s) -> accepted, noted
15 Inno nits: DefaultGroupName removed, 6.3+ noted, no data removal while Keepin runs; installer downgrade documented. FIXED/DOC
16 status "up to date" after rollback; notice lost if crash before window -> accepted, noted
Verified correct by reviewer: signed bytes survive envelope Marshal, sign defaults, probe only after hash, running-exe rename, same-folder renames, second instance not counted, lock order, crash-before/after-swap settle, restart flag, build.ps1 PS 5.1 quoting, Inno constants with lowest privileges.
