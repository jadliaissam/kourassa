package online.kourassa.app.notifications

import android.content.res.Resources
import androidx.annotation.DrawableRes
import java.text.DateFormat
import java.text.SimpleDateFormat
import java.util.Locale
import java.util.TimeZone
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.doubleOrNull
import online.kourassa.app.R
import online.kourassa.app.api.Notification
import online.kourassa.app.i18n.Strings

/**
 * A notification's sentence and icon, in the web's words (web/src/app/
 * notification-kinds.ts and NotificationBell's Sentence): the kind picks the
 * message, the payload fills {class}, {item}, {project}, {phd}, {count},
 * {limit} and {date}. Plain (no Compose) so the push service can use it too.
 */
object NotificationText {
    data class Shown(val text: String, @DrawableRes val icon: Int)

    private const val FSI = '\u2068'
    private const val PDI = '\u2069'
    private fun isolate(s: String) = "$FSI$s$PDI"

    private fun Notification.str(key: String): String = (payload[key] as? JsonPrimitive)?.takeIf { it.isString }?.content.orEmpty()

    private fun Notification.num(key: String): Int = (payload[key] as? JsonPrimitive)?.doubleOrNull?.toInt() ?: 0

    private val BADGES = mapOf(
        "first_checkin" to R.string.notifications_kind_badge_first_checkin,
        "steady_5" to R.string.notifications_kind_badge_steady_5,
        "quiz_ace" to R.string.notifications_kind_badge_quiz_ace,
        "on_time_3" to R.string.notifications_kind_badge_on_time_3,
        "reader" to R.string.notifications_kind_badge_reader,
        "participant" to R.string.notifications_kind_badge_participant,
    )

    /** The sentence and icon of [n]; [zone] is the IANA zone dates are shown in (the active org's). */
    fun describe(n: Notification, res: Resources, zone: String? = null): Shown {
        var icon = R.drawable.ic_notifications
        var item = ""
        var plural: Int? = null
        var count = 0
        var date = ""
        val key: Int = when (n.kind) {
            "grades.published" -> { icon = R.drawable.ic_grades; R.string.notifications_kind_gradesPublished }
            "join.requested" -> { icon = R.drawable.ic_person; R.string.notifications_kind_joinRequested }
            "join.approved" -> R.string.notifications_kind_joinApproved
            "join.rejected" -> R.string.notifications_kind_joinRejected
            "quiz.opened" -> { item = n.str("quiz_title"); R.string.notifications_kind_quizOpened }
            "quiz.extension" -> { item = n.str("quiz_title"); R.string.notifications_kind_quizExtension }
            "lab.opened" -> { item = n.str("lab_title"); R.string.notifications_kind_labOpened }
            "lab.extension" -> { item = n.str("lab_title"); R.string.notifications_kind_labExtension }
            "lab.feedback" -> { icon = R.drawable.ic_chat; item = n.str("lab_title"); R.string.notifications_kind_labFeedback }
            "content.released" -> {
                icon = R.drawable.ic_book
                if (n.str("section_title").isEmpty() && n.num("sections") > 1) {
                    count = n.num("sections")
                    R.string.notifications_kind_contentReleasedMany
                } else {
                    item = n.str("section_title")
                    R.string.notifications_kind_contentReleased
                }
            }
            "announcement.published" -> { icon = R.drawable.ic_chat; item = n.str("announcement_title"); R.string.notifications_kind_announcementPublished }
            "assignment.extension" -> { item = n.str("assignment_title"); R.string.notifications_kind_assignmentExtension }
            "absence.warning", "absence.limit", "absence.limit_reached" -> {
                icon = R.drawable.ic_calendar
                count = n.num("count")
                plural = when (n.kind) {
                    "absence.warning" -> R.plurals.notifications_kind_absenceWarning
                    "absence.limit" -> R.plurals.notifications_kind_absenceLimit
                    else -> R.plurals.notifications_kind_absenceLimitReached
                }
                0
            }
            "attendance.session_cancelled" -> { icon = R.drawable.ic_calendar; date = formatDate(n.str("starts_at"), zone); R.string.notifications_kind_sessionCancelled }
            "badge.earned" -> BADGES[n.str("badge")] ?: R.string.notifications_kind_badgeEarned
            "student.reminder" -> R.string.notifications_kind_studentReminder
            "project.milestone_created" -> { item = n.str("milestone_title"); R.string.notifications_kind_projectMilestoneCreated }
            "project.milestone_due" -> { item = n.str("milestone_title"); R.string.notifications_kind_projectMilestoneDue }
            "project.meeting_scheduled" -> { icon = R.drawable.ic_calendar; item = n.str("meeting_title"); R.string.notifications_kind_projectMeetingScheduled }
            "project.meeting_updated" -> { icon = R.drawable.ic_calendar; item = n.str("meeting_title"); R.string.notifications_kind_projectMeetingUpdated }
            "project.report_submitted" -> { item = n.num("rev").takeIf { it > 0 }?.let { "v$it" }.orEmpty(); R.string.notifications_kind_projectReportSubmitted }
            "project.report_feedback" -> { icon = R.drawable.ic_chat; item = n.num("rev").takeIf { it > 0 }?.let { "v$it" }.orEmpty(); R.string.notifications_kind_projectReportFeedback }
            "phd.comment" -> { icon = R.drawable.ic_chat; item = n.str("phd_title"); R.string.notifications_kind_phdComment }
            "phd.stage" -> { item = n.str("stage_title"); if (n.str("event") == "completed") R.string.notifications_kind_phdStageCompleted else R.string.notifications_kind_phdStageCreated }
            "phd.report" -> {
                item = n.str("year_label")
                when (n.str("event")) {
                    "reviewed" -> R.string.notifications_kind_phdReportReviewed
                    "updated" -> R.string.notifications_kind_phdReportUpdated
                    else -> R.string.notifications_kind_phdReportSubmitted
                }
            }
            "phd.deliverable" -> {
                item = n.str("deliverable_title")
                if (n.str("event") == "status_changed") R.string.notifications_kind_phdDeliverableStatus else R.string.notifications_kind_phdDeliverableCreated
            }
            "chat.reported" -> R.string.notifications_kind_chatReported
            "presentation.assigned" -> { item = n.str("presentation_title"); R.string.notifications_kind_presentationAssigned }
            "presentation.unassigned" -> { item = n.str("presentation_title"); R.string.notifications_kind_presentationUnassigned }
            "presentation.marks_published" -> { icon = R.drawable.ic_grades; item = n.str("presentation_title"); R.string.notifications_kind_presentationMarksPublished }
            "presentation.status_changed" -> { item = n.str("presentation_title"); R.string.notifications_kind_presentationStatusChanged }
            "survey.opened" -> { item = n.str("survey_title"); R.string.notifications_kind_surveyOpened }
            "survey.reminder" -> { item = n.str("survey_title"); R.string.notifications_kind_surveyReminder }
            "survey.closed" -> { item = n.str("survey_title"); if (n.str("scope") == "global") R.string.notifications_kind_surveyClosedGlobal else R.string.notifications_kind_surveyClosed }
            else -> { icon = R.drawable.ic_inbox; if (n.str("class_title").isNotEmpty()) R.string.notifications_kind_otherClass else R.string.notifications_kind_other }
        }
        val template = plural?.let { res.getQuantityString(it, count) } ?: res.getString(key)
        val text = Strings.fill(
            template,
            "class" to isolate(n.str("class_title")),
            "project" to isolate(n.str("project_title")),
            "phd" to isolate(n.str("phd_title")),
            "item" to isolate(item),
            "student" to res.getString(R.string.notifications_someStudent),
            "count" to count,
            "limit" to n.num("limit"),
            "date" to if (date.isEmpty()) "" else isolate(date),
        )
        return Shown(text, icon)
    }

    /** An RFC 3339 instant as a short date and time in [zone] (the device's when unknown); "" when unreadable. */
    fun formatDate(rfc3339: String, zone: String?): String {
        if (rfc3339.isEmpty()) return ""
        val tz = zone?.let { TimeZone.getTimeZone(it) } ?: TimeZone.getDefault()
        val normalized = rfc3339.replace(Regex("""\.\d+"""), "")
        val date = runCatching { SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ssXXX", Locale.US).parse(normalized) }.getOrNull() ?: return ""
        val out = DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT, Locale.getDefault())
        out.timeZone = tz
        return out.format(date)
    }
}
