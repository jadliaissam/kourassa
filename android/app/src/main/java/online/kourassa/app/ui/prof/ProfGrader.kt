package online.kourassa.app.ui.prof

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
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
import online.kourassa.app.api.AttachedRubric
import online.kourassa.app.api.GradingRow
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.grade.GradeDraft
import online.kourassa.app.grade.Graded
import online.kourassa.app.grade.Grader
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
import online.kourassa.app.ui.kit.ListRow
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.Segmented
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.markdown.Markdown
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private val COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

internal fun gradeStateLabel(state: String) = when (state) {
    "excused" -> R.string.grader_state_excused
    "overridden" -> R.string.grader_state_overridden
    "graded" -> R.string.grader_state_graded
    "submitted" -> R.string.grader_state_submitted
    else -> R.string.grader_state_missing
}

internal fun gradeStateTone(state: String) = when (state) {
    "graded" -> Tone.Success
    "submitted" -> Tone.Brand
    "overridden", "excused" -> Tone.Warning
    else -> Tone.Neutral
}

/**
 * The grader (web /workspace/…/assignments/{id}/grade): one student at a
 * time, their copy and files, the rubric or plain points, the comment, then
 * save or save and go to the next copy to grade.
 */
@Composable
fun AssignmentGrader(graph: AppGraph, klass: SchoolClass, id: String, readOnly: Boolean, onBack: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val open = rememberFileOpener(graph)
    val queue = rememberLoaded(id) { graph.assessApi.grading(klass.id, id) }
    var rows by remember(id) { mutableStateOf<List<GradingRow>?>(null) }
    var index by rememberSaveable(id) { mutableIntStateOf(-1) }
    var onlyToGrade by rememberSaveable(id) { mutableStateOf(true) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var saved by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    Column(Modifier.fillMaxSize().testTag("prof-grader")) {
        BackHeader(tr(R.string.grader_title, "title" to (queue.value?.assignment?.title ?: "")), null, onBack)
        LoadedContent(queue) { q ->
            val list = rows ?: q.students
            if (index < 0) index = list.indexOfFirst { it.state == "submitted" }.coerceAtLeast(0)
            if (list.isEmpty()) {
                Text(stringResource(R.string.grader_empty), Modifier.padding(16.dp), color = c.fgMuted)
                return@LoadedContent
            }
            val i = index.coerceIn(0, list.lastIndex)
            val row = list[i]
            val max = q.assignment.maxPoints
            val graded = Graded(row.value, row.comment, row.rubricScores)
            var draft by remember(row.memberId, row.gradedAt, q.rubric?.attachedAt) { mutableStateOf(Grader.initial(graded, q.rubric)) }
            val eval = Grader.evaluate(draft, graded, q.rubric, max)
            fun move(step: Int) {
                val order = (1..list.size).map { (i + step * it).mod(list.size) }
                val next = order.firstOrNull { !onlyToGrade || list[it].state == "submitted" }
                if (next != null) { index = next; saved = false; failure = null }
            }
            fun save(next: Boolean) {
                busy = true
                scope.launch {
                    when (val r = graph.assessApi.saveGrade(klass.id, id, row.memberId, Grader.body(eval, draft))) {
                        is ApiResult.Ok -> {
                            rows = list.map { if (it.memberId == r.value.student.memberId) r.value.student else it }
                            failure = null
                            saved = true
                            if (next) move(1)
                        }
                        is ApiResult.HttpError -> { failure = r; if (r.code == "rubric_changed" || r.code == "no_rubric") { rows = null; queue.reload() } }
                        else -> failure = r
                    }
                    busy = false
                }
            }
            Column(COLUMN.verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                // The redesign: round previous/next buttons around the student's name and position.
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    online.kourassa.app.ui.kit.CircleIconButton(R.drawable.ic_arrow_back, stringResource(R.string.grader_prev), { move(-1) }, mirror = true)
                    Column(Modifier.weight(1f), horizontalAlignment = Alignment.CenterHorizontally) {
                        Text(row.name, style = MaterialTheme.typography.titleSmall, color = c.fg, textAlign = androidx.compose.ui.text.style.TextAlign.Center)
                        Text(tr(R.string.grader_position, "n" to (i + 1), "total" to list.size), color = c.fgMuted, style = MaterialTheme.typography.bodySmall)
                    }
                    online.kourassa.app.ui.kit.CircleIconButton(R.drawable.ic_chevron_right, stringResource(R.string.grader_next), { move(1) }, mirror = true)
                }
                KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 14.dp, vertical = 4.dp)) {
                    SwitchRow(stringResource(R.string.grader_filter), onlyToGrade, true) { onlyToGrade = it }
                }
                StatusChip(stringResource(gradeStateLabel(row.state)), gradeStateTone(row.state))
                if (readOnly) Banner(stringResource(R.string.grader_readOnly), Tone.Neutral)
                row.override?.let { o ->
                    Banner(if (o.excused) stringResource(R.string.grader_excused) else tr(R.string.grader_overridden, "value" to (o.value?.let(Grader::num) ?: "—"), "max" to Grader.num(max)), Tone.Warning)
                }
                ErrorText.text(failure, AssessApi.GRADER_ERRORS)?.let { Banner(it, Tone.Danger) }
                if (saved) Banner(stringResource(R.string.grader_status_saved), Tone.Success)
                KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(14.dp)) {
                    val s = row.submission
                    if (s == null) {
                        Text(stringResource(R.string.grader_none), color = c.fgMuted)
                    } else {
                        Dates.parse(s.updatedAt)?.let { Text(tr(R.string.grader_submitted, "date" to Dates.dateTime(it, null), "rev" to s.rev), style = MaterialTheme.typography.labelMedium, color = c.fgMuted) }
                        if (row.lateMinutes > 0) Text(tr(R.string.grader_lateBy, "duration" to lateText(row.lateMinutes)), style = MaterialTheme.typography.labelMedium, color = c.warningFg)
                        if (s.textMd.isNotBlank()) Markdown(s.textMd, Modifier.padding(top = 8.dp))
                        if (s.files.isNotEmpty()) {
                            online.kourassa.app.ui.kit.GroupCard(s.files, Modifier.padding(top = 10.dp)) { f ->
                                online.kourassa.app.ui.kit.KRow(f.name, subtitle = f.mime, icon = R.drawable.ic_download, onClick = { open(f.url, f.name, f.mime) })
                            }
                        }
                    }
                }
                if (!readOnly && row.override == null) {
                    GradeForm(draft, q.rubric, max, eval, onChange = { draft = it.copy(touched = true); saved = false })
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        val can = !eval.invalid && !Grader.sameAsStored(eval, draft, graded)
                        SecondaryButton(stringResource(R.string.grader_save), onClick = { save(false) }, enabled = can && !busy, modifier = Modifier.weight(1f))
                        PrimaryButton(stringResource(R.string.grader_saveNext), onClick = { save(true) }, enabled = can && !busy, loading = busy, modifier = Modifier.weight(1f))
                    }
                }
            }
        }
    }
}

private fun lateText(minutes: Int): String = when {
    minutes >= 1440 -> "${minutes / 1440} j ${minutes % 1440 / 60} h"
    minutes >= 60 -> "${minutes / 60} h ${minutes % 60}"
    else -> "$minutes min"
}

/** The grade form: the rubric's levels (with optional points and notes) or the points, and the comment. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun GradeForm(draft: GradeDraft, rubric: AttachedRubric?, max: Double, eval: online.kourassa.app.grade.Evaluation, onChange: (GradeDraft) -> Unit) {
    val c = KTheme.colors
    KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(14.dp)) {
        if (rubric != null) {
            Segmented(listOf(true to stringResource(R.string.grader_mode_rubric), false to stringResource(R.string.grader_mode_points)), draft.rubricMode, { onChange(draft.copy(rubricMode = it)) })
        }
        if (draft.rubricMode && rubric != null) {
            Text(tr(R.string.grader_progress, "scored" to eval.scored, "total" to eval.criteria), style = MaterialTheme.typography.labelMedium, color = c.fgMuted, modifier = Modifier.padding(top = 8.dp))
            for (cr in rubric.criteria) {
                Column(Modifier.padding(top = 10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(cr.title, style = MaterialTheme.typography.titleSmall, color = c.fg)
                    if (cr.description.isNotBlank()) Text(cr.description, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        for (l in cr.levels) {
                            val label = "${l.title} · ${tr(R.string.grader_levelPoints, "points" to Grader.num(l.points))}"
                            online.kourassa.app.ui.kit.FilterPill(label, draft.levels[cr.id] == l.id, onClick = { onChange(draft.copy(levels = draft.levels + (cr.id to l.id))) })
                        }
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        KTextField(
                            draft.overrides[cr.id].orEmpty(), { onChange(draft.copy(overrides = draft.overrides + (cr.id to it.take(7)))) },
                            tr(R.string.grader_override, "max" to Grader.num(cr.max)), Modifier.weight(1f),
                            error = if (cr.id in eval.overridesInvalid) stringResource(R.string.grader_error_override) else null,
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                        )
                    }
                    KTextField(draft.notes[cr.id].orEmpty(), { onChange(draft.copy(notes = draft.notes + (cr.id to it.take(1000)))) }, stringResource(R.string.grader_note), singleLine = false)
                }
            }
            if (eval.incomplete) Text(stringResource(R.string.grader_incomplete), style = MaterialTheme.typography.bodySmall, color = c.warningFg, modifier = Modifier.padding(top = 6.dp))
        } else {
            KTextField(
                draft.points, { onChange(draft.copy(points = it.take(7))) }, tr(R.string.grader_points, "max" to Grader.num(max)),
                Modifier.padding(top = 8.dp),
                error = if (eval.pointsInvalid) stringResource(R.string.grader_error_points) else null,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
            )
        }
        val total = eval.total
        Text(
            if (total != null) tr(R.string.grader_total, "total" to Grader.num(total), "max" to Grader.num(max)) else tr(R.string.grader_totalNone, "max" to Grader.num(max)),
            style = MaterialTheme.typography.headlineSmall, color = c.primary, modifier = Modifier.padding(top = 12.dp),
        )
        KTextField(draft.comment, { onChange(draft.copy(comment = it.take(2000))) }, stringResource(R.string.grader_comment), Modifier.padding(top = 8.dp), singleLine = false, minLines = 3)
    }
}

