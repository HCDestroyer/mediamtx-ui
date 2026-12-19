package com.nodo.tv.data

import org.json.JSONArray
import org.json.JSONObject

// The Lineup API of Nodo (agent/modules/iptv/device_openapi.yaml). Unknown fields are ignored, missing ones get
// defaults: a newer Nodo never breaks an older app.

data class Site(
    val name: String,
    val api: String,
    val time: Long,
    val deliveries: List<String>,
    val recommended: String,
    val multicastNetworks: List<String>,
    val multicastTest: String,
    val support: String,
    val key: String,
)

data class DeviceConfig(
    val mode: String = "",
    val label: String = "",
    val delivery: String = "",
    val fallback: String = "",
    val startChannel: Int = 0,
    val startAlways: Boolean = false,
    val kids: Boolean = false,
    val link: String = "",
    val welcome: String = "",
    val multicastPermit: String = "",
    val room: String = "",
) {
    val isTvMode get() = mode == "stb"
    val wireless get() = link == "inalambrico"
}

data class Account(
    val name: String = "",
    val user: String = "",
    val kind: String = "",
    val state: String = "",
    val overdue: Boolean = false,
    val watch: Boolean = true,
    val support: String = "",
    val screen: String = "",
)

data class DeviceState(
    val id: Long,
    val code: String,
    val mac: String,
    val state: String,
    val token: String,
    val message: String,
    val pollSeconds: Int,
    val config: DeviceConfig,
    val account: Account?,
    /** The newest app on the node, when the operator uploaded one. */
    val app: AppUpdate? = null,
) {
    val enabled get() = state == "habilitado"
}

/** An APK the node offers ([url] is relative to the server, downloaded with the device token). */
data class AppUpdate(val pkg: String, val versionCode: Long, val versionName: String, val size: Long, val sha256: String, val url: String) {
    /** Whether this app ([pkg], [versionCode]) should offer it: the same package, newer, and with a hash to check. */
    fun newerThan(pkg: String, versionCode: Long) =
        this.pkg == pkg && this.versionCode > versionCode && sha256.length == 64 && url.isNotEmpty()
}

data class Delivery(val type: String, val url: String, val networks: List<String>)

data class Channel(
    val num: Int,
    val id: Int,
    val key: String,
    val name: String,
    val category: Int,
    val logo: String,
    val audio: List<String>,
    val subtitles: List<String>,
    val deliveries: List<Delivery>,
    /** Kids channels: a one-keyframe MPEG-TS clip of what is on, cut by Nodo, which the app decodes itself. */
    val frame: String = "",
    /** The same picture as a JPEG, when the server has FFmpeg. */
    val thumb: String = "",
)

/** [kids]: the operator offers this category's channels by default on a TV in kids mode. */
data class Category(val id: Int, val name: String, val sort: Int, val kids: Boolean = false)

/**
 * The channels of kids mode: the operator's kids categories (all channels when it marked none), less those the family
 * took out, plus those it added. The family decides on its own TV; the operator only sets the starting point.
 */
object Kids {
    fun defaults(l: Lineup): Set<String> {
        val cats = l.categories.filter { it.kids }.map { it.id }.toSet()
        return l.channels.filter { cats.isEmpty() || it.category in cats }.map { it.key }.toSet()
    }

    fun channels(l: Lineup, added: Set<String>, removed: Set<String>): List<Channel> {
        val base = defaults(l)
        return l.channels.filter { (it.key in base && it.key !in removed) || it.key in added }
    }
}

data class Lineup(
    val version: String,
    val watch: Boolean,
    /** The subscriber is cut for not paying and this lineup holds only the operator's channel. */
    val cut: Boolean,
    val categories: List<Category>,
    val channels: List<Channel>,
    /** The operator wants the logos in black and white: Nodo sends its gallery's grey, the app greys the rest. */
    val monoLogos: Boolean = false,
)

data class Program(val title: String, val description: String, val start: Long, val end: Long)

data class GuideEntry(val now: Program?, val next: Program?)

/** A message of the operator (plan §4.11): a live event, a banner, a reminder or the switch-on notice. */
data class TvMessage(
    val id: Long, val kind: String, val title: String, val text: String,
    val channel: String, val eventAt: Long, val maxPerDay: Int, val kids: Boolean,
    /** Full address of its picture, empty when it has none (the banner never shows one). */
    val image: String = "",
    /** A banner: seconds it stays up (0: the app's own, 10). */
    val seconds: Int = 0,
    /** A banner or a reminder: where it shows ("arriba-izquierda" … "abajo-derecha"); empty, the kind's own place. */
    val position: String = "",
    /** Shown a single time on this device: the server stops offering it once told "visto". */
    val once: Boolean = false,
) {
    /** Where on the screen it goes: the operator's place, else a banner at the bottom and the rest in the middle. */
    val place: String get() = position.takeIf { kind == "banner" || kind == "recordatorio" }?.ifEmpty { null }
        ?: if (kind == "banner") "abajo" else "centro"
}

/** The message picked to show now; begun tells a live event already started. */
data class MessagePick(val message: TvMessage, val begun: Boolean, val reminded: Boolean = false)

/**
 * Which message comes up now, the same rule as the web TV: a reminded live event that began first, then the
 * switch-on notice (only before the first one after starting), then the rest, each at most its maxPerDay times a
 * day; in kids mode only the messages for kids. Among the rest the one shown fewest times today goes first (the
 * operator's order breaks ties), and a message that already came up waits [AGAIN] seconds before it comes again, so
 * three a day are spread over the day instead of one after the other.
 */
object Messages {
    const val REMINDED = 99
    const val AGAIN = 3600L

    fun next(
        list: List<TvMessage>, seen: Map<Long, Int>, reminded: Set<Long>, kids: Boolean, booted: Boolean,
        nowSec: Long, lastShown: Map<Long, Long> = emptyMap(), done: Set<Long> = emptySet(),
        /** Whether the message's picture is already on the device: one still being fetched waits (the switch-on notice does not). */
        pictureReady: (TvMessage) -> Boolean = { true },
        hasChannel: (String) -> Boolean,
    ): MessagePick? {
        list.firstOrNull { m ->
            (!kids || m.kids) && m.kind == "evento" && m.id in reminded && nowSec >= m.eventAt && nowSec < m.eventAt + 3600 &&
                (seen[m.id] ?: 0) < REMINDED
        }?.let { return MessagePick(it, begun = true, reminded = true) }
        // A single-time message comes first: sent now for the devices that are on, or waiting for this one to start.
        list.firstOrNull { m ->
            m.once && m.id !in done && (!kids || m.kids) && pictureReady(m) &&
                !(m.kind == "evento" && m.channel.isNotEmpty() && !hasChannel(m.channel))
        }?.let { return MessagePick(it, begun = it.kind == "evento" && nowSec >= it.eventAt) }
        val m = list.filter { m ->
            val times = seen[m.id] ?: 0
            !m.once && (!kids || m.kids) && times < m.maxPerDay.coerceAtLeast(1) &&
                (times == 0 || nowSec - (lastShown[m.id] ?: 0L) >= AGAIN) &&
                !(m.kind == "anuncio" && booted) && (m.kind == "anuncio" || pictureReady(m)) &&
                !(m.kind == "evento" && m.channel.isNotEmpty() && !hasChannel(m.channel))
        }.minByOrNull { seen[it.id] ?: 0 } ?: return null
        return MessagePick(m, begun = m.kind == "evento" && nowSec >= m.eventAt)
    }
}

/**
 * Message pictures kept on the device, one file per picture: its address ends in the hash of its bytes, so a file never
 * goes stale and a new picture is a new file.
 */
object MessagePictures {
    /** A message sent now reaches every device switched on within seconds: each one fetches its picture after a random
     *  pause of up to this long, so hundreds of pictures do not cross the network at once with the channels. */
    const val SPREAD_MS = 30_000L

    fun file(dir: java.io.File, url: String): java.io.File =
        java.io.File(dir, "msg-" + url.substringAfterLast('/').filter { it.isLetterOrDigit() }.take(64).ifEmpty { "x" })
}

/** A programme of the guide the family asked to be told of when it begins. */
data class GuideReminder(val key: String, val start: Long, val title: String)

/** The guide's reminders, kept in the TV as JSON; the same rules as the web TV. */
object Reminders {
    const val MAX = 30
    private const val AFTER = 600L // a reminder still comes up this long after its programme began

    fun decode(s: String, nowSec: Long): List<GuideReminder> = runCatching {
        val a = org.json.JSONArray(s.ifEmpty { "[]" })
        (0 until a.length()).mapNotNull { i -> a.optJSONObject(i) }
            .map { GuideReminder(it.optString("key"), it.optLong("start"), it.optString("title")) }
            .filter { it.key.isNotEmpty() && it.start + AFTER > nowSec }
    }.getOrDefault(emptyList())

    fun encode(list: List<GuideReminder>): String = org.json.JSONArray(list.takeLast(MAX).map {
        org.json.JSONObject().put("key", it.key).put("start", it.start).put("title", it.title)
    }).toString()

    /** Adds the reminder, or takes it away when it was there; says whether it is set now. */
    fun toggle(list: List<GuideReminder>, r: GuideReminder): Pair<List<GuideReminder>, Boolean> {
        val had = list.any { it.key == r.key && it.start == r.start }
        return if (had) list.filterNot { it.key == r.key && it.start == r.start } to false else (list + r) to true
    }

    /** The reminder whose programme begins now (from 30 s before to ten minutes after), on a channel there is. */
    fun due(list: List<GuideReminder>, nowSec: Long, hasChannel: (String) -> Boolean): GuideReminder? =
        list.firstOrNull { nowSec >= it.start - 30 && nowSec < it.start + AFTER && hasChannel(it.key) }

    /** The reminder as a live event of the operator, to show on the same card; its negative id marks it local. */
    fun asMessage(r: GuideReminder) = TvMessage(-maxOf(1L, r.start), "evento", r.title, "", r.key, r.start, 1, false)
}

/** A channel's programmes split by day, from what is on now; each day starts at the first programme of its date. */
object GuideDays {
    fun split(list: List<Program>, nowSec: Long, tz: java.util.TimeZone = java.util.TimeZone.getDefault()): List<List<Program>> {
        val c = java.util.Calendar.getInstance(tz)
        val out = LinkedHashMap<Int, MutableList<Program>>()
        for (p in list) {
            if (p.end in 1..nowSec) continue
            c.timeInMillis = maxOf(p.start, nowSec) * 1000
            out.getOrPut(c.get(java.util.Calendar.YEAR) * 400 + c.get(java.util.Calendar.DAY_OF_YEAR)) { mutableListOf() }.add(p)
        }
        return out.values.toList()
    }
}

data class BankAccount(val bank: String, val kind: String, val number: String, val holder: String)

data class Statement(
    val screen: String,
    val balance: String,
    val currency: String,
    val reference: String,
    val link: String,
    val instructions: String,
    val accounts: List<BankAccount>,
    val qr: String,
    val qrImage: String,
    val support: String,
    val stale: Boolean,
    val unavailable: Boolean,
)

/** An RFC 9457 problem from Nodo; [mensaje] is ready to show the viewer. */
class ApiProblem(val status: Int, val code: String, val mensaje: String, val retryAfter: Int = 0) :
    Exception("$status $code")

object Json {
    private fun JSONObject.str(k: String) = optString(k, "").let { if (it == "null") "" else it }
    private fun JSONArray?.strings(): List<String> =
        if (this == null) emptyList() else (0 until length()).map { optString(it) }
    private inline fun <T> JSONArray?.objects(f: (JSONObject) -> T): List<T> =
        if (this == null) emptyList() else (0 until length()).mapNotNull { optJSONObject(it)?.let(f) }

    fun site(o: JSONObject): Site {
        val mc = o.optJSONObject("multicast")
        return Site(
            name = o.str("name").ifEmpty { "Nodo" },
            api = o.str("api").ifEmpty { "/nodo/v1" },
            time = o.optLong("time"),
            deliveries = o.optJSONArray("deliveries").strings(),
            recommended = o.str("recommended"),
            multicastNetworks = mc?.optJSONArray("networks").strings(),
            multicastTest = mc?.str("testUrl") ?: "",
            support = o.str("support"),
            key = o.str("key"),
        )
    }

    fun config(o: JSONObject?): DeviceConfig = if (o == null) DeviceConfig() else DeviceConfig(
        mode = o.str("mode"), label = o.str("label"), delivery = o.str("delivery"), fallback = o.str("fallback"),
        startChannel = o.optInt("startChannel"), startAlways = o.optBoolean("startAlways"), kids = o.optBoolean("kids"),
        link = o.str("link"), welcome = o.str("welcome"), multicastPermit = o.str("multicastPermit"), room = o.str("room"),
    )

    fun account(o: JSONObject?): Account? = if (o == null) null else Account(
        name = o.str("name"), user = o.str("user"), kind = o.str("kind"), state = o.str("state"),
        overdue = o.optBoolean("overdue"), watch = o.optBoolean("watch", true), support = o.str("support"),
        screen = o.str("screen"),
    )

    fun device(o: JSONObject) = DeviceState(
        id = o.optLong("id"), code = o.str("code"), mac = o.str("mac"), state = o.str("state"), token = o.str("token"),
        message = o.str("message"), pollSeconds = o.optInt("pollSeconds", 5).coerceIn(2, 60),
        config = config(o.optJSONObject("config")), account = account(o.optJSONObject("account")),
        app = o.optJSONObject("app")?.let {
            AppUpdate(it.str("package"), it.optLong("versionCode"), it.str("versionName"), it.optLong("size"), it.str("sha256").lowercase(), it.str("url"))
        },
    )

    fun lineup(o: JSONObject) = Lineup(
        version = o.str("version"),
        watch = o.optBoolean("watch", true),
        cut = o.optBoolean("cut"),
        monoLogos = o.optBoolean("monoLogos"),
        categories = o.optJSONArray("categories").objects { Category(it.optInt("id"), it.str("name"), it.optInt("sort"), it.optBoolean("kids")) }
            .sortedBy { it.sort },
        channels = o.optJSONArray("channels").objects { c ->
            Channel(
                num = c.optInt("num"), id = c.optInt("id"), key = c.str("key"), name = c.str("name"),
                category = c.optInt("category"), logo = c.str("logo"),
                audio = c.optJSONArray("audio").strings(), subtitles = c.optJSONArray("subtitles").strings(),
                deliveries = c.optJSONArray("deliveries").objects { d ->
                    Delivery(d.str("type"), d.str("url"), d.optJSONArray("networks").strings())
                },
                frame = c.str("frame"), thumb = c.str("thumb"),
            )
        }.sortedBy { it.num },
    )

    private fun program(o: JSONObject?): Program? = o?.let {
        Program(it.str("title"), it.str("description"), it.optLong("start"), it.optLong("end"))
    }?.takeIf { it.title.isNotEmpty() }

    /** GET /guia/{key}: a channel's programmes from the one on air, in order. */
    fun channelGuide(o: JSONObject): List<Program> =
        o.optJSONArray("programmes").objects { program(it) }.filterNotNull().sortedBy { it.start }

    fun guide(o: JSONObject): Map<String, GuideEntry> =
        o.optJSONArray("channels").objects { it.str("key") to GuideEntry(program(it.optJSONObject("now")), program(it.optJSONObject("next"))) }
            .toMap()

    /** The messages; a picture's path is made absolute against [origin], the server that sent them. */
    fun messages(o: JSONObject, origin: String = ""): List<TvMessage> = o.optJSONArray("messages").objects {
        TvMessage(it.optLong("id"), it.str("kind"), it.str("title"), it.str("text"), it.str("channel"), it.optLong("eventAt"),
            it.optInt("maxPerDay", 1), it.optBoolean("kids"), resolve(origin, it.str("image")),
            seconds = it.optInt("seconds"), position = it.str("position"), once = it.optBoolean("once"))
    }

    fun statement(o: JSONObject) = Statement(
        screen = o.str("screen"), balance = o.str("balance"), currency = o.str("currency"),
        reference = o.str("paymentReference"), link = o.str("paymentLink"), instructions = o.str("instructions"),
        accounts = o.optJSONArray("accounts").objects { BankAccount(it.str("bank"), it.str("kind"), it.str("number"), it.str("holder")) },
        qr = o.str("qr"), qrImage = o.str("qrImage"), support = o.str("support"),
        stale = o.optBoolean("stale"), unavailable = o.optBoolean("unavailable"),
    )

    fun problem(status: Int, body: String?, retryAfter: Int): ApiProblem {
        val o = runCatching { JSONObject(body ?: "") }.getOrNull()
        return ApiProblem(status, o?.str("code") ?: "", o?.str("mensaje") ?: "", retryAfter)
    }
}
