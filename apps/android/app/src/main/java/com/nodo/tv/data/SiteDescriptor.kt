package com.nodo.tv.data

import org.json.JSONObject

/**
 * Reads the descriptor a Nodo server publishes at /sitio. The app connects to any Nodo server: it only checks that the
 * address is one (the descriptor parses). The server still signs it; the app no longer looks at the signature.
 */
object SiteDescriptor {
    fun parse(body: ByteArray): Site? = runCatching { Json.site(JSONObject(String(body))) }.getOrNull()
}
