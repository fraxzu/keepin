package id.my.keepin.desktop.cmd.keepin_mobile.python

import android.system.Os
import dev.mygo.*
import java.io.File
import java.io.IOException
import java.util.zip.ZipInputStream

fun makeRuntime(): Runtime = AppRuntime()

private class AppRuntime : Runtime {
    private val context = Native.context
    private val libs = context.applicationInfo.nativeLibraryDir

    override fun libraries(): String = libs

    @Synchronized
    override fun unpack(): String {
        // Each install has libraries in a folder of its own, which the links
        // below name, and may bring other code.
        val installed = context.packageManager.getPackageInfo(context.packageName, 0).lastUpdateTime
        val root = context.noBackupFilesDir
        val dir = File(root, "python-$installed")
        if (dir.isDirectory) return dir.path
        root.listFiles { f -> f.name.startsWith("python-") }?.forEach { it.deleteRecursively() }

        val part = File(root, "python-part")
        ZipInputStream(context.assets.open("keepinpy.zip").buffered()).use { zip ->
            while (true) {
                val entry = zip.nextEntry ?: break
                val file = File(part, entry.name)
                file.parentFile!!.mkdirs()
                file.outputStream().use { zip.copyTo(it) }
            }
        }
        // Python looks for its compiled modules by their own names; the
        // installer extracts only files named lib*.so.
        val modules = File(part, "modules").apply { mkdirs() }
        File(libs).listFiles { f -> f.name.startsWith("libpy_") }?.forEach {
            Os.symlink(it.path, File(modules, it.name.removePrefix("libpy_")).path)
        }
        if (!part.renameTo(dir)) throw IOException("the Python folder could not be named")
        return dir.path
    }
}
