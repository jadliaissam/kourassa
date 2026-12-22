package online.kourassa.app.ui.prof

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.ClassDataApi
import online.kourassa.app.api.DetailsRecord
import online.kourassa.app.api.MarkInput
import online.kourassa.app.api.MemberAttempt
import online.kourassa.app.api.MemberDetails
import online.kourassa.app.api.MemberGradeCell
import online.kourassa.app.api.MemberGrades
import online.kourassa.app.api.MemberPoints
import online.kourassa.app.api.MemberRisk
import online.kourassa.app.api.RiskFlag
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.api.StudentProfile
import online.kourassa.app.grade.Grader
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Avatar
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.DangerButton
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.ErrorState
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionHeader
import online.kourassa.app.ui.kit.Skeleton
import online.kourassa.app.ui.kit.StatTile
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.student.statusLabel
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private val PAGE_COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()
private const val RECORDS_SHOWN = 8
private const val NOTE_MAX = 2000

private val POINT_KINDS = mapOf(
    "attendance_present" to R.string.engagement_kind_attendance_present,
    "attendance_late" to R.string.engagement_kind_attendance_late,
    "quiz_submitted" to R.string.engagement_kind_quiz_submitted,
    "quiz_pass" to R.string.engagement_kind_quiz_pass,
    "lab_on_time" to R.string.engagement_kind_lab_on_time,
    "assignment_on_time" to R.string.engagement_kind_assignment_on_time,
    "material_done" to R.string.engagement_kind_material_done,
    "participation_plus" to R.string.engagement_kind_participation_plus,
    "participation_minus" to R.string.engagement_kind_participation_minus,
)

private val BADGE_NAMES = mapOf(
    "first_checkin" to R.string.badge_name_first_checkin,
    "steady_5" to R.string.badge_name_steady_5,
    "quiz_ace" to R.string.badge_name_quiz_ace,
    "on_time_3" to R.string.badge_name_on_time_3,
    "reader" to R.string.badge_name_reader,
    "participant" to R.string.badge_name_participant,
)

private val MARK_TAGS = mapOf(
    "answer" to R.string.participation_tag_answer,
    "question" to R.string.participation_tag_question,
    "help" to R.string.participation_tag_help,
    "board" to R.string.participation_tag_board,
    "chatter" to R.string.participation_tag_chatter,
    "phone" to R.string.participation_tag_phone,
    "unprepared" to R.string.participation_tag_unprepared,
    "disruption" to R.string.participation_tag_disruption,
)

private fun riskRuleLabel(rule: String) = when (rule) {
    "absences" -> R.string.risk_rule_absences
    "deadlines" -> R.string.risk_rule_deadlines
    "grades" -> R.string.risk_rule_grades
    else -> R.string.risk_rule_silence
}

private fun memberStatusLabel(status: String) = when (status) {
    "pending" -> R.string.details_status_pending
    "removed" -> R.string.details_status_removed
    "rejected" -> R.string.details_status_rejected
    else -> R.string.details_status_active
}

private fun attemptStateLabel(state: String) = when (state) {
    "in_progress" -> R.string.details_attemptState_in_progress
    "grading" -> R.string.details_attemptState_grading
    "scored" -> R.string.details_attemptState_scored
    else -> R.string.details_attemptState_submitted
}

private fun attemptStateTone(state: String) = when (state) {
    "in_progress", "grading" -> Tone.Warning
    "scored" -> Tone.Success
    else -> Tone.Neutral
}

private fun recordTone(status: String) = when (status) {
    "present" -> Tone.Success
    "late" -> Tone.Warning
    "absent" -> Tone.Danger
    else -> Tone.Accent
}

/** A number in the app's language with at most [digits] decimals. */
private fun numText(v: Double, digits: Int): String =
    java.text.NumberFormat.getNumberInstance(java.util.Locale.getDefault()).apply { maximumFractionDigits = digits }.format(v)

/** A value already in % ("87,5 %"), or a dash (web formatPercent). */
private fun percentText(v: Double?, digits: Int): String = if (v == null) "–" else numText(v, digits) + " %"

/** "il y a 3 heures" / "dans 2 jours" in the app's language (web fmt.relative). */
internal fun relativeTime(iso: String?): String {
    val d = Dates.parse(iso) ?: return ""
    return relativeTo(d.time)
}

private fun relativeTo(at: Long): String {
    val f = android.icu.text.RelativeDateTimeFormatter.getInstance(java.util.Locale.getDefault())
    val diff = at - System.currentTimeMillis()
    val dir = if (diff < 0) android.icu.text.RelativeDateTimeFormatter.Direction.LAST else android.icu.text.RelativeDateTimeFormatter.Direction.NEXT
    val mins = kotlin.math.abs(diff) / 60_000.0
    return when {
        mins < 1 -> f.format(android.icu.text.RelativeDateTimeFormatter.Direction.PLAIN, android.icu.text.RelativeDateTimeFormatter.AbsoluteUnit.NOW)
        mins < 60 -> f.format(kotlin.math.floor(mins), dir, android.icu.text.RelativeDateTimeFormatter.RelativeUnit.MINUTES)
        mins < 60 * 24 -> f.format(kotlin.math.floor(mins / 60), dir, android.icu.text.RelativeDateTimeFormatter.RelativeUnit.HOURS)
        else -> f.format(kotlin.math.floor(mins / (60 * 24)), dir, android.icu.text.RelativeDateTimeFormatter.RelativeUnit.DAYS)
    }
}

/**
 * The professor's page for one student of a class (web StudentDetailsPage.tsx
 * and StudentProfileParts.tsx): identity, KPIs and alert, attendance strip
 * and records, grades and quiz attempts, course progress, discussion,
 * participation, points and badges, at-risk flags, the private note and the
 * latest activity; remind, write, mute and remove. [order] (the list's ids)
 * adds previous / next.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ProfStudentScreen(graph: AppGraph, klass: SchoolClass, memberId: String, onBack: () -> Unit, order: List<String> = emptyList()) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val api = remember(graph) { ClassDataApi(graph.http) }
    val zone = graph.session.account?.activeOrgTimezone
    val impersonating = graph.session.account?.impersonating == true
    val writable = !klass.archived && !impersonating
    var current by rememberSaveable(memberId) { mutableStateOf(memberId) }
    val id = current
    var tick by remember(id) { mutableStateOf(0) }
    val details = rememberLoaded(klass.id, id, refresh = tick) { api.details(klass.id, id) }
    val profile = rememberLoaded(klass.id, id, refresh = tick) { api.profile(klass.id, id) }
    val grades = rememberLoaded(klass.id, id) { api.grades(klass.id, id) }
    val progress = rememberLoaded(klass.id, id) { api.progress(klass.id, id) }
    val marks = rememberLoaded(klass.id, id, refresh = tick) { api.marks(klass.id, id) }
    val chat = rememberLoaded(klass.id) { graph.chatApi.classChat(klass.id) }
    val risk = rememberLoaded(klass.id, id, refresh = tick) { graph.profApi.risk(klass.id) }
    val engagement = rememberLoaded(klass.id) { api.engagement(klass.id) }
    val points = rememberLoaded(klass.id, id, refresh = tick) { api.points(klass.id) }
    var failure by remember(id) { mutableStateOf<Pair<ApiResult<*>, Map<String, Int>>?>(null) }
    var tooSoon by remember(id) { mutableStateOf<Long?>(null) }
    var notice by remember(id) { mutableStateOf<String?>(null) }
    var dm by rememberSaveable(id) { mutableStateOf<String?>(null) }
    var confirm by remember(id) { mutableStateOf<String?>(null) }
    var snoozing by remember(id) { mutableStateOf<String?>(null) }
    var removingBadge by remember(id) { mutableStateOf<String?>(null) }
    var showAll by remember(id) { mutableStateOf(false) }
    val reload = { tick++ }
    val d = details.value
    dm?.let { channel ->
        BackHandler { dm = null }
        DmScreen(graph, channel, d?.member?.name.orEmpty(), onBack = { dm = null })
        return
    }
    fun fail(r: ApiResult<*>, map: Map<String, Int> = emptyMap()) {
        failure = r to map
        tooSoon = null
    }
    val doneTexts = mapOf(
        "remind" to tr(R.string.profile_remind_sent, "name" to d?.member?.name.orEmpty()),
        "muted" to tr(R.string.chat_mute_done, "name" to d?.member?.name.orEmpty()),
        "unmuted" to tr(R.string.chat_mute_undone, "name" to d?.member?.name.orEmpty()),
        "badge" to stringResource(R.string.badges_removed),
        "note" to stringResource(R.string.details_noteSaved),
        "snooze" to tr(R.string.risk_snooze_done, "days" to 14),
    )
    Column(Modifier.fillMaxSize().testTag("prof-student")) {
        BackHeader(d?.member?.name ?: stringResource(R.string.details_back), d?.member?.email, onBack) {
            val at = order.indexOf(id)
            if (order.size > 1 && at >= 0) {
                Text(tr(R.string.profile_position, "position" to at + 1, "total" to order.size), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                if (at > 0) online.kourassa.app.ui.kit.CircleIconButton(R.drawable.ic_arrow_back, stringResource(R.string.profile_prev), { current = order[at - 1] }, mirror = true)
                if (at < order.size - 1) online.kourassa.app.ui.kit.CircleIconButton(R.drawable.ic_chevron_right, stringResource(R.string.profile_next), { current = order[at + 1] }, mirror = true)
            }
        }
        when {
            d == null && details.failure != null -> {
                val f = details.failure
                if (f is ApiResult.HttpError && f.status == 404) EmptyState(stringResource(R.string.details_missing), icon = R.drawable.ic_person)
                else ErrorState(ErrorText.text(f) ?: "", onRetry = details.reload)
            }
            d == null -> Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) { repeat(4) { Skeleton(Modifier.fillMaxWidth(), height = 56.dp) } }
            else -> {
                val m = d.member
                val active = m.status == "active"
                val pf = profile.value?.takeIf { profile.failure == null || (profile.failure as? ApiResult.HttpError)?.status != 404 }
                val profileFailed = profile.failure != null && (profile.failure as? ApiResult.HttpError)?.status != 404
                val ch = chat.value
                val canMute = writable && ch?.readOnly == ""
                LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    item(key = "msg") {
                        Column(PAGE_COLUMN, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            tooSoon?.let { Banner(tr(R.string.profile_remind_tooSoon, "when" to relativeTo(it)), Tone.Danger, onDismiss = { tooSoon = null }) }
                            failure?.let { (r, map) -> ErrorText.text(r, map)?.let { Banner(it, Tone.Danger, onDismiss = { failure = null }) } }
                            notice?.let { n -> doneTexts[n]?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) } }
                        }
                    }
                    item(key = "header") {
                        HeaderCard(d, pf, PAGE_COLUMN) {
                            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                if (active && ch != null && ch.dmEnabled && ch.readOnly == "" && !impersonating) {
                                    SecondaryButton(stringResource(R.string.chat_dm_write), icon = R.drawable.ic_chat, onClick = {
                                        scope.launch {
                                            when (val r = graph.profApi.openDm(klass.id, m.memberId)) {
                                                is ApiResult.Ok -> dm = r.value.id
                                                else -> fail(r)
                                            }
                                        }
                                    })
                                }
                                if (pf != null && active) {
                                    PrimaryButton(stringResource(R.string.profile_remind), icon = R.drawable.ic_notifications, enabled = writable && pf.reminder.canSend, onClick = {
                                        scope.launch {
                                            when (val r = api.remind(klass.id, m.memberId)) {
                                                is ApiResult.Ok -> { notice = "remind"; failure = null; tooSoon = null }
                                                is ApiResult.HttpError -> if (r.code == "reminder_too_soon") {
                                                    val next = r.retryAfterSeconds?.let { System.currentTimeMillis() + it * 1000 }
                                                        ?: Dates.parse(pf.reminder.nextAt)?.time ?: (System.currentTimeMillis() + 86_400_000L)
                                                    failure = null
                                                    tooSoon = next
                                                } else fail(r, ClassDataApi.REMIND_ERRORS)
                                                else -> fail(r)
                                            }
                                            reload()
                                        }
                                    })
                                }
                            }
                            if (pf != null && active) ReminderHint(pf, if (impersonating) "impersonation" else if (klass.archived || (ch != null && ch.readOnly != "")) "readOnly" else null)
                        }
                    }
                    if (!active) item(key = "inactive") { Text(stringResource(R.string.profile_notActive), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted, modifier = PAGE_COLUMN) }
                    if (profileFailed) item(key = "profile-error") {
                        Column(PAGE_COLUMN, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Banner(stringResource(R.string.profile_loadError), Tone.Danger)
                            SecondaryButton(stringResource(R.string.profile_retry), onClick = profile.reload)
                        }
                    }
                    if (pf != null) {
                        item(key = "alert") { AlertCard(pf, PAGE_COLUMN) }
                        item(key = "kpis") { Kpis(pf, d.participation.net, d.participation.plus, d.participation.minus, PAGE_COLUMN) }
                    }
                    item(key = "attendance") {
                        AttendanceCard(d, pf, zone, showAll, { showAll = !showAll }, PAGE_COLUMN)
                    }
                    item(key = "grades") { GradesCard(grades.value, grades.failure, pf, zone, PAGE_COLUMN) }
                    if (pf != null) item(key = "course") { CourseCard(pf, PAGE_COLUMN) }
                    item(key = "materials") {
                        KCard(PAGE_COLUMN) {
                            val p = progress.value
                            SectionHeader(stringResource(R.string.details_progress))
                            if (p != null && p.released > 0) Text(tr(R.string.details_progressCount, "done" to p.done, "total" to p.released), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                            when {
                                p == null && progress.failure != null -> Text(ErrorText.text(progress.failure) ?: "", color = c.dangerFg, style = MaterialTheme.typography.bodySmall)
                                p == null -> Skeleton(Modifier.fillMaxWidth(), height = 40.dp)
                                p.items.isEmpty() -> Text(stringResource(R.string.details_progressEmpty), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
                                else -> {
                                    for (item in p.items) {
                                        LineRow(item.title, item.sectionTitle) {
                                            val done = Dates.parse(item.doneAt)
                                            StatusChip(if (done != null) tr(R.string.details_progressDone, "date" to Dates.shortDay(done, zone)) else stringResource(R.string.details_progressTodo), if (done != null) Tone.Success else Tone.Neutral)
                                        }
                                    }
                                }
                            }
                        }
                    }
                    item(key = "identity") { IdentityCard(d, pf, zone, PAGE_COLUMN) }
                    if (pf != null) item(key = "discussion") {
                        KCard(PAGE_COLUMN) {
                            val x = pf.discussion
                            SectionHeader(stringResource(R.string.profile_discussion_title))
                            Text(trp(R.plurals.profile_discussion_messages, x.messages) + " · " + trp(R.plurals.profile_discussion_reports, x.reports), style = MaterialTheme.typography.bodyMedium, color = c.fg)
                            val last = if (x.lastMessageAt != null) tr(R.string.profile_discussion_last, "when" to relativeTime(x.lastMessageAt)) else stringResource(R.string.profile_discussion_none)
                            val sem = if (x.semester.isNotEmpty()) " · " + tr(R.string.profile_discussion_semester, "semester" to x.semester) else ""
                            Text(last + sem, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        }
                    }
                    item(key = "participation") {
                        KCard(PAGE_COLUMN) {
                            val p = d.participation
                            SectionHeader(stringResource(R.string.details_participation))
                            Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Text(if (p.net > 0) "+${p.net}" else if (p.net < 0) "−${-p.net}" else "0", style = MaterialTheme.typography.headlineSmall, color = c.fg)
                                Text(tr(R.string.details_split, "plus" to p.plus, "minus" to p.minus), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                            }
                            if (active && writable) {
                                Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    for (v in listOf(1, -1)) {
                                        SecondaryButton(stringResource(if (v > 0) R.string.students_pointsDialog_plus else R.string.students_pointsDialog_minus), onClick = {
                                            scope.launch {
                                                val r = graph.profApi.addMark(klass.id, MarkInput(m.memberId, v))
                                                if (r is ApiResult.Ok) failure = null else fail(r)
                                                reload()
                                            }
                                        })
                                    }
                                }
                            }
                            for (mk in marks.value.orEmpty().take(5)) {
                                Row(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                                    Text(if (mk.value == 1) "+1" else "−1", style = MaterialTheme.typography.titleSmall, color = if (mk.value == 1) c.successFg else c.dangerFg)
                                    val tag = mk.tag?.let { t -> MARK_TAGS[t]?.let { stringResource(it) } }.orEmpty()
                                    Text(listOf(tag, mk.note.orEmpty()).filter(String::isNotEmpty).joinToString(" · "), Modifier.weight(1f), style = MaterialTheme.typography.bodySmall, color = c.fg)
                                    Text(Dates.parse(mk.createdAt)?.let { Dates.dateTime(it, zone) }.orEmpty(), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                                }
                            }
                        }
                    }
                    val eng = engagement.value
                    val mine = points.value?.firstOrNull { it.memberId == m.memberId }
                    if (active && eng?.enabled == true && mine != null) {
                        item(key = "points") { PointsCard(mine, PAGE_COLUMN) }
                        item(key = "badges") { BadgesCard(mine, eng.leaderboard, writable, zone, PAGE_COLUMN) { removingBadge = it } }
                    }
                    val rk = risk.value
                    if (active && rk?.enabled == true) {
                        item(key = "risk") {
                            RiskCard(rk.members.firstOrNull { it.memberId == m.memberId }, writable, zone, PAGE_COLUMN, onSnooze = { snoozing = it }, onLift = { rule ->
                                scope.launch {
                                    val r = api.liftSnooze(klass.id, m.memberId, rule)
                                    if (r is ApiResult.Ok) failure = null else fail(r, ClassDataApi.RISK_ERRORS)
                                    reload()
                                }
                            })
                        }
                    }
                    item(key = "note-${d.note?.updatedAt ?: "none"}") {
                        NoteCard(d, PAGE_COLUMN) { body ->
                            scope.launch {
                                when (val r = api.saveNote(klass.id, m.memberId, body)) {
                                    is ApiResult.Ok -> { notice = "note"; failure = null; reload() }
                                    else -> fail(r)
                                }
                            }
                        }
                    }
                    if (pf != null) item(key = "activity") { ActivityCard(pf, zone, PAGE_COLUMN) }
                    if (pf != null && active) item(key = "zone") {
                        KCard(PAGE_COLUMN) {
                            SectionHeader(stringResource(R.string.profile_sensitive_title))
                            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                SecondaryButton(stringResource(if (pf.member.muted) R.string.students_menu_unmute else R.string.students_mute), enabled = canMute, onClick = {
                                    if (pf.member.muted) {
                                        scope.launch {
                                            when (val r = api.mute(klass.id, listOf(m.memberId), false)) {
                                                is ApiResult.Ok -> { notice = "unmuted"; failure = null; reload() }
                                                else -> fail(r, ClassDataApi.MEMBER_ERRORS)
                                            }
                                        }
                                    } else confirm = "mute"
                                })
                                DangerButton(stringResource(R.string.students_menu_remove), enabled = writable, onClick = { confirm = "remove" })
                            }
                            if (!canMute && writable) Text(stringResource(R.string.profile_sensitive_muteOff), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 6.dp))
                            Text(stringResource(R.string.profile_sensitive_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 6.dp))
                        }
                    }
                }
            }
        }
    }
    val name = d?.member?.name.orEmpty()
    when (confirm) {
        "mute" -> AlertDialog(
            onDismissRequest = { confirm = null },
            title = { Text(trp(R.plurals.students_confirm_muteTitle, 1)) },
            text = { Text(trp(R.plurals.students_confirm_muteBody, 1)) },
            confirmButton = {
                PrimaryButton(stringResource(R.string.students_mute), onClick = {
                    confirm = null
                    scope.launch {
                        when (val r = api.mute(klass.id, listOf(id), true)) {
                            is ApiResult.Ok -> { notice = "muted"; failure = null; reload() }
                            else -> fail(r, ClassDataApi.MEMBER_ERRORS)
                        }
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { confirm = null }) },
            containerColor = c.surface,
        )
        "remove" -> AlertDialog(
            onDismissRequest = { confirm = null },
            title = { Text(tr(R.string.students_removeTitle, "name" to name)) },
            text = { Text(stringResource(R.string.students_removeBody)) },
            confirmButton = {
                DangerButton(stringResource(R.string.students_remove), onClick = {
                    confirm = null
                    scope.launch {
                        when (val r = api.remove(klass.id, listOf(id))) {
                            is ApiResult.Ok -> onBack()
                            else -> fail(r, ClassDataApi.MEMBER_ERRORS)
                        }
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { confirm = null }) },
            containerColor = c.surface,
        )
    }
    removingBadge?.let { b ->
        AlertDialog(
            onDismissRequest = { removingBadge = null },
            title = { Text(tr(R.string.badges_removeTitle, "name" to (BADGE_NAMES[b]?.let { stringResource(it) } ?: b))) },
            text = { Text(stringResource(R.string.badges_removeBody)) },
            confirmButton = {
                DangerButton(stringResource(R.string.badges_remove), onClick = {
                    removingBadge = null
                    scope.launch {
                        when (val r = api.removeBadge(klass.id, id, b)) {
                            is ApiResult.Ok -> { notice = "badge"; failure = null; reload() }
                            else -> { fail(r, ClassDataApi.BADGE_ERRORS); reload() }
                        }
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { removingBadge = null }) },
            containerColor = c.surface,
        )
    }
    snoozing?.let { rule ->
        var note by remember(rule) { mutableStateOf("") }
        val ruleName = stringResource(riskRuleLabel(rule))
        AlertDialog(
            onDismissRequest = { snoozing = null },
            title = { Text(tr(R.string.risk_snooze_title, "rule" to ruleName, "name" to name)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(tr(R.string.risk_snooze_body, "days" to 14), color = c.fgMuted)
                    KTextField(note, { note = it.take(500) }, stringResource(R.string.risk_snooze_note), hint = tr(R.string.risk_snooze_noteHint, "max" to 500), singleLine = false, minLines = 2)
                }
            },
            confirmButton = {
                PrimaryButton(stringResource(R.string.risk_snooze_confirm), onClick = {
                    snoozing = null
                    scope.launch {
                        when (val r = api.snooze(klass.id, id, rule, note)) {
                            is ApiResult.Ok -> { notice = "snooze"; failure = null; reload() }
                            else -> fail(r, ClassDataApi.RISK_ERRORS)
                        }
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { snoozing = null }) },
            containerColor = c.surface,
        )
    }
}

/** A label, an optional line under it, and something at the end (a list row inside a card). */
@Composable
private fun LineRow(title: String, sub: String?, end: @Composable () -> Unit) {
    val c = KTheme.colors
    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.bodyMedium, color = c.fg)
            if (!sub.isNullOrEmpty()) Text(sub, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        }
        end()
    }
}

/** The header card (web ProfileHeader): avatar, name and status chips, identity line, groups, then the actions. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun HeaderCard(d: MemberDetails, pf: StudentProfile?, modifier: Modifier, actions: @Composable ColumnScope.() -> Unit) {
    val c = KTheme.colors
    val m = d.member
    val groups = pf?.member?.groups ?: m.groups
    val matched = if (pf != null) pf.member.matched else m.rosterMatched
    val muted = pf?.member?.muted ?: (m.chatMutedAt != null)
    KCard(modifier) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Avatar(m.name, size = 56.dp)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    StatusChip(stringResource(memberStatusLabel(m.status)), if (m.status == "active") Tone.Success else Tone.Warning)
                    if (matched == false) StatusChip(stringResource(R.string.details_rosterNone), Tone.Brand)
                    if (muted) StatusChip(stringResource(R.string.students_chatMuted), Tone.Warning)
                }
                (m.altName ?: pf?.member?.altName)?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
                Text(listOfNotNull(m.email, m.institutionalId).joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
        }
        if (groups.isNotEmpty()) {
            FlowRow(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                for (g in groups) StatusChip(if (g.kind == "cours") g.name else "${stringResource(kindLabel(g.kind))} ${g.name}", if (g.kind == "cours") Tone.Accent else Tone.Brand)
            }
        }
        Column(Modifier.padding(top = 10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) { actions() }
    }
}

/** The reminder's state under the actions (web ReminderHint): the real cause when it cannot go, else the last and next times. */
@Composable
private fun ReminderHint(pf: StudentProfile, cause: String?) {
    val r = pf.reminder
    val text = when {
        !pf.member.accountActive -> stringResource(R.string.profile_remind_disabled)
        cause == "impersonation" -> stringResource(R.string.profile_remind_impersonating)
        cause == "readOnly" -> stringResource(R.string.profile_remind_readOnly)
        !r.canSend && r.nextAt != null -> tr(R.string.profile_remind_next, "when" to relativeTime(r.nextAt))
        !r.canSend -> stringResource(R.string.profile_remind_unavailable)
        r.lastSentAt != null -> tr(R.string.profile_remind_last, "when" to relativeTime(r.lastSentAt))
        else -> null
    } ?: return
    Text(text, style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fgMuted)
}

/** The alert (web AlertBanner), written from the alert's fields; nothing when no flag fires. */
@Composable
private fun AlertCard(pf: StudentProfile, modifier: Modifier) {
    val a = pf.alert
    if (a.flags.isEmpty()) return
    val run = a.consecutiveAbsences
    val absences = a.flags.any { it.rule == "absences" } && run.count > 0
    val parts = mutableListOf<String>()
    if (absences && run.since != null) Dates.parse(run.since)?.let { parts += tr(R.string.profile_alert_since, "date" to Dates.shortDay(it, null)) }
    val rate = a.rate
    if (rate != null && a.rateThreshold > 0 && rate < a.rateThreshold) parts += tr(R.string.profile_alert_rate, "rate" to percentText(rate, 1), "threshold" to percentText(a.rateThreshold, 0))
    if (a.average != null && a.average < a.passMark) parts += tr(R.string.profile_alert_average, "average" to numText(a.average, 1), "max" to numText(20.0, 0))
    val title = if (absences) trp(R.plurals.profile_alert_absences, run.count) else trp(R.plurals.profile_alert_flags, a.flags.size)
    val rules = a.flags.map { stringResource(riskRuleLabel(it.rule)) }.joinToString(" · ")
    Banner(listOf(title, parts.joinToString(" · "), rules).filter(String::isNotEmpty).joinToString(" — "), Tone.Danger, modifier)
}

/** Attendance, provisional average, course progress and participation (web ProfileKpis). */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Kpis(pf: StudentProfile, net: Int, plus: Int, minus: Int, modifier: Modifier) {
    val c = KTheme.colors
    val at = pf.attendance
    val g = pf.grades
    val pr = pf.progress
    val attNote = when {
        at.rate == null -> stringResource(R.string.profile_kpi_attendanceNone)
        at.late == 0 -> tr(R.string.profile_kpi_attendanceNoteShort, "attended" to at.attended, "sessions" to at.sessions)
        else -> trp(R.plurals.profile_kpi_attendanceNote, at.late, "attended" to at.attended, "sessions" to at.sessions, "late" to at.late)
    }
    val categories = g.categories.filter { it.average != null }.joinToString(" · ") { "${it.name} ${numText(it.average!!, 1)}" }
    val avgNote = if (g.finalRounded == null) stringResource(R.string.profile_kpi_averageNone) else categories
    val prNote = stringResource(if (pr.percent == null) R.string.profile_kpi_progressNone else R.string.profile_kpi_progressNote)
    val low = at.rate != null && pf.alert.rateThreshold > 0 && at.rate < pf.alert.rateThreshold
    val tiles = listOf(
        Triple(stringResource(R.string.profile_kpi_attendance), percentText(at.rate, 1), attNote) to (if (low) Tone.Danger else null),
        Triple(stringResource(R.string.profile_kpi_average), g.finalRounded?.let { "${Grader.num(it)} / 20" } ?: "–", avgNote) to (if (g.passed == false) Tone.Danger else null),
        Triple(stringResource(R.string.profile_kpi_progress), percentText(pr.percent, 0), prNote) to null,
        Triple(stringResource(R.string.profile_kpi_participation), (if (net > 0) "+$net" else if (net < 0) "−${-net}" else "0") + stringResource(R.string.profile_kpi_unit), "+$plus / −$minus ${stringResource(R.string.profile_kpi_participationNote)}") to null,
    )
    val label = stringResource(R.string.profile_kpi_title)
    FlowRow(modifier.semantics { contentDescription = label }, horizontalArrangement = Arrangement.spacedBy(10.dp), verticalArrangement = Arrangement.spacedBy(10.dp), maxItemsInEachRow = 2) {
        for ((t, tone) in tiles) {
            Column(Modifier.weight(1f)) {
                StatTile(t.second, t.first, Modifier.fillMaxWidth(), tone = tone)
                if (t.third.isNotEmpty()) Text(t.third, style = MaterialTheme.typography.labelSmall, color = c.fgMuted, modifier = Modifier.padding(start = 4.dp, top = 2.dp))
            }
        }
    }
}

/** Attendance (web AttendanceSection): the strip and counts (profile) or the rates, then the records, latest first. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AttendanceCard(d: MemberDetails, pf: StudentProfile?, zone: String?, all: Boolean, onToggle: () -> Unit, modifier: Modifier) {
    val c = KTheme.colors
    val records = d.attendance.records
    KCard(modifier) {
        SectionHeader(
            stringResource(R.string.details_attendance),
            action = if (records.size > RECORDS_SHOWN) (if (all) stringResource(R.string.profile_attendance_showLess) else tr(R.string.profile_attendance_showAll, "count" to records.size)) else null,
            onAction = onToggle,
        )
        if (pf != null) {
            val at = pf.attendance
            val ordered = records.filter { it.sessionStatus == "closed" }.sortedBy { it.openedAt }
            if (ordered.isNotEmpty()) {
                val label = tr(R.string.profile_attendance_strip, "count" to ordered.size)
                FlowRow(Modifier.padding(vertical = 6.dp).semantics { contentDescription = label }, horizontalArrangement = Arrangement.spacedBy(3.dp), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                    for (r in ordered) Box(Modifier.width(10.dp).height(20.dp).background(stripColor(r.status), online.kourassa.app.ui.theme.Radii.Small))
                }
            }
            FlowRow(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                for ((k, n, res) in listOf(Triple("present", at.present, R.string.profile_attendance_present), Triple("late", at.late, R.string.profile_attendance_late), Triple("absent", at.absent, R.string.profile_attendance_absent), Triple("excused", at.excused, R.string.profile_attendance_excused))) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                        Box(Modifier.size(8.dp).background(stripColor(k), online.kourassa.app.ui.theme.Radii.Pill))
                        Text(tr(res, "count" to n), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                    }
                }
            }
            for (g in at.groups) {
                val group = if (g.kind == "cours") g.name else "${stringResource(kindLabel(g.kind))} ${g.name}"
                Text(tr(R.string.profile_attendance_group, "group" to group, "rate" to (g.rate?.let { percentText(it, 1) } ?: stringResource(R.string.profile_attendance_groupNone))), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
        } else {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                StatTile(d.attendance.rate?.let { percentText(it * 100, 1) } ?: "–", stringResource(R.string.details_rate))
                for (g in d.attendance.groups) StatTile(g.rate?.let { percentText(it * 100, 1) } ?: "–", "${stringResource(kindLabel(g.groupKind))} ${g.groupName}")
            }
        }
        if (records.isEmpty()) {
            Text(stringResource(R.string.details_noRecords), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted, modifier = Modifier.padding(top = 6.dp))
        } else {
            for (r in if (all) records else records.take(RECORDS_SHOWN)) RecordRow(r, zone)
        }
    }
}

@Composable
private fun stripColor(status: String) = when (status) {
    "present" -> KTheme.colors.success
    "late" -> KTheme.colors.warning
    "absent" -> KTheme.colors.danger
    else -> KTheme.colors.accent
}

@Composable
private fun RecordRow(r: DetailsRecord, zone: String?) {
    val at = Dates.parse(r.openedAt)?.let { Dates.dateTime(it, zone) }.orEmpty()
    LineRow("$at · ${r.groupName.ifEmpty { stringResource(R.string.attendance_wholeClass) }}", r.correctionReason?.let { tr(R.string.details_reason, "reason" to it) }) {
        val open = if (r.sessionStatus == "open") " · " + stringResource(R.string.attendance_status_open) else ""
        StatusChip(stringResource(statusLabel(r.status)) + open, recordTone(r.status))
    }
}

/** Grades and attempts (web GradesSection): the student's line of the gradebook, then their quiz attempts with the device log. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun GradesCard(g: MemberGrades?, failure: ApiResult<*>?, pf: StudentProfile?, zone: String?, modifier: Modifier) {
    val c = KTheme.colors
    KCard(modifier) {
        SectionHeader(stringResource(R.string.details_gradesTitle))
        when {
            g == null && failure != null -> Text(ErrorText.text(failure) ?: "", color = c.dangerFg, style = MaterialTheme.typography.bodySmall)
            g == null -> Skeleton(Modifier.fillMaxWidth(), height = 56.dp)
            !g.listed -> Text(stringResource(R.string.details_gradesUnlisted), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
            g.columns.isEmpty() -> Text(stringResource(R.string.details_gradesEmpty), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
            else -> {
                val scale = Grader.num(g.rules.scale)
                val passMark = pf?.alert?.passMark ?: g.rules.passMark
                val finalRounded = if (pf != null) pf.grades.finalRounded else g.finalRounded
                val passed = if (pf != null) pf.grades.passed else g.passed
                val categories = if (pf != null) pf.grades.categories else g.categories
                FlowRow(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    StatTile(finalRounded?.let { tr(R.string.myGrades_grade, "grade" to Grader.num(it), "max" to scale) } ?: "–", stringResource(R.string.gradebook_finalGrade), tone = if (passed == false) Tone.Danger else null)
                    for (k in categories) StatTile(k.average?.let { Grader.num(Grader.round2(it)) } ?: "–", k.name)
                }
                val names = categories.associate { it.id to it.name }
                for (col in g.columns) {
                    val cell = pf?.grades?.columns?.firstOrNull { it.id == col.id }?.cell ?: col.cell
                    GradeLine(col.title, col.replacesId, col.categoryId?.let { names[it] }, col.publishedAt != null, cell, scale, passMark)
                }
            }
        }
        if (g != null) AttemptsBlock(g, zone)
    }
}

@Composable
private fun GradeLine(title: String, replacesId: String?, category: String?, published: Boolean, cell: MemberGradeCell, scale: String, passMark: Double) {
    val c = KTheme.colors
    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.bodyMedium, color = c.fg)
            Text(if (replacesId != null) stringResource(R.string.details_gradesRattrapage) else category ?: stringResource(R.string.myGrades_uncategorized), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            if (cell.overridden) Text(tr(R.string.gradebook_activeOverride, "reason" to cell.reason.orEmpty()), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            if (cell.dropped) Text(stringResource(R.string.gradebook_dropped), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            cell.counts?.let { Text(tr(R.string.myGrades_counts, "grade" to Grader.num(it), "max" to scale), style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
        }
        val v = cell.value
        if (v != null && cell.status == "graded") {
            val counted = cell.counts ?: v
            Text(
                tr(R.string.myGrades_grade, "grade" to Grader.num(Grader.round2(v)), "max" to scale),
                style = MaterialTheme.typography.titleSmall.copy(textDecoration = if (cell.dropped) TextDecoration.LineThrough else null),
                color = if (cell.dropped) c.fgMuted else if (counted < passMark) c.dangerFg else c.fg,
            )
        } else {
            val st = when (cell.status) { "missing" -> R.string.myGrades_status_missing; "excused" -> R.string.myGrades_status_excused; else -> R.string.myGrades_status_pending }
            StatusChip(stringResource(st), if (cell.status == "missing") Tone.Danger else Tone.Neutral)
        }
        StatusChip(stringResource(if (published) R.string.gradebook_publish_published else R.string.gradebook_publish_draft), if (published) Tone.Success else Tone.Neutral)
    }
}

/** The student's attempts at each quiz (web AttemptsBlock): number, state, times, score and the devices. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AttemptsBlock(g: MemberGrades, zone: String?) {
    val c = KTheme.colors
    Text(stringResource(R.string.details_attempts), style = MaterialTheme.typography.titleSmall, color = c.fg, modifier = Modifier.padding(top = 10.dp))
    if (g.quizzes.isEmpty()) {
        Text(stringResource(R.string.details_attemptsEmpty), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
        return
    }
    for (q in g.quizzes) {
        Column(Modifier.fillMaxWidth().padding(top = 6.dp).background(c.surfaceSunken, online.kourassa.app.ui.theme.Radii.Small).padding(10.dp)) {
            Text(q.title, style = MaterialTheme.typography.bodyMedium, color = c.fg)
            for (a in q.attempts) AttemptLine(a, zone)
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AttemptLine(a: MemberAttempt, zone: String?) {
    val c = KTheme.colors
    fun at(iso: String?) = Dates.parse(iso)?.let { Dates.dateTime(it, zone) }.orEmpty()
    Column(Modifier.padding(top = 6.dp)) {
        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(tr(R.string.details_attemptNo, "n" to a.attemptNo), style = MaterialTheme.typography.labelLarge, color = c.fg)
            a.score?.let { Text(tr(R.string.details_attemptScore, "score" to Grader.num(Grader.round2(it)), "total" to Grader.num(a.total)), style = MaterialTheme.typography.labelLarge, color = c.fg) }
            StatusChip(stringResource(attemptStateLabel(a.state)), attemptStateTone(a.state))
            if (a.deviceSwitch) StatusChip(stringResource(R.string.details_deviceSwitch), Tone.Warning)
        }
        val times = tr(R.string.details_attemptStarted, "date" to at(a.startedAt)) + (a.submittedAt?.let { " · " + tr(R.string.details_attemptSubmitted, "date" to at(it)) } ?: "")
        Text(times, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        if (a.devices.isNotEmpty()) {
            val label = stringResource(R.string.details_devices)
            val visit = stringResource(R.string.details_deviceVisit)
            val text = a.devices.joinToString(" · ") { dv -> online.kourassa.app.i18n.Strings.fill(visit, "n" to dv.device, "time" to at(dv.at)) }
            Text(text, style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.semantics { contentDescription = "$label: $text" })
        }
    }
}

/** The four counts of the course as bars, and the last activity (web CourseProgress). */
@Composable
private fun CourseCard(pf: StudentProfile, modifier: Modifier) {
    val c = KTheme.colors
    val rows = listOf(
        R.string.profile_progress_materials to pf.progress.materials,
        R.string.profile_progress_assignments to pf.progress.assignments,
        R.string.profile_progress_labs to pf.progress.labs,
        R.string.profile_progress_quizzes to pf.progress.quizzes,
    )
    KCard(modifier) {
        SectionHeader(stringResource(R.string.profile_progress_title))
        for ((label, n) in rows) {
            val pct = if (n.total == 0) 0 else Math.round(n.done * 100f / n.total)
            Row(Modifier.fillMaxWidth().padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(label), Modifier.weight(1f), style = MaterialTheme.typography.bodySmall, color = c.fg)
                Text(tr(R.string.profile_progress_value, "done" to n.done, "total" to n.total), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
            val color = when {
                n.total == 0 -> c.accent
                pct < 70 -> c.danger
                pct < 80 -> c.warning
                else -> c.success
            }
            LinearProgressIndicator(progress = { pct / 100f }, modifier = Modifier.fillMaxWidth().padding(top = 4.dp), color = color, trackColor = c.surfaceSunken)
        }
        Text(
            if (pf.lastActivityAt != null) tr(R.string.profile_progress_last, "when" to relativeTime(pf.lastActivityAt)) else stringResource(R.string.profile_progress_lastNone),
            style = MaterialTheme.typography.labelSmall, color = c.fgMuted, modifier = Modifier.padding(top = 8.dp),
        )
    }
}

/** Identity (web): institutional id, institutional email, groups, official list, joined. */
@Composable
private fun IdentityCard(d: MemberDetails, pf: StudentProfile?, zone: String?, modifier: Modifier) {
    val m = d.member
    val rows = listOf(
        R.string.details_field_id to (m.institutionalId?.let { "$it · " + stringResource(if (m.institutionalIdConfirmed) R.string.details_confirmed else R.string.details_unconfirmed) } ?: "–"),
        R.string.details_field_instEmail to (m.institutionalEmail ?: "–"),
        R.string.details_field_groups to (if (m.groups.isEmpty()) "–" else m.groups.map { "${stringResource(kindLabel(it.kind))} ${it.name}" }.joinToString(", ")),
        R.string.details_field_roster to stringResource(if (pf != null && pf.member.matched == null) R.string.profile_identity_noRoster else if (m.rosterMatched) R.string.details_rosterMatched else R.string.details_rosterNone),
        R.string.details_field_joined to (Dates.parse(m.joinedAt)?.let { Dates.day(it, zone) } ?: "–"),
    )
    KCard(modifier) {
        SectionHeader(stringResource(R.string.details_identity))
        for ((label, value) in rows) LineRow(stringResource(label), null) { Text(value, style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fg) }
    }
}

/** The student's points under the class's current rules (web PointsCard); never in grades. */
@Composable
private fun PointsCard(mine: MemberPoints, modifier: Modifier) {
    val c = KTheme.colors
    KCard(modifier) {
        SectionHeader(stringResource(R.string.engagement_details_title))
        Text(mine.total.toString(), style = MaterialTheme.typography.headlineSmall, color = c.fg)
        Text(stringResource(R.string.engagement_details_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        val lines = mine.breakdown.filter { it.count > 0 }
        if (lines.isEmpty()) Text(stringResource(R.string.engagement_details_empty), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
        for (l in lines) {
            LineRow((POINT_KINDS[l.kind]?.let { stringResource(it) } ?: l.kind) + " · " + tr(R.string.engagement_line, "count" to l.count, "each" to l.each), null) {
                Text(l.points.toString(), style = MaterialTheme.typography.titleSmall, color = c.fg)
            }
        }
    }
}

/** The student's badges with "Retirer" (web BadgesCard); a removed badge comes back at the next sweep if still earned. */
@Composable
private fun BadgesCard(mine: MemberPoints, leaderboard: Boolean, canRemove: Boolean, zone: String?, modifier: Modifier, onRemove: (String) -> Unit) {
    val c = KTheme.colors
    val held = mine.badges.orEmpty().associate { it.badge to it.earnedAt }
    val shown = online.kourassa.app.api.EngagementApi.BADGES.filter { it in held }
    KCard(modifier) {
        SectionHeader(stringResource(R.string.badges_details_title))
        if (leaderboard && mine.leaderboardOptin != null) {
            Text(stringResource(if (mine.leaderboardOptin) R.string.badges_details_optinYes else R.string.badges_details_optinNo), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        }
        if (shown.isEmpty()) Text(stringResource(R.string.badges_details_empty), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
        for (b in shown) {
            LineRow(BADGE_NAMES[b]?.let { stringResource(it) } ?: b, Dates.parse(held[b])?.let { Dates.shortDay(it, zone) }) {
                if (canRemove) GhostButton(stringResource(R.string.badges_remove), onClick = { onRemove(b) })
            }
        }
    }
}

/** A flag's reasons as sentences (web risk-hooks.ts useReasonTexts). */
@Composable
private fun reasonTexts(f: RiskFlag): List<String> {
    val n = f.numbers
    fun i(k: String) = (n[k] ?: 0.0).toLong().toString()
    fun dec(k: String) = numText(n[k] ?: 0.0, 2)
    return f.reasons.mapNotNull { reason ->
        when ("${f.rule}.$reason") {
            "absences.count" -> tr(R.string.risk_reason_absences_count, "absent" to i("absent"), "count" to i("count"))
            "absences.rate" -> tr(R.string.risk_reason_absences_rate, "rate" to numText(n["rate"] ?: 0.0, 1), "counted" to i("counted"), "threshold" to i("rate_threshold"))
            "deadlines.count" -> tr(R.string.risk_reason_deadlines_count, "missed" to i("missed"), "count" to i("count"))
            "grades.under_pass" -> tr(R.string.risk_reason_grades_under_pass, "previous" to dec("previous"), "last" to dec("last"), "pass" to dec("pass_mark"))
            "grades.drop" -> tr(R.string.risk_reason_grades_drop, "drop" to dec("drop"), "previous" to dec("previous"), "last" to dec("last"), "threshold" to i("drop_threshold"))
            "silence.days" -> tr(R.string.risk_reason_silence_days, "since" to i("since_days"), "days" to i("days"))
            else -> null
        }
    }
}

/** The student's at-risk flags (web RiskSection): each with its reasons and "Mettre en pause", the snoozed ones with "Réactiver". */
@Composable
private fun RiskCard(mine: MemberRisk?, canWrite: Boolean, zone: String?, modifier: Modifier, onSnooze: (String) -> Unit, onLift: (String) -> Unit) {
    val c = KTheme.colors
    KCard(modifier) {
        SectionHeader(stringResource(R.string.risk_details_title))
        Text(stringResource(R.string.risk_details_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        if (mine == null || (mine.flags.isEmpty() && mine.snoozed.isEmpty())) {
            Text(stringResource(R.string.risk_details_empty), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted, modifier = Modifier.padding(top = 6.dp))
            return@KCard
        }
        for (f in mine.flags) {
            Column(Modifier.fillMaxWidth().padding(top = 8.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    StatusChip(stringResource(riskRuleLabel(f.rule)), Tone.Danger)
                    Box(Modifier.weight(1f))
                    if (canWrite) GhostButton(stringResource(R.string.risk_snooze_open), onClick = { onSnooze(f.rule) })
                }
                for (t in reasonTexts(f)) Text(t, style = MaterialTheme.typography.bodySmall, color = c.fg)
            }
        }
        for (s in mine.snoozed) {
            val rule = stringResource(riskRuleLabel(s.rule))
            Column(Modifier.fillMaxWidth().padding(top = 8.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    StatusChip(tr(R.string.risk_snoozed_badge, "rule" to rule), Tone.Neutral)
                    Text(Dates.parse(s.until)?.let { tr(R.string.risk_snoozed_until, "date" to Dates.shortDay(it, zone)) }.orEmpty(), Modifier.weight(1f), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    if (canWrite) GhostButton(stringResource(R.string.risk_lift_open), onClick = { onLift(s.rule) })
                }
                s.note?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
            }
        }
    }
}

/** The private note (web NoteSection): visible to the professor only; empty deletes it. */
@Composable
private fun NoteCard(d: MemberDetails, modifier: Modifier, onSave: (String) -> Unit) {
    val c = KTheme.colors
    var body by remember(d.note?.updatedAt) { mutableStateOf(d.note?.body.orEmpty()) }
    val changed = body.trim() != d.note?.body.orEmpty()
    KCard(modifier) {
        SectionHeader(stringResource(R.string.details_note))
        Text(stringResource(R.string.details_noteHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        KTextField(
            body, { body = it.take(NOTE_MAX) }, stringResource(R.string.details_note), Modifier.padding(top = 8.dp),
            hint = d.note?.let { tr(R.string.details_noteUpdated, "when" to relativeTime(it.updatedAt)) } ?: tr(R.string.details_noteMax, "max" to NOTE_MAX),
            singleLine = false, minLines = 4, keyboardOptions = KeyboardOptions.Default,
        )
        PrimaryButton(stringResource(R.string.common_save), onClick = { onSave(body.trim()) }, enabled = changed, modifier = Modifier.padding(top = 8.dp))
    }
}

/** The latest events in the class, newest first (web ActivityFeed). */
@Composable
private fun ActivityCard(pf: StudentProfile, zone: String?, modifier: Modifier) {
    val c = KTheme.colors
    KCard(modifier) {
        SectionHeader(stringResource(R.string.profile_activity_title))
        if (pf.activity.isEmpty()) Text(stringResource(R.string.profile_activity_empty), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
        for (e in pf.activity) {
            val status = if (e.kind == "attendance") stringResource(statusLabel(e.detail)) else ""
            val state = if (e.kind == "quiz") stringResource(attemptStateLabel(e.detail)) else ""
            val res = when (e.kind) {
                "attendance" -> R.string.profile_activity_attendance
                "material" -> R.string.profile_activity_material
                "lab" -> R.string.profile_activity_lab
                "assignment" -> R.string.profile_activity_assignment
                "quiz" -> R.string.profile_activity_quiz
                else -> R.string.profile_activity_message
            }
            LineRow(tr(res, "title" to e.title, "status" to status, "state" to state), Dates.parse(e.at)?.let { Dates.dateTime(it, zone) }) {}
        }
    }
}
