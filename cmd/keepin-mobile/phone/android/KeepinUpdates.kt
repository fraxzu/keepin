package dev.mygo

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.SharedPreferences
import android.os.SystemClock
import android.util.Log
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.net.URL
import java.time.Instant
import javax.net.ssl.HttpsURLConnection
import org.json.JSONObject

/**
 * Tells of a new version while Keepin is closed, once for each. It reads the
 * version's number and nothing else, and downloads and installs nothing: the
 * manifest's signature is checked by Go, once the user opens Keepin, before
 * anything of it is offered. Go gives the address and the words, kept here for
 * the days it does not run.
 */
internal object KeepinUpdates {
    private const val JOB = 0x6b75
    private const val DAY = 24 * 60 * 60 * 1000L
    private const val NOTE = 2
    private const val CHANNEL = "keepin.updates"
    private const val OPENED = "keepin.update"
    private const val MOST = 64 * 1024
    private const val STEP = 15_000 // milliseconds
    private const val WHOLE = 60_000L

    private fun store(c: Context): SharedPreferences = c.getSharedPreferences("keepin.updates", Context.MODE_PRIVATE)

    private fun SharedPreferences.text(key: String): String = getString(key, null).orEmpty()

    private fun notes(c: Context): NotificationManager = c.getSystemService(NotificationManager::class.java)

    private fun channel(c: Context) {
        val made = NotificationChannel(CHANNEL, store(c).text("channel").ifEmpty { "Keepin" }, NotificationManager.IMPORTANCE_DEFAULT)
        made.setSound(null, null) // the job may run at night
        notes(c).createNotificationChannel(made)
    }

    /** Takes what Go says of the updates, and starts or ends the daily look. Not on the UI thread. */
    fun follow(c: Context, args: JSONObject) {
        val kept = store(c)
        val edit = kept.edit()
        for (key in listOf("url", "title", "text", "channel")) edit.putString(key, args.getString(key))
        val told = args.optString("told")
        if (told.isNotEmpty()) edit.putString("told", told)
        edit.commit()
        // One the user was told of in Keepin, or has by now.
        val notified = kept.text("notified")
        if (notified.isNotEmpty() && (notified == told || !newer(notified, installed(c)))) notes(c).cancel(NOTE)

        val jobs = c.getSystemService(JobScheduler::class.java)
        if (!args.getBoolean("on")) {
            jobs.cancel(JOB)
            return
        }
        channel(c)
        // Left alone while it stands: made anew at each start, its day would
        // never end for who opens Keepin every day.
        if (jobs.getPendingJob(JOB)?.intervalMillis == DAY) return
        val job = JobInfo.Builder(JOB, ComponentName(c, KeepinUpdateService::class.java))
            .setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY)
            .setPeriodic(DAY, DAY / 3) // late in the day: Keepin checked as it was open
            .setPersisted(true)
            .build()
        if (jobs.schedule(job) != JobScheduler.RESULT_SUCCESS) throw IOException("job not scheduled")
    }

    /** The version to tell of, null without one. Not on the UI thread. */
    fun look(c: Context): String? {
        val url = store(c).text("url")
        if (!url.startsWith("https://") || !allowed(c)) return null
        val signed = JSONObject(fetch(url)).getJSONObject("signed")
        if (!Instant.parse(signed.getString("expires")).isAfter(Instant.now())) return null
        return signed.getJSONObject("app").getString("version").takeIf { isNews(c, it) }
    }

    /** Whether version is newer than Keepin and than those the user was told of. */
    fun isNews(c: Context, version: String): Boolean = newer(version, installed(c)) &&
        listOf("told", "notified").all { key -> store(c).text(key).let { it.isEmpty() || newer(version, it) } }

    private fun allowed(c: Context): Boolean {
        val manager = notes(c)
        return manager.areNotificationsEnabled() &&
            manager.getNotificationChannel(CHANNEL)?.importance != NotificationManager.IMPORTANCE_NONE
    }

    private fun installed(c: Context): String = c.packageManager.getPackageInfo(c.packageName, 0).versionName.orEmpty()

    private fun fetch(url: String): String {
        val until = SystemClock.elapsedRealtime() + WHOLE
        // It follows no redirect away from HTTPS.
        val from = URL(url).openConnection() as HttpsURLConnection
        try {
            from.connectTimeout = STEP
            from.readTimeout = STEP
            from.useCaches = false
            from.setRequestProperty("User-Agent", "Keepin-Desktop") // as Go's; Android's own names the phone
            if (from.responseCode != 200) throw IOException("HTTP ${from.responseCode}")
            val out = ByteArrayOutputStream()
            val part = ByteArray(8 * 1024)
            from.inputStream.use { body ->
                while (true) {
                    val n = body.read(part)
                    if (n < 0) break
                    out.write(part, 0, n)
                    if (out.size() > MOST || SystemClock.elapsedRealtime() > until) throw IOException("too long")
                }
            }
            return String(out.toByteArray(), Charsets.UTF_8)
        } finally {
            from.disconnect()
        }
    }

    fun tell(c: Context, version: String) {
        val kept = store(c)
        channel(c)
        // Its own request code: the other notifications open Keepin with
        // nothing to say. The Intent names only the version.
        val open = PendingIntent.getActivity(
            c, NOTE, Intent(c, MyGoActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK).putExtra(OPENED, version),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        kept.edit().putString("notified", version).commit()
        notes(c).notify(
            NOTE,
            Notification.Builder(c, CHANNEL)
                .setSmallIcon(android.R.drawable.stat_sys_download_done)
                .setContentTitle(kept.text("title").ifEmpty { "Keepin %s" }.replace("%s", version))
                .setContentText(kept.text("text"))
                .setContentIntent(open).setAutoCancel(true).build(),
        )
    }

    /**
     * Whether intent is the notification's, tapped. Once for each: Android
     * gives the same Intent again to an Activity it makes anew, and any app
     * may send one.
     */
    fun tapped(c: Context, intent: Intent): Boolean {
        val version = intent.getStringExtra(OPENED) ?: return false
        intent.removeExtra(OPENED)
        val kept = store(c)
        if (version != kept.text("notified") || version == kept.text("opened")) return false
        kept.edit().putString("opened", version).apply()
        return true
    }

    // matchEntire: a $ would let a line's end pass.
    private val VERSION = Regex("([0-9]{1,4})\\.([0-9]{1,4})\\.([0-9]{1,4})(?:-([0-9A-Za-z.]{1,40}))?")

    /** Whether version a comes after b, by SemVer; not if either is none. */
    fun newer(a: String, b: String): Boolean {
        val x = VERSION.matchEntire(a)?.groupValues ?: return false
        val y = VERSION.matchEntire(b)?.groupValues ?: return false
        for (i in 1..3) {
            val order = x[i].toInt().compareTo(y[i].toInt())
            if (order != 0) return order > 0
        }
        // A release comes after its pre-releases.
        if (x[4].isEmpty() || y[4].isEmpty()) return x[4].isEmpty() && y[4].isNotEmpty()
        val p = x[4].split('.')
        val q = y[4].split('.')
        for ((s, t) in p.zip(q)) {
            if (s == t) continue
            val m = number(s)
            val n = number(t)
            return when {
                m != null && n != null -> if (m.length != n.length) m.length > n.length else m > n
                m != null || n != null -> m == null // numbers come first
                else -> s > t
            }
        }
        return p.size > q.size
    }

    /** The digits of s without zeros before them, null unless it is a number. */
    private fun number(s: String): String? = if (s.isNotEmpty() && s.all { it in '0'..'9' }) s.trimStart('0') else null
}

/** The daily look for a new version, which Android runs while Keepin is closed. */
class KeepinUpdateService : JobService() {
    private class Run { @Volatile var stopped = false }

    private var run = Run()

    override fun onStartJob(params: JobParameters): Boolean {
        if (KeepinNotices.inFront()) return false // Go checks by itself then
        val context = applicationContext
        val mine = Run()
        run = mine
        Thread {
            try {
                val version = KeepinUpdates.look(context)
                // Opened meanwhile, Keepin tells of it.
                if (version != null && !mine.stopped && !KeepinNotices.inFront() && KeepinUpdates.isNews(context, version)) {
                    KeepinUpdates.tell(context, version)
                }
            } catch (e: Exception) {
                Log.w("keepin", "update look: ${e.javaClass.simpleName}") // the next day tries again
            } finally {
                if (!mine.stopped) jobFinished(params, false)
            }
        }.start()
        return true
    }

    // The network went, or the setting: Android runs it again, unless the job
    // itself is gone.
    override fun onStopJob(params: JobParameters): Boolean {
        run.stopped = true
        return true
    }
}
