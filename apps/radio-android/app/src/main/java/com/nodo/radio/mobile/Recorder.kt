package com.nodo.radio.mobile

import android.content.ContentValues
import android.content.Context
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import java.io.BufferedOutputStream
import java.io.IOException
import java.io.OutputStream
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.concurrent.Executors
import java.util.concurrent.RejectedExecutionException

/** Keeps in the phone, in Music/Nodo Radio, what goes on the air. Its own thread writes: a slow card stops nothing. */
class Recorder private constructor(private val context: Context, private val uri: Uri, private val name: String, private val out: OutputStream, private val packing: Packing) {
    private val writer = Executors.newSingleThreadExecutor()
    @Volatile private var broken = false

    init { write { packing.head() } }

    fun add(p: Packet) = write { packing.pack(p) }

    private fun write(b: () -> ByteArray) = try {
        writer.execute {
            if (!broken) try { out.write(b()) } catch (_: IOException) { broken = true } // the phone is full: what is written stays
        }
    } catch (_: RejectedExecutionException) { // the sound's thread had a last packet when the file was finished
    }

    fun finish(done: (String) -> Unit) {
        writer.execute {
            runCatching { out.close() }
            if (Build.VERSION.SDK_INT >= 29) runCatching {
                context.contentResolver.update(uri, ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }, null, null)
            }
            done(name)
        }
        writer.shutdown()
    }

    companion object {
        /** Before Android 10 it would need the right to every file of the phone: it is not worth it. */
        val possible: Boolean get() = Build.VERSION.SDK_INT >= 29

        fun open(context: Context, station: String, shape: Shape, skip: Int): Recorder? {
            if (Build.VERSION.SDK_INT < 29) return null
            val (end, type) = when (shape.codec) { "opus" -> "ogg" to "audio/ogg"; "aac" -> "aac" to "audio/aac"; else -> "mp3" to "audio/mpeg" }
            val clean = station.map { if (it.isLetterOrDigit() || it in " -_") it else ' ' }.joinToString("").trim().ifEmpty { "radio" }
            val name = "$clean ${SimpleDateFormat("yyyy-MM-dd HH-mm-ss", Locale.US).format(Date())}.$end"
            return runCatching {
                val uri = context.contentResolver.insert(
                    MediaStore.Audio.Media.getContentUri(MediaStore.VOLUME_EXTERNAL_PRIMARY),
                    ContentValues().apply {
                        put(MediaStore.MediaColumns.DISPLAY_NAME, name)
                        put(MediaStore.MediaColumns.MIME_TYPE, type)
                        put(MediaStore.MediaColumns.RELATIVE_PATH, Environment.DIRECTORY_MUSIC + "/Nodo Radio")
                        put(MediaStore.MediaColumns.IS_PENDING, 1)
                    },
                )!!
                Recorder(context, uri, name, BufferedOutputStream(context.contentResolver.openOutputStream(uri)!!, 32 * 1024), packingFor(shape, skip))
            }.getOrNull()
        }
    }
}
