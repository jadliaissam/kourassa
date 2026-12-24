package online.kourassa.app.api

import java.io.IOException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import okhttp3.MediaType.Companion.toMediaTypeOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody

// The class settings the phone did not have yet, as the web's
// workspace/classes-api.ts, engagement-api.ts, risk-api.ts, timetable-api.ts,
// materials-api.ts (setNotifyOnRelease) and api/media.ts (class media).

/** The professor's switches for the emails to the class's students (M7-T01d4); all off by default. */
@Serializable
data class ClassEmail(
    val announcements: Boolean = false,
    val grades: Boolean = false,
    val absence: Boolean = false,
    val activity: Boolean = false,
    @SerialName("join_decisions") val joinDecisions: Boolean = false,
) {
    fun of(category: String): Boolean = when (category) {
        "announcements" -> announcements
        "grades" -> grades
        "absence" -> absence
        "activity" -> activity
        else -> joinDecisions
    }

    fun with(category: String, on: Boolean): ClassEmail = when (category) {
        "announcements" -> copy(announcements = on)
        "grades" -> copy(grades = on)
        "absence" -> copy(absence = on)
        "activity" -> copy(activity = on)
        else -> copy(joinDecisions = on)
    }

    companion object {
        /** The categories in display order (web CLASS_EMAIL_CATEGORIES). */
        val CATEGORIES = listOf("announcements", "grades", "absence", "activity", "join_decisions")
    }
}

/** A class's images after the fallback (class, then course), per slot (MD-T01s). */
@Serializable
data class ClassMediaView(
    @SerialName("logo_url") val logoUrl: String? = null,
    @SerialName("logo_from") val logoFrom: String? = null,
    @SerialName("banner_url") val bannerUrl: String? = null,
    @SerialName("banner_from") val bannerFrom: String? = null,
)

/** The fields of GET /app/classes/{id} that [SchoolClass] does not carry. */
@Serializable
data class ClassExtras(
    val id: String,
    val title: String = "",
    @SerialName("course_title") val courseTitle: String = "",
    @SerialName("archived_at") val archivedAt: String? = null,
    val email: ClassEmail = ClassEmail(),
    @SerialName("absence_limit") val absenceLimit: Int? = null,
    @SerialName("ai_language") val aiLanguage: String = "fr",
    @SerialName("attendance_auto_open") val attendanceAutoOpen: Boolean = false,
    @SerialName("notify_on_release") val notifyOnRelease: Boolean = true,
    @SerialName("logo_url") val logoUrl: String? = null,
    @SerialName("banner_url") val bannerUrl: String? = null,
    val media: ClassMediaView = ClassMediaView(),
)

/** A class's points settings (M11-T01b): the switch, the leaderboard switch and each event's points (0 to 100). */
@Serializable
data class EngagementSettings(
    val enabled: Boolean = false,
    val leaderboard: Boolean = false,
    val rules: Map<String, Int> = emptyMap(),
    @SerialName("updated_at") val updatedAt: String? = null,
)

@Serializable
data class EngagementRead(val engagement: EngagementSettings, val preset: Map<String, Int> = emptyMap())

@Serializable
data class RiskAbsences(val on: Boolean = false, val count: Int = 0, val rate: Int = 0)

@Serializable
data class RiskDeadlines(val on: Boolean = false, val count: Int = 0)

@Serializable
data class RiskGrades(val on: Boolean = false, val drop: Int = 0)

@Serializable
data class RiskSilence(val on: Boolean = false, val days: Int = 0)

/** The four at-risk rules with their thresholds (M11-T03b). */
@Serializable
data class RiskRuleSet(
    val absences: RiskAbsences = RiskAbsences(),
    val deadlines: RiskDeadlines = RiskDeadlines(),
    val grades: RiskGrades = RiskGrades(),
    val silence: RiskSilence = RiskSilence(),
)

@Serializable
data class RiskSettings(val enabled: Boolean = false, val rules: RiskRuleSet = RiskRuleSet(), @SerialName("updated_at") val updatedAt: String? = null)

/** A weekly slot (M7-T06): wall-clock in the org's zone; group null: the whole class; active_to null: open-ended. */
@Serializable
data class TimetableSlot(
    val id: String,
    @SerialName("group_id") val groupId: String? = null,
    val weekday: Int = 1,
    @SerialName("starts_local") val startsLocal: String = "",
    val minutes: Int = 0,
    val room: String = "",
    @SerialName("active_from") val activeFrom: String = "",
    @SerialName("active_to") val activeTo: String? = null,
) {
    /** The end, `HH:MM` (wrapping past midnight), as the web's slotEnd. */
    val end: String
        get() {
            val h = startsLocal.take(2).toIntOrNull() ?: 0
            val m = startsLocal.drop(3).take(2).toIntOrNull() ?: 0
            val e = (h * 60 + m + minutes) % 1440
            return "%02d:%02d".format(java.util.Locale.ROOT, e / 60, e % 60)
        }
}

@Serializable
data class Timetable(val slots: List<TimetableSlot> = emptyList(), val timezone: String = "")

/** A slot save's answer: the planned sessions created and removed. */
@Serializable
data class SlotSaved(val slot: TimetableSlot? = null, val created: Int = 0, val removed: Int = 0)

@Serializable
private data class CsExtrasAnswer(@SerialName("class") val klass: ClassExtras)

@Serializable
private data class CsClassAnswer(@SerialName("class") val klass: SchoolClass)

@Serializable
private data class CsAiBody(@SerialName("ai_language") val aiLanguage: String)

@Serializable
private data class CsAutoOpenBody(@SerialName("attendance_auto_open") val autoOpen: Boolean)

@Serializable
private data class CsNotifyBody(@SerialName("notify_on_release") val notifyOnRelease: Boolean)

/** A partial engagement save: an absent (null) field is kept by the server. */
@Serializable
private data class CsEngagementBody(val enabled: Boolean? = null, val leaderboard: Boolean? = null, val rules: Map<String, Int>? = null)

@Serializable
private data class CsEngagementAnswer(val engagement: EngagementSettings)

@Serializable
private data class CsRiskBody(val enabled: Boolean? = null, val rules: RiskRuleSet? = null)

@Serializable
private data class CsRiskAnswer(val risk: RiskSettings)

@Serializable
private data class CsReuseBody(val title: String, @SerialName("semester_id") val semesterId: String)

@Serializable
private data class CsMediaSignBody(val name: String, val size: Long)

@Serializable
private data class CsMediaSigned(val file: FileView, val upload: Presigned)

@Serializable
private data class CsMediaFileBody(@SerialName("file_id") val fileId: String)

class ClassSettingsApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun base(id: String) = "app/classes/${enc(id)}"

    /** The bucket: no session cookies (the presigned URL is the credential). */
    private val bucket: OkHttpClient by lazy {
        OkHttpClient.Builder().cookieJar(okhttp3.CookieJar.NO_COOKIES).retryOnConnectionFailure(false).build()
    }

    suspend fun klass(id: String): ApiResult<ClassExtras> = http.get(base(id), CsExtrasAnswer.serializer()).map { it.klass }

    /**
     * PUT /app/classes/{id} with the whole settings body; an allocation left
     * null is sent as null (cleared), not omitted (kept).
     */
    suspend fun updateSettings(id: String, body: ClassSettingsBody): ApiResult<SchoolClass> {
        val obj = ApiJson.encodeToJsonElement(ClassSettingsBody.serializer(), body).jsonObject
        val nulls = mapOf(
            "allocated_cours_minutes" to body.allocatedCoursMinutes,
            "allocated_td_minutes" to body.allocatedTdMinutes,
            "allocated_tp_minutes" to body.allocatedTpMinutes,
        ).filterValues { it == null }.mapValues { JsonNull as JsonElement }
        return http.send("PUT", base(id), JsonObject(obj + nulls), JsonObject.serializer(), CsClassAnswer.serializer()).map { it.klass }
    }

    /** One email switch (the others keep their value). */
    suspend fun setEmail(id: String, category: String, on: Boolean): ApiResult<ClassExtras> =
        http.send("PUT", "${base(id)}/email-settings", JsonObject(mapOf(category to JsonPrimitive(on))), JsonObject.serializer(), CsExtrasAnswer.serializer()).map { it.klass }

    /** The absence limit, 1 to 50, or null: off (M7-T07). */
    suspend fun setAbsenceLimit(id: String, limit: Int?): ApiResult<ClassExtras> {
        val body = JsonObject(mapOf("absence_limit" to (limit?.let { JsonPrimitive(it) } ?: JsonNull)))
        return http.send("PUT", "${base(id)}/email-settings", body, JsonObject.serializer(), CsExtrasAnswer.serializer()).map { it.klass }
    }

    suspend fun setAiLanguage(id: String, language: String): ApiResult<ClassExtras> =
        http.send("PUT", "${base(id)}/ai-settings", CsAiBody(language), CsAiBody.serializer(), CsExtrasAnswer.serializer()).map { it.klass }

    suspend fun setAutoOpen(id: String, on: Boolean): ApiResult<ClassExtras> =
        http.send("PUT", "${base(id)}/attendance-settings", CsAutoOpenBody(on), CsAutoOpenBody.serializer(), CsExtrasAnswer.serializer()).map { it.klass }

    /** Whether releasing a section or chapter tells the students (UX6-T01s). */
    suspend fun setNotifyOnRelease(id: String, on: Boolean): ApiResult<Boolean> =
        http.send("PUT", "${base(id)}/materials/settings", CsNotifyBody(on), CsNotifyBody.serializer(), CsNotifyBody.serializer()).map { it.notifyOnRelease }

    suspend fun engagement(id: String): ApiResult<EngagementRead> = http.get("${base(id)}/engagement", EngagementRead.serializer())

    suspend fun saveEngagement(id: String, enabled: Boolean?, leaderboard: Boolean?, rules: Map<String, Int>?): ApiResult<EngagementSettings> =
        http.send("PUT", "${base(id)}/engagement", CsEngagementBody(enabled, leaderboard, rules), CsEngagementBody.serializer(), CsEngagementAnswer.serializer()).map { it.engagement }

    suspend fun riskRules(id: String): ApiResult<RiskSettings> = http.get("${base(id)}/risk-rules", CsRiskAnswer.serializer()).map { it.risk }

    suspend fun saveRiskRules(id: String, enabled: Boolean?, rules: RiskRuleSet?): ApiResult<RiskSettings> =
        http.send("PUT", "${base(id)}/risk-rules", CsRiskBody(enabled, rules), CsRiskBody.serializer(), CsRiskAnswer.serializer()).map { it.risk }

    suspend fun timetable(id: String): ApiResult<Timetable> = http.get("${base(id)}/timetable/slots", Timetable.serializer())

    /** A create takes every field; [input] holds JSON nulls where the server needs them (group_id, active_to). */
    suspend fun createSlot(id: String, input: JsonObject): ApiResult<SlotSaved> =
        http.send("POST", "${base(id)}/timetable/slots", input, JsonObject.serializer(), SlotSaved.serializer())

    /** An update takes only the fields that changed. */
    suspend fun updateSlot(id: String, slotId: String, input: JsonObject): ApiResult<SlotSaved> =
        http.send("PUT", "${base(id)}/timetable/slots/${enc(slotId)}", input, JsonObject.serializer(), SlotSaved.serializer())

    suspend fun deleteSlot(id: String, slotId: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${base(id)}/timetable/slots/${enc(slotId)}", null)

    /** A new class from an archived one (UX12-T03s): the semester is always sent (an absent one keeps the source's). */
    suspend fun reuse(id: String, title: String, semesterId: String): ApiResult<SchoolClass> =
        http.send("POST", "${base(id)}/reuse", CsReuseBody(title, semesterId), CsReuseBody.serializer(), CsClassAnswer.serializer()).map { it.klass }

    /** Signs a slot's upload, sends [bytes] to the bucket, then gives the class the file (web setClassMedia). */
    suspend fun setMedia(id: String, slot: String, name: String, mime: String, bytes: ByteArray): ApiResult<ClassExtras> {
        val signed = http.send("POST", "${base(id)}/media/$slot/upload", CsMediaSignBody(name, bytes.size.toLong()), CsMediaSignBody.serializer(), CsMediaSigned.serializer())
        val s = when (signed) {
            is ApiResult.Ok -> signed.value
            is ApiResult.HttpError -> return signed
            is ApiResult.NetworkError -> return signed
        }
        val type = (s.upload.headers.entries.firstOrNull { it.key.equals("Content-Type", true) }?.value ?: mime).toMediaTypeOrNull()
        val req = Request.Builder().url(s.upload.url).method(s.upload.method, bytes.toRequestBody(type)).apply {
            s.upload.headers.forEach { (k, v) -> if (!k.equals("Content-Length", true) && !k.equals("Host", true)) header(k, v) }
        }.build()
        val code = try {
            withContext(Dispatchers.IO) { bucket.newCall(req).execute().use { it.code } }
        } catch (e: IOException) {
            return ApiResult.NetworkError(e)
        }
        if (code !in 200..299) return ApiResult.HttpError(code, FilesApi.UPLOAD_REFUSED, "the storage refused the upload")
        return http.send("PUT", "${base(id)}/media/$slot", CsMediaFileBody(s.file.id), CsMediaFileBody.serializer(), CsExtrasAnswer.serializer()).map { it.klass }
    }

    suspend fun removeMedia(id: String, slot: String): ApiResult<ClassExtras> =
        http.sendEmpty("DELETE", "${base(id)}/media/$slot", CsExtrasAnswer.serializer()).map { it.klass }

    /** A presigned image's bytes, or null. */
    suspend fun image(url: String): ByteArray? = withContext(Dispatchers.IO) {
        runCatching { bucket.newCall(Request.Builder().url(url).build()).execute().use { if (it.isSuccessful) it.body.bytes() else null } }.getOrNull()
    }

    companion object {
        /** The engagement events in screen order (web ENGAGEMENT_KINDS). */
        val ENGAGEMENT_KINDS = listOf(
            "attendance_present", "attendance_late", "quiz_submitted", "quiz_pass", "lab_on_time",
            "assignment_on_time", "material_done", "participation_plus", "participation_minus",
        )

        /** What enabling offers (web ENGAGEMENT_PRESET). */
        val ENGAGEMENT_PRESET = mapOf(
            "attendance_present" to 2, "attendance_late" to 1, "quiz_submitted" to 3, "quiz_pass" to 2, "lab_on_time" to 3,
            "assignment_on_time" to 3, "material_done" to 1, "participation_plus" to 1, "participation_minus" to 0,
        )

        /** Arabic-Indic (٠–٩) and Eastern Arabic-Indic (۰–۹) digits as Latin ones. */
        fun latinDigits(v: String): String = buildString {
            for (ch in v) append(if (ch in '\u0660'..'\u0669' || ch in '\u06F0'..'\u06F9') ('0' + (ch.code and 0xf)) else ch)
        }

        /** A typed whole number in [min, max], or null (web parsePoints / parseThreshold). */
        fun parseWhole(text: String, min: Int, max: Int): Int? {
            val v = latinDigits(text.trim())
            if (v.isEmpty() || !v.all { it in '0'..'9' } || v.length > 6) return null
            return v.toInt().takeIf { it in min..max }
        }

        /**
         * Typed hours ("30", "1,5", "1.25") as minutes (web parseHours): null
         * for empty (no allocation), [INVALID] when not 0 to 1000 h in whole minutes.
         */
        fun parseHours(text: String): Int? {
            val value = latinDigits(text.trim())
            if (value.isEmpty()) return null
            val m = Regex("""^(\d+)(?:[.,](\d{1,6}))?$""").matchEntire(value) ?: return INVALID
            val whole = m.groupValues[1].toLongOrNull() ?: return INVALID
            val fraction = m.groupValues[2]
            var scale = 1L
            repeat(fraction.length) { scale *= 10 }
            val parts = (if (fraction.isEmpty()) 0L else fraction.toLong()) * 60
            if (parts % scale != 0L) return INVALID
            val minutes = whole * 60 + parts / scale
            return if (minutes <= 60_000) minutes.toInt() else INVALID
        }

        const val INVALID = -1

        /** A stored allocation as the field's text, with the language's decimal mark (web hoursText). */
        fun hoursText(minutes: Int?, comma: Boolean): String {
            if (minutes == null) return ""
            val h = Math.round(minutes / 60.0 * 10_000) / 10_000.0
            val text = if (h == Math.floor(h)) h.toLong().toString() else java.math.BigDecimal(h).setScale(4, java.math.RoundingMode.HALF_UP).stripTrailingZeros().toPlainString()
            return if (comma) text.replace('.', ',') else text
        }
    }
}
