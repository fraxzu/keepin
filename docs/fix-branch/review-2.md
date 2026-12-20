# Independent review of fix-branch 0475aee, 9f31e42, 1b0152f (fresh subagent, 2026-12-20)
Fixed in 504bd26 unless noted.
1 HIGH  TikTok fetcher-only formats dropped (403 counted definite) -> kept unverified on yt-dlp metadata. FIXED (test, mutant caught)
2 MED   fallback asked with no HD; muxed kept not counted -> require >360p left out, count muxed. FIXED (test, mutant caught)
3 MED   Deno missing lost native formats -> native kept with Needs=deno, UI note + Pasang, re-search when ready; Deno bound 480p. FIXED (tests)
4 MED   unverified codec/class never confirmed -> confirmOffered after mp4check. FIXED (test)
5 MED-LOW all probes 401/403 -> source_refused. FIXED (test)
6 MED-LOW timeout retried -> no retry after DeadlineExceeded. FIXED
7 LOW   silent higher fallback won -> needs sound when native has it. FIXED (test)
8 LOW   dead assertion for estimated size -> planner unit test. FIXED
9 LOW   refresh Size mismatch for unverified (pre-existing) -> NOTED
10 LOW  portrait class without width; topClass test-only; PHASE2 report old names (historical); AV1 note NoWrap -> NOTED
