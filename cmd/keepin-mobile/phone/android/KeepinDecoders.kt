package dev.mygo

import android.media.MediaCodecInfo
import android.media.MediaCodecList
import android.os.Build

/** The decoders of this phone, for the videos that not every phone plays. */
internal object KeepinDecoders {
    /** Asks Android's media service, which takes a moment: not on the UI thread. */
    fun read(): Map<String, Any> {
        val decoders = MediaCodecList(MediaCodecList.REGULAR_CODECS).codecInfos.filter { !it.isEncoder }
        fun of(mime: String): List<MediaCodecInfo> =
            decoders.filter { d -> d.supportedTypes.any { it.equals(mime, ignoreCase = true) } }
        // Android itself brings a decoder for AV1 in software, too slow for many
        // phones and not used by many galleries: only one in hardware counts.
        // Before Android 10 it does not tell them apart, and phones had none.
        val av1 = if (Build.VERSION.SDK_INT >= 29) of("video/av01").any { it.isHardwareAccelerated } else false
        return mapOf("av1" to av1, "h265" to of("video/hevc").isNotEmpty())
    }
}
