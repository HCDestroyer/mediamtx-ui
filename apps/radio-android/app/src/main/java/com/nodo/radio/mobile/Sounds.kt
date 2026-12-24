package com.nodo.radio.mobile

import android.content.Context
import android.content.Intent
import android.media.AudioFormat
import android.media.MediaCodec
import android.media.MediaExtractor
import android.media.MediaFormat
import android.media.MediaMetadataRetriever
import android.net.Uri
import android.provider.OpenableColumns
import org.json.JSONArray
import org.json.JSONObject
import java.nio.ByteOrder

/** A sound of the phone: music or a cart. */
data class Sound(val uri: String, val name: String, val ms: Long = 0)

fun soundToJson(s: Sound): JSONObject = JSONObject().put("uri", s.uri).put("name", s.name).put("ms", s.ms)
fun soundFromJson(o: JSONObject): Sound? =
    o.optString("uri").takeIf { it.isNotEmpty() }?.let { Sound(it, o.optString("name"), o.optLong("ms")) }

/** The name of a sound on the air: "Artist - Title" from its tags, or its file's name without the ending. */
fun soundName(artist: String?, title: String?, file: String): String {
    val t = title?.trim().orEmpty()
    val a = artist?.trim().orEmpty()
    return when {
        t.isNotEmpty() && a.isNotEmpty() -> "$a - $t"
        t.isNotEmpty() -> t
        else -> file.substringBeforeLast('.').replace('_', ' ').trim().ifEmpty { file }
    }.take(200)
}

/** Takes a file someone chose: keeps the right to read it and learns its name. Null when it cannot be read. */
fun takeSound(context: Context, uri: Uri): Sound? {
    runCatching { context.contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION) }
    val file = runCatching {
        context.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { if (it.moveToFirst()) it.getString(0) else null }
    }.getOrNull() ?: uri.lastPathSegment.orEmpty()
    val r = MediaMetadataRetriever()
    return try {
        r.setDataSource(context, uri)
        if (r.extractMetadata(MediaMetadataRetriever.METADATA_KEY_HAS_AUDIO) != "yes") null
        else Sound(
            uri.toString(),
            soundName(r.extractMetadata(MediaMetadataRetriever.METADATA_KEY_ARTIST), r.extractMetadata(MediaMetadataRetriever.METADATA_KEY_TITLE), file),
            r.extractMetadata(MediaMetadataRetriever.METADATA_KEY_DURATION)?.toLongOrNull() ?: 0,
        )
    } catch (_: Exception) { // the retriever throws several, all of them "not a sound"
        null
    } finally {
        runCatching { r.release() }
    }
}

/** The music and the carts chosen, the same for every station. */
class SoundStore(private val context: Context) {
    private val prefs = context.getSharedPreferences("sounds", Context.MODE_PRIVATE)

    fun music(): List<Sound> = list("music").filterNotNull()
    fun carts(): List<Sound?> = list("carts").let { l -> List(CARTS) { l.getOrNull(it) } }

    fun save(music: List<Sound>, carts: List<Sound?>) {
        val was = (music() + carts().filterNotNull()).map { it.uri }.toSet()
        prefs.edit()
            .putString("music", JSONArray(music.map(::soundToJson)).toString())
            .putString("carts", JSONArray(carts.map { it?.let(::soundToJson) ?: JSONObject() }).toString()).apply()
        // Android lets an app keep a limited number of files: the ones no longer used go back.
        val now = (music + carts.filterNotNull()).map { it.uri }.toSet()
        for (u in was - now) runCatching { context.contentResolver.releasePersistableUriPermission(Uri.parse(u), Intent.FLAG_GRANT_READ_URI_PERMISSION) }
    }

    private fun list(key: String): List<Sound?> = runCatching {
        val a = JSONArray(prefs.getString(key, "[]"))
        List(a.length()) { soundFromJson(a.getJSONObject(it)) }
    }.getOrDefault(emptyList())

    companion object {
        const val CARTS = 8
    }
}

/** A sound being played: a thread decodes it a little ahead of what is heard. */
class Playing(private val context: Context, val sound: Sound) {
    private val ring = Ring(RATE * 2)
    @Volatile var failed = false; private set
    @Volatile private var heard = 0L
    @Volatile private var lenUs = sound.ms * 1000
    private val thread = Thread({ decode() }, "sound").apply { start() }

    val ms: Long get() = heard * 1000 / RATE
    val lengthMs: Long get() = lenUs / 1000
    val done: Boolean get() = ring.done

    /** Adds its next piece to a block. */
    fun mixInto(block: FloatArray) {
        if (heard == 0L && !ring.ready) return // a first moment to fill, or it would start broken
        heard += ring.mixInto(block)
    }

    fun close() {
        ring.close()
        thread.interrupt()
    }

    private fun decode() {
        val ex = MediaExtractor()
        var codec: MediaCodec? = null
        try {
            ex.setDataSource(context, Uri.parse(sound.uri), null)
            val track = (0 until ex.trackCount).first { ex.getTrackFormat(it).getString(MediaFormat.KEY_MIME).orEmpty().startsWith("audio/") }
            ex.selectTrack(track)
            val format = ex.getTrackFormat(track)
            if (format.containsKey(MediaFormat.KEY_DURATION)) lenUs = format.getLong(MediaFormat.KEY_DURATION)
            codec = MediaCodec.createDecoderByType(format.getString(MediaFormat.KEY_MIME)!!)
            codec.configure(format, null, null, 0)
            codec.start()
            drive(ex, codec, format)
        } catch (_: InterruptedException) {
            // closed
        } catch (_: Exception) { // a missing file, a codec the phone does not have, a broken file: all the same here
            failed = true
        } finally {
            ring.end()
            runCatching { codec?.stop() }
            runCatching { codec?.release() }
            ex.release()
        }
    }

    private fun drive(ex: MediaExtractor, codec: MediaCodec, first: MediaFormat) {
        val info = MediaCodec.BufferInfo()
        var channels = first.getInteger(MediaFormat.KEY_CHANNEL_COUNT)
        var rate = first.getInteger(MediaFormat.KEY_SAMPLE_RATE)
        var floats = false
        var fit = Resampler(rate, RATE, 2)
        var fed = false
        while (true) {
            if (!fed) {
                val i = codec.dequeueInputBuffer(10_000)
                if (i >= 0) {
                    val n = ex.readSampleData(codec.getInputBuffer(i)!!, 0)
                    if (n < 0) {
                        codec.queueInputBuffer(i, 0, 0, 0, MediaCodec.BUFFER_FLAG_END_OF_STREAM)
                        fed = true
                    } else {
                        codec.queueInputBuffer(i, 0, n, ex.sampleTime, 0)
                        ex.advance()
                    }
                }
            }
            val o = codec.dequeueOutputBuffer(info, 10_000)
            if (o == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                val f = codec.outputFormat
                channels = f.getInteger(MediaFormat.KEY_CHANNEL_COUNT)
                floats = f.containsKey(MediaFormat.KEY_PCM_ENCODING) && f.getInteger(MediaFormat.KEY_PCM_ENCODING) == AudioFormat.ENCODING_PCM_FLOAT
                val r = f.getInteger(MediaFormat.KEY_SAMPLE_RATE)
                if (r != rate) {
                    rate = r
                    fit = Resampler(rate, RATE, 2)
                }
            }
            if (o < 0) continue
            val b = codec.getOutputBuffer(o)!!.order(ByteOrder.nativeOrder())
            b.position(info.offset)
            b.limit(info.offset + info.size)
            val pcm = if (floats) FloatArray(info.size / 4).also { b.asFloatBuffer().get(it) }
            else b.asShortBuffer().let { s -> FloatArray(info.size / 2) { s.get() / 32768f } }
            codec.releaseOutputBuffer(o, false)
            if (pcm.isNotEmpty()) {
                val frames = pcm.size / channels
                if (!ring.write(fit.push(toStereo(pcm, frames, channels), frames))) return
            }
            if (info.flags and MediaCodec.BUFFER_FLAG_END_OF_STREAM != 0) return
        }
    }
}
