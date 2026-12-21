package online.kourassa.app.ui.auth

import android.net.Uri

/**
 * A web link the app opens itself (App Links on the server's host, see the
 * manifest): the class join link and QR code (/join?code=, /signup?code=),
 * the password reset (/reset#token) and email verification (/verify-email#token)
 * emails. Professor invitations (/invite#token) stay on the web.
 */
sealed interface DeepLink {
    data class Join(val code: String) : DeepLink

    data class Reset(val token: String) : DeepLink

    data class VerifyEmail(val token: String) : DeepLink

    /** The projector's QR code: `/c/<session>#t=<token>` (docs/specs/attendance.md). */
    data class CheckIn(val sessionId: String, val token: String) : DeepLink

    companion object {
        private val CODE = Regex("^[A-HJ-NP-Z2-9]{8}$")
        private val TOKEN = Regex("^[A-Za-z0-9_-]{16,256}$")
        private val CHECK_IN = Regex("^/c/([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})$")
        private val CHECK_TOKEN = Regex("^[A-Za-z0-9_-]{16}$")

        /** A scanned check-in link on any host (the web's parseCheckInUrl): the session and its token. */
        fun parseCheckIn(text: String): CheckIn? {
            val m = Regex("""/c/([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})/?#t=([A-Za-z0-9_-]{16})$""").find(text.trim()) ?: return null
            return CheckIn(m.groupValues[1].lowercase(), m.groupValues[2])
        }

        /** The link in [uri] when it is on [host] and one the app handles, else null. */
        fun parse(uri: Uri?, host: String): DeepLink? {
            if (uri == null || uri.scheme != "https" || !uri.host.equals(host, ignoreCase = true)) return null
            return parse(uri.path.orEmpty(), uri.getQueryParameter("code"), uri.fragment)
        }

        /** Same, from the parts (testable without Android). */
        fun parse(path: String, code: String?, fragment: String?): DeepLink? {
            val token = fragment?.removePrefix("token=")?.takeIf { TOKEN.matches(it) }
            CHECK_IN.matchEntire(path.trimEnd('/'))?.let { m ->
                val t = fragment?.removePrefix("t=")?.takeIf { CHECK_TOKEN.matches(it) } ?: return null
                return CheckIn(m.groupValues[1].lowercase(), t)
            }
            return when (path.trimEnd('/')) {
                "/join", "/signup" -> code?.let(::normalizeCode)?.takeIf { CODE.matches(it) }?.let(::Join)
                "/reset" -> token?.let(::Reset)
                "/verify-email" -> token?.let(::VerifyEmail)
                else -> null
            }
        }
    }
}
