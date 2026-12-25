package com.nodo.tv.data

import kotlinx.coroutines.isActive
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONObject
import com.nodo.tv.BuildConfig
import java.io.File
import java.io.IOException
import java.security.MessageDigest
import java.net.HttpURLConnection
import java.net.URL

/** Turns what the subscriber typed ("10.0.0.1:8080", "nodo.cable.gt") into the server's origin. */
/** The address answered, but there is no Nodo there (it may be an Xtream server, or a mistyped one). */
class NotNodo(val status: Int) : IOException("not a Nodo server: $status")

/** Why a server could not be reached, in words for the viewer. */
fun reachError(e: Throwable): String = when (e) {
    is java.net.SocketTimeoutException -> "El servidor no respondió a tiempo. Revise que este equipo esté en la misma red que el servidor (Wi-Fi o cable, no datos móviles)."
    is java.net.UnknownHostException -> "No se encontró esa dirección. Revise que esté bien escrita."
    is java.net.NoRouteToHostException, is java.net.ConnectException ->
        "No se llega a esa dirección desde este equipo. Revise que esté en la red del servidor (Wi-Fi o cable, no datos móviles) y el puerto."
    is javax.net.ssl.SSLException -> "No se pudo abrir una conexión segura con ese servidor. Revise la dirección con su operador."
    is org.json.JSONException -> "El servidor respondió, pero no con canales. Revise la dirección y el puerto."
    else -> "No se pudo conectar con ese servidor (${e.javaClass.simpleName}${e.message?.let { ": " + it.take(80) } ?: ""})."
}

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
class Api(val origin: String, private val base: String = "/nodo/v1") : NetProbe {
    @Volatile var token: String = ""
    /** Told of every device status the server answers, so the app sees an update as soon as one is on offer. */
    @Volatile var onDevice: ((DeviceState) -> Unit)? = null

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
                c.setRequestProperty("X-Nodo-App", BuildConfig.VERSION_NAME) // the panel sees which TVs still run an older app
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

    /**
     * Listens to the live events (/eventos, Server-Sent Events) until the server or the network closes the stream;
     * [onEvent] gets each event's name ("mensajes", "estado"). A ping comes every 25 s, so a minute of silence means
     * the stream is gone.
     */
    suspend fun events(onEvent: (String) -> Unit) = withContext(Dispatchers.IO) {
        val c = URL(url("/eventos")).openConnection() as HttpURLConnection
        try {
            c.connectTimeout = 6000
            c.readTimeout = 60_000
            c.useCaches = false
            c.setRequestProperty("Accept", "text/event-stream")
            if (token.isNotEmpty()) c.setRequestProperty("Authorization", "Bearer $token")
            c.setRequestProperty("X-Nodo-App", BuildConfig.VERSION_NAME)
            if (c.responseCode != 200) throw IOException("eventos ${c.responseCode}")
            val reader = c.inputStream.bufferedReader()
            while (isActive) {
                val line = reader.readLine() ?: break
                Sse.eventName(line)?.let(onEvent)
            }
        } finally {
            c.disconnect()
        }
    }

    /** The site descriptor as the server sent it. It comes signed, but the app does not check it (see [SiteDescriptor]). */
    suspend fun site(): ByteArray = withContext(Dispatchers.IO) {
        val c = URL(url("/sitio")).openConnection() as HttpURLConnection
        try {
            c.connectTimeout = 6000
            c.readTimeout = 8000
            val code = c.responseCode
            if (code in 400..499) throw NotNodo(code)
            if (code != 200) throw IOException("sitio $code")
            val body = c.inputStream.use { it.readBytes() }
            body
        } finally {
            c.disconnect()
        }
    }

    suspend fun register(reg: JSONObject) = Json.device(JSONObject(call("POST", "/equipos", reg, auth = false).body)).also { onDevice?.invoke(it) }
    suspend fun device() = Json.device(JSONObject(call("GET", "/equipo").body)).also { onDevice?.invoke(it) }
    suspend fun login(user: String, password: String) =
        Json.device(JSONObject(call("POST", "/equipo/acceso", JSONObject().put("username", user).put("password", password)).body))
    suspend fun logout() = Json.device(JSONObject(call("DELETE", "/equipo/acceso").body))

    /** The lineup, or null when it did not change since [etag]. */
    suspend fun lineup(etag: String?): Lineup? {
        val r = call("GET", "/canales", etag = etag)
        return if (r.status == 304) null else Json.lineup(JSONObject(r.body))
    }

    suspend fun guide() = Json.guide(JSONObject(call("GET", "/guia").body))
    suspend fun channelGuide(key: String, hours: Int = 24) =
        Json.channelGuide(JSONObject(call("GET", "/guia/" + java.net.URLEncoder.encode(key, "UTF-8") + "?horas=$hours").body))
    suspend fun statement() = Json.statement(JSONObject(call("GET", "/equipo/cuenta").body))
    suspend fun messages() = Json.messages(JSONObject(call("GET", "/mensajes").body), origin)
    suspend fun radios() = RadioJson.stations(JSONObject(call("GET", "/radios").body), origin)
    suspend fun radiosNow() = RadioJson.now(JSONObject(call("GET", "/radios/now").body))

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
    override suspend fun ping(): Double = withContext(Dispatchers.IO) {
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
    override suspend fun download(kb: Int, progress: (Long) -> Unit): Pair<Long, Double> = withContext(Dispatchers.IO) {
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

    /**
     * Downloads the app update to [dest], resuming a partial file, and checks its SHA-256: a file that does not match
     * is deleted and the call fails. [progress] gets 0..100.
     */
    suspend fun fetchApp(u: AppUpdate, dest: File, progress: (Int) -> Unit) = withContext(Dispatchers.IO) {
        if (dest.length() > u.size) dest.delete()
        if (dest.length() < u.size) {
            val c = URL(resolve(origin, u.url)).openConnection() as HttpURLConnection
            try {
                c.connectTimeout = 8000
                c.readTimeout = 20000
                c.useCaches = false
                if (token.isNotEmpty()) c.setRequestProperty("Authorization", "Bearer $token")
                val from = dest.length()
                if (from > 0) c.setRequestProperty("Range", "bytes=$from-")
                val code = c.responseCode
                if (code >= 400) throw Json.problem(code, c.errorStream?.bufferedReader()?.use { it.readText() }, 0)
                val append = code == 206
                var got = if (append) from else 0L
                java.io.FileOutputStream(dest, append).use { out ->
                    c.inputStream.use { s ->
                        val buf = ByteArray(64 * 1024)
                        while (true) {
                            val n = s.read(buf)
                            if (n < 0) break
                            out.write(buf, 0, n)
                            got += n
                            if (u.size > 0) progress((got * 100 / u.size).toInt().coerceIn(0, 99))
                        }
                    }
                }
            } finally {
                c.disconnect()
            }
        }
        val md = MessageDigest.getInstance("SHA-256")
        dest.inputStream().use { s ->
            val buf = ByteArray(64 * 1024)
            while (true) {
                val n = s.read(buf)
                if (n < 0) break
                md.update(buf, 0, n)
            }
        }
        val sum = md.digest().joinToString("") { "%02x".format(it) }
        if (sum != u.sha256) {
            dest.delete()
            throw IOException("el archivo descargado no coincide")
        }
        progress(100)
    }

    suspend fun report(r: JSONObject) {
        runCatching { call("POST", "/equipo/red", r) }
    }
}

/** Server-Sent Events, the little the app reads of them: the name on an "event:" line. */
object Sse {
    fun eventName(line: String): String? =
        if (line.startsWith("event:")) line.substring(6).trim().ifEmpty { null } else null
}
