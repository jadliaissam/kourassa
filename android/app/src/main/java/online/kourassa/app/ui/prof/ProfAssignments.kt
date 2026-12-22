package online.kourassa.app.ui.prof

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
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
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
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
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.AssessApi
import online.kourassa.app.api.AssignmentInput
import online.kourassa.app.api.AssignmentSummary
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.api.SubmissionRow
import online.kourassa.app.grade.Grader
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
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
import online.kourassa.app.ui.markdown.Markdown
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone
import java.util.Date

private val COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

/** The class's assignments (web: the Assignments tab): each with its state, due date and copies to grade. */
@Composable
fun ProfAssignmentsTab(graph: AppGraph, klass: SchoolClass, live: Int, readOnly: Boolean) {
    val c = KTheme.colors
    val zone = graph.session.account?.activeOrgTimezone
    val list = rememberLoaded(klass.id, refresh = live) { graph.assessApi.assignments(klass.id) }
    var open by rememberSaveable(klass.id) { mutableStateOf<String?>(null) }
    var creating by remember { mutableStateOf(false) }
    open?.let { id ->
        BackHandler { open = null; list.reload() }
        AssignmentScreen(graph, klass, id, live, readOnly, onBack = { open = null; list.reload() })
        return
    }
    LoadedContent(list) { l ->
        online.kourassa.app.ui.kit.FabBox(if (!readOnly) stringResource(R.string.assignments_newTitle) else null, { creating = true }) {
        LazyColumn(Modifier.fillMaxSize().testTag("prof-assignments"), contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 96.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            if (l.assignments.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.assignments_empty), body = stringResource(R.string.assignments_emptyHint), icon = R.drawable.ic_list) }
            if (l.assignments.isNotEmpty()) item(key = "list") {
                online.kourassa.app.ui.kit.GroupCard(l.assignments, COLUMN) { a ->
                    val due = Dates.parse(a.closesAt)?.let { tr(R.string.assignments_dueOn, "date" to Dates.dateTime(it, zone)) }
                    val meta = listOfNotNull(due, "${Grader.num(a.maxPoints)} pts", trp(R.plurals.assignments_submissionsCount, a.submissions)).joinToString(" · ")
                    val toGrade = a.stats?.toGrade ?: 0
                    val draft = a.state == "draft"
                    online.kourassa.app.ui.kit.KRow(a.title, subtitle = meta, icon = R.drawable.ic_list, tone = if (draft) Tone.Neutral else if (toGrade > 0) Tone.Brand else Tone.Success, onClick = { open = a.id }) {
                        when {
                            toGrade > 0 -> StatusChip(trp(R.plurals.grader_toGrade, toGrade), Tone.Brand)
                            else -> StatusChip(stringResource(if (draft) R.string.assignments_state_draft else R.string.assignments_state_open), if (draft) Tone.Neutral else Tone.Success)
                        }
                    }
                }
            }
        }
        }
    }
    if (creating) {
        AssignmentEditor(graph, klass, null, zone, onDismiss = { creating = false }) { saved -> creating = false; list.reload(); open = saved.id }
    }
}

/** The form for a new or changed assignment (dates in the institution's wall clock). */
@Composable
private fun AssignmentEditor(graph: AppGraph, klass: SchoolClass, a: AssignmentSummary?, zone: String?, onDismiss: () -> Unit, onSaved: (AssignmentSummary) -> Unit) {
    val scope = rememberCoroutineScope()
    var title by remember { mutableStateOf(a?.title.orEmpty()) }
    var points by remember { mutableStateOf(a?.maxPoints?.let(Grader::num) ?: "20") }
    var body by remember { mutableStateOf(a?.bodyMd.orEmpty()) }
    val opens0 = Dates.parse(a?.opensAt)?.let { wallClock(it, zone) }
    val closes0 = wallClock(Dates.parse(a?.closesAt) ?: Date(System.currentTimeMillis() + 7 * 86_400_000L), zone)
    var opensDay by remember { mutableStateOf(opens0?.first.orEmpty()) }
    var opensTime by remember { mutableStateOf(opens0?.second.orEmpty()) }
    var closesDay by remember { mutableStateOf(closes0.first) }
    var closesTime by remember { mutableStateOf(if (a?.closesAt != null) closes0.second else "23:59") }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var busy by remember { mutableStateOf(false) }
    val tz = zone ?: java.util.TimeZone.getDefault().id
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(if (a == null) R.string.assignments_newTitle else R.string.common_edit)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                ErrorText.text(failure, AssessApi.ASSIGNMENT_ERRORS)?.let { Banner(it, Tone.Danger) }
                KTextField(title, { title = it.take(200) }, stringResource(R.string.assignments_title), hint = stringResource(R.string.assignments_newPlaceholder))
                KTextField(points, { points = it.take(7) }, stringResource(R.string.assignments_points), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal))
                Text(tr(R.string.assignments_opens, "zone" to tz), style = MaterialTheme.typography.labelMedium, color = KTheme.colors.fgMuted)
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    KTextField(opensDay, { opensDay = it.take(10) }, "YYYY-MM-DD", Modifier.weight(1f), hint = stringResource(R.string.assignments_opensHint))
                    KTextField(opensTime, { opensTime = it.take(5) }, "HH:MM", Modifier.weight(1f))
                }
                Text(tr(R.string.assignments_due, "zone" to tz), style = MaterialTheme.typography.labelMedium, color = KTheme.colors.fgMuted)
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    KTextField(closesDay, { closesDay = it.take(10) }, "YYYY-MM-DD", Modifier.weight(1f))
                    KTextField(closesTime, { closesTime = it.take(5) }, "HH:MM", Modifier.weight(1f))
                }
                KTextField(body, { body = it.take(100_000) }, stringResource(R.string.assignments_body), singleLine = false, minLines = 5)
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(R.string.assignments_save), loading = busy, enabled = title.isNotBlank() && Grader.numberOf(points) != null, onClick = {
                busy = true
                scope.launch {
                    val opens = if (opensDay.isBlank()) "" else "${opensDay.trim()}T${opensTime.trim().ifEmpty { "00:00" }}"
                    val input = AssignmentInput(title.trim(), Grader.numberOf(points) ?: 20.0, a?.categoryId, opens, "${closesDay.trim()}T${closesTime.trim()}", body)
                    when (val r = graph.assessApi.saveAssignment(klass.id, a?.id, input)) {
                        is ApiResult.Ok -> onSaved(r.value)
                        else -> failure = r
                    }
                    busy = false
                }
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

/** One assignment (web: the assignment page): numbers, actions, the instructions and each student's copy. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AssignmentScreen(graph: AppGraph, klass: SchoolClass, id: String, live: Int, readOnly: Boolean, onBack: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val zone = graph.session.account?.activeOrgTimezone
    val a = rememberLoaded(id, refresh = live) { graph.assessApi.assignment(klass.id, id) }
    val subs = rememberLoaded(id, refresh = live) { graph.assessApi.submissions(klass.id, id) }
    var grading by rememberSaveable(id) { mutableStateOf(false) }
    var editing by remember { mutableStateOf(false) }
    var attaching by remember { mutableStateOf(false) }
    var confirm by remember { mutableStateOf<String?>(null) }
    var extending by remember { mutableStateOf<SubmissionRow?>(null) }
    var result by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    val publishedText = stringResource(R.string.apage_published)
    if (grading) {
        BackHandler { grading = false; a.reload(); subs.reload() }
        AssignmentGrader(graph, klass, id, readOnly, onBack = { grading = false; a.reload(); subs.reload() })
        return
    }
    fun run(block: suspend () -> ApiResult<*>, done: String? = null) {
        scope.launch {
            val r = block()
            result = if (r is ApiResult.Ok) null else r
            if (r is ApiResult.Ok) notice = done
            a.reload()
            subs.reload()
        }
    }
    Column(Modifier.fillMaxSize().testTag("prof-assignment")) {
        BackHeader(a.value?.title ?: "", a.value?.closesAt?.let { Dates.parse(it) }?.let { tr(R.string.assignments_dueOn, "date" to Dates.dateTime(it, zone)) }, onBack)
        LoadedContent(a) { x ->
            val st = x.stats
            Column(COLUMN.verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                ErrorText.text(result, AssessApi.ASSIGNMENT_ERRORS)?.let { Banner(it, Tone.Danger) }
                notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
                if (st != null) {
                    FlowRow(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalArrangement = Arrangement.spacedBy(12.dp), maxItemsInEachRow = 2) {
                        KpiTile(stringResource(R.string.apage_kpi_submitted), "${st.submitted} / ${st.students}", null, Modifier.weight(1f))
                        KpiTile(stringResource(R.string.apage_kpi_graded), st.graded.toString(), if (st.toGrade > 0) trp(R.plurals.apage_kpi_toGradeLeft, st.toGrade) else null, Modifier.weight(1f))
                        KpiTile(stringResource(R.string.apage_kpi_missing), st.notSubmitted.toString(), null, Modifier.weight(1f))
                        KpiTile(stringResource(R.string.apage_kpi_average), st.average?.let { Grader.num(Grader.round2(it)) } ?: "—", null, Modifier.weight(1f))
                    }
                }
                if (!readOnly) {
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        if (x.state == "open") PrimaryButton(tr(R.string.apage_gradeAll, "count" to (st?.toGrade ?: 0)), onClick = { grading = true })
                        if (x.state == "draft") PrimaryButton(stringResource(R.string.assignments_open), onClick = { run({ graph.assessApi.openAssignment(klass.id, id) }) })
                        if (x.state == "open" && x.closedAt == null) SecondaryButton(stringResource(R.string.assignments_close), onClick = { confirm = "close" })
                        if (x.state == "open") SecondaryButton(stringResource(R.string.apage_publish), onClick = {
                            scope.launch {
                                when (val r = graph.assessApi.publish(klass.id, listOf(id))) {
                                    is ApiResult.Ok -> { result = null; notice = publishedText }
                                    is ApiResult.HttpError -> if (r.code == "ungraded_work") confirm = "publish" else result = r
                                    else -> result = r
                                }
                            }
                        })
                        GhostButton(stringResource(R.string.common_edit), onClick = { editing = true })
                        if (x.state == "draft") GhostButton(stringResource(R.string.assignments_delete), onClick = { confirm = "delete" })
                    }
                }
                if (!readOnly) GhostButton(stringResource(R.string.rubricAttach_title), onClick = { attaching = true })
                if (attaching) RubricAttachDialog(graph, klass.id, id, onDone = { attaching = false; a.reload() }, readOnly = readOnly)
                if (x.rubric != null) {
                    SwitchRow(stringResource(R.string.assignments_showRubric), x.showRubric, !readOnly) { on -> run({ graph.assessApi.setShowRubric(klass.id, id, on) }) }
                }
                if (x.bodyMd.isNotBlank()) {
                    KCard(Modifier.fillMaxWidth()) {
                        SectionTitle(stringResource(R.string.apage_tab_body))
                        Markdown(x.bodyMd)
                    }
                }
                SectionTitle(stringResource(R.string.apage_tab_submissions))
                val rows = subs.value.orEmpty()
                if (rows.isEmpty()) Text(stringResource(R.string.assignments_noStudents), color = c.fgMuted)
                for (r in rows) SubmissionLine(r, x, zone, readOnly,
                    onRemind = { run({ graph.assessApi.remind(klass.id, id, r.memberId) }) },
                    onExtend = { extending = r })
            }
        }
    }
    val x = a.value
    if (editing && x != null) AssignmentEditor(graph, klass, x, zone, onDismiss = { editing = false }) { editing = false; a.reload() }
    confirm?.let { what ->
        AlertDialog(
            onDismissRequest = { confirm = null },
            title = {
                Text(
                    when (what) {
                        "close" -> tr(R.string.assignments_closeTitle, "title" to (x?.title ?: ""))
                        "publish" -> stringResource(R.string.apage_publish_confirmTitle)
                        else -> stringResource(R.string.assignments_delete)
                    },
                )
            },
            text = { if (what != "delete") Text(stringResource(if (what == "close") R.string.assignments_closeBody else R.string.apage_publish_confirmBody)) },
            confirmButton = {
                val label = stringResource(when (what) { "close" -> R.string.assignments_close; "publish" -> R.string.apage_publish_confirm; else -> R.string.common_delete })
                val go = {
                    confirm = null
                    when (what) {
                        "close" -> run({ graph.assessApi.closeAssignment(klass.id, id) })
                        "publish" -> run({ graph.assessApi.publish(klass.id, listOf(id), true) }, publishedText)
                        else -> scope.launch { if (graph.assessApi.deleteAssignment(klass.id, id) is ApiResult.Ok) onBack() }
                    }
                    Unit
                }
                if (what == "delete") DangerButton(label, onClick = go) else PrimaryButton(label, onClick = go)
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { confirm = null }) },
            containerColor = c.surface,
        )
    }
    extending?.let { r ->
        var day by remember(r.memberId) { mutableStateOf(wallClock(Dates.parse(r.extensionUntil) ?: Date(System.currentTimeMillis() + 2 * 86_400_000L), zone).first) }
        var time by remember(r.memberId) { mutableStateOf("23:59") }
        AlertDialog(
            onDismissRequest = { extending = null },
            title = { Text(tr(R.string.assignments_extension_title, "name" to r.name)) },
            text = {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    KTextField(day, { day = it.take(10) }, "YYYY-MM-DD", Modifier.weight(1f))
                    KTextField(time, { time = it.take(5) }, "HH:MM", Modifier.weight(1f))
                }
            },
            confirmButton = { PrimaryButton(stringResource(R.string.assignments_extension_save), onClick = { extending = null; run({ graph.assessApi.setExtension(klass.id, id, r.memberId, "${day.trim()}T${time.trim()}") }) }) },
            dismissButton = {
                if (r.extensionUntil != null) GhostButton(stringResource(R.string.assignments_extension_remove), onClick = { extending = null; run({ graph.assessApi.setExtension(klass.id, id, r.memberId, null) }) })
                else GhostButton(stringResource(R.string.common_cancel), onClick = { extending = null })
            },
            containerColor = c.surface,
        )
    }
}

@Composable
private fun SubmissionLine(r: SubmissionRow, a: AssignmentSummary, zone: String?, readOnly: Boolean, onRemind: () -> Unit, onExtend: () -> Unit) {
    val c = KTheme.colors
    KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Column(Modifier.weight(1f)) {
                Text(r.name, style = MaterialTheme.typography.bodyLarge, color = c.fg)
                val at = Dates.parse(r.submittedAt)?.let { tr(R.string.apage_submittedAt, "date" to Dates.dateTime(it, zone)) }
                val ext = Dates.parse(r.extensionUntil)?.let { tr(R.string.assignments_extension_until, "date" to Dates.dateTime(it, zone)) }
                val reminded = Dates.parse(r.remindedAt)?.let { tr(R.string.apage_remind_sentAt, "date" to Dates.dateTime(it, zone)) }
                val meta = listOfNotNull(at, ext, reminded).joinToString(" · ")
                if (meta.isNotEmpty()) Text(meta, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
            if (r.submissionId != null) StatusChip(stringResource(R.string.assignments_submitted), Tone.Success)
            else StatusChip(stringResource(R.string.apage_status_missing), Tone.Neutral)
        }
        if (!readOnly && r.submissionId == null && a.state == "open") {
            Row(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                GhostButton(stringResource(R.string.apage_remind), onClick = onRemind)
                GhostButton(stringResource(R.string.assignments_extension_save), onClick = onExtend)
            }
        }
    }
}
