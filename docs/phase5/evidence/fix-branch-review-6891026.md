# Independent review of 6891026 (fix/yt-quality-audio-mp4), fresh subagent, 2026-12-19
Ranked findings (summary of the reviewer's report):
1. BUG DRC preferred (planner.go:339 `return a.IsDrc`; mirrored in ytdlp prioritizeProbes ~598); tests planner_test.go:320, youtube_test.go:370, ytdlp_test.go:496 pin it; flipping makes exactly those 3 fail. Contradicts owner's stated order and youtube.go:383 comment.
2. BUG native 360p lost: youtube.go:327-331 returns fallback error without media; engine.Lookup only tries yt-dlp -> tool_required when yt-dlp missing, yt-dlp error when it fails; PRD U03 risk.
3. RISK mp4check check.go:341 rejects >5 s video with >30 samples and <=1 sync sample: valid long-GOP clips (x264 keyint 250) fail MediaInvalid.
4. RISK ytdlp maxVideoClass counts VP9/webm: Deno not asked when only VP9 HD + H.264 360p.
5. RISK partial HD drop (480p kept, 720p+ dropped) -> no fallback.
6. RISK AV1 now offered below top H.264 class (planner.go:202-206) - policy decision, WhatsApp compat.
7. RISK probe failures keep streams (ytdlp.go:689) incl. 403 / ErrNotMP4.
8. BUG(CI) gofmt fails on ytdlp.go, youtube_test.go, mux_fix_test.go.
9. Nits: esds avgBitrate for VBR (spec says 0, ffmpeg fills), ES_ID convention, AVC NAL length fixed at 4 (fails safe), trace video_id vs PRD 10.3, expectFor duration from borrowed stream, vp09 brand, tkhd ignores pasp.
Verified correct: native fallback triggers, muxed-audio pairing, fragmented keep, ftyp, esds ES_ID/bitrates, tkhd alternate_group/dims, sample_depends_on, probeAll mutex (by reading; no -race locally: no gcc), dubbed/original detection, Deno <=360 rule, mp4check vs mp4mux consistency except #3.
Checks: go vet clean; go test ./internal/... pass; race not runnable locally.
