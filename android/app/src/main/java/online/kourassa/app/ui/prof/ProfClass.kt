package online.kourassa.app.ui.prof

import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.height
import androidx.compose.ui.draw.clip
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.clickable
import online.kourassa.app.ui.kit.SectionTab
import online.kourassa.app.ui.kit.SectionTabs

import android.content.Intent
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ScrollableTabRow
import androidx.compose.material3.Switch
import androidx.compose.material3.Tab
import androidx.compose.material3.TabRowDefaults
import androidx.compose.material3.TabRowDefaults.tabIndicatorOffset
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.ClassOverview
import online.kourassa.app.api.ClassSettingsBody
import online.kourassa.app.api.GroupInfo
import online.kourassa.app.api.MarkInput
import online.kourassa.app.api.Member
import online.kourassa.app.api.MemberRisk
import online.kourassa.app.api.ParticipationTotal
import online.kourassa.app.api.ProfApi
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLiveRefresh
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Avatar
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.DangerButton
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

/** The professor's class tabs on the phone; assessment and content come in the next milestones. */
enum class ProfTab { Overview, Students, Attendance, Materials, Assignments, Quizzes, Labs, Exams, Presentations, Gradebook, Surveys, Announcements, Discussion, Moderation, Justifications, Timetable, Risk, Settings }

private val COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

/** A professor's class (web /workspace/classes/{id}). */
@Composable
fun ProfClassScreen(graph: AppGraph, classId: String, title: String, onBack: () -> Unit) {
    val c = KTheme.colors
    var tab by rememberSaveable(classId) { mutableStateOf(ProfTab.Overview) }
    val live = rememberLiveRefresh(graph, *PROF_EVENTS)
    val klass = rememberLoaded(classId, refresh = live) { graph.profApi.klass(classId) }
    val overview = rememberLoaded(classId, refresh = live) { graph.profApi.overview(classId) }
    val groups = rememberLoaded(classId, refresh = live) { graph.profApi.groups(classId) }
    BackHandler(onBack = onBack)
    val k = klass.value
    val readOnly = k?.archived == true || overview.value?.readOnly?.isNotEmpty() == true || graph.session.account?.impersonating == true
    Column(Modifier.fillMaxSize().testTag("prof-class")) {
        BackHeader(k?.title ?: title, k?.let { listOf(it.courseTitle, it.semesterLabel).filter(String::isNotEmpty).joinToString(" · ") }, onBack)
        if (k?.archived == true) Banner(tr(R.string.class_archivedBody, "date" to (Dates.parse(k.purgeAt)?.let { Dates.day(it, null) } ?: "—")), Tone.Neutral, Modifier.padding(horizontal = 12.dp))
        val pending = overview.value?.counts?.pendingRequests ?: 0
        val tabs = listOf(
            SectionTab(ProfTab.Overview, stringResource(R.string.class_tab_overview), R.drawable.ic_home),
            SectionTab(ProfTab.Students, stringResource(R.string.class_tab_students), R.drawable.ic_groups, pending),
            SectionTab(ProfTab.Attendance, stringResource(R.string.class_tab_attendance), R.drawable.ic_check),
            SectionTab(ProfTab.Materials, stringResource(R.string.class_tab_materials), R.drawable.ic_book),
            SectionTab(ProfTab.Assignments, stringResource(R.string.class_tab_assignments), R.drawable.ic_list),
            SectionTab(ProfTab.Quizzes, stringResource(R.string.class_tab_quizzes), R.drawable.ic_timer),
            SectionTab(ProfTab.Labs, stringResource(R.string.class_tab_labs), R.drawable.ic_school),
            SectionTab(ProfTab.Exams, stringResource(R.string.class_tab_exams), R.drawable.ic_grades),
            SectionTab(ProfTab.Presentations, stringResource(R.string.class_tab_presentations), R.drawable.ic_person),
            SectionTab(ProfTab.Gradebook, stringResource(R.string.class_tab_grades), R.drawable.ic_grades),
            SectionTab(ProfTab.Surveys, stringResource(R.string.surveys_title), R.drawable.ic_list),
            SectionTab(ProfTab.Announcements, stringResource(R.string.class_tab_announcements), R.drawable.ic_notifications),
            SectionTab(ProfTab.Discussion, stringResource(R.string.class_tab_discussion), R.drawable.ic_chat),
            SectionTab(ProfTab.Moderation, stringResource(R.string.mod_tab), R.drawable.ic_visibility),
            SectionTab(ProfTab.Justifications, stringResource(R.string.justify_panel), R.drawable.ic_inbox),
            SectionTab(ProfTab.Timetable, stringResource(R.string.timetable_title), R.drawable.ic_calendar),
            SectionTab(ProfTab.Risk, stringResource(R.string.risk_title), R.drawable.ic_alert),
            SectionTab(ProfTab.Settings, stringResource(R.string.class_tab_settings), R.drawable.ic_settings),
        )
        SectionTabs(tabs, tab, { tab = it }, sheetTitle = k?.title ?: title, moreLabel = stringResource(R.string.mobile_more))
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
            if (k == null) {
                LoadedContent(klass) { }
            } else {
                when (tab) {
                    ProfTab.Overview -> LoadedContent(overview) { o -> OverviewTab(o, onTab = { tab = it }) }
                    ProfTab.Students -> StudentsTab(graph, k, groups.value.orEmpty(), live, readOnly)
                    ProfTab.Attendance -> ProfAttendanceTab(graph, k, groups.value.orEmpty(), live, readOnly)
                    ProfTab.Materials -> ProfSupportsRelease(graph, k, readOnly, onBack = { tab = ProfTab.Overview })
                    ProfTab.Assignments -> ProfAssignmentsTab(graph, k, live, readOnly)
                    ProfTab.Quizzes -> ProfQuizzesTab(graph, k, live, readOnly)
                    ProfTab.Labs -> ProfLabsTab(graph, k, live, readOnly)
                    ProfTab.Exams -> ProfExamsTab(graph, k, live, readOnly)
                    ProfTab.Presentations -> ProfPresentationsTab(graph, k, live, readOnly)
                    ProfTab.Gradebook -> ProfGradebookTab(graph, k, live, readOnly)
                    ProfTab.Surveys -> ProfSurveysTab(graph, k.id, readOnly)
                    ProfTab.Announcements -> ProfAnnouncementsTab(graph, k, groups.value.orEmpty(), live, readOnly)
                    ProfTab.Discussion -> ProfClassDiscussion(graph, k, live, readOnly)
                    ProfTab.Moderation -> ProfModerationTab(graph, k, readOnly)
                    ProfTab.Justifications -> ProfJustificationsTab(graph, k, readOnly)
                    ProfTab.Timetable -> ProfTimetableTab(graph, k, groups.value.orEmpty(), readOnly)
                    ProfTab.Risk -> ProfRiskTab(graph, k, live)
                    ProfTab.Settings -> SettingsTab(graph, k, readOnly, onSaved = { klass.reload(); overview.reload() }, onReused = { onBack() })
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun OverviewTab(o: ClassOverview, onTab: (ProfTab) -> Unit) {
    val c = KTheme.colors
    Column(COLUMN.verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        val next = o.nextSession
        // The redesign's session card: a calendar bubble, the date and times, then what and where; a full-width call button.
        KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp), onClick = { onTab(ProfTab.Attendance) }, onClickLabel = stringResource(R.string.class_tab_attendance)) {
            if (next == null) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    online.kourassa.app.ui.kit.IconTile(R.drawable.ic_calendar, Tone.Neutral, size = 44)
                    Column(Modifier.weight(1f)) {
                        Text(stringResource(R.string.overview_hero_noneTitle), style = MaterialTheme.typography.titleMedium, color = c.fg)
                        Text(stringResource(R.string.overview_hero_noneText), color = c.fgMuted, style = MaterialTheme.typography.bodySmall)
                    }
                }
            } else {
                val start = Dates.parse(next.startsAt)
                val end = Dates.parse(next.endsAt)
                val live = next.status == "open"
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    online.kourassa.app.ui.kit.IconTile(R.drawable.ic_calendar, if (live) Tone.Success else Tone.Brand, size = 44)
                    Column(Modifier.weight(1f)) {
                        val times = listOfNotNull(start?.let { Dates.time(it, null) }, end?.let { Dates.time(it, null) }).joinToString(" – ")
                        Text(listOfNotNull(start?.let { Dates.shortDay(it, null) }, times.ifEmpty { null }).joinToString(" · "), style = MaterialTheme.typography.titleMedium, color = c.fg)
                        val meta = listOfNotNull(
                            stringResource(if (live) R.string.overview_hero_live else R.string.overview_hero_next),
                            next.group?.name?.let { tr(R.string.overview_hero_group, "name" to it) },
                            next.room,
                        ).joinToString(" · ")
                        Text(meta, color = if (live) c.successFg else c.fgMuted, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(top = 1.dp))
                    }
                    if (next.number > 0) StatusChip(tr(R.string.overview_hero_title, "number" to next.number), Tone.Brand)
                }
                PrimaryButton(stringResource(if (live) R.string.overview_hero_resume else R.string.overview_hero_launch), onClick = { onTab(ProfTab.Attendance) }, modifier = Modifier.padding(top = 12.dp).fillMaxWidth(), icon = R.drawable.ic_qr)
            }
        }
        val att = o.kpis.attendance
        val rate = att.rate?.let { "${Math.round(it * 100)} %" }
        val quiz = o.kpis.lastQuiz
        val locale = androidx.compose.ui.platform.LocalConfiguration.current.locales[0]
        FlowRow(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalArrangement = Arrangement.spacedBy(12.dp), maxItemsInEachRow = 2) {
            KpiTile(stringResource(R.string.overview_kpi_students), o.counts.students.toString(), if (o.counts.pendingRequests > 0) trp(R.plurals.overview_kpi_pending, o.counts.pendingRequests) else null, Modifier.weight(1f))
            KpiTile(stringResource(R.string.overview_kpi_attendance), rate ?: "—", if (rate == null) stringResource(R.string.overview_kpi_attendanceNone) else trp(R.plurals.overview_kpi_attendanceNote, att.sessions), Modifier.weight(1f))
            KpiTile(stringResource(R.string.overview_kpi_toGrade), o.kpis.toGrade.count.toString(), if (o.kpis.toGrade.count == 0) stringResource(R.string.overview_kpi_toGradeNone) else null, Modifier.weight(1f))
            KpiTile(
                stringResource(R.string.overview_kpi_quiz),
                quiz?.mean?.let { String.format(locale, "%.1f", it) } ?: "—",
                if (quiz == null) stringResource(R.string.overview_kpi_quizNone) else tr(R.string.overview_kpi_quizNote, "title" to quiz.title, "submitted" to quiz.submitted, "enrolled" to quiz.enrolled),
                Modifier.weight(1f),
            )
        }
        KCard(Modifier.fillMaxWidth()) {
            SectionTitle(stringResource(R.string.overview_join_title))
            Text(o.join.code, style = MaterialTheme.typography.headlineSmall, color = c.fg)
            Text(stringResource(if (!o.join.enabled) R.string.overview_join_closed else if (o.join.autoApprove) R.string.overview_join_openAuto else R.string.overview_join_open), color = c.fgMuted, style = MaterialTheme.typography.bodySmall)
        }
        if (o.attendance.sessions.isNotEmpty()) {
            // The redesign's attendance card: the last sessions as bars, the latest in primary.
            KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
                Text(stringResource(R.string.overview_attendance_title), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                val last = o.attendance.sessions.takeLast(8)
                Row(Modifier.fillMaxWidth().padding(top = 10.dp).heightIn(min = 72.dp), verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                    last.forEachIndexed { i, sess ->
                        val r = (sess.rate ?: 0.0).toFloat().coerceIn(0.04f, 1f)
                        val low = (sess.rate ?: 0.0) * 100 < o.attendance.threshold
                        Column(Modifier.weight(1f), horizontalAlignment = Alignment.CenterHorizontally) {
                            Box(
                                Modifier.fillMaxWidth().height((64 * r).dp).clip(androidx.compose.foundation.shape.RoundedCornerShape(5.dp))
                                    .background(if (low) c.warning else if (i == last.lastIndex) c.primary else KTheme.brand.s200),
                            )
                            Text("S${sess.number}", style = MaterialTheme.typography.labelSmall, color = c.fgMuted, modifier = Modifier.padding(top = 3.dp))
                        }
                    }
                }
            }
        }
        if (o.hours.isNotEmpty()) {
            KCard(Modifier.fillMaxWidth()) {
                SectionTitle(stringResource(R.string.overview_hours_title))
                for (h in o.hours) {
                    val kind = stringResource(kindLabel(h.type))
                    val done = hm(h.doneMinutes)
                    val planned = h.allocatedMinutes?.let { hm(it) }
                    Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text(kind, style = MaterialTheme.typography.labelLarge, color = c.fg, modifier = Modifier.weight(1f))
                        Text(if (planned != null) "$done / $planned" else done, style = MaterialTheme.typography.bodyMedium, color = if ((h.overMinutes ?: 0) > 0) c.dangerFg else c.fg)
                    }
                }
            }
        }
    }
}

internal fun kindLabel(kind: String) = when (kind) {
    "td" -> R.string.students_kind_td
    "tp" -> R.string.students_kind_tp
    else -> R.string.students_kind_cours
}

internal fun hm(minutes: Int): String = if (minutes % 60 == 0) "${minutes / 60} h" else "${minutes / 60} h ${"%02d".format(minutes % 60)}"

/**
 * The roster (web: the Students tab): join requests to accept or refuse,
 * then active students with their groups, participation and risk flags. A
 * tap opens the student's actions (points, private message, remove).
 */
@Composable
private fun StudentsTab(graph: AppGraph, klass: SchoolClass, groups: List<GroupInfo>, live: Int, readOnly: Boolean) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val members = rememberLoaded(klass.id, refresh = live) { graph.profApi.allMembers(klass.id) }
    val pending = rememberLoaded(klass.id, refresh = live) { graph.profApi.members(klass.id, pending = true) }
    val totals = rememberLoaded(klass.id, refresh = live) { graph.profApi.participationTotals(klass.id) }
    val risk = rememberLoaded(klass.id, refresh = live) { graph.profApi.risk(klass.id) }
    var query by rememberSaveable(klass.id) { mutableStateOf("") }
    var group by rememberSaveable(klass.id) { mutableStateOf("") }
    var acting by remember { mutableStateOf<Member?>(null) }
    var removing by remember { mutableStateOf<Member?>(null) }
    var dm by rememberSaveable(klass.id) { mutableStateOf<Pair<String, String>?>(null) }
    var profile by rememberSaveable(klass.id) { mutableStateOf<String?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    profile?.let { id ->
        BackHandler { profile = null }
        ProfStudentScreen(graph, klass, id, onBack = { profile = null; members.reload(); pending.reload(); totals.reload() }, order = members.value.orEmpty().map { it.id })
        return
    }
    dm?.let { (channel, name) ->
        BackHandler { dm = null }
        DmScreen(graph, channel, name, onBack = { dm = null })
        return
    }
    fun reloadAll() { members.reload(); pending.reload(); totals.reload() }
    LoadedContent(members) { list ->
        val byTotal: Map<String, ParticipationTotal> = totals.value.orEmpty().associateBy { it.memberId }
        val byRisk: Map<String, MemberRisk> = risk.value?.takeIf { it.enabled }?.members.orEmpty().associateBy { it.memberId }
        val waiting = pending.value?.members.orEmpty()
        val shown = list.filter { m ->
            (group.isEmpty() || m.groups.any { it.id == group }) &&
                (query.isBlank() || m.displayName.contains(query.trim(), true) || m.email.contains(query.trim(), true))
        }
        LazyColumn(Modifier.fillMaxSize().testTag("prof-students"), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            item(key = "err") { ErrorText.text(failure)?.let { Banner(it, Tone.Danger, COLUMN) } }
            notice?.let { n -> item(key = "notice") { Banner(n, Tone.Success, COLUMN, onDismiss = { notice = null }) } }
            if (waiting.isNotEmpty()) {
                item(key = "req-title") {
                    Row(COLUMN, verticalAlignment = Alignment.CenterVertically) {
                        SectionTitle(stringResource(R.string.overview_todo_requestsDialog) + " (${waiting.size})", Modifier.weight(1f))
                        if (!readOnly && waiting.size > 1) {
                            GhostButton(stringResource(R.string.overview_todo_validate), onClick = {
                                scope.launch {
                                    val r = graph.profApi.decideJoins(klass.id, waiting.map { it.id }, true)
                                    failure = if (r is ApiResult.Ok) null else r
                                    reloadAll()
                                }
                            })
                        }
                    }
                }
                items(waiting, key = { "w" + it.id }) { m ->
                    KCard(COLUMN, contentPadding = PaddingValues(14.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            Avatar(m.displayName, size = 36.dp)
                            Column(Modifier.weight(1f)) {
                                Text(m.displayName, style = MaterialTheme.typography.bodyLarge, color = c.fg)
                                Text(m.email, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                            }
                        }
                        if (!readOnly) {
                            Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                PrimaryButton(stringResource(R.string.overview_todo_validate), onClick = {
                                    scope.launch {
                                        val r = graph.profApi.decideJoins(klass.id, listOf(m.id), true)
                                        failure = if (r is ApiResult.Ok) null else r
                                        reloadAll()
                                    }
                                })
                                GhostButton(stringResource(R.string.joinQueue_reject), onClick = {
                                    scope.launch {
                                        val r = graph.profApi.decideJoins(klass.id, listOf(m.id), false)
                                        failure = if (r is ApiResult.Ok) null else r
                                        reloadAll()
                                    }
                                })
                            }
                        }
                    }
                }
            }
            item(key = "filters") {
                Column(COLUMN, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    online.kourassa.app.ui.kit.SectionHeader(trp(R.plurals.class_studentsCount, list.size))
                    KTextField(query, { query = it }, stringResource(R.string.students_search_label), hint = stringResource(R.string.students_search_placeholder))
                    if (groups.isNotEmpty()) {
                        // The redesign's group pills: all, then each group with its count.
                        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            online.kourassa.app.ui.kit.FilterPill("${stringResource(R.string.students_groupFilter_all)} ${list.size}", group.isEmpty(), { group = "" })
                            for (g in groups) {
                                val n = list.count { m -> m.groups.any { it.id == g.id } }
                                online.kourassa.app.ui.kit.FilterPill("${g.name} $n", group == g.id, { group = g.id })
                            }
                        }
                    }
                }
            }
            if (list.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.students_empty), body = stringResource(R.string.students_emptyHint), icon = R.drawable.ic_groups) }
            if (shown.isNotEmpty()) item(key = "roster") {
                online.kourassa.app.ui.kit.GroupCard(shown, COLUMN) { m -> MemberRow(m, byTotal[m.id], byRisk[m.id], Modifier) { acting = m } }
            }
        }
    }
    acting?.let { m ->
        MemberActions(
            m, readOnly,
            onDismiss = { acting = null },
            onPoint = { value ->
                acting = null
                scope.launch {
                    val r = graph.profApi.addMark(klass.id, MarkInput(m.id, value))
                    failure = if (r is ApiResult.Ok) null else r
                    if (r is ApiResult.Ok) notice = "${if (value > 0) "+1" else "−1"} · ${m.displayName}"
                    totals.reload()
                }
            },
            onMessage = {
                acting = null
                scope.launch {
                    when (val r = graph.profApi.openDm(klass.id, m.id)) {
                        is ApiResult.Ok -> dm = r.value.id to m.displayName
                        else -> failure = r
                    }
                }
            },
            onRemove = { acting = null; removing = m },
            onProfile = { acting = null; profile = m.id },
        )
    }
    removing?.let { m ->
        AlertDialog(
            onDismissRequest = { removing = null },
            title = { Text(tr(R.string.students_removeTitle, "name" to m.displayName)) },
            text = { Text(stringResource(R.string.students_removeBody)) },
            confirmButton = {
                DangerButton(stringResource(R.string.students_remove), onClick = {
                    removing = null
                    scope.launch {
                        val r = graph.profApi.removeMember(klass.id, m.id)
                        failure = if (r is ApiResult.Ok) null else r
                        reloadAll()
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { removing = null }) },
            containerColor = c.surface,
        )
    }
}

@Composable
private fun MemberRow(m: Member, total: ParticipationTotal?, risk: MemberRisk?, modifier: Modifier, onClick: () -> Unit) {
    val c = KTheme.colors
    Column(
        modifier.fillMaxWidth()
            .clickable(role = androidx.compose.ui.semantics.Role.Button, onClickLabel = tr(R.string.students_rowActions, "name" to m.displayName), onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 10.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Avatar(m.displayName, size = 36.dp)
            Column(Modifier.weight(1f)) {
                Text(m.displayName, style = MaterialTheme.typography.titleSmall, color = c.fg)
                val g = m.groups.joinToString(" · ") { it.name }
                Text(listOf(m.email, g).filter(String::isNotEmpty).joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, maxLines = 1)
            }
            if (total != null && (total.plus > 0 || total.minus > 0)) {
                val net = total.plus - total.minus
                Text((if (net > 0) "+" else "") + net + " " + stringResource(R.string.students_pts), style = MaterialTheme.typography.titleSmall, color = if (net >= 0) c.successFg else c.dangerFg)
            }
            if (risk != null && risk.flags.isNotEmpty()) StatusChip(risk.flags.size.toString(), Tone.Warning)
            if (m.chatMutedAt != null) StatusChip(stringResource(R.string.students_chip_muted), Tone.Neutral)
        }
    }
}

@Composable
private fun MemberActions(m: Member, readOnly: Boolean, onDismiss: () -> Unit, onPoint: (Int) -> Unit, onMessage: () -> Unit, onRemove: () -> Unit, onProfile: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(m.displayName) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(m.email, color = KTheme.colors.fgMuted)
                SecondaryButton(stringResource(R.string.profile_title), onClick = onProfile, icon = R.drawable.ic_person)
                if (!readOnly) {
                    Text(stringResource(R.string.students_pointsDialog_title), style = MaterialTheme.typography.labelLarge)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        SecondaryButton(stringResource(R.string.students_pointsDialog_plus), onClick = { onPoint(1) })
                        SecondaryButton(stringResource(R.string.students_pointsDialog_minus), onClick = { onPoint(-1) })
                    }
                    SecondaryButton(stringResource(R.string.students_menu_message), onClick = onMessage, icon = R.drawable.ic_chat)
                    DangerButton(stringResource(R.string.students_menu_remove), onClick = onRemove)
                }
            }
        },
        confirmButton = { GhostButton(stringResource(R.string.common_close), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

/** The class settings (web: the Settings tab): join, attendance defaults, archive. */
@Composable
private fun SettingsTab(graph: AppGraph, k: SchoolClass, readOnly: Boolean, onSaved: () -> Unit, onReused: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var title by remember(k) { mutableStateOf(k.title) }
    var joinEnabled by remember(k) { mutableStateOf(k.joinEnabled) }
    var autoApprove by remember(k) { mutableStateOf(k.joinAutoApprove) }
    var showNames by remember(k) { mutableStateOf(k.projectorShowNames) }
    var minutes by remember(k) { mutableStateOf(k.defaultSessionMinutes.toString()) }
    var late by remember(k) { mutableStateOf(k.defaultLateAfterMinutes.toString()) }
    var qr by remember(k) { mutableStateOf(k.qrStepSeconds.toString()) }
    var result by remember { mutableStateOf<ApiResult<*>?>(null) }
    var busy by remember { mutableStateOf(false) }
    var confirm by remember { mutableStateOf<String?>(null) }
    val editable = !readOnly
    Column(COLUMN.verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        when (val r = result) {
            is ApiResult.Ok -> Banner(stringResource(R.string.class_saved), Tone.Success)
            null -> {}
            else -> ErrorText.text(r, ProfApi.CLASS_ERRORS)?.let { Banner(it, Tone.Danger) }
        }
        KCard(Modifier.fillMaxWidth()) {
            SectionTitle(stringResource(R.string.class_joinCode))
            Text(k.joinCode, style = MaterialTheme.typography.headlineSmall, color = c.fg)
            if (editable) GhostButton(stringResource(R.string.class_joinCodeRegenerate), onClick = { confirm = "code" })
        }
        KCard(Modifier.fillMaxWidth()) {
            KTextField(title, { title = it.take(200) }, stringResource(R.string.class_field_title), enabled = editable)
            SwitchRow(stringResource(R.string.class_field_join_enabled), joinEnabled, editable) { joinEnabled = it }
            SwitchRow(stringResource(R.string.class_field_join_auto_approve), autoApprove, editable && joinEnabled) { autoApprove = it }
            SwitchRow(stringResource(R.string.class_field_projector_show_names), showNames, editable) { showNames = it }
            val num = androidx.compose.foundation.text.KeyboardOptions(keyboardType = androidx.compose.ui.text.input.KeyboardType.Number)
            KTextField(minutes, { minutes = it.filter(Char::isDigit).take(3) }, stringResource(R.string.class_field_default_session_minutes), enabled = editable, keyboardOptions = num)
            KTextField(late, { late = it.filter(Char::isDigit).take(3) }, stringResource(R.string.class_field_default_late_after_minutes), enabled = editable, keyboardOptions = num)
            KTextField(qr, { qr = it.filter(Char::isDigit).take(3) }, stringResource(R.string.class_field_qr_step_seconds), enabled = editable, keyboardOptions = num)
            if (editable) {
                PrimaryButton(stringResource(R.string.common_save), loading = busy, modifier = Modifier.padding(top = 8.dp), onClick = {
                    busy = true
                    scope.launch {
                        val body = ClassSettingsBody.of(k).copy(
                            title = title.trim(), joinEnabled = joinEnabled, joinAutoApprove = autoApprove, projectorShowNames = showNames,
                            defaultSessionMinutes = minutes.toIntOrNull() ?: k.defaultSessionMinutes,
                            defaultLateAfterMinutes = late.toIntOrNull() ?: k.defaultLateAfterMinutes,
                            qrStepSeconds = qr.toIntOrNull() ?: k.qrStepSeconds,
                        )
                        result = graph.profApi.updateClass(k.id, body)
                        busy = false
                        if (result is ApiResult.Ok) onSaved()
                    }
                })
            }
        }
        ClassMoreSettings(graph, k, readOnly, onSaved)
        if (graph.session.account?.impersonating != true) {
            KCard(Modifier.fillMaxWidth()) {
                if (k.archived) {
                    SecondaryButton(stringResource(R.string.class_unarchive), onClick = { confirm = "unarchive" })
                    ReuseClassButton(graph, k, onCreated = { _, _ -> onReused() })
                } else {
                    Text(stringResource(R.string.class_archiveHint), color = c.fgMuted, style = MaterialTheme.typography.bodySmall)
                    DangerButton(stringResource(R.string.class_archive), onClick = { confirm = "archive" }, modifier = Modifier.padding(top = 8.dp))
                }
            }
        }
    }
    confirm?.let { what ->
        AlertDialog(
            onDismissRequest = { confirm = null },
            title = { Text(stringResource(when (what) { "code" -> R.string.class_joinCodeRegenerate; "archive" -> R.string.class_archive; else -> R.string.class_unarchive })) },
            text = { if (what != "unarchive") Text(stringResource(if (what == "code") R.string.class_joinCodeRegenerateBody else R.string.class_archiveBody)) },
            confirmButton = {
                PrimaryButton(stringResource(when (what) { "code" -> R.string.class_joinCodeRegenerate; "archive" -> R.string.class_archive; else -> R.string.class_unarchive }), onClick = {
                    confirm = null
                    scope.launch {
                        result = when (what) {
                            "code" -> graph.profApi.regenerateJoinCode(k.id)
                            "archive" -> graph.profApi.setArchived(k.id, true)
                            else -> graph.profApi.setArchived(k.id, false)
                        }
                        if (result is ApiResult.Ok) onSaved()
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { confirm = null }) },
            containerColor = c.surface,
        )
    }
}

@Composable
internal fun SwitchRow(label: String, on: Boolean, enabled: Boolean, onChange: (Boolean) -> Unit) {
    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(label, Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium, color = KTheme.colors.fg)
        Switch(checked = on, onCheckedChange = onChange, enabled = enabled)
    }
}

/** A part not built on the phone yet: opens the class's web page. */
@Composable
internal fun WebTab(graph: AppGraph, path: String) {
    val context = LocalContext.current
    Box(Modifier.fillMaxSize().padding(24.dp), contentAlignment = Alignment.Center) {
        EmptyState(
            stringResource(R.string.mobile_soon_title),
            body = stringResource(R.string.mobile_soon_body),
            icon = R.drawable.ic_school,
            modifier = Modifier.widthIn(max = 420.dp),
            action = {
                online.kourassa.app.ui.kit.PrimaryButton(stringResource(R.string.mobile_open_web), onClick = { runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, "${graph.serverUrl}$path".toUri())) } }, modifier = Modifier.fillMaxWidth(), icon = R.drawable.ic_link)
            },
        )
    }
}
