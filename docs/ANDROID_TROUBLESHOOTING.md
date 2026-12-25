# Android link checks and text selection

## When YouTube requests verification

After a failed check **Detail koneksi** is already open. After a successful
one it is a button. HTTP 200 means the request
received a response. Read the player result separately. Keepin shows the
human verification message only when the player returns `LOGIN_REQUIRED`
and the reason mentions the bot check. An ordinary sign-in requirement,
an HTTP 403 and a DNS failure have different meanings.

The signed-out player session belongs to one running Keepin process.
**Buka di YouTube** opens a normalized page. Signing in there does not
sign Keepin in. The [YouTube Data API](https://developers.google.com/youtube/data/reference/rest/v3/videos/list)
provides video resources. Its [OAuth scopes](https://developers.google.com/youtube/data/guides/authentication)
do not turn the response into a downloadable media file.
[YouTube's API policies](https://developers.google.com/youtube/terms/developer-policies)
also restrict downloading audiovisual content. For your own uploads, see
[Save to device in YouTube Studio](https://support.google.com/youtube/answer/56100?co=GENIE.Platform%3DAndroid&hl=en).

Keepin does not know why one request is refused and another is not. On
22 December 2026 the same engine asked about the same video from a PC and a
phone, in the same second and from the same public address. The PC got
`OK` and the phone `LOGIN_REQUIRED`. Half an hour earlier the PC had been
refused as well, for another video it had read ten minutes before. A local recorder showed the
same TLS handshake, HTTP/2 settings and request bodies from both, with only
Go's random header order differing between runs, and the phone's test ran
without MyGo or the app. Later that day the phone read that video at the
first try. See [the report](ANDROID_REPORT_0.2.5.md).
yt-dlp's maintainers name the address, the pace of requests and the trust
of the session as [possible causes](https://github.com/yt-dlp/yt-dlp/issues/10128),
and YouTube publishes none. What Keepin controls is how often it asks: since
0.2.5 one check serves every format of a video until its addresses expire,
and a network Android merely reports again no longer discards it.

On that bot check, and when YouTube's media server still refuses a download
after its addresses were renewed (once per download), Keepin reads the video through the bundled yt-dlp
instead, with yt-dlp-ejs, QuickJS-NG and a PO token made by an offline
WebView, without an account or cookies. It tries the default route, then
IPv4, then IPv6, and the connection details list these steps. If that is
refused too, Keepin stops and says so. It cannot get past a block of the
whole network address.

After that, or any other refusal, stop. The queue retains any saved checkpoint. A manual
retry validates the current source before appending data. In 0.2.4 the
Android link form remembers the last verification in memory so sharing
that video again does not silently retry it. An explicit check remains
available. Concurrent requests on one client share visitor initialization.

## Comparing the phone and Windows

1. Use a video you own or have permission to test. On Android, use **Cari**
   once. A cached result has no new connection report.
2. For an independent Windows observation use
   `go run ./cmd/keepin-engine diagnose <youtube-link>`. This checks the
   native engine and stops before media transfer. Each CLI process starts
   with a fresh visitor session.
3. Compare the time, session reuse, DNS counts, connected IP family,
   HTTP and TLS versions, HTTP status and player result. DNS counts
   describe the answers seen during resolution. They cannot identify the
   server, public IP or reason for verification. Two devices on one Wi-Fi
   network can receive different player results. Android lists IPv6 answers
   on networks without IPv6, because Go asks its resolver for all of them,
   and Windows leaves them out. The connected family is what counts.
4. Share only the text of the diagnostic panel. Crop out the input,
   download list and system notifications from screenshots.

## Xiaomi selection toolbar

In 0.2.3 the MIUI toolbar attempted to cast MyGo's surface to a
`TextView` during a long press. MyGo requests a [floating action mode](https://developer.android.com/reference/android/view/ActionMode#TYPE_FLOATING)
from its [surface](https://github.com/egoist/mygo/blob/v1.0.0-beta.13/internal/mobile/android/mygo/src/main/java/dev/mygo/SurfaceWindow.kt).
In 0.2.4 Keepin uses a native [EditText](https://developer.android.com/reference/android/widget/EditText)
via the [MyGo plugin view API](https://github.com/egoist/mygo/blob/v1.0.0-beta.13/docs/mobile/plugins.md#native-views).
If view creation fails, the Go field remains available.

To check the fix, long-press the field, paste harmless text, select it
and use the keyboard action. Invalid text should produce feedback without
a network request. Check only the Keepin process log for
`ClassCastException` involving `miuix.toolbar` or a native field creation
failure. Verify **Tempel**, sharing into the app, scrolling and keyboard
dismissal separately. A player refusal does not test the toolbar.

Run offline regression tests from the repository root.

```powershell
go test -count=1 ./cmd/keepin-mobile/... ./internal/platform/youtube ./internal/jobs ./internal/engine
go vet ./...
```
