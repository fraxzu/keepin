package dev.mygo

import android.Manifest
import android.app.Activity
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.ActivityNotFoundException
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Environment
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager
import android.provider.DocumentsContract
import android.provider.MediaStore
import android.provider.Settings
import androidx.core.content.FileProvider
import java.io.File
import java.io.IOException
import org.json.JSONObject

/** Keepin's Android side: the download service, the gallery and links shared to the app. */
class KeepinPlugin : MyGoPlugin {
    private var field: KeepinLinkField? = null

    init {
        PluginHost.registerView("keepin.link") { context, id, args ->
            KeepinLinkField(context, id, args.optString("font")).also { field = it }
        }
        PluginHost.registerView("keepin.player") { context, id, args -> KeepinPlayer(context, id, args) }
        PluginHost.onIntent = { if (KeepinUpdates.tapped(PluginHost.context, it)) updateTapped() }
    }

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "link" -> {
                field?.applyState(args)
                reply.success(null)
            }
            "player" -> {
                KeepinPlayer.order(args)
                reply.success(null)
            }
            "ready" -> {
                if (!ready) watchConnection()
                ready = true
                shared?.let { PluginHost.emit(ID, "shared", mapOf("text" to it)) }
                shared = null
                if (tapped) PluginHost.emit(ID, "update")
                tapped = false
                reply.success(null)
            }
            "work" -> {
                KeepinDownloadService.show(
                    PluginHost.context,
                    KeepinWork(args.optString("title"), args.optString("text"), args.optInt("percent", -1), args.optBoolean("pausable")),
                )
                reply.success(null)
            }
            "idle" -> {
                KeepinDownloadService.stop(PluginHost.context)
                reply.success(null)
            }
            "finished" -> {
                // In front, the app shows it itself.
                if (!KeepinNotices.inFront()) KeepinNotices.finished(PluginHost.context, args.optString("title"), args.optString("text"))
                reply.success(null)
            }
            "notifications" -> {
                if (Build.VERSION.SDK_INT < 33) reply.success(true)
                else PluginHost.requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS)) { reply.success(it) }
            }
            "play" -> {
                // Shell.OpenPath shares the file rather than opens it.
                val a = PluginHost.activity ?: throw IOException("no activity")
                val c = PluginHost.context
                val uri = FileProvider.getUriForFile(c, c.packageName + ".mygo.files", File(args.optString("path")))
                try {
                    a.startActivity(
                        Intent(Intent.ACTION_VIEW).setDataAndType(uri, args.optString("mime")).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION),
                    )
                    reply.success(null)
                } catch (e: ActivityNotFoundException) {
                    reply.failure(PluginFailure("NoPlayer", e.toString()))
                }
            }
            "texts" -> {
                KeepinTexts.hint = args.getString("hint")
                KeepinTexts.field = args.getString("field")
                KeepinTexts.pause = args.getString("pause")
                KeepinTexts.working = args.getString("working")
                KeepinTexts.done = args.getString("done")
                KeepinTexts.light = KeepinFieldColors.of(args.getJSONObject("light"))
                KeepinTexts.dark = KeepinFieldColors.of(args.getJSONObject("dark"))
                field?.texts()
                // They come with the theme too, whose change no view hears of
                // below Android 12.
                field?.colors()
                field?.useFont(args.optString("font"))
                reply.success(null)
            }
            "picture" -> away(reply, "Picture") {
                KeepinPictures.draw(File(args.getString("from")), File(args.getString("to")), args.getInt("side"))
            }
            "folder" -> pickFolder(reply)
            "copyTo" -> away(reply, "Copy") {
                copyTo(Uri.parse(args.getString("folder")), File(args.getString("path")), args.getString("name"), args.getString("mime"))
            }
            "decoders" -> away(reply, "Decoders") { KeepinDecoders.read() }
            "updates" -> away(reply, "Updates") {
                KeepinUpdates.follow(PluginHost.context, args)
                null
            }
            "hasGallery" -> reply.success(Build.VERSION.SDK_INT >= 29)
            "install" -> install(File(args.getString("path")), reply)
            "gallery" -> gallery(File(args.optString("path")), args.optString("name"), args.optString("mime"), reply)
            "bgSnapshot" -> KeepinBotGuard.snapshot(
                PluginHost.context,
                args.getString("interpreterJs"),
                args.getString("program"),
                args.getString("globalName"),
                reply,
            )
            "bgMint" -> KeepinBotGuard.mint(
                args.getString("integrityToken"),
                args.getString("contentBinding"),
                reply,
            )
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }

    private fun away(reply: PluginReply, code: String, work: () -> Any?) {
        Thread {
            try {
                reply.success(work())
            } catch (e: Throwable) { // a damaged file may also exhaust the memory
                reply.failure(PluginFailure(code, e.toString()))
            }
        }.start()
    }

    // Android checks that the APK carries the app's own signature and is not
    // older, and asks the user. The name is checked here: another app's APK
    // would install beside Keepin.
    private fun install(apk: File, reply: PluginReply) {
        val context = PluginHost.context
        val packages = context.packageManager
        if (packages.getPackageArchiveInfo(apk.path, 0)?.packageName != context.packageName) {
            reply.failure(PluginFailure("Package", "not this app"))
            return
        }
        fun open() {
            val uri = FileProvider.getUriForFile(context, context.packageName + ".mygo.files", apk)
            val intent = Intent(Intent.ACTION_VIEW).setDataAndType(uri, "application/vnd.android.package-archive")
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            try {
                (PluginHost.activity ?: throw IOException("no activity")).startActivity(intent)
                reply.success(true)
            } catch (e: Exception) {
                reply.failure(PluginFailure("Install", e.toString()))
            }
        }
        if (packages.canRequestPackageInstalls()) {
            open()
            return
        }
        val ask = Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:" + context.packageName))
        PluginHost.startForResult(ask) { _, _ ->
            if (packages.canRequestPackageInstalls()) open() else reply.success(false)
        }
    }

    // The folder stays Keepin's to write to after a restart.
    private fun pickFolder(reply: PluginReply) {
        PluginHost.startForResult(Intent(Intent.ACTION_OPEN_DOCUMENT_TREE)) { result, data ->
            val tree = data?.data
            if (result != Activity.RESULT_OK || tree == null) {
                reply.success(mapOf("uri" to "", "name" to ""))
                return@startForResult
            }
            away(reply, "Folder") {
                val resolver = PluginHost.context.contentResolver
                resolver.takePersistableUriPermission(
                    tree, Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION,
                )
                val doc = DocumentsContract.buildDocumentUriUsingTree(tree, DocumentsContract.getTreeDocumentId(tree))
                val name = resolver.query(doc, arrayOf(DocumentsContract.Document.COLUMN_DISPLAY_NAME), null, null, null)
                    ?.use { if (it.moveToFirst()) it.getString(0) else null }
                mapOf("uri" to tree.toString(), "name" to (name ?: tree.lastPathSegment ?: ""))
            }
        }
    }

    private fun copyTo(tree: Uri, file: File, name: String, mime: String) {
        val resolver = PluginHost.context.contentResolver
        val dir = DocumentsContract.buildDocumentUriUsingTree(tree, DocumentsContract.getTreeDocumentId(tree))
        val made = DocumentsContract.createDocument(resolver, dir, mime, name) ?: throw IOException("no document")
        try {
            val copied = file.inputStream().use { from ->
                (resolver.openOutputStream(made, "w") ?: throw IOException("no stream")).use { from.copyTo(it, 1 shl 18) }
            }
            if (copied != file.length()) throw IOException("copied $copied of ${file.length()} bytes")
        } catch (e: Exception) {
            runCatching { DocumentsContract.deleteDocument(resolver, made) }
            throw e
        }
    }

    // One observer for the process, like the listener in Go. Keep the network
    // identity here: Go gets a number that changes with it, also between two
    // Wi-Fi networks.
    private fun watchConnection() {
        val cm = PluginHost.context.getSystemService(ConnectivityManager::class.java)
        val observer = object : ConnectivityManager.NetworkCallback() {
            private var current: Network? = null
            private var last: Map<String, Any>? = null
            private var count = 0

            fun report(network: Network?, caps: NetworkCapabilities?) {
                val transport = when {
                    network == null -> "offline"
                    caps == null -> "other"
                    caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN) -> "vpn"
                    caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
                    caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "cellular"
                    caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> "ethernet"
                    else -> "other"
                }
                if (network != null && network != current) count++
                val data = mapOf(
                    "network" to count,
                    "transport" to transport,
                    "validated" to (caps?.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED) == true),
                    "portal" to (caps?.hasCapability(NetworkCapabilities.NET_CAPABILITY_CAPTIVE_PORTAL) == true),
                )
                if (network == current && data == last) return
                current = network
                last = data
                PluginHost.emit(ID, "connection", data)
            }

            override fun onCapabilitiesChanged(network: Network, caps: NetworkCapabilities) = report(network, caps)
            override fun onLost(network: Network) {
                if (current == network) report(null, null)
            }
        }
        cm.registerDefaultNetworkCallback(observer, Handler(Looper.getMainLooper()))
        val initial = cm.activeNetwork
        observer.report(initial, cm.getNetworkCapabilities(initial))
    }

    // MediaStore takes an app's own files without a permission since
    // Android 10. The row stays pending, hidden from other apps, until the
    // whole copy is written, and goes when the copy fails.
    private fun gallery(file: File, name: String, mime: String, reply: PluginReply) {
        if (Build.VERSION.SDK_INT < 29) {
            reply.failure(PluginFailure("Unsupported", "needs Android 10"))
            return
        }
        val volume = MediaStore.VOLUME_EXTERNAL_PRIMARY
        val (collection, folder) = when {
            mime.startsWith("video/") -> MediaStore.Video.Media.getContentUri(volume) to Environment.DIRECTORY_MOVIES
            mime.startsWith("audio/") -> MediaStore.Audio.Media.getContentUri(volume) to Environment.DIRECTORY_MUSIC
            else -> MediaStore.Downloads.getContentUri(volume) to Environment.DIRECTORY_DOWNLOADS
        }
        Thread {
            val resolver = PluginHost.context.contentResolver
            val uri = try {
                resolver.insert(collection, ContentValues().apply {
                    put(MediaStore.MediaColumns.DISPLAY_NAME, name)
                    put(MediaStore.MediaColumns.MIME_TYPE, mime)
                    put(MediaStore.MediaColumns.RELATIVE_PATH, "$folder/Keepin")
                    put(MediaStore.MediaColumns.IS_PENDING, 1)
                }) ?: throw IOException("no row")
            } catch (e: Exception) {
                reply.failure(PluginFailure("Insert", e.toString()))
                return@Thread
            }
            try {
                val copied = file.inputStream().use { from ->
                    (resolver.openOutputStream(uri, "w") ?: throw IOException("no stream")).use { from.copyTo(it, 1 shl 18) }
                }
                if (copied != file.length()) throw IOException("copied $copied of ${file.length()} bytes")
                resolver.update(uri, ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }, null, null)
                reply.success("$folder/Keepin")
            } catch (e: Exception) {
                runCatching { resolver.delete(uri, null, null) }
                reply.failure(PluginFailure("Copy", e.toString()))
            }
        }.start()
    }

    companion object {
        const val ID = "keepin"
        private var ready = false
        private var shared: String? = null
        private var tapped = false

        /** Text another app shared, on the UI thread: kept until Go listens. */
        fun share(text: String) {
            if (ready) PluginHost.emit(ID, "shared", mapOf("text" to text)) else shared = text
        }

        /** The notification of a new version was tapped, on the UI thread: kept until Go listens. */
        private fun updateTapped() {
            if (ready) PluginHost.emit(ID, "update") else tapped = true
        }
    }
}

internal class KeepinWork(val title: String, val text: String, val percent: Int, val pausable: Boolean)

/** What Android shows by itself, until Go gives the words of the app's language. */
internal object KeepinTexts {
    @Volatile var hint = "Tempel tautan di sini"
    @Volatile var field = "Tautan video"
    @Volatile var pause = "Jeda"
    @Volatile var working = "Unduhan berjalan"
    @Volatile var done = "Unduhan selesai"
    @Volatile var light = KeepinFieldColors("#15110C", "#5F5A53", "#FFFFFF")
    @Volatile var dark = KeepinFieldColors("#EDE8DF", "#A8A29A", "#222120")
}

/** The notifications, on channels the user can turn off one by one. */
internal object KeepinNotices {
    const val WORK = 1
    private const val WORK_CHANNEL = "keepin.downloads"
    private const val DONE_CHANNEL = "keepin.finished"
    private var next = 100

    fun inFront() = (PluginHost.activity as? androidx.activity.ComponentActivity)
        ?.lifecycle?.currentState?.isAtLeast(androidx.lifecycle.Lifecycle.State.STARTED) == true

    private fun manager(c: Context) = c.getSystemService(NotificationManager::class.java)

    private fun open(c: Context): PendingIntent = PendingIntent.getActivity(
        c, 0, Intent(c, MyGoActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK), PendingIntent.FLAG_IMMUTABLE,
    )

    fun working(c: Context, w: KeepinWork): Notification {
        manager(c).createNotificationChannel(NotificationChannel(WORK_CHANNEL, KeepinTexts.working, NotificationManager.IMPORTANCE_LOW))
        val b = Notification.Builder(c, WORK_CHANNEL)
            .setSmallIcon(android.R.drawable.stat_sys_download)
            .setContentTitle(w.title)
            .setContentText(w.text)
            .setProgress(100, w.percent.coerceIn(0, 100), w.percent < 0)
            .setContentIntent(open(c))
            .setOnlyAlertOnce(true)
            .setOngoing(true)
        if (w.pausable) {
            val pause = PendingIntent.getService(
                c, 1, Intent(c, KeepinDownloadService::class.java).setAction(KeepinDownloadService.PAUSE), PendingIntent.FLAG_IMMUTABLE,
            )
            b.addAction(Notification.Action.Builder(null, KeepinTexts.pause, pause).build())
        }
        if (Build.VERSION.SDK_INT >= 31) b.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE)
        return b.build()
    }

    fun update(c: Context, w: KeepinWork) = manager(c).notify(WORK, working(c, w))

    fun finished(c: Context, title: String, text: String) {
        manager(c).createNotificationChannel(NotificationChannel(DONE_CHANNEL, KeepinTexts.done, NotificationManager.IMPORTANCE_DEFAULT))
        manager(c).notify(
            next++,
            Notification.Builder(c, DONE_CHANNEL)
                .setSmallIcon(android.R.drawable.stat_sys_download_done)
                .setContentTitle(title).setContentText(text)
                .setContentIntent(open(c)).setAutoCancel(true).build(),
        )
    }
}

/** Keeps the process and its network running while downloads are under way. */
class KeepinDownloadService : Service() {
    private var lock: PowerManager.WakeLock? = null

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == PAUSE) {
            PluginHost.emit(KeepinPlugin.ID, "pause")
            return START_NOT_STICKY
        }
        pending = false
        // Always, even when the work ended meanwhile: Android ends an app
        // whose foreground service does not say so in time.
        val w = work ?: KeepinWork("Keepin", "", -1, false)
        try {
            if (Build.VERSION.SDK_INT >= 29) {
                startForeground(KeepinNotices.WORK, KeepinNotices.working(this, w), ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
            } else {
                startForeground(KeepinNotices.WORK, KeepinNotices.working(this, w))
            }
        } catch (e: Exception) {
            android.util.Log.w("keepin", "download service: ${e.message}")
            stopSelf()
            return START_NOT_STICKY
        }
        started = work != null
        if (!started) {
            stopSelf()
        } else if (lock == null) {
            // Bounded, should a release be missed: Android gives dataSync
            // services six hours a day.
            lock = getSystemService(PowerManager::class.java)
                .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "keepin:download").apply { acquire(6 * 60 * 60 * 1000L) }
        }
        return START_NOT_STICKY
    }

    // Android 15 ends dataSync services after six hours: the downloads
    // pause, their saved bytes kept.
    override fun onTimeout(startId: Int, fgsType: Int) {
        PluginHost.emit(KeepinPlugin.ID, "pause")
        work = null
        started = false
        stopSelf()
    }

    override fun onDestroy() {
        lock?.let { if (it.isHeld) it.release() }
        lock = null
        started = false
        super.onDestroy()
    }

    companion object {
        const val PAUSE = "my.id.keepin.PAUSE"
        private var work: KeepinWork? = null
        // pending: asked for, onStartCommand still to come. Stopping a
        // service then would have Android end the app for the promised
        // startForeground, so it is left to stop itself.
        private var pending = false
        private var started = false

        internal fun show(c: Context, w: KeepinWork) {
            work = w
            if (started) KeepinNotices.update(c, w)
            if (started || pending) return
            try {
                c.startForegroundService(Intent(c, KeepinDownloadService::class.java))
                pending = true
            } catch (e: Exception) {
                // Not allowed from the background: the work goes on while
                // Android lets it, and the next one from the app has it.
                android.util.Log.w("keepin", "download service: ${e.message}")
            }
        }

        fun stop(c: Context) {
            work = null
            if (!started) return
            started = false
            c.stopService(Intent(c, KeepinDownloadService::class.java))
        }
    }
}

/** The app in the Share sheet for text: hands the text on and opens Keepin. */
class KeepinShareActivity : Activity() {
    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        val text = if (intent?.action == Intent.ACTION_SEND) intent.getCharSequenceExtra(Intent.EXTRA_TEXT)?.toString() else null
        if (!text.isNullOrBlank()) KeepinPlugin.share(text.take(4096))
        startActivity(Intent(this, MyGoActivity::class.java).setAction(Intent.ACTION_MAIN).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        finish()
    }
}
