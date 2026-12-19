package com.nodo.tv.data

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.util.LruCache
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest

/**
 * The channel logos, kept on the device: a logo comes from memory, else from its file, and from the network only the
 * first time. The whole lineup is fetched ahead ([prefetch]), so zapping fast never shows a channel without its logo.
 *
 * A logo from Nodo's gallery has its content's hash in its address, so a changed logo is a new address and nothing
 * needs checking. A logo from elsewhere (an Xtream provider) can change under the same address: once a day it is
 * asked again with its ETag / date, and a 304 keeps the file.
 */
object Logos {
    private const val RECHECK_MS = 24 * 3600 * 1000L
    private const val MAX_FILES = 3000
    private const val MAX_SIDE = 192 // a logo shows at most some 150 pixels wide: decode it no bigger

    @Volatile private var dir: File? = null
    /** Decoded logos, by size: an eighth of the app's memory, at most 32 MB (some 300 logos). */
    private val memKb = minOf(32 * 1024, (Runtime.getRuntime().maxMemory() / 1024 / 8).toInt())
    private val mem = object : LruCache<String, Bitmap>(memKb) {
        override fun sizeOf(key: String, value: Bitmap) = maxOf(1, value.byteCount / 1024)
    }
    private val lock = Mutex()

    fun init(cacheDir: File) {
        if (dir != null) return
        dir = File(cacheDir, "logos").apply { mkdirs() }
    }

    /** The logo in memory now, without waiting (null if it still has to be read). */
    fun cached(url: String): Bitmap? = if (url.isEmpty()) null else mem.get(url)

    /** The logo, from memory, its file or the network; null when it has none or it does not load. */
    suspend fun get(url: String): Bitmap? {
        if (!url.startsWith("http")) return null
        mem.get(url)?.let { return it }
        return withContext(Dispatchers.IO) {
            val f = fileOf(url)
            var bmp = f?.takeIf { it.exists() }?.let { decode(it.readBytes()) }
            val stale = f != null && bmp != null && !isGallery(url) && System.currentTimeMillis() - f.lastModified() > RECHECK_MS
            if (bmp == null || stale) download(url, if (stale) f else null)?.let { bmp = decode(it) ?: bmp }
            bmp?.also { mem.put(url, it) }
        }
    }

    /**
     * Fetches ahead the logos not on the device yet, one at a time so the stream keeps the network, and reads into
     * memory as many as fit, in the lineup's order, so the first channels show theirs at once.
     */
    suspend fun prefetch(urls: List<String>) = withContext(Dispatchers.IO) {
        lock.withLock {
            for (u in urls.distinct()) {
                if (!u.startsWith("http")) continue
                val f = fileOf(u) ?: return@withLock
                val bytes = if (f.exists()) null else download(u, null)
                if (mem.get(u) == null && mem.size() < memKb * 3 / 4) {
                    (bytes ?: runCatching { f.readBytes() }.getOrNull())?.let { b -> decode(b)?.let { mem.put(u, it) } }
                }
            }
            prune()
        }
    }

    private fun isGallery(url: String) = url.contains("/nodo/v1/logos/")

    private fun fileOf(url: String): File? {
        val d = dir ?: return null
        val h = MessageDigest.getInstance("SHA-256").digest(url.toByteArray())
        return File(d, h.take(12).joinToString("") { "%02x".format(it) })
    }

    /** Downloads [url] into its file. With [old], asks only if it changed (304: the file stays and counts as fresh). */
    private fun download(url: String, old: File?): ByteArray? = runCatching {
        val f = fileOf(url) ?: return null
        val tag = File(f.path + ".etag")
        val c = URL(url).openConnection() as HttpURLConnection
        try {
            c.connectTimeout = 4000
            c.readTimeout = 8000
            if (old != null) {
                c.ifModifiedSince = old.lastModified()
                if (tag.exists()) c.setRequestProperty("If-None-Match", tag.readText())
            }
            when (c.responseCode) {
                304 -> { old?.setLastModified(System.currentTimeMillis()); null }
                200 -> {
                    val bytes = c.inputStream.use { it.readBytes() }
                    if (bytes.isEmpty() || bytes.size > 2 shl 20) return null
                    val tmp = File(f.path + ".tmp")
                    tmp.writeBytes(bytes)
                    tmp.renameTo(f)
                    c.getHeaderField("ETag")?.let { tag.writeText(it) } ?: tag.delete()
                    bytes
                }
                else -> null
            }
        } finally {
            c.disconnect()
        }
    }.getOrNull()

    private fun decode(bytes: ByteArray): Bitmap? {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
        if (bounds.outWidth <= 0) return null
        var sample = 1
        while (bounds.outWidth / (sample * 2) >= MAX_SIDE && bounds.outHeight / (sample * 2) >= MAX_SIDE) sample *= 2
        return BitmapFactory.decodeByteArray(bytes, 0, bytes.size, BitmapFactory.Options().apply { inSampleSize = sample })
    }

    /** Keeps the folder within [MAX_FILES]: the logos not used for longest go first. */
    private fun prune() {
        val files = dir?.listFiles { f -> !f.name.contains('.') } ?: return
        if (files.size <= MAX_FILES) return
        files.sortedBy { it.lastModified() }.take(files.size - MAX_FILES).forEach {
            it.delete()
            File(it.path + ".etag").delete()
        }
    }
}
