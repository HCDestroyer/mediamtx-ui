package com.nodo.tv.data

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL

/** Turns what the subscriber typed ("10.0.0.1:8080", "nodo.cable.gt") into the server's origin. */
fun serverOrigin(input: String): String {
    var s = input.trim().trimEnd('/')
    if (s.isEmpty()) return ""
    if (!s.startsWith("http://") && !s.startsWith("https://")) s = "http://$s"
    return runCatching { URL(s) }.getOrNull()?.let { u ->
        u.protocol + "://" + u.host + (if (u.port > 0) ":" + u.port else "")
    } ?: ""
}

/** Resolves a URL the server gave (absolute, or a path) against its origin. */
fun resolve(origin: String, url: String): String = when {
    url.isEmpty() -> ""
    url.contains("://") -> url
    url.startsWith("/") -> origin + url
    else -> "$origin/$url"
}

class Response(val status: Int, val body: String, val headers: Map<String, String>)

/** The device side of the Lineup API, at [origin] + [base] ("/nodo/v1"). */
class Api(val origin: String, private val base: String = "/nodo/v1") {
    @Volatile var token: String = ""

    private fun url(path: String) = resolve(origin, base.trimEnd('/')) + path

    private suspend fun call(method: String, path: String, body: JSONObject? = null, etag: String? = null, auth: Boolean = true): Response =
        withContext(Dispatchers.IO) {
            val c = URL(if (path.contains("://")) path else url(path)).openConnection() as HttpURLConnection
            try {
                c.requestMethod = method
                c.connectTimeout = 6000
                c.readTimeout = 10000
                c.useCaches = false
                c.setRequestProperty("Accept", "application/json")
                if (auth && token.isNotEmpty()) c.setRequestProperty("Authorization", "Bearer $token")
                if (etag != null) c.setRequestProperty("If-None-Match", "\"$etag\"")
                if (body != null) {
                    c.doOutput = true
                    c.setRequestProperty("Content-Type", "application/json")
                    c.outputStream.use { it.write(body.toString().toByteArray()) }
                }
                val status = c.responseCode
                val stream = if (status >= 400) c.errorStream else c.inputStream
                val text = stream?.bufferedReader()?.use { it.readText() } ?: ""
                val headers = c.headerFields.filterKeys { it != null }.mapKeys { it.key.lowercase() }
                    .mapValues { it.value.firstOrNull() ?: "" }
                if (status >= 400) {
                    throw Json.problem(status, text, headers["retry-after"]?.toIntOrNull() ?: 0)
                }
                Response(status, text, headers)
            } finally {
                c.disconnect()
            }
        }

    /** The signed site descriptor: the raw body (what was signed) and its signature. */
    suspend fun site(): Pair<ByteArray, String> = withContext(Dispatchers.IO) {
        val c = URL(url("/sitio")).openConnection() as HttpURLConnection
        try {
            c.connectTimeout = 6000
            c.readTimeout = 8000
            if (c.responseCode != 200) throw IOException("sitio ${c.responseCode}")
            val body = c.inputStream.use { it.readBytes() }
            body to (c.getHeaderField("X-Nodo-Signature") ?: "")
        } finally {
            c.disconnect()
        }
    }

    suspend fun register(reg: JSONObject) = Json.device(JSONObject(call("POST", "/equipos", reg, auth = false).body))
    suspend fun device() = Json.device(JSONObject(call("GET", "/equipo").body))
    suspend fun login(user: String, password: String) =
        Json.device(JSONObject(call("POST", "/equipo/acceso", JSONObject().put("username", user).put("password", password)).body))
    suspend fun logout() = Json.device(JSONObject(call("DELETE", "/equipo/acceso").body))

    /** The lineup, or null when it did not change since [etag]. */
    suspend fun lineup(etag: String?): Lineup? {
        val r = call("GET", "/canales", etag = etag)
        return if (r.status == 304) null else Json.lineup(JSONObject(r.body))
    }

    suspend fun guide() = Json.guide(JSONObject(call("GET", "/guia").body))
    suspend fun statement() = Json.statement(JSONObject(call("GET", "/equipo/cuenta").body))
    suspend fun messages() = Json.messages(JSONObject(call("GET", "/mensajes").body), origin)

    /** Counts a message for the panel: visto, cerrado or ver. */
    suspend fun messageSeen(id: Long, what: String) {
        runCatching { call("POST", "/mensajes/$id/$what") }
    }

    /** Asks leave to watch [streamId] by multicast; returns the seconds until it must be renewed. */
    suspend fun multicastLease(permit: String, streamId: Int): Int {
        val r = call("POST", resolve(origin, permit), JSONObject().put("streamId", streamId))
        return JSONObject(r.body.ifEmpty { "{}" }).optInt("renewSeconds", 60).coerceIn(10, 600)
    }

    suspend fun multicastRelease(permit: String) {
        runCatching { call("DELETE", resolve(origin, permit)) }
    }

    /** One round trip to the server (GET /prueba, empty answer): its time in milliseconds. */
    suspend fun ping(): Double = withContext(Dispatchers.IO) {
        val c = URL(url("/prueba")).openConnection() as HttpURLConnection
        try {
            c.connectTimeout = 5000
            c.readTimeout = 5000
            c.useCaches = false
            if (token.isNotEmpty()) c.setRequestProperty("Authorization", "Bearer $token")
            val t0 = System.nanoTime()
            val code = c.responseCode
            c.inputStream.use { it.readBytes() }
            if (code >= 400) throw IOException("prueba $code")
            (System.nanoTime() - t0) / 1e6
        } finally {
            c.disconnect()
        }
    }

    /** Downloads [kb] kilobytes of test data; [progress] gets the bytes read so far. Returns bytes and seconds. */
    suspend fun download(kb: Int, progress: (Long) -> Unit = {}): Pair<Long, Double> = withContext(Dispatchers.IO) {
        val c = URL(url("/prueba?kb=$kb")).openConnection() as HttpURLConnection
        try {
            c.connectTimeout = 5000
            c.readTimeout = 10000
            c.useCaches = false
            if (token.isNotEmpty()) c.setRequestProperty("Authorization", "Bearer $token")
            val t0 = System.nanoTime()
            if (c.responseCode >= 400) throw Json.problem(c.responseCode, c.errorStream?.bufferedReader()?.use { it.readText() }, 0)
            var got = 0L
            val buf = ByteArray(64 * 1024)
            c.inputStream.use { s ->
                while (true) {
                    val n = s.read(buf)
                    if (n < 0) break
                    got += n
                    progress(got)
                }
            }
            got to (System.nanoTime() - t0) / 1e9
        } finally {
            c.disconnect()
        }
    }

    suspend fun report(r: JSONObject) {
        runCatching { call("POST", "/equipo/red", r) }
    }
}
