package online.kourassa.app.ui.prof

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
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.remember
import kotlinx.coroutines.launch
import online.kourassa.app.ui.kit.PrimaryButton
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ClassSummary
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.api.SummarySession
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLiveRefresh
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.Segmented
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

/** What changes a professor's class lists: joins, sessions, grading. */
val PROF_EVENTS = arrayOf("join.*", "attendance.*", "member.*", "class.*", "submission.*", "attempt.*", "announcement.*", "participation.*", "risk.*", "quiz.*", "presentation.*", "grades.*")

private val COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

/** The workspace home (web /workspace): this week's numbers, then each active class with its next session. */
@Composable
fun ProfHome(graph: AppGraph, onClass: (SchoolClass) -> Unit) {
    val live = rememberLiveRefresh(graph, *PROF_EVENTS)
    val summary = rememberLoaded(refresh = live) { graph.profApi.summary() }
    val classes = rememberLoaded(refresh = live) { graph.profApi.allClasses() }
    LoadedContent(summary) { s ->
        val byId = classes.value.orEmpty().associateBy { it.id }
        val rows = s.classes.mapNotNull { sum -> byId[sum.id]?.let { it to sum } }
        LazyColumn(
            Modifier.fillMaxSize().testTag("prof-home"),
            contentPadding = PaddingValues(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            item(key = "kpis") { Kpis(s.kpis) }
            if (s.truncated) item(key = "trunc") { Banner(stringResource(R.string.classesList_truncated), Tone.Neutral, COLUMN) }
            if (rows.isEmpty() && classes.value != null) {
                item(key = "empty") { EmptyState(stringResource(R.string.workspace_classes_empty), body = stringResource(R.string.workspace_classes_emptyHint), icon = R.drawable.ic_school) }
            }
            items(rows, key = { it.first.id }) { (c, sum) -> ProfClassCard(c, sum, COLUMN) { onClass(c) } }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Kpis(k: online.kourassa.app.api.SummaryKpis) {
    val a = trp(R.plurals.classesList_kpi_activeNote, k.archivedClasses)
    val s = trp(R.plurals.classesList_kpi_sessionsNote, k.sessionsRemaining)
    FlowRow(COLUMN, horizontalArrangement = Arrangement.spacedBy(12.dp), verticalArrangement = Arrangement.spacedBy(12.dp), maxItemsInEachRow = 2) {
        KpiTile(stringResource(R.string.classesList_kpi_active), k.activeClasses.toString(), a, Modifier.weight(1f))
        KpiTile(stringResource(R.string.classesList_kpi_students), k.students.toString(), stringResource(R.string.classesList_kpi_studentsNote), Modifier.weight(1f))
        KpiTile(stringResource(R.string.classesList_kpi_toGrade), k.toGrade.toString(), stringResource(R.string.classesList_kpi_toGradeNote), Modifier.weight(1f))
        KpiTile(stringResource(R.string.classesList_kpi_sessions), k.sessionsWeek.toString(), s, Modifier.weight(1f))
    }
}

@Composable
internal fun KpiTile(label: String, value: String, note: String?, modifier: Modifier = Modifier) {
    val c = KTheme.colors
    KCard(modifier, contentPadding = PaddingValues(14.dp)) {
        Text(label, style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
        Text(value, style = MaterialTheme.typography.headlineMedium, color = c.fg)
        if (!note.isNullOrEmpty()) Text(note, style = MaterialTheme.typography.bodySmall, color = c.fgSubtle)
    }
}

/** One class: title, course and semester, students, requests, copies to grade, today's or next session. */
@Composable
fun ProfClassCard(c: SchoolClass, sum: ClassSummary?, modifier: Modifier = Modifier, onClick: () -> Unit) {
    val colors = KTheme.colors
    KCard(modifier, onClick = onClick, onClickLabel = c.title) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(c.title, style = MaterialTheme.typography.titleMedium, color = colors.fg, modifier = Modifier.weight(1f).semantics { heading() })
            if (c.archived) StatusChip(stringResource(R.string.class_archived), Tone.Neutral)
        }
        val meta = listOf(c.courseTitle, c.semesterLabel).filter { it.isNotEmpty() }.joinToString(" · ")
        if (meta.isNotEmpty()) Text(meta, style = MaterialTheme.typography.bodySmall, color = colors.fgMuted)
        if (sum != null) {
            Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                StatusChip(trp(R.plurals.classesList_card_students, sum.students), Tone.Neutral)
                if (sum.pendingRequests > 0) StatusChip(trp(R.plurals.classesList_card_pending, sum.pendingRequests), Tone.Warning)
                if (sum.toGrade > 0) StatusChip(trp(R.plurals.classesList_card_toGrade, sum.toGrade), Tone.Brand)
            }
            SessionLine(sum.todaySession, sum.nextSession)
        }
    }
}

@Composable
private fun SessionLine(today: SummarySession?, next: SummarySession?) {
    val c = KTheme.colors
    val text = when {
        today != null -> {
            val at = Dates.parse(today.startsAt)?.let { Dates.time(it, null) }.orEmpty()
            val base = tr(R.string.classesList_session_today, "time" to at)
            when (today.status) {
                "open" -> "$base · ${stringResource(R.string.classesList_session_open)}"
                "closed" -> "$base · ${stringResource(R.string.classesList_session_closed)}"
                else -> base
            }
        }
        next != null -> tr(R.string.classesList_session_next, "when" to (Dates.parse(next.startsAt)?.let { Dates.dateTime(it, null) }.orEmpty()))
        else -> null
    } ?: return
    Text(text, style = MaterialTheme.typography.bodySmall, color = if (today?.status == "open") c.successFg else c.fgMuted, modifier = Modifier.padding(top = 6.dp))
}

private enum class Filter { Active, Archived, All }

/** Every class (web /workspace/classes), active by default. */
@Composable
fun ProfClasses(graph: AppGraph, onClass: (SchoolClass) -> Unit) {
    val live = rememberLiveRefresh(graph, *PROF_EVENTS)
    val classes = rememberLoaded(refresh = live) { graph.profApi.allClasses() }
    val summary = rememberLoaded(refresh = live) { graph.profApi.summary() }
    var filter by rememberSaveable { mutableStateOf(Filter.Active) }
    var creating by remember { mutableStateOf(false) }
    if (creating) NewClassDialog(graph, onDismiss = { creating = false }) { creating = false; classes.reload(); onClass(it) }
    LoadedContent(classes) { list ->
        val sums = summary.value?.classes.orEmpty().associateBy { it.id }
        val shown = list.filter {
            when (filter) {
                Filter.Active -> !it.archived
                Filter.Archived -> it.archived
                Filter.All -> true
            }
        }
        Column(Modifier.fillMaxSize().testTag("prof-classes"), horizontalAlignment = Alignment.CenterHorizontally) {
            Segmented(
                listOf(
                    Filter.Active to stringResource(R.string.classesList_filter_active),
                    Filter.Archived to stringResource(R.string.classesList_filter_archived),
                    Filter.All to stringResource(R.string.classesList_filter_all),
                ),
                filter,
                { filter = it },
                COLUMN.padding(horizontal = 16.dp, vertical = 8.dp),
            )
            if (graph.session.account?.impersonating != true) PrimaryButton(stringResource(R.string.class_new), onClick = { creating = true }, modifier = COLUMN.padding(horizontal = 16.dp))
            if (shown.isEmpty()) {
                EmptyState(stringResource(if (list.isEmpty()) R.string.workspace_classes_empty else R.string.classesList_emptyFilter), icon = R.drawable.ic_school)
            } else {
                LazyColumn(
                    Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(16.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    items(shown, key = { it.id }) { c -> ProfClassCard(c, sums[c.id], COLUMN) { onClass(c) } }
                }
            }
        }
    }
}

/** A new class: its name, a course of the professor's and a semester of the institution; the rest starts as the server's defaults. */
@Composable
private fun NewClassDialog(graph: AppGraph, onDismiss: () -> Unit, onCreated: (SchoolClass) -> Unit) {
    val scope = androidx.compose.runtime.rememberCoroutineScope()
    val courses = rememberLoaded(Unit) { graph.contentApi.courses() }
    val years = rememberLoaded(Unit) { graph.profApi.years() }
    var title by remember { mutableStateOf("") }
    var course by remember { mutableStateOf("") }
    var semester by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<online.kourassa.app.api.ApiResult<*>?>(null) }
    val courseChoices = courses.value?.courses.orEmpty().filter { it.access == "owner" }.map { online.kourassa.app.api.Choice(it.id, it.title) }
    val semesterChoices = years.value.orEmpty().flatMap { y -> y.semesters.map { online.kourassa.app.api.Choice(it.id, "${y.label} · ${it.label}") } }
    androidx.compose.material3.AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.class_new)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                online.kourassa.app.ui.common.ErrorText.text(failure, online.kourassa.app.api.ProfApi.CLASS_ERRORS)?.let { online.kourassa.app.ui.kit.Banner(it, online.kourassa.app.ui.theme.Tone.Danger) }
                online.kourassa.app.ui.kit.KTextField(title, { title = it.take(200) }, stringResource(R.string.class_field_title), hint = stringResource(R.string.class_field_titleHint))
                online.kourassa.app.ui.student.Picker(stringResource(R.string.class_field_course), courseChoices, course, stringResource(R.string.class_field_coursePick), true) { course = it }
                if (years.value != null && semesterChoices.isEmpty()) Text(stringResource(R.string.class_field_noSemester), style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fgMuted)
                else online.kourassa.app.ui.student.Picker(stringResource(R.string.class_field_semester), semesterChoices, semester, stringResource(R.string.class_field_semesterPick), true) { semester = it }
                Text(stringResource(R.string.class_createHint), style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fgMuted)
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(R.string.class_new), loading = busy, enabled = title.isNotBlank() && course.isNotEmpty() && semester.isNotEmpty() && !busy, onClick = {
                busy = true
                scope.launch {
                    when (val r = graph.profApi.createClass(online.kourassa.app.api.ClassSettingsBody.new(title.trim(), course, semester))) {
                        is online.kourassa.app.api.ApiResult.Ok -> onCreated(r.value)
                        else -> failure = r
                    }
                    busy = false
                }
            })
        },
        dismissButton = { online.kourassa.app.ui.kit.GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}
