package online.kourassa.app.auth

import java.io.File
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import okhttp3.Cookie
import okhttp3.CookieJar
import okhttp3.HttpUrl
import online.kourassa.app.api.ApiJson

/**
 * The cookie jar holding the web's session cookie (`__Host-kourassa_session`,
 * docs/specs/auth.md) for the Kourassa server only. Persistent cookies are
 * saved encrypted (AES-GCM, Keystore key) in one small file, so the session
 * survives restarts and never leaves the device in clear. Cookies from any
 * other host are refused.
 */
class SessionCookies(
    private val host: String,
    private val file: File,
    private val cipher: TokenCipher,
    private val now: () -> Long = System::currentTimeMillis,
) : CookieJar {
    private var cookies: MutableList<Cookie>? = null

    @Synchronized
    private fun all(): MutableList<Cookie> {
        cookies?.let { return it }
        val loaded = runCatching {
            if (!file.exists()) return@runCatching emptyList()
            val plain = cipher.decrypt(file.readText()) ?: return@runCatching emptyList()
            ApiJson.decodeFromString(ListSerializer(Stored.serializer()), plain).mapNotNull { it.toCookie(host) }
        }.getOrDefault(emptyList())
        return loaded.filter { it.expiresAt > now() }.toMutableList().also { cookies = it }
    }

    @Synchronized
    override fun saveFromResponse(url: HttpUrl, cookies: List<Cookie>) {
        if (url.host != host) return
        val list = all()
        for (c in cookies) {
            list.removeAll { it.name == c.name && it.path == c.path }
            if (c.expiresAt > now()) list += c
        }
        persist(list)
    }

    @Synchronized
    override fun loadForRequest(url: HttpUrl): List<Cookie> {
        if (url.host != host) return emptyList()
        val list = all()
        if (list.removeAll { it.expiresAt <= now() }) persist(list)
        return list.filter { it.matches(url) }
    }

    /** True when a session cookie is stored (the app may be signed in). */
    @Synchronized
    fun hasSession(): Boolean = all().any { it.name in SESSION_NAMES }

    /** Forgets every cookie (sign-out, ended session). */
    @Synchronized
    fun clear() {
        cookies = mutableListOf()
        file.delete()
    }

    private fun persist(list: List<Cookie>) {
        val keep = list.filter { it.persistent }
        if (keep.isEmpty()) {
            file.delete()
            return
        }
        val json = ApiJson.encodeToString(ListSerializer(Stored.serializer()), keep.map(Stored::of))
        runCatching {
            val tmp = File(file.parentFile, file.name + ".tmp")
            tmp.writeText(cipher.encrypt(json))
            tmp.renameTo(file)
        }
    }

    @Serializable
    private data class Stored(
        val name: String,
        val value: String,
        val expiresAt: Long,
        val path: String,
        val secure: Boolean,
        val httpOnly: Boolean,
        val hostOnly: Boolean,
    ) {
        fun toCookie(host: String): Cookie? = runCatching {
            Cookie.Builder().name(name).value(value).expiresAt(expiresAt).path(path)
                .apply { if (hostOnly) hostOnlyDomain(host) else domain(host) }
                .apply { if (secure) secure() }
                .apply { if (httpOnly) httpOnly() }
                .build()
        }.getOrNull()

        companion object {
            fun of(c: Cookie) = Stored(c.name, c.value, c.expiresAt, c.path, c.secure, c.httpOnly, c.hostOnly)
        }
    }

    companion object {
        val SESSION_NAMES = setOf("__Host-kourassa_session", "kourassa_session")
    }
}
