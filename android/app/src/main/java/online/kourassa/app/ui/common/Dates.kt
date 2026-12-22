package online.kourassa.app.ui.common

import java.text.DateFormat
import java.text.SimpleDateFormat
import java.util.Calendar
import java.util.Date
import java.util.Locale
import java.util.TimeZone

/** Dates as the web shows them: in the class's or org's zone, never the phone's (ROADMAP 2.9 rule 13). */
object Dates {
    fun parse(rfc3339: String?): Date? {
        if (rfc3339.isNullOrEmpty()) return null
        val s = rfc3339.replace(Regex("""\.\d+"""), "")
        return runCatching { SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ssXXX", Locale.US).parse(s) }.getOrNull()
    }

    private fun tz(zone: String?) = zone?.let { TimeZone.getTimeZone(it) } ?: TimeZone.getDefault()

    /** "lundi 22 décembre" in [zone]. */
    fun day(d: Date, zone: String?): String =
        SimpleDateFormat("EEEE d MMMM", Locale.getDefault()).apply { timeZone = tz(zone) }.format(d).replaceFirstChar { it.titlecase(Locale.getDefault()) }

    /** "mer. 23 déc." in [zone] (the redesign's short dates). */
    fun shortDay(d: Date, zone: String?): String =
        SimpleDateFormat("EEE d MMM", Locale.getDefault()).apply { timeZone = tz(zone) }.format(d).replaceFirstChar { it.titlecase(Locale.getDefault()) }

    /** "Mer. 10:30" in [zone]: the weekday and the time. */
    fun weekdayTime(d: Date, zone: String?): String =
        SimpleDateFormat("EEE", Locale.getDefault()).apply { timeZone = tz(zone) }.format(d).replaceFirstChar { it.titlecase(Locale.getDefault()) } + " " + time(d, zone)

    /** "08:30" (the locale's short time) in [zone]. */
    fun time(d: Date, zone: String?): String = DateFormat.getTimeInstance(DateFormat.SHORT, Locale.getDefault()).apply { timeZone = tz(zone) }.format(d)

    /** "22 déc. 2026 08:30" in [zone]. */
    fun dateTime(d: Date, zone: String?): String =
        DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT, Locale.getDefault()).apply { timeZone = tz(zone) }.format(d)

    /** The calendar day of [d] in [zone], as yyyymmdd (for grouping). */
    fun dayKey(d: Date, zone: String?): Int {
        val c = Calendar.getInstance(tz(zone)).apply { time = d }
        return c.get(Calendar.YEAR) * 10000 + (c.get(Calendar.MONTH) + 1) * 100 + c.get(Calendar.DAY_OF_MONTH)
    }

    /** Midnight today in [zone]. */
    fun startOfToday(zone: String?): Date = Calendar.getInstance(tz(zone)).apply {
        set(Calendar.HOUR_OF_DAY, 0); set(Calendar.MINUTE, 0); set(Calendar.SECOND, 0); set(Calendar.MILLISECOND, 0)
    }.time

    fun plusDays(d: Date, days: Int): Date = Date(d.time + days * 86_400_000L)
}
