package dev.mygo

import android.annotation.SuppressLint
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.graphics.Color
import android.graphics.SurfaceTexture
import android.media.AudioAttributes
import android.media.AudioFocusRequest
import android.media.AudioManager
import android.media.MediaPlayer
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Log
import android.view.Surface
import android.view.TextureView
import android.view.View
import android.widget.FrameLayout
import androidx.activity.ComponentActivity
import androidx.activity.OnBackPressedCallback
import java.io.File
import java.io.FileInputStream
import org.json.JSONObject

/**
 * Plays one of Keepin's saved files, or a video at its address before it is
 * saved, under the controls MyGo draws (player.go).
 * All of it runs on the UI thread: MyGo calls plugins there, and a MediaPlayer
 * made there answers there.
 */
@SuppressLint("ViewConstructor")
internal class KeepinPlayer(context: Context, private val viewId: Long, args: JSONObject) :
    FrameLayout(context), TextureView.SurfaceTextureListener {
    private val path = args.optString("path")
    private val address = args.optString("address")
    private val header = args.optJSONObject("header")
    private val main = Handler(Looper.getMainLooper())
    private val app: Context = PluginHost.context
    private val player = MediaPlayer()
    private val texture = TextureView(context)
    /** The texture the video draws on, kept while the view is out of the window. */
    private var kept: SurfaceTexture? = null
    private var surface: Surface? = null

    private var ready = false
    private var closed = false
    private var failed = ""
    /** What the user asked for, which waits for the file and its surface. */
    private var wanted = false
    private var playing = false
    private var ended = false
    private var muted = false
    private var length = 0
    private var videoWidth = 0
    private var videoHeight = 0

    /** The file has a video, and some of it reached the screen. */
    private var picture = false
    private var drawn = false
    private var blankAt = 0L
    private var blankFrom = 0

    // One seek at a time: the newest asked for meanwhile goes next. A finger
    // on the slider asks for more than any decoder follows.
    private var seeking = false
    private var seekAt = 0L
    private var goingN = 0L
    private var nextMs = -1L
    private var nextN = 0L
    private var soughtN = 0L

    private val sound: AudioAttributes = AudioAttributes.Builder()
        .setUsage(AudioAttributes.USAGE_MEDIA)
        .setContentType(AudioAttributes.CONTENT_TYPE_MOVIE)
        .build()
    private val audio: AudioManager? = app.getSystemService(AudioManager::class.java)
    // Android lowers the sound by itself for a short notice of another app.
    private val focus: AudioFocusRequest = AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN)
        .setAudioAttributes(sound)
        .setOnAudioFocusChangeListener({ change -> focusChanged(change) }, main)
        .build()
    private var focused = false
    /** Goes on by itself once the other app, such as a call, is done. */
    private var resume = false

    /** Headphones pulled out: the sound must not go on from the speaker. */
    private val noisy = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) = pause()
    }

    /**
     * Android's back. MyGo takes the deepest of several Android views for the
     * window in front, and with the link field on the page too would leave
     * Keepin instead of closing the player.
     */
    private val back = object : OnBackPressedCallback(true) {
        override fun handleOnBackPressed() = send(back = true)
    }

    private val tick = object : Runnable {
        override fun run() {
            if (!playing) return
            if (blank()) {
                fail("picture", "no frame drawn")
                return
            }
            send()
            main.postDelayed(this, TICK)
        }
    }

    init {
        players[viewId] = this
        setBackgroundColor(Color.BLACK)
        // The controls are MyGo's; a screen reader finds nothing here.
        importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS
        texture.surfaceTextureListener = this
        addView(texture, FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT))
        player.setOnPreparedListener { prepared() }
        player.setOnVideoSizeChangedListener { _, width, height -> resized(width, height) }
        player.setOnSeekCompleteListener { sought() }
        player.setOnCompletionListener { finished() }
        player.setOnInfoListener { _, what, _ ->
            when (what) {
                MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START -> shown()
                MediaPlayer.MEDIA_INFO_VIDEO_NOT_PLAYING -> fail("picture", "video not playing")
            }
            false
        }
        player.setOnErrorListener { _, what, extra ->
            fail(if (extra == MediaPlayer.MEDIA_ERROR_IO) "open" else "decode", "error $what/$extra")
            true
        }
        // Go waits while a view is made: the file is opened after that.
        main.post { load() }
    }

    private fun load() {
        if (closed) return
        if (address.isNotEmpty()) {
            stream()
            return
        }
        val file = File(path)
        if (!file.isFile) {
            fail("missing", "no file")
            return
        }
        try {
            player.setAudioAttributes(sound)
            // By its descriptor, so that a path is never taken for an address.
            FileInputStream(file).use { player.setDataSource(it.fd) }
            player.prepareAsync()
        } catch (e: Exception) {
            fail("open", e.javaClass.simpleName)
        }
    }

    /** Opens the address, which only a source found by Keepin gives. */
    private fun stream() {
        val at = Uri.parse(address)
        if (at.scheme != "https") {
            fail("open", "not https")
            return
        }
        val sent = HashMap<String, String>()
        header?.keys()?.forEach { sent[it] = header.getString(it) }
        try {
            player.setAudioAttributes(sound)
            player.setDataSource(app, at, sent)
            player.prepareAsync()
        } catch (e: Exception) {
            fail("open", e.javaClass.simpleName)
            return
        }
        main.postDelayed({ if (!ready) fail("open", "no answer") }, 30_000)
    }

    private fun prepared() {
        if (closed || failed.isNotEmpty()) return
        ready = true
        length = player.duration.coerceAtLeast(0)
        picture = runCatching {
            player.trackInfo.any { it.trackType == MediaPlayer.TrackInfo.MEDIA_TRACK_TYPE_VIDEO }
        }.getOrDefault(player.videoWidth > 0)
        resized(player.videoWidth, player.videoHeight)
        volume()
        if (nextMs >= 0) startSeek()
        begin()
        send()
    }

    fun play() {
        if (closed || failed.isNotEmpty()) return
        wanted = true
        begin()
        send()
    }

    /** Starts what the user wants played, once the file and its surface are there. */
    private fun begin() {
        if (!wanted || playing || !ready || closed || failed.isNotEmpty()) return
        if ((picture || address.isNotEmpty()) && surface == null) return
        if (!muted && !takeFocus()) {
            wanted = false
            send(busy = true)
            return
        }
        try {
            player.start()
        } catch (e: IllegalStateException) {
            fail("decode", "start")
            return
        }
        playing = true
        ended = false
        watch()
        keepScreenOn = true
        app.registerReceiver(noisy, IntentFilter(AudioManager.ACTION_AUDIO_BECOMING_NOISY))
        main.removeCallbacks(tick)
        main.postDelayed(tick, TICK)
    }

    fun pause() {
        if (closed) return
        wanted = false
        resume = false
        halt()
        dropFocus()
        send()
    }

    /** Stops the file where it is, for now or for good. */
    private fun halt() {
        if (!playing) return
        playing = false
        keepScreenOn = false
        main.removeCallbacks(tick)
        runCatching { app.unregisterReceiver(noisy) }
        if (!ended) runCatching { player.pause() }
    }

    private fun finished() {
        if (closed || failed.isNotEmpty()) return
        ended = true
        wanted = false
        resume = false
        halt()
        dropFocus()
        send()
    }

    fun seek(ms: Long, n: Long) {
        if (closed || failed.isNotEmpty()) return
        nextMs = ms.coerceAtLeast(0)
        nextN = n
        // A decoder that never answers holds up no later seek.
        if (ready && (!seeking || SystemClock.elapsedRealtime() - seekAt > 3000)) startSeek()
    }

    private fun startSeek() {
        val to = nextMs.coerceAtMost(length.toLong())
        goingN = nextN
        nextMs = -1
        seeking = true
        seekAt = SystemClock.elapsedRealtime()
        ended = false
        // The moment under the finger, not the key frame before it.
        try {
            player.seekTo(to, MediaPlayer.SEEK_CLOSEST)
        } catch (e: RuntimeException) {
            Log.w("keepin", "player: seek: ${e.javaClass.simpleName}")
            sought()
        }
    }

    private fun sought() {
        if (closed) return
        seeking = false
        if (nextMs >= 0) {
            startSeek()
            return
        }
        soughtN = goingN
        watch()
        send()
    }

    fun mute(on: Boolean) {
        if (closed) return
        var busy = false
        muted = on
        // Without a sound of its own, it leaves the others theirs.
        if (on) {
            dropFocus()
        } else if (playing && !takeFocus()) {
            muted = true
            busy = true
        }
        if (failed.isEmpty()) volume()
        send(busy)
    }

    private fun volume() {
        val v = if (muted) 0f else 1f
        runCatching { player.setVolume(v, v) }
    }

    private fun takeFocus(): Boolean {
        if (!focused) focused = audio == null || audio.requestAudioFocus(focus) == AudioManager.AUDIOFOCUS_REQUEST_GRANTED
        return focused
    }

    private fun dropFocus() {
        focused = false
        audio?.abandonAudioFocusRequest(focus)
    }

    private fun focusChanged(change: Int) {
        if (closed) return
        when (change) {
            AudioManager.AUDIOFOCUS_LOSS -> pause()
            AudioManager.AUDIOFOCUS_LOSS_TRANSIENT -> {
                focused = false
                if (!playing) return
                resume = true
                wanted = false
                halt()
                send()
            }
            AudioManager.AUDIOFOCUS_GAIN -> {
                focused = true
                if (!resume) return
                resume = false
                play()
            }
        }
    }

    private fun fail(code: String, why: String) {
        if (closed || failed.isNotEmpty()) return
        Log.w("keepin", "player: $code: $why")
        failed = code
        back.remove() // the view goes, and the reason takes its place
        wanted = false
        resume = false
        halt()
        dropFocus()
        send()
    }

    /**
     * Whether the sound goes on over a stage that stays black: Android plays a
     * file's sound alone when it cannot decode its picture, and may not say so.
     */
    private fun blank(): Boolean = picture && !drawn && !seeking &&
        (position() - blankFrom > 4000 ||
            // A stream may only be waiting for the network.
            address.isEmpty() && SystemClock.elapsedRealtime() - blankAt > 12_000)

    private fun watch() {
        blankAt = SystemClock.elapsedRealtime()
        blankFrom = position()
    }

    private fun shown() {
        if (drawn || closed) return
        drawn = true
        picture = true
        send()
    }

    private fun position(): Int = when {
        !ready || failed.isNotEmpty() -> 0
        ended -> length
        else -> runCatching { player.currentPosition }.getOrDefault(0)
    }

    private fun send(busy: Boolean = false, back: Boolean = false) {
        if (closed) return
        PluginHost.emit(KeepinPlugin.ID, "player", mapOf(
            "id" to viewId, "ready" to ready, "playing" to playing, "ended" to ended, "picture" to picture, "drawn" to drawn,
            "width" to videoWidth, "height" to videoHeight, "muted" to muted, "busy" to busy, "back" to back,
            "positionMs" to position(), "durationMs" to length, "seek" to soughtN, "failed" to failed,
        ))
    }

    // MediaPlayer gives the size as the video shows, a phone's rotation
    // applied.
    private fun resized(width: Int, height: Int) {
        if (width <= 0 || height <= 0 || (width == videoWidth && height == videoHeight)) return
        picture = true // which Android's list of tracks leaves out for a playlist
        videoWidth = width
        videoHeight = height
        requestLayout()
        send()
    }

    /** The whole picture in the middle of the stage, in its own shape. */
    override fun onLayout(changed: Boolean, left: Int, top: Int, right: Int, bottom: Int) {
        val w = right - left
        val h = bottom - top
        var pw = w
        var ph = h
        if (videoWidth > 0 && videoHeight > 0 && w > 0 && h > 0) {
            if (videoWidth.toLong() * h > videoHeight.toLong() * w) {
                ph = (w.toLong() * videoHeight / videoWidth).toInt().coerceAtLeast(1)
            } else {
                pw = (h.toLong() * videoWidth / videoHeight).toInt().coerceAtLeast(1)
            }
        }
        texture.measure(
            View.MeasureSpec.makeMeasureSpec(pw, View.MeasureSpec.EXACTLY),
            View.MeasureSpec.makeMeasureSpec(ph, View.MeasureSpec.EXACTLY),
        )
        val x = (w - pw) / 2
        val y = (h - ph) / 2
        texture.layout(x, y, x + pw, y + ph)
    }

    override fun onAttachedToWindow() {
        super.onAttachedToWindow()
        back.remove()
        if (!closed) (PluginHost.activity as? ComponentActivity)?.onBackPressedDispatcher?.addCallback(back)
    }

    override fun onDetachedFromWindow() {
        back.remove()
        super.onDetachedFromWindow()
    }

    // The Activity stopped, or the view left the window.
    override fun onWindowVisibilityChanged(visibility: Int) {
        super.onWindowVisibilityChanged(visibility)
        if (visibility != View.VISIBLE) pause()
    }

    override fun onSurfaceTextureAvailable(t: SurfaceTexture, width: Int, height: Int) {
        if (closed) return
        val old = kept
        if (old != null) {
            // Back in the window, with the texture the decoder still draws on.
            if (old !== t) texture.setSurfaceTexture(old)
            if (ready && !playing && !ended && !seeking && picture) {
                nextMs = position().toLong()
                startSeek() // draws the picture it stands at again
            }
            return
        }
        kept = t
        val s = Surface(t)
        surface = s
        player.setSurface(s)
        begin()
        send()
    }

    override fun onSurfaceTextureSizeChanged(t: SurfaceTexture, width: Int, height: Int) {}

    override fun onSurfaceTextureDestroyed(t: SurfaceTexture): Boolean = closed

    // Also called as the view changes its size: a frame has a time.
    override fun onSurfaceTextureUpdated(t: SurfaceTexture) {
        if (!drawn && t.timestamp != 0L) shown()
    }

    /** Frees everything, also while the file is still being opened. */
    fun close() {
        if (closed) return
        halt()
        dropFocus()
        closed = true
        back.remove()
        players.remove(viewId)
        main.removeCallbacksAndMessages(null)
        player.setOnPreparedListener(null)
        player.setOnVideoSizeChangedListener(null)
        player.setOnSeekCompleteListener(null)
        player.setOnCompletionListener(null)
        player.setOnInfoListener(null)
        player.setOnErrorListener(null)
        val drew = surface
        // One the view has goes with the view (onSurfaceTextureDestroyed).
        val loose = if (texture.isAvailable) null else kept
        surface = null
        kept = null
        // It waits for the decoder, which the UI thread should not.
        Thread {
            runCatching { player.release() }
            drew?.release()
            loose?.release()
        }.start()
    }

    companion object {
        private const val TICK = 250L
        private val players = HashMap<Long, KeepinPlayer>()

        /** An order of Go's (phone.Player), about a view that may be gone. */
        fun order(args: JSONObject) {
            val p = players[args.getLong("id")] ?: return
            when (args.getString("do")) {
                "play" -> p.play()
                "pause" -> p.pause()
                "mute" -> p.mute(args.optBoolean("on"))
                "seek" -> p.seek(args.optLong("ms"), args.optLong("n"))
                "close" -> p.close()
            }
        }
    }
}
