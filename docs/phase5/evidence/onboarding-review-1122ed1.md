# Independent review of 1122ed1 (yt-dlp onboarding), fresh subagent, 2026-12-20
1 BUG repair of Broken-with-record flipped window -> set-up latched at start until Ready. FIXED (TestARepairStaysOnTheSetUp)
2 BUG yt-dlp Hapus/Nanti still offered in lookup and queue panels -> required for yt-dlp everywhere. FIXED (TestYtDlpStaysRequiredAfterTheSetUp, tool tests)
3 RISK Batal left no way in -> Pakai YouTube dulu after any attempt. FIXED (TestOnboardingLaterAfterBatal)
4 RISK focus/Narrator -> autofocus action on set-up only, announce failure/ready. FIXED (TestOnboardingFocusAndAnnouncements)
5 RISK mid-session Broken took the window -> latch. FIXED (TestYtDlpBreakingLaterKeepsTheScreens)
6 RISK no language switch on set-up -> segmented Indonesia/English. FIXED (TestOnboardingLanguage)
7 NIT damaged components.json unexplained -> problem line on set-up. FIXED
8 NIT lost Perbarui test -> TestSettingsUpdateInstalls; cancel/en/nil-components tests added. FIXED
9 NIT stale toolErr -> cleared when set-up ends. FIXED
Mutations M1 (no latch), M2 (queue panel not required), M3 (no later after Batal): all caught.
