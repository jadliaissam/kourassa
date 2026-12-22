package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// A professor's office hours (backend internal/calendar/office_hours.go, web
// app/calendar-api.ts OfficeHour): one-off or weekly, in a room, shown to the
// classes chosen. Times are wall-clock in the org's zone.

/** An office hour as `/app/office-hours` lists it. */
@Serializable
data class OfficeHour(
    val id: String,
    val room: String = "",
    /** YYYY-MM-DD: a one-off's day, a weekly series' first day (its weekday). */
    val date: String = "",
    /** HH:MM in the org's zone. */
    @SerialName("start_time") val startTime: String = "",
    @SerialName("end_time") val endTime: String = "",
    val weekly: Boolean = false,
    /** A weekly series' last day (YYYY-MM-DD), null: no end. */
    val until: String? = null,
    @SerialName("class_ids") val classIds: List<String> = emptyList(),
    @SerialName("created_at") val createdAt: String? = null,
    @SerialName("updated_at") val updatedAt: String? = null,
)

/** The body of a create or a replace (every field, the classes too). */
@Serializable
data class OfficeHourInput(
    val room: String,
    val date: String,
    @SerialName("start_time") val startTime: String,
    @SerialName("end_time") val endTime: String,
    val weekly: Boolean,
    /** Null (left out): no end; only for a weekly series. */
    val until: String? = null,
    @SerialName("class_ids") val classIds: List<String> = emptyList(),
)

/** What a calendar item of kind `office_hour` adds (`office_hour` in /app/me/calendar and /app/calendar). */
@Serializable
data class OfficeHourInfo(
    val room: String = "",
    val weekly: Boolean = false,
    val classes: List<OfficeHourClass> = emptyList(),
)

@Serializable
data class OfficeHourClass(val id: String, val title: String = "")

@Serializable
private data class OfficeHourList(@SerialName("office_hours") val officeHours: List<OfficeHour> = emptyList())

@Serializable
private data class OfficeHourOne(@SerialName("office_hour") val officeHour: OfficeHour)

class OfficeHoursApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")

    /** The professor's office hours in the active org, by date and start. */
    suspend fun list(): ApiResult<List<OfficeHour>> = http.get("app/office-hours", OfficeHourList.serializer()).map { it.officeHours }

    suspend fun create(input: OfficeHourInput): ApiResult<OfficeHour> =
        http.send("POST", "app/office-hours", input, OfficeHourInput.serializer(), OfficeHourOne.serializer()).map { it.officeHour }

    suspend fun replace(id: String, input: OfficeHourInput): ApiResult<OfficeHour> =
        http.send("PUT", "app/office-hours/${enc(id)}", input, OfficeHourInput.serializer(), OfficeHourOne.serializer()).map { it.officeHour }

    suspend fun delete(id: String): ApiResult<Unit> = http.sendEmpty("DELETE", "app/office-hours/${enc(id)}", null)

    companion object {
        /** The server's bounds (office_hours.go). */
        const val MAX_ROOM = 120
        const val MAX_OFFICE_HOURS = 100
        const val MAX_CLASSES = 100

        private val DAY = Regex("""^\d{4}-\d{2}-\d{2}$""")
        private val CLOCK = Regex("""^([01]\d|2[0-3]):[0-5]\d$""")

        /** A YYYY-MM-DD day between 2000 and 2100, as the server reads it. */
        fun isDay(s: String): Boolean {
            if (!DAY.matches(s)) return false
            val y = s.take(4).toInt()
            if (y < 2000 || y > 2100) return false
            return runCatching {
                java.text.SimpleDateFormat("yyyy-MM-dd", java.util.Locale.ROOT).apply { isLenient = false; timeZone = java.util.TimeZone.getTimeZone("UTC") }.parse(s)
            }.getOrNull() != null
        }

        fun isClock(s: String): Boolean = CLOCK.matches(s)

        /** A room: 1 to 120 characters on one line (trimmed). */
        fun isRoom(s: String): Boolean {
            val r = s.trim()
            return r.isNotEmpty() && r.codePointCount(0, r.length) <= MAX_ROOM && r.none { it.code < 0x20 || it.code == 0x7f }
        }
    }
}
