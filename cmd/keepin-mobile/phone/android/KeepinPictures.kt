package dev.mygo

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.media.MediaMetadataRetriever
import java.io.File
import java.io.IOException

/** Pictures of the files on the phone, made by Android's own decoders. */
internal object KeepinPictures {
    // An image first: its header tells at once whether it is one.
    fun draw(from: File, to: File, side: Int): Map<String, Any> {
        val head = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeFile(from.path, head)
        if (head.outWidth > 0) {
            val image = decode(side, head) { BitmapFactory.decodeFile(from.path, it) } ?: throw IOException("unreadable image")
            write(image, to, side)
            return mapOf("Made" to true, "Width" to head.outWidth, "Height" to head.outHeight, "Millis" to 0L)
        }
        val media = MediaMetadataRetriever()
        try {
            media.setDataSource(from.path)
            fun number(key: Int) = media.extractMetadata(key)?.toLongOrNull() ?: 0L
            val length = number(MediaMetadataRetriever.METADATA_KEY_DURATION)
            var w = number(MediaMetadataRetriever.METADATA_KEY_VIDEO_WIDTH).toInt()
            var h = number(MediaMetadataRetriever.METADATA_KEY_VIDEO_HEIGHT).toInt()
            if (number(MediaMetadataRetriever.METADATA_KEY_VIDEO_ROTATION) % 180 != 0L) w = h.also { h = w }
            // The first frame is often black: take one a little further in.
            val frame = if (w > 0) media.getFrameAtTime(length * 100, MediaMetadataRetriever.OPTION_CLOSEST_SYNC) ?: media.frameAtTime else cover(media, side)
            if (frame != null) write(frame, to, side)
            return mapOf("Made" to (frame != null), "Width" to w, "Height" to h, "Millis" to length)
        } finally {
            media.release()
        }
    }

    private fun cover(media: MediaMetadataRetriever, side: Int): Bitmap? {
        val data = media.embeddedPicture ?: return null
        val head = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(data, 0, data.size, head)
        return if (head.outWidth > 0) decode(side, head) { BitmapFactory.decodeByteArray(data, 0, data.size, it) } else null
    }

    private fun decode(side: Int, head: BitmapFactory.Options, read: (BitmapFactory.Options) -> Bitmap?): Bitmap? {
        var step = 1
        while (maxOf(head.outWidth, head.outHeight) / (step * 2) >= side) step *= 2
        return read(BitmapFactory.Options().apply { inSampleSize = step })
    }

    private fun write(from: Bitmap, to: File, side: Int) {
        val long = maxOf(from.width, from.height)
        val small = if (long <= side) from else Bitmap.createScaledBitmap(
            from, (from.width * side / long).coerceAtLeast(1), (from.height * side / long).coerceAtLeast(1), true,
        )
        to.outputStream().use { if (!small.compress(Bitmap.CompressFormat.JPEG, 85, it)) throw IOException("no picture") }
    }
}
