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
import androidx.compose.foundation.text.KeyboardOptions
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
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.Choice
import online.kourassa.app.api.PhdDeliverable
import online.kourassa.app.api.PhdDeliverableBody
import online.kourassa.app.api.PhdRecord
import online.kourassa.app.api.PhdReport
import online.kourassa.app.api.PhdReportBody
import online.kourassa.app.api.PhdReportPatch
import online.kourassa.app.api.ReportFile
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberFileOpener
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.DangerButton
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

private val PHD_STATE = mapOf("active" to R.string.phd_state_active, "defended" to R.string.phd_state_defended, "suspended" to R.string.phd_state_suspended, "archived" to R.string.phd_state_archived)
private val STAGE_STATUS = mapOf("todo" to R.string.phd_stages_status_todo, "in_progress" to R.string.phd_stages_status_in_progress, "done" to R.string.phd_stages_status_done)
private val DELIVERABLE_KIND = mapOf(
    "journal" to R.string.phd_deliverables_kind_journal,
    "conference" to R.string.phd_deliverables_kind_conference,
    "book_chapter" to R.string.phd_deliverables_kind_book_chapter,
    "patent" to R.string.phd_deliverables_kind_patent,
)
private val DELIVERABLE_STATUS = mapOf(
    "draft" to R.string.phd_deliverables_status_draft,
    "submitted" to R.string.phd_deliverables_status_submitted,
    "accepted" to R.string.phd_deliverables_status_accepted,
    "published" to R.string.phd_deliverables_status_published,
)
private val EVENT = mapOf(
    "record_created" to R.string.phd_timeline_event_record_created,
    "report_submitted" to R.string.phd_timeline_event_report_submitted,
    "deliverable_added" to R.string.phd_timeline_event_deliverable_added,
    "stage_completed" to R.string.phd_timeline_event_stage_completed,
    "report_reviewed" to R.string.phd_timeline_event_report_reviewed,
    "comment_posted" to R.string.phd_timeline_event_comment_posted,
)
private val PHD_ERRORS = mapOf(
    "invalid_body" to R.string.phd_comments_error_body,
    "invalid_year_label" to R.string.phd_reports_error_yearLabel,
    "report_exists" to R.string.phd_reports_error_exists,
    "invalid_summary" to R.string.phd_reports_error_summary,
    "invalid_files" to R.string.phd_reports_error_files,
    "invalid_file_id" to R.string.phd_reports_error_fileId,
    "report_limit" to R.string.phd_reports_error_limit,
    "report_reviewed" to R.string.phd_reports_error_reviewed,
    "invalid_kind" to R.string.phd_deliverables_error_kind,
    "invalid_title" to R.string.phd_deliverables_error_title,
    "invalid_year" to R.string.phd_deliverables_error_year,
    "invalid_status" to R.string.phd_deliverables_error_status,
    "invalid_doi_or_url" to R.string.phd_deliverables_error_link,
    "not_author" to R.string.phd_deliverables_error_notAuthor,
    "deliverable_limit" to R.string.phd_deliverables_error_limit,
)

private enum class PhdTab(val label: Int) {
    Overview(R.string.phd_field_title),
    Stages(R.string.phd_stages_title),
    Reports(R.string.phd_reports_title),
    Publications(R.string.phd_deliverables_title),
    Comments(R.string.phd_comments_title),
    History(R.string.phd_timeline_title),
}

/** One PhD record card, for the classes screen. */
@Composable
fun PhdCard(p: PhdRecord, modifier: Modifier = Modifier, onOpen: () -> Unit) {
    val c = KTheme.colors
    KCard(modifier.fillMaxWidth(), onClick = onOpen, onClickLabel = p.title) {
        Text(p.title.ifBlank { stringResource(R.string.phd_studentTitle) }, style = MaterialTheme.typography.titleMedium, color = c.fg)
        Text(p.supervisorName, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        StatusChip(stringResource(PHD_STATE[p.state] ?: R.string.phd_state_active), if (p.state == "active") Tone.Success else Tone.Neutral, Modifier.padding(top = 6.dp))
    }
}

/** The student's PhD record (web /home/phd/$id): the thesis, stages, yearly reports, publications, comments, history. */
@Composable
fun PhdScreen(graph: AppGraph, phdId: String, onBack: () -> Unit) {
    val c = KTheme.colors
    val record = rememberLoaded(phdId) { graph.phdApi.get(phdId) }
    var tab by rememberSaveable(phdId) { mutableStateOf(PhdTab.Overview) }
    BackHandler(onBack = onBack)
    Column(Modifier.fillMaxSize()) {
        Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 10.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = androidx.compose.foundation.layout.Arrangement.spacedBy(10.dp)) {
            online.kourassa.app.ui.kit.BackButton(onBack, stringResource(R.string.phd_studentBackToList))
            Text(stringResource(R.string.phd_studentTitle), style = MaterialTheme.typography.titleLarge, color = c.fg, modifier = Modifier.weight(1f).semantics { heading() })
        }
        online.kourassa.app.ui.kit.UnderlineTabs(PhdTab.entries.map { it to stringResource(it.label) }, tab, { tab = it })
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
            LoadedContent(record) { p ->
                Column(Modifier.widthIn(max = 720.dp).fillMaxWidth().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    when (tab) {
                        PhdTab.Overview -> PhdOverview(p)
                        PhdTab.Stages -> PhdStages(graph, p)
                        PhdTab.Reports -> PhdReports(graph, p)
                        PhdTab.Publications -> PhdPublications(graph, p)
                        PhdTab.Comments -> PhdComments(graph, p)
                        PhdTab.History -> PhdHistory(graph, p)
                    }
                }
            }
        }
    }
}

@Composable
private fun PhdOverview(p: PhdRecord) {
    val c = KTheme.colors
    KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(14.dp)) {
        Text(p.title, style = MaterialTheme.typography.titleMedium, color = c.fg)
        StatusChip(stringResource(PHD_STATE[p.state] ?: R.string.phd_state_active), if (p.state == "active") Tone.Success else Tone.Neutral, Modifier.padding(top = 8.dp))
    }
    val rows = listOf(
        R.string.phd_field_supervisor to (p.supervisorName + if (p.cosupervisors.isNotEmpty()) " · " + p.cosupervisors.joinToString(", ") { it.displayName } else ""),
        R.string.phd_field_laboratory to p.laboratory,
        R.string.phd_field_specialty to p.specialty,
        R.string.phd_field_enrollmentYear to p.enrollmentYear.takeIf { it > 0 }?.toString(),
        R.string.phd_field_startedOn to p.startedOn,
        R.string.phd_field_defendedOn to p.defendedOn,
    ).filter { !it.second.isNullOrBlank() }.map { stringResource(it.first) to it.second.orEmpty() }
    if (rows.isNotEmpty()) online.kourassa.app.ui.kit.GroupCard(rows, dividerStart = 14.dp) { (l, v) -> online.kourassa.app.ui.kit.KeyValueRow(l, v) }
    if (p.abstractMd.isNotBlank()) {
        online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.phd_field_abstract), Modifier.padding(top = 6.dp))
        KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(14.dp)) { Markdown(p.abstractMd) }
    }
}

@Composable
private fun PhdRow(label: Int, value: String?) {
    if (value.isNullOrBlank()) return
    val c = KTheme.colors
    Text(stringResource(label), style = MaterialTheme.typography.labelMedium, color = c.fgMuted, modifier = Modifier.padding(top = 6.dp))
    Text(value, style = MaterialTheme.typography.bodyMedium, color = c.fg)
}

@Composable
private fun PhdStages(graph: AppGraph, p: PhdRecord) {
    val c = KTheme.colors
    val loaded = rememberLoaded(p.id) { graph.phdApi.stages(p.id) }
    LoadedContent(loaded) { list ->
        if (list.isEmpty()) Text(stringResource(R.string.phd_stages_empty), color = c.fgMuted)
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            for (s in list.sortedBy { it.position }) {
                KCard(Modifier.fillMaxWidth()) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(s.title, style = MaterialTheme.typography.titleSmall, color = c.fg, modifier = Modifier.weight(1f))
                        StatusChip(stringResource(STAGE_STATUS[s.status] ?: R.string.phd_stages_status_todo), if (s.status == "done") Tone.Success else if (s.status == "in_progress") Tone.Brand else Tone.Neutral)
                    }
                    s.dueOn?.let { Text(tr(R.string.phd_stages_dueOn, "date" to it), style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
                    if (s.descriptionMd.isNotBlank()) Markdown(s.descriptionMd, Modifier.padding(top = 6.dp))
                }
            }
        }
    }
}

@Composable
private fun PhdReports(graph: AppGraph, p: PhdRecord) {
    val c = KTheme.colors
    val openFile = rememberFileOpener(graph)
    val loaded = rememberLoaded(p.id) { graph.phdApi.reports(p.id) }
    var editing by remember { mutableStateOf<PhdReport?>(null) }
    var creating by remember { mutableStateOf(false) }
    var note by remember { mutableStateOf<Int?>(null) }
    note?.let { Banner(stringResource(it), Tone.Success, onDismiss = { note = null }) }
    if (!p.readOnly && !creating && editing == null) PrimaryButton(stringResource(R.string.phd_reports_new), onClick = { creating = true; note = null })
    if (creating || editing != null) {
        ReportForm(graph, p, editing, onDone = { saved ->
            if (saved) { note = if (editing != null) R.string.phd_reports_saved else R.string.phd_reports_submitted; loaded.reload() }
            creating = false
            editing = null
        })
    }
    LoadedContent(loaded) { list ->
        if (list.isEmpty()) Text(stringResource(R.string.phd_reports_empty), color = c.fgMuted)
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            for (r in list) {
                KCard(Modifier.fillMaxWidth()) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(r.yearLabel, style = MaterialTheme.typography.titleSmall, color = c.fg, modifier = Modifier.weight(1f))
                        StatusChip(stringResource(if (r.state == "reviewed") R.string.phd_reports_state_reviewed else R.string.phd_reports_state_submitted), if (r.state == "reviewed") Tone.Success else Tone.Brand)
                    }
                    Dates.parse(r.createdAt)?.let { Text(tr(R.string.phd_reports_submittedOn, "date" to Dates.dateTime(it, null)), style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
                    if (r.summaryMd.isNotBlank()) Markdown(r.summaryMd, Modifier.padding(top = 6.dp))
                    for (f in r.files) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(f.name, style = MaterialTheme.typography.bodyMedium, color = c.primaryFg, modifier = Modifier.weight(1f))
                            GhostButton(stringResource(R.string.mobile_open_web), onClick = { openFile(graph.phdApi.fileUrl(p.id, f.id), f.name, f.mime) })
                        }
                    }
                    if (r.state == "reviewed") {
                        Dates.parse(r.reviewedAt)?.let { Text(tr(R.string.phd_reports_reviewedBy, "name" to r.reviewerName, "date" to Dates.dateTime(it, null)), style = MaterialTheme.typography.labelSmall, color = c.fgMuted, modifier = Modifier.padding(top = 6.dp)) }
                        if (r.reviewerNoteMd.isNotBlank()) {
                            Text(stringResource(R.string.phd_reports_noteTitle), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                            Markdown(r.reviewerNoteMd)
                        }
                    } else if (!p.readOnly && editing == null && !creating) {
                        GhostButton(stringResource(R.string.phd_reports_edit), onClick = { editing = r; note = null })
                    }
                }
            }
        }
    }
}

@Composable
private fun ReportForm(graph: AppGraph, p: PhdRecord, report: PhdReport?, onDone: (Boolean) -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var year by remember { mutableStateOf(report?.yearLabel.orEmpty()) }
    var summary by remember { mutableStateOf(report?.summaryMd.orEmpty()) }
    val files = remember { mutableStateListOf<ReportFile>().apply { addAll(report?.files.orEmpty()) } }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri == null || files.size >= 5) return@rememberLauncherForActivityResult
        val picked = graph.filesApi.describe(uri) ?: return@rememberLauncherForActivityResult
        busy = true
        scope.launch {
            when (val up = graph.filesApi.upload("phd_report", picked)) {
                is ApiResult.Ok -> files += ReportFile(up.value.id, up.value.name, up.value.mime, up.value.size)
                else -> failure = up
            }
            busy = false
        }
    }
    KCard(Modifier.fillMaxWidth()) {
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            ErrorText.text(failure, PHD_ERRORS)?.let { Banner(it, Tone.Danger) }
            if (report == null) KTextField(value = year, onValueChange = { if (it.length <= 9) year = it }, label = stringResource(R.string.phd_reports_yearLabel), hint = stringResource(R.string.phd_reports_yearHint), modifier = Modifier.fillMaxWidth(), enabled = !busy)
            KTextField(value = summary, onValueChange = { if (it.length <= 10_000) summary = it }, label = stringResource(R.string.phd_reports_summaryLabel), modifier = Modifier.fillMaxWidth(), singleLine = false, minLines = 5, enabled = !busy)
            Text(stringResource(R.string.phd_reports_filesLabel), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
            for (f in files.toList()) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(f.name, style = MaterialTheme.typography.bodyMedium, color = c.fg, modifier = Modifier.weight(1f))
                    GhostButton(stringResource(R.string.phd_reports_removeFile), onClick = { files.remove(f) })
                }
            }
            if (files.size < 5) SecondaryButton(
                tr(R.string.phd_reports_addFile, "count" to files.size, "max" to 5),
                onClick = { picker.launch(arrayOf("application/pdf", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")) },
                enabled = !busy,
                icon = R.drawable.ic_link,
            )
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                PrimaryButton(stringResource(if (report == null) R.string.phd_reports_submit else R.string.phd_reports_save), loading = busy, enabled = !busy && summary.isNotBlank() && (report != null || year.isNotBlank()), onClick = {
                    busy = true
                    scope.launch {
                        val ids = files.map { it.id }
                        val r = if (report == null) graph.phdApi.submitReport(p.id, PhdReportBody(year.trim(), summary.trim(), ids)) else graph.phdApi.editReport(p.id, report.id, PhdReportPatch(summary.trim(), ids))
                        busy = false
                        if (r is ApiResult.Ok) onDone(true) else failure = r
                    }
                })
                GhostButton(stringResource(R.string.phd_reports_cancel), onClick = { onDone(false) }, enabled = !busy)
            }
        }
    }
}

@Composable
private fun PhdPublications(graph: AppGraph, p: PhdRecord) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val loaded = rememberLoaded(p.id) { graph.phdApi.deliverables(p.id) }
    var editing by remember { mutableStateOf<PhdDeliverable?>(null) }
    var creating by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    ErrorText.text(failure, PHD_ERRORS)?.let { Banner(it, Tone.Danger, onDismiss = { failure = null }) }
    if (!p.readOnly && !creating && editing == null) PrimaryButton(stringResource(R.string.phd_deliverables_add), onClick = { creating = true })
    if (creating || editing != null) DeliverableForm(graph, p, editing, onDone = { saved -> if (saved) loaded.reload(); creating = false; editing = null })
    LoadedContent(loaded) { list ->
        if (list.isEmpty()) Text(stringResource(R.string.phd_deliverables_empty), color = c.fgMuted)
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            for (d in list) {
                KCard(Modifier.fillMaxWidth()) {
                    Text(d.title, style = MaterialTheme.typography.titleSmall, color = c.fg)
                    Text(listOfNotNull(DELIVERABLE_KIND[d.kind]?.let { stringResource(it) }, d.venue.ifBlank { null }, d.year?.toString()).joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    if (d.authorsText.isNotBlank()) Text(d.authorsText, style = MaterialTheme.typography.bodySmall, color = c.fg)
                    if (d.doiOrUrl.isNotBlank()) Text(d.doiOrUrl, style = MaterialTheme.typography.bodySmall, color = c.primaryFg)
                    Row(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                        StatusChip(stringResource(DELIVERABLE_STATUS[d.status] ?: R.string.phd_deliverables_status_draft), if (d.status == "published" || d.status == "accepted") Tone.Success else Tone.Neutral)
                        Text(stringResource(if (d.createdByRole == "supervisor") R.string.phd_deliverables_addedBy_supervisor else R.string.phd_deliverables_addedBy_student), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                    }
                    if (d.notesMd.isNotBlank()) Markdown(d.notesMd, Modifier.padding(top = 6.dp))
                    if (!p.readOnly && editing == null && !creating) {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            GhostButton(stringResource(R.string.phd_deliverables_edit), onClick = { editing = d })
                            if (d.createdByRole == "student") GhostButton(stringResource(R.string.phd_deliverables_delete), onClick = {
                                scope.launch {
                                    val r = graph.phdApi.deleteDeliverable(p.id, d.id)
                                    if (r is ApiResult.Ok) loaded.reload() else failure = r
                                }
                            })
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun DeliverableForm(graph: AppGraph, p: PhdRecord, d: PhdDeliverable?, onDone: (Boolean) -> Unit) {
    val scope = rememberCoroutineScope()
    var kind by remember { mutableStateOf(d?.kind ?: "journal") }
    var status by remember { mutableStateOf(d?.status ?: "draft") }
    var title by remember { mutableStateOf(d?.title.orEmpty()) }
    var venue by remember { mutableStateOf(d?.venue.orEmpty()) }
    var year by remember { mutableStateOf(d?.year?.toString().orEmpty()) }
    var link by remember { mutableStateOf(d?.doiOrUrl.orEmpty()) }
    var authors by remember { mutableStateOf(d?.authorsText.orEmpty()) }
    var notes by remember { mutableStateOf(d?.notesMd.orEmpty()) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    KCard(Modifier.fillMaxWidth()) {
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            ErrorText.text(failure, PHD_ERRORS)?.let { Banner(it, Tone.Danger) }
            Picker(stringResource(R.string.phd_deliverables_field_kind), DELIVERABLE_KIND.map { (k, v) -> Choice(k, stringResource(v)) }, kind, stringResource(DELIVERABLE_KIND.getValue(kind)), !busy) { if (it.isNotEmpty()) kind = it }
            Picker(stringResource(R.string.phd_deliverables_field_status), DELIVERABLE_STATUS.map { (k, v) -> Choice(k, stringResource(v)) }, status, stringResource(DELIVERABLE_STATUS.getValue(status)), !busy) { if (it.isNotEmpty()) status = it }
            KTextField(value = title, onValueChange = { if (it.length <= 300 && '\n' !in it) title = it }, label = stringResource(R.string.phd_deliverables_field_title), modifier = Modifier.fillMaxWidth(), enabled = !busy)
            KTextField(value = venue, onValueChange = { if (it.length <= 300 && '\n' !in it) venue = it }, label = stringResource(R.string.phd_deliverables_field_venue), modifier = Modifier.fillMaxWidth(), enabled = !busy)
            KTextField(value = year, onValueChange = { if (it.length <= 4 && it.all(Char::isDigit)) year = it }, label = stringResource(R.string.phd_deliverables_field_year), modifier = Modifier.fillMaxWidth(), enabled = !busy, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
            KTextField(value = link, onValueChange = { if (it.length <= 2048) link = it.trim() }, label = stringResource(R.string.phd_deliverables_field_link), hint = stringResource(R.string.phd_deliverables_field_linkHint), modifier = Modifier.fillMaxWidth(), enabled = !busy, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri))
            KTextField(value = authors, onValueChange = { if (it.length <= 2000 && '\n' !in it) authors = it }, label = stringResource(R.string.phd_deliverables_field_authors), modifier = Modifier.fillMaxWidth(), enabled = !busy)
            KTextField(value = notes, onValueChange = { if (it.length <= 10_000) notes = it }, label = stringResource(R.string.phd_deliverables_field_notes), modifier = Modifier.fillMaxWidth(), singleLine = false, minLines = 3, enabled = !busy)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                PrimaryButton(stringResource(if (d == null) R.string.phd_deliverables_create else R.string.phd_deliverables_save), loading = busy, enabled = !busy && title.isNotBlank(), onClick = {
                    busy = true
                    scope.launch {
                        val body = PhdDeliverableBody(kind, title.trim(), venue.trim(), year.toIntOrNull(), status, link, authors.trim(), notes.trim())
                        val r = if (d == null) graph.phdApi.addDeliverable(p.id, body) else graph.phdApi.editDeliverable(p.id, d.id, body)
                        busy = false
                        if (r is ApiResult.Ok) onDone(true) else failure = r
                    }
                })
                GhostButton(stringResource(R.string.phd_deliverables_cancel), onClick = { onDone(false) }, enabled = !busy)
            }
        }
    }
}

@Composable
private fun PhdComments(graph: AppGraph, p: PhdRecord) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val loaded = rememberLoaded(p.id) { graph.phdApi.comments(p.id) }
    var body by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    if (!p.readOnly) {
        KCard(Modifier.fillMaxWidth()) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                ErrorText.text(failure, PHD_ERRORS)?.let { Banner(it, Tone.Danger) }
                KTextField(value = body, onValueChange = { if (it.length <= 10_000) body = it }, label = stringResource(R.string.phd_comments_label), modifier = Modifier.fillMaxWidth(), singleLine = false, minLines = 3, enabled = !busy)
                PrimaryButton(stringResource(R.string.phd_comments_submit), loading = busy, enabled = !busy && body.isNotBlank(), onClick = {
                    busy = true
                    scope.launch {
                        val r = graph.phdApi.comment(p.id, body.trim())
                        busy = false
                        if (r is ApiResult.Ok) { body = ""; failure = null; loaded.reload() } else failure = r
                    }
                })
            }
        }
    }
    LoadedContent(loaded) { list ->
        if (list.isEmpty()) Text(stringResource(R.string.phd_comments_empty), color = c.fgMuted)
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            for (cm in list) {
                KCard(Modifier.fillMaxWidth()) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(cm.authorName, style = MaterialTheme.typography.titleSmall, color = c.fg, modifier = Modifier.weight(1f))
                        Text(stringResource(if (cm.authorKind == "student") R.string.phd_comments_authorStudent else R.string.phd_comments_authorProfessor), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                    }
                    Dates.parse(cm.createdAt)?.let { Text(Dates.dateTime(it, null), style = MaterialTheme.typography.labelSmall, color = c.fgMuted) }
                    Markdown(cm.bodyMd, Modifier.padding(top = 6.dp))
                }
            }
        }
    }
}

@Composable
private fun PhdHistory(graph: AppGraph, p: PhdRecord) {
    val c = KTheme.colors
    val loaded = rememberLoaded(p.id) { graph.phdApi.timeline(p.id) }
    LoadedContent(loaded) { list ->
        if (list.isEmpty()) Text(stringResource(R.string.phd_timeline_empty), color = c.fgMuted)
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            for (e in list) {
                Column(Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
                    Text(EVENT[e.type]?.let { stringResource(it) } ?: e.type, style = MaterialTheme.typography.titleSmall, color = c.fg)
                    Text(listOfNotNull(Dates.parse(e.at)?.let { Dates.dateTime(it, null) }, e.actorName.ifBlank { null }).joinToString(" · "), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                    val detail = e.title.ifBlank { e.excerpt }
                    if (detail.isNotBlank()) Text(detail, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                }
            }
        }
    }
}
