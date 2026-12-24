package online.kourassa.app.ui.student

import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.Choice
import online.kourassa.app.api.FileView
import online.kourassa.app.api.Project
import online.kourassa.app.api.ReportBody
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberFileOpener
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.kit.autoMirror
import online.kourassa.app.ui.markdown.Markdown
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private val KIND_LABEL = mapOf("pfe" to R.string.projects_kind_pfe, "internship" to R.string.projects_kind_internship, "project" to R.string.projects_kind_project)
private val STATE_LABEL = mapOf("active" to R.string.projects_state_active, "completed" to R.string.projects_state_completed, "archived" to R.string.projects_state_archived)
private val MILESTONE_LABEL = mapOf("todo" to R.string.projects_milestones_status_todo, "in_progress" to R.string.projects_milestones_status_in_progress, "done" to R.string.projects_milestones_status_done)
private val MEETING_LABEL = mapOf("scheduled" to R.string.projects_meetings_state_scheduled, "held" to R.string.projects_meetings_state_held, "cancelled" to R.string.projects_meetings_state_cancelled)
private val FEEDBACK_LABEL = mapOf(
    "approved" to R.string.projects_reports_feedback_status_approved,
    "needs_revision" to R.string.projects_reports_feedback_status_needs_revision,
    "commented" to R.string.projects_reports_feedback_status_commented,
)
private val REPORT_ERRORS = mapOf(
    "invalid_files" to R.string.projects_reports_error_files,
    "invalid_file_id" to R.string.projects_reports_error_fileId,
    "report_limit" to R.string.projects_reports_error_limit,
    "invalid_note" to R.string.projects_reports_error_note,
    "project_archived" to R.string.projects_readOnlyBanner,
)
private val MILESTONE_ERRORS = mapOf("invalid_status" to R.string.projects_milestones_error_status, "supervisor_inactive" to R.string.projects_milestones_error_supervisorInactive, "project_archived" to R.string.projects_readOnlyBanner)

private enum class ProjectTab(val label: Int) {
    Overview(R.string.projects_tab_overview),
    Plan(R.string.projects_tab_plan),
    Meetings(R.string.projects_tab_meetings),
    Reports(R.string.projects_tab_reports),
    Discussion(R.string.projects_tab_discussion),
    Details(R.string.projects_tab_details),
}

/** One project card, for the classes screen's "Mes projets" list. */
@Composable
fun ProjectCard(p: Project, modifier: Modifier = Modifier, onOpen: () -> Unit) {
    val c = KTheme.colors
    KCard(modifier.fillMaxWidth(), onClick = onOpen, onClickLabel = p.title) {
        Text(p.title, style = MaterialTheme.typography.titleMedium, color = c.fg)
        Text(listOfNotNull(KIND_LABEL[p.kind]?.let { stringResource(it) }, p.supervisorName.ifBlank { null }).joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        Row(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            StatusChip(stringResource(STATE_LABEL[p.state] ?: R.string.projects_state_active), if (p.state == "active") Tone.Success else Tone.Neutral)
            p.attention?.takeIf { it.needsAction }?.let { a ->
                val text = when {
                    a.revisionRequested -> stringResource(R.string.projects_reports_feedback_status_needs_revision)
                    a.overdueMilestones > 0 -> stringResource(R.string.projects_overviewTab_todo)
                    else -> stringResource(R.string.projects_overviewTab_todoFirstReport)
                }
                StatusChip(text, Tone.Warning)
            }
        }
    }
}

/** A project as its student sees it (web /home/projects/$id): overview, plan, meetings, reports, details. */
@Composable
fun ProjectScreen(graph: AppGraph, projectId: String, onBack: () -> Unit) {
    val c = KTheme.colors
    val project = rememberLoaded(projectId) { graph.projectsApi.get(projectId) }
    var tab by rememberSaveable(projectId) { mutableStateOf(ProjectTab.Overview) }
    BackHandler(onBack = onBack)
    Column(Modifier.fillMaxSize()) {
        Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 10.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = androidx.compose.foundation.layout.Arrangement.spacedBy(10.dp)) {
            online.kourassa.app.ui.kit.BackButton(onBack, stringResource(R.string.projects_studentBackToList))
            Text(project.value?.title.orEmpty(), style = MaterialTheme.typography.titleLarge, color = c.fg, modifier = Modifier.weight(1f).semantics { heading() })
        }
        online.kourassa.app.ui.kit.UnderlineTabs(ProjectTab.entries.map { it to stringResource(it.label) }, tab, { tab = it })
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
            LoadedContent(project) { p ->
                if (tab == ProjectTab.Discussion) {
                    online.kourassa.app.ui.chat.ProjectChatPanel(graph, p)
                    return@LoadedContent
                }
                Column(Modifier.widthIn(max = 720.dp).fillMaxWidth().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    if (p.readOnly) Banner(stringResource(R.string.projects_readOnlyBanner), Tone.Neutral)
                    when (tab) {
                        ProjectTab.Overview -> Overview(graph, p)
                        ProjectTab.Plan -> Plan(graph, p)
                        ProjectTab.Meetings -> Meetings(graph, p)
                        ProjectTab.Reports -> Reports(graph, p)
                        ProjectTab.Details -> Details(p)
                        ProjectTab.Discussion -> Unit
                    }
                }
            }
        }
    }
}

@Composable
private fun Overview(graph: AppGraph, p: Project) {
    val c = KTheme.colors
    val milestones = rememberLoaded(p.id) { graph.projectsApi.milestones(p.id) }.value.orEmpty()
    val meetings = rememberLoaded(p.id) { graph.projectsApi.meetings(p.id) }.value.orEmpty()
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.projects_overviewTab_todo))
        val a = p.attention
        val todo = buildList {
            if (a?.revisionRequested == true) add(stringResource(R.string.projects_reports_feedback_status_needs_revision))
            if (a?.noReport == true) add(stringResource(R.string.projects_overviewTab_todoFirstReport))
            val now = System.currentTimeMillis()
            milestones.filter { it.status != "done" && (Dates.parse(it.dueAt)?.time ?: Long.MAX_VALUE) < now }
                .forEach { add(tr(R.string.projects_overviewTab_todoMilestone, "title" to it.title)) }
        }
        if (todo.isEmpty()) Text(stringResource(R.string.projects_overviewTab_todoEmpty), color = c.fgMuted)
        todo.forEach { Text("• $it", style = MaterialTheme.typography.bodyMedium, color = c.fg) }
    }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.projects_overviewTab_progress))
        Text(tr(R.string.projects_overviewTab_progressValue, "done" to milestones.count { it.status == "done" }, "total" to milestones.size), color = c.fg)
    }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.projects_overviewTab_nextMeeting))
        val now = System.currentTimeMillis()
        val next = meetings.filter { it.state == "scheduled" && (Dates.parse(it.scheduledAt)?.time ?: 0) >= now }.minByOrNull { Dates.parse(it.scheduledAt)?.time ?: 0 }
        if (next == null) Text(stringResource(R.string.projects_overviewTab_nextMeetingEmpty), color = c.fgMuted)
        else {
            Text(next.title, style = MaterialTheme.typography.titleSmall, color = c.fg)
            Dates.parse(next.scheduledAt)?.let { Text(Dates.dateTime(it, null), style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
            if (next.location.isNotBlank()) Text(tr(R.string.projects_meetings_location, "location" to next.location), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        }
    }
}

@Composable
private fun Plan(graph: AppGraph, p: Project) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val loaded = rememberLoaded(p.id) { graph.projectsApi.milestones(p.id) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    ErrorText.text(failure, MILESTONE_ERRORS)?.let { Banner(it, Tone.Danger, onDismiss = { failure = null }) }
    LoadedContent(loaded) { list ->
        if (list.isEmpty()) Text(stringResource(R.string.projects_milestones_empty), color = c.fgMuted)
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            for (m in list.sortedBy { it.position }) {
                KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(14.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        online.kourassa.app.ui.kit.IconTile(R.drawable.ic_check, if (m.status == "done") Tone.Success else Tone.Neutral)
                        Column(Modifier.weight(1f)) {
                            Text(m.title, style = MaterialTheme.typography.titleSmall, color = c.fg)
                            Dates.parse(m.dueAt)?.let { Text(tr(R.string.projects_milestones_dueAt, "date" to Dates.dateTime(it, null)), style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
                        }
                    }
                    if (m.descriptionMd.isNotBlank()) Markdown(m.descriptionMd, Modifier.padding(top = 6.dp))
                    if (p.readOnly) {
                        StatusChip(stringResource(MILESTONE_LABEL[m.status] ?: R.string.projects_milestones_status_todo), if (m.status == "done") Tone.Success else Tone.Neutral, Modifier.padding(top = 6.dp))
                    } else {
                        Box(Modifier.padding(top = 6.dp)) {
                            Picker(
                                tr(R.string.projects_milestones_statusOf, "title" to m.title),
                                MILESTONE_LABEL.map { (k, v) -> Choice(k, stringResource(v)) },
                                m.status,
                                stringResource(MILESTONE_LABEL[m.status] ?: R.string.projects_milestones_status_todo),
                                true,
                            ) { s ->
                                if (s.isNotEmpty() && s != m.status) scope.launch {
                                    val r = graph.projectsApi.setMilestone(p.id, m.id, s)
                                    if (r is ApiResult.Ok) { failure = null; loaded.reload() } else failure = r
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun Meetings(graph: AppGraph, p: Project) {
    val c = KTheme.colors
    val loaded = rememberLoaded(p.id) { graph.projectsApi.meetings(p.id) }
    LoadedContent(loaded) { list ->
        if (list.isEmpty()) Text(stringResource(R.string.projects_meetings_empty), color = c.fgMuted)
        val now = System.currentTimeMillis()
        val (upcoming, past) = list.sortedBy { Dates.parse(it.scheduledAt)?.time ?: 0 }.partition { it.state == "scheduled" && (Dates.parse(it.scheduledAt)?.time ?: 0) >= now }
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            if (upcoming.isNotEmpty()) online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.projects_meetings_upcoming))
            upcoming.forEach { MeetingCard(it) }
            if (past.isNotEmpty()) online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.projects_meetings_past))
            past.reversed().forEach { MeetingCard(it) }
        }
    }
}

@Composable
private fun MeetingCard(m: online.kourassa.app.api.Meeting) {
    val c = KTheme.colors
    KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(14.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            online.kourassa.app.ui.kit.IconTile(R.drawable.ic_calendar, if (m.state == "cancelled") Tone.Danger else if (m.state == "held") Tone.Success else Tone.Brand)
            Column(Modifier.weight(1f)) {
                Text(m.title, style = MaterialTheme.typography.titleSmall, color = c.fg)
                val meta = listOfNotNull(Dates.parse(m.scheduledAt)?.let { Dates.dateTime(it, null) }, m.location.ifBlank { null }).joinToString(" · ")
                if (meta.isNotEmpty()) Text(meta, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
            StatusChip(stringResource(MEETING_LABEL[m.state] ?: R.string.projects_meetings_state_scheduled), if (m.state == "cancelled") Tone.Danger else if (m.state == "held") Tone.Success else Tone.Brand)
        }
        if (m.agendaMd.isNotBlank()) {
            Text(stringResource(R.string.projects_meetings_agendaLabel), style = MaterialTheme.typography.labelMedium, color = c.fgMuted, modifier = Modifier.padding(top = 6.dp))
            Markdown(m.agendaMd)
        }
        if (m.minutesMd.isNotBlank()) {
            Text(stringResource(R.string.projects_meetings_minutesLabel), style = MaterialTheme.typography.labelMedium, color = c.fgMuted, modifier = Modifier.padding(top = 6.dp))
            Markdown(m.minutesMd)
        }
    }
}

@Composable
private fun Reports(graph: AppGraph, p: Project) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val openFile = rememberFileOpener(graph)
    val loaded = rememberLoaded(p.id) { graph.projectsApi.reports(p.id) }
    var composing by remember { mutableStateOf(false) }
    var note by remember { mutableStateOf("") }
    val files = remember { mutableStateListOf<FileView>() }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var sent by remember { mutableStateOf(false) }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        val room = 5 - files.size
        if (uris.isEmpty() || room <= 0) return@rememberLauncherForActivityResult
        busy = true
        scope.launch {
            for (uri in uris.take(room)) {
                val picked = graph.filesApi.describe(uri) ?: continue
                when (val r = graph.filesApi.upload("project_report", picked)) {
                    is ApiResult.Ok -> files += r.value
                    else -> failure = r
                }
            }
            busy = false
        }
    }
    if (sent) Banner(stringResource(R.string.projects_reports_submitted), Tone.Success, onDismiss = { sent = false })
    if (!p.readOnly) {
        if (!composing) {
            PrimaryButton(stringResource(R.string.projects_reports_open), onClick = { composing = true; sent = false })
        } else {
            KCard(Modifier.fillMaxWidth()) {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    ErrorText.text(failure, REPORT_ERRORS)?.let { Banner(it, Tone.Danger) }
                    KTextField(value = note, onValueChange = { if (it.length <= 10_000) note = it }, label = stringResource(R.string.projects_reports_noteLabel), modifier = Modifier.fillMaxWidth(), singleLine = false, minLines = 3, enabled = !busy)
                    Text(stringResource(R.string.projects_reports_filesLabel), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                    for (f in files.toList()) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(f.name, style = MaterialTheme.typography.bodyMedium, color = c.fg, modifier = Modifier.weight(1f))
                            GhostButton(stringResource(R.string.projects_reports_removeFile), onClick = { files.remove(f) })
                        }
                    }
                    if (files.size < 5) SecondaryButton(stringResource(R.string.projects_reports_addFiles), onClick = { picker.launch(arrayOf("*/*")) }, enabled = !busy, icon = R.drawable.ic_link)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        PrimaryButton(stringResource(R.string.projects_reports_submit), loading = busy, enabled = !busy && files.isNotEmpty(), onClick = {
                            busy = true
                            scope.launch {
                                val r = graph.projectsApi.submitReport(p.id, ReportBody(note.trim(), files.map { it.id }))
                                busy = false
                                if (r is ApiResult.Ok) { composing = false; note = ""; files.clear(); failure = null; sent = true; loaded.reload() } else failure = r
                            }
                        })
                        GhostButton(stringResource(R.string.common_cancel), onClick = { composing = false }, enabled = !busy)
                    }
                }
            }
        }
    }
    LoadedContent(loaded) { list ->
        if (list.isEmpty()) Text(stringResource(R.string.projects_reports_empty), color = c.fgMuted)
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            for (r in list.sortedByDescending { it.rev }) {
                KCard(Modifier.fillMaxWidth()) {
                    Text(tr(R.string.projects_reports_rev, "rev" to r.rev), style = MaterialTheme.typography.titleSmall, color = c.fg)
                    Dates.parse(r.createdAt)?.let { Text(tr(R.string.projects_reports_submittedBy, "name" to r.submittedByName, "date" to Dates.dateTime(it, null)), style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
                    if (r.noteMd.isNotBlank()) Markdown(r.noteMd, Modifier.padding(top = 6.dp))
                    for (f in r.files) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(f.name, style = MaterialTheme.typography.bodyMedium, color = c.primaryFg, modifier = Modifier.weight(1f))
                            GhostButton(stringResource(R.string.mobile_open_web), onClick = { openFile(graph.projectsApi.fileUrl(p.id, f.id), f.name, f.mime) })
                        }
                    }
                    for (fb in r.feedback) {
                        Column(Modifier.padding(top = 8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            StatusChip(stringResource(FEEDBACK_LABEL[fb.status] ?: R.string.projects_reports_feedback_status_commented), when (fb.status) { "approved" -> Tone.Success; "needs_revision" -> Tone.Warning; else -> Tone.Neutral })
                            Dates.parse(fb.createdAt)?.let { Text(tr(R.string.projects_reports_feedback_by, "name" to fb.authorName, "date" to Dates.dateTime(it, null)), style = MaterialTheme.typography.labelSmall, color = c.fgMuted) }
                            if (fb.commentMd.isNotBlank()) Markdown(fb.commentMd)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun Details(p: Project) {
    // The redesign: the description in its own card, then label / value rows.
    if (p.descriptionMd.isNotBlank()) KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(14.dp)) { Markdown(p.descriptionMd) }
    val rows = listOf(
        R.string.projects_field_kind to KIND_LABEL[p.kind]?.let { stringResource(it) },
        R.string.projects_field_state to STATE_LABEL[p.state]?.let { stringResource(it) },
        R.string.projects_field_supervisor to p.supervisorName,
        R.string.projects_field_externalSupervisor to p.externalSupervisor,
        R.string.projects_field_company to p.companyName,
        R.string.projects_field_semester to p.semesterLabel,
        R.string.projects_field_dates to listOfNotNull(p.startsOn, p.endsOn).joinToString(" → "),
    ).filter { !it.second.isNullOrBlank() }.map { stringResource(it.first) to it.second.orEmpty() }
    if (rows.isNotEmpty()) online.kourassa.app.ui.kit.GroupCard(rows, dividerStart = 14.dp) { (l, v) -> online.kourassa.app.ui.kit.KeyValueRow(l, v) }
    if (p.students.isNotEmpty()) {
        online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.projects_students_title), Modifier.padding(top = 6.dp))
        online.kourassa.app.ui.kit.GroupCard(p.students) { st ->
            androidx.compose.foundation.layout.Row(Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 9.dp), verticalAlignment = androidx.compose.ui.Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                online.kourassa.app.ui.kit.Avatar(st.displayName, size = 36.dp)
                Text(st.displayName, style = MaterialTheme.typography.titleSmall, color = KTheme.colors.fg)
            }
        }
    }
}

@Composable
private fun DetailRow(label: Int, value: String?) {
    if (value.isNullOrBlank()) return
    val c = KTheme.colors
    Text(stringResource(label), style = MaterialTheme.typography.labelMedium, color = c.fgMuted, modifier = Modifier.padding(top = 6.dp))
    Text(value, style = MaterialTheme.typography.bodyMedium, color = c.fg)
}
