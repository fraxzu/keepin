# Test fixtures

`one-b2.mp4` and `one-b2.m4a` are a synthetic one-second clip, 25 frames
at 25 fps, 160×90 H.264 **with B-frames** (reorder delay of two frames),
and its AAC tone, each progressive with the moov after the mdat.
`one-b0.mp4` and `one-b0.m4a` are the same clip **without B-frames**, the
control. Every frame shows a generated pattern; the last frame is a white
flash at 0.96 s.

GPT Codex generated them for the independent re-review of Phase 1
Revision 1 (finding R2-01, 17 December 2026). They contain no third-party
media.

| File | Bytes | SHA-256 |
| --- | --- | --- |
| one-b0.m4a | 2,706 | `6cfe8d1a11830ae099ebc2c1f3c038ce616b98488a87092ee5f264ed719ff556` |
| one-b0.mp4 | 2,084 | `577db7712a0a0a7ff47d2a4bf2c00a5e20b556820f58a96b7961ad5c62e36cb0` |
| one-b2.m4a | 2,706 | `6cfe8d1a11830ae099ebc2c1f3c038ce616b98488a87092ee5f264ed719ff556` |
| one-b2.mp4 | 2,236 | `cec59a71db593ed3039b570c93a8bf51ea7622924b8bf25bb66d378c0de5fcd9` |
