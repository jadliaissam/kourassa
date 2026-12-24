package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// The account page's routes (web pages/AccountPage.tsx and its parts): the
// profile, the password, the signed-in devices, the login emails, Google, the
// email preferences, the calendar feed and the professor's AI settings.

/** A student's profile (`GET /app/me/profile`, web auth/profile-api.ts). */
@Serializable
data class Profile(
    @SerialName("display_name") val displayName: String = "",
    @SerialName("display_name_ar") val displayNameAr: String? = null,
    @SerialName("first_name") val firstName: String? = null,
    @SerialName("last_name") val lastName: String? = null,
    @SerialName("first_name_ar") val firstNameAr: String? = null,
    @SerialName("last_name_ar") val lastNameAr: String? = null,
    @SerialName("name_review") val nameReview: Boolean = false,
    val email: String = "",
    val phone: String? = null,
    @SerialName("photo_file_id") val photoFileId: String? = null,
    @SerialName("institutional_id") val institutionalId: String? = null,
    @SerialName("institutional_id_confirmed") val institutionalIdConfirmed: Boolean = false,
    @SerialName("institutional_email") val institutionalEmail: String? = null,
    @SerialName("pending_email") val pendingEmail: String? = null,
    val review: IdReview? = null,
    val timezone: String = "",
)

@Serializable
data class IdReview(@SerialName("new_institutional_id") val newInstitutionalId: String? = null, @SerialName("created_at") val createdAt: String = "")

@Serializable
private data class ProfileAnswer(val profile: Profile)

@Serializable
data class ContactBody(
    @SerialName("first_name") val firstName: String,
    @SerialName("last_name") val lastName: String,
    @SerialName("first_name_ar") val firstNameAr: String,
    @SerialName("last_name_ar") val lastNameAr: String,
    val phone: String? = null,
)

@Serializable
private data class FileIdBody(@SerialName("file_id") val fileId: String)

@Serializable
private data class InstitutionalIdBody(@SerialName("institutional_id") val institutionalId: String)

@Serializable
private data class EmailOnly(val email: String)

@Serializable
private data class CodeOnly(val code: String)

@Serializable
private data class AccPasswordBody(@SerialName("current_password") val current: String? = null, @SerialName("new_password") val next: String)

@Serializable
data class SessionsEnded(@SerialName("sessions_ended") val sessionsEnded: Int = 0)

/** A signed-in browser or phone (`GET /app/me/sessions`). */
@Serializable
data class Device(
    val id: String,
    val current: Boolean = false,
    @SerialName("user_agent") val userAgent: String = "",
    val ip: String = "",
    @SerialName("created_at") val createdAt: String = "",
    @SerialName("last_used_at") val lastUsedAt: String = "",
)

@Serializable
private data class Devices(val sessions: List<Device> = emptyList())

@Serializable
data class Revoked(val revoked: Int = 0)

/** The account's own login emails (`GET /app/me/emails`). */
@Serializable
data class MyLogins(val primary: String = "", @SerialName("google_linked") val googleLinked: Boolean = false, val emails: List<LoginEmail> = emptyList())

/** One email category's switch (`/app/notifications/prefs`). */
@Serializable
data class EmailPref(val category: String, val email: Boolean = false, val default: Boolean = false)

@Serializable
private data class EmailPrefs(val prefs: List<EmailPref> = emptyList())

@Serializable
private data class EmailPrefBody(val category: String, val email: Boolean)

@Serializable
data class CalendarFeedState(@SerialName("created_at") val createdAt: String = "")

@Serializable
private data class CalendarFeedAnswer(val feed: CalendarFeedState? = null)

@Serializable
data class CalendarFeedCreated(val feed: CalendarFeedState = CalendarFeedState(), val url: String = "", val replaced: Boolean = false)

/** A professor's (or an institution's) AI key, never its secret. */
@Serializable
data class AiKey(
    val provider: String,
    val label: String = "",
    val model: String = "",
    @SerialName("base_url") val baseUrl: String? = null,
    val last4: String = "",
    @SerialName("updated_at") val updatedAt: String = "",
    @SerialName("price_in_per_mtok") val priceIn: Double? = null,
    @SerialName("price_out_per_mtok") val priceOut: Double? = null,
)

@Serializable
private data class AiKeys(val keys: List<AiKey> = emptyList())

@Serializable
data class AiKeyInput(
    val key: String? = null,
    val label: String,
    val model: String,
    @SerialName("base_url") val baseUrl: String? = null,
    @SerialName("price_in_per_mtok") val priceIn: Double? = null,
    @SerialName("price_out_per_mtok") val priceOut: Double? = null,
)

@Serializable
data class AiRequestRef(val id: String, val status: String = "")

/** An AI request's state (`GET /app/ai/requests/{id}`). */
@Serializable
data class AiRequestState(
    val id: String,
    val kind: String = "",
    val provider: String = "",
    val model: String = "",
    val status: String = "",
    @SerialName("error_code") val errorCode: String? = null,
    @SerialName("provider_code") val providerCode: String? = null,
    @SerialName("tokens_in") val tokensIn: Long = 0,
    @SerialName("tokens_out") val tokensOut: Long = 0,
    @SerialName("created_at") val createdAt: String = "",
    @SerialName("finished_at") val finishedAt: String? = null,
) {
    val settled: Boolean get() = status == "done" || status == "failed" || status == "canceled"
}

@Serializable
data class AiUsageRow(
    val provider: String = "",
    @SerialName("key_source") val keySource: String = "",
    val requests: Long = 0,
    @SerialName("tokens_in") val tokensIn: Long = 0,
    @SerialName("tokens_out") val tokensOut: Long = 0,
    @SerialName("estimate_usd") val estimateUsd: Double? = null,
)

@Serializable
data class AiUsage(
    val month: String = "",
    val rows: List<AiUsageRow> = emptyList(),
    val requests: Long = 0,
    @SerialName("tokens_in") val tokensIn: Long = 0,
    @SerialName("tokens_out") val tokensOut: Long = 0,
    @SerialName("monthly_requests_limit") val monthlyRequestsLimit: Long = 0,
    @SerialName("per_minute_limit") val perMinuteLimit: Long = 0,
)

@Serializable
private data class PromptBody(val prompt: String)

class AccountApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")

    // Profile (students) and name (professors, admins).
    suspend fun profile(): ApiResult<Profile> = http.get("app/me/profile", ProfileAnswer.serializer()).map { it.profile }
    suspend fun saveContact(body: ContactBody): ApiResult<Profile> = http.send("PUT", "app/me/profile", body, ContactBody.serializer(), ProfileAnswer.serializer()).map { it.profile }
    suspend fun setPhoto(fileId: String): ApiResult<Profile> = http.send("PUT", "app/me/photo", FileIdBody(fileId), FileIdBody.serializer(), ProfileAnswer.serializer()).map { it.profile }
    suspend fun removePhoto(): ApiResult<Profile> = http.sendEmpty("DELETE", "app/me/photo", ProfileAnswer.serializer()).map { it.profile }
    suspend fun saveInstitutionalId(id: String): ApiResult<Profile> =
        http.send("PUT", "app/me/institutional-id", InstitutionalIdBody(id), InstitutionalIdBody.serializer(), ProfileAnswer.serializer()).map { it.profile }
    suspend fun sendInstitutionalCode(email: String): ApiResult<Profile> =
        http.send("POST", "app/me/institutional-email", EmailOnly(email), EmailOnly.serializer(), ProfileAnswer.serializer()).map { it.profile }
    suspend fun verifyInstitutionalEmail(code: String): ApiResult<Profile> =
        http.send("POST", "app/me/institutional-email/verify", CodeOnly(code), CodeOnly.serializer(), ProfileAnswer.serializer()).map { it.profile }
    suspend fun removeInstitutionalEmail(): ApiResult<Profile> = http.sendEmpty("DELETE", "app/me/institutional-email", ProfileAnswer.serializer()).map { it.profile }
    suspend fun cancelInstitutionalCode(): ApiResult<Profile> = http.sendEmpty("DELETE", "app/me/institutional-email/pending", ProfileAnswer.serializer()).map { it.profile }
    suspend fun saveName(body: ContactBody): ApiResult<Account> =
        http.send("PUT", "app/me/name", body.copy(phone = null), ContactBody.serializer(), AccountResponse.serializer()).map { it.account }

    // Password and devices.
    suspend fun changePassword(current: String, next: String): ApiResult<SessionsEnded> =
        http.send("POST", "app/me/password", AccPasswordBody(current, next), AccPasswordBody.serializer(), SessionsEnded.serializer())
    suspend fun setFirstPassword(next: String): ApiResult<SessionsEnded> =
        http.send("POST", "app/me/password", AccPasswordBody(null, next), AccPasswordBody.serializer(), SessionsEnded.serializer())
    suspend fun devices(): ApiResult<List<Device>> = http.get("app/me/sessions", Devices.serializer()).map { it.sessions }
    suspend fun revokeDevice(id: String): ApiResult<Unit> = http.sendEmpty("DELETE", "app/me/sessions/${enc(id)}", null)
    suspend fun revokeOthers(): ApiResult<Revoked> = http.sendEmpty("POST", "app/me/sessions/revoke-others", Revoked.serializer())

    // Login emails and Google.
    suspend fun myEmails(): ApiResult<MyLogins> = http.get("app/me/emails", MyLogins.serializer())
    suspend fun changeEmailPassword(id: String, current: String, next: String): ApiResult<SessionsEnded> =
        http.send("POST", "app/me/emails/${enc(id)}/password", AccPasswordBody(current, next), AccPasswordBody.serializer(), SessionsEnded.serializer())
    suspend fun acceptEmail(id: String): ApiResult<Unit> = http.sendEmpty("POST", "app/me/emails/${enc(id)}/accept", null)
    suspend fun removeEmail(id: String): ApiResult<Unit> = http.sendEmpty("DELETE", "app/me/emails/${enc(id)}", null)
    suspend fun unlinkGoogle(): ApiResult<Unit> = http.sendEmpty("DELETE", "app/me/google", null)

    // Email preferences and the calendar feed.
    suspend fun emailPrefs(): ApiResult<List<EmailPref>> = http.get("app/notifications/prefs", EmailPrefs.serializer()).map { it.prefs }
    suspend fun setEmailPref(category: String, email: Boolean): ApiResult<List<EmailPref>> =
        http.send("PUT", "app/notifications/prefs", EmailPrefBody(category, email), EmailPrefBody.serializer(), EmailPrefs.serializer()).map { it.prefs }
    suspend fun calendarFeed(): ApiResult<CalendarFeedState?> = http.get("app/me/calendar/feed", CalendarFeedAnswer.serializer()).map { it.feed }
    suspend fun createCalendarFeed(): ApiResult<CalendarFeedCreated> = http.sendEmpty("POST", "app/me/calendar/feed", CalendarFeedCreated.serializer())
    suspend fun deleteCalendarFeed(): ApiResult<Unit> = http.sendEmpty("DELETE", "app/me/calendar/feed", null)

    // The professor's AI settings (and, with [org], an institution's keys for the admin).
    private fun keysBase(org: String?) = if (org == null) "app/ai/keys" else "app/admin/orgs/${enc(org)}/ai/keys"
    suspend fun aiKeys(org: String? = null): ApiResult<List<AiKey>> = http.get(keysBase(org), AiKeys.serializer()).map { it.keys }
    suspend fun putAiKey(provider: String, input: AiKeyInput, org: String? = null): ApiResult<AiKey> =
        http.send("PUT", "${keysBase(org)}/${enc(provider)}", input, AiKeyInput.serializer(), AiKey.serializer())
    suspend fun deleteAiKey(provider: String, org: String? = null): ApiResult<Unit> = http.sendEmpty("DELETE", "${keysBase(org)}/${enc(provider)}", null)
    suspend fun testAiKey(provider: String, org: String? = null): ApiResult<AiRequestRef> = http.sendEmpty("POST", "${keysBase(org)}/${enc(provider)}/test", AiRequestRef.serializer())
    suspend fun aiRequest(id: String, admin: Boolean = false): ApiResult<AiRequestState> =
        http.get("${if (admin) "app/admin/ai/requests" else "app/ai/requests"}/${enc(id)}", AiRequestState.serializer())
    suspend fun aiUsage(month: String? = null): ApiResult<AiUsage> = http.get("app/ai/usage" + (month?.let { "?month=${enc(it)}" } ?: ""), AiUsage.serializer())
    suspend fun aiPrompt(path: String = "app/ai/prompt"): ApiResult<String> = http.get(path, PromptBody.serializer()).map { it.prompt }
    suspend fun saveAiPrompt(prompt: String, path: String = "app/ai/prompt"): ApiResult<String> =
        http.send("PUT", path, PromptBody(prompt), PromptBody.serializer(), PromptBody.serializer()).map { it.prompt }

    companion object {
        const val MIN_PASSWORD = 10
        val PROVIDERS = listOf("openai", "anthropic", "gemini")

        /** "Chrome · Android" from a User-Agent, as the web's describeAgent. */
        fun describeAgent(ua: String): String {
            val browser = when {
                Regex("Edg/").containsMatchIn(ua) -> "Edge"
                Regex("Firefox/").containsMatchIn(ua) -> "Firefox"
                Regex("Chrome/").containsMatchIn(ua) -> "Chrome"
                Regex("Safari/").containsMatchIn(ua) -> "Safari"
                ua.startsWith("Kourassa-Android/") -> "Kourassa"
                else -> ""
            }
            val os = when {
                ua.contains("Android") -> "Android"
                Regex("iPhone|iPad").containsMatchIn(ua) -> "iOS"
                Regex("Mac OS X|Macintosh").containsMatchIn(ua) -> "macOS"
                ua.contains("Windows") -> "Windows"
                ua.contains("Linux") -> "Linux"
                else -> ""
            }
            return listOf(browser, os).filter { it.isNotEmpty() }.joinToString(" · ")
        }
    }
}
