package online.kourassa.app.ui.prof

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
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
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.BookCell
import online.kourassa.app.api.BookColumn
import online.kourassa.app.api.BookStudent
import online.kourassa.app.api.ColumnInput
import online.kourassa.app.api.Gradebook
import online.kourassa.app.api.GradebookApi
import online.kourassa.app.api.OverrideInput
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.grade.Grader
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberFileOpener
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.Segmented
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private val COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

private enum class BookView { Columns, Students, Grid }

/** A cell as shown: its grade on 20, or the short word for its state. */
@Composable
internal fun cellText(cell: BookCell?): String = when {
    cell == null -> "—"
    cell.outside -> stringResource(R.string.gradebook_outsideShort)
    cell.status == "excused" -> stringResource(R.string.gradebook_excusedShort)
    cell.status == "missing" -> stringResource(R.string.gradebook_missingShort) + " 0"
    cell.toGrade -> stringResource(R.string.gradebook_toGradeShort)
    cell.value != null -> Grader.num(Grader.round2(cell.value)) + if (cell.overridden) "*" else ""
    else -> "—"
}

/**
 * The class's gradebook (web: the Gradebook tab): the numbers, each column
 * with its publication and whether it counts, each student's final grade,
 * and a grid; a tap on a cell types a grade or sets an override.
 */
@Composable
fun ProfGradebookTab(graph: AppGraph, klass: SchoolClass, live: Int, readOnly: Boolean) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val open = rememberFileOpener(graph)
    val loaded = rememberLoaded(klass.id, refresh = live) { graph.gradebookApi.book(klass.id) }
    var book by remember(klass.id) { mutableStateOf<Gradebook?>(null) }
    var view by rememberSaveable(klass.id) { mutableStateOf(BookView.Columns) }
    var query by rememberSaveable(klass.id) { mutableStateOf("") }
    var column by rememberSaveable(klass.id) { mutableStateOf<String?>(null) }
    var student by rememberSaveable(klass.id) { mutableStateOf<String?>(null) }
    var editing by remember { mutableStateOf<Pair<BookStudent, BookColumn>?>(null) }
    var adding by remember { mutableStateOf(false) }
    var confirmPublish by remember { mutableStateOf<Pair<String, String>?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val lang = if (androidx.compose.ui.platform.LocalConfiguration.current.locales[0].language == "ar") "ar" else "fr"
    val g = book ?: loaded.value
    androidx.compose.runtime.LaunchedEffect(loaded.value) { book = null }
    fun act(action: String, id: String, confirm: Boolean = false) {
        scope.launch {
            when (val r = graph.gradebookApi.act(klass.id, action, listOf(id), confirm)) {
                is ApiResult.Ok -> { book = r.value; failure = null }
                is ApiResult.HttpError -> if (r.code == "ungraded_work" && !confirm) confirmPublish = action to id else failure = r
                else -> failure = r
            }
        }
    }
    val colId = column
    val stuId = student
    if (g != null && colId != null) {
        val col = g.columns.firstOrNull { it.id == colId }
        if (col != null) {
            BackHandler { column = null }
            val j = g.columns.indexOf(col)
            Column(Modifier.fillMaxSize()) {
                BackHeader(col.title, "/ ${Grader.num(col.maxPoints)}", { column = null })
                LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    items(g.students, key = { it.memberId }) { s ->
                        CellRow(s.name, s.cells.getOrNull(j), COLUMN, if (readOnly) null else ({ editing = s to col }))
                    }
                }
            }
            return
        }
    }
    if (g != null && stuId != null) {
        val s = g.students.firstOrNull { it.memberId == stuId }
        if (s != null) {
            BackHandler { student = null }
            Column(Modifier.fillMaxSize()) {
                BackHeader(s.name, finalLine(s, g), { student = null })
                LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    items(g.columns.indices.toList(), key = { g.columns[it].id }) { j ->
                        val col = g.columns[j]
                        CellRow(col.title, s.cells.getOrNull(j), COLUMN, if (readOnly) null else ({ editing = s to col }))
                    }
                }
            }
            return
        }
    }
    LoadedContent(loaded) { _ ->
        val b = g ?: return@LoadedContent
        Column(Modifier.fillMaxSize().testTag("prof-gradebook")) {
            Column(COLUMN.padding(horizontal = 16.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Kpis(b)
                ErrorText.text(failure, GradebookApi.ERRORS)?.let { Banner(it, Tone.Danger) }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    SecondaryButton(stringResource(R.string.gradebook_export), onClick = { open(graph.gradebookApi.exportPath(klass.id, "xlsx", lang), "${klass.title}.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet") }, icon = R.drawable.ic_download)
                    GhostButton(stringResource(R.string.gradebook_exportCsv), onClick = { open(graph.gradebookApi.exportPath(klass.id, "csv", lang), "${klass.title}.csv", "text/csv") })
                    if (!readOnly) GhostButton(stringResource(R.string.gradebook_addColumn), onClick = { adding = true })
                }
                Segmented(listOf(BookView.Columns to stringResource(R.string.gradebook_view_book), BookView.Students to stringResource(R.string.qres_students_title), BookView.Grid to stringResource(R.string.grader_tabs_grid)), view, { view = it })
            }
            if (b.columns.isEmpty()) {
                EmptyState(stringResource(R.string.gradebook_empty), body = stringResource(R.string.gradebook_emptyHint), icon = R.drawable.ic_grades)
                return@Column
            }
            when (view) {
                BookView.Columns -> LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    item(key = "extras") { ProfGradebookExtras(graph, klass, readOnly, onChanged = { loaded.reload() }, live = live) }
                    items(b.columns, key = { it.id }) { col -> ColumnCard(col, readOnly, COLUMN, onOpen = { column = col.id }, onAct = { action -> act(action, col.id) }) }
                }
                BookView.Students -> {
                    KTextField(query, { query = it }, stringResource(R.string.gradebook_search), COLUMN.padding(horizontal = 16.dp))
                    val shown = b.students.filter { query.isBlank() || it.name.contains(query.trim(), true) }
                    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                        if (shown.isEmpty()) item(key = "none") { Text(stringResource(R.string.gradebook_noMatch), color = c.fgMuted) }
                        items(shown, key = { it.memberId }) { s ->
                            KCard(COLUMN, contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp), onClick = { student = s.memberId }, onClickLabel = s.name) {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    Text(s.name, Modifier.weight(1f), style = MaterialTheme.typography.bodyLarge, color = c.fg)
                                    Text(s.finalRounded?.let(Grader::num) ?: "—", style = MaterialTheme.typography.titleMedium, color = if (s.passed == false) c.dangerFg else c.fg)
                                    s.passed?.let { StatusChip(stringResource(if (it) R.string.gradebook_validated else R.string.gradebook_notValidated), if (it) Tone.Success else Tone.Danger) }
                                }
                            }
                        }
                    }
                }
                BookView.Grid -> Grid(b, readOnly) { s, col -> editing = s to col }
            }
        }
    }
    editing?.let { (s, col) ->
        val b = g ?: return@let
        val cell = s.cells.getOrNull(b.columns.indexOf(col))
        CellDialog(s, col, cell, onDismiss = { editing = null }) { op ->
            scope.launch {
                val r = when (op) {
                    is CellOp.Grade -> graph.gradebookApi.setGrade(klass.id, col.id, s.memberId, op.value)
                    is CellOp.Override -> graph.gradebookApi.setOverride(klass.id, col.id, s.memberId, op.input)
                    CellOp.Remove -> graph.gradebookApi.removeOverride(klass.id, col.id, s.memberId)
                }
                when (r) {
                    is ApiResult.Ok -> { editing = null; failure = null; book = GradebookApi.merge(b, r.value) ?: run { loaded.reload(); null } }
                    else -> failure = r
                }
            }
        }
    }
    confirmPublish?.let { (action, id) ->
        AlertDialog(
            onDismissRequest = { confirmPublish = null },
            title = { Text(stringResource(R.string.apage_publish_confirmTitle)) },
            text = { Text(stringResource(R.string.apage_publish_confirmBody)) },
            confirmButton = { PrimaryButton(stringResource(R.string.gradebook_publish_confirmUngraded), onClick = { confirmPublish = null; act(action, id, true) }) },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { confirmPublish = null }) },
            containerColor = c.surface,
        )
    }
    if (adding) AddColumnDialog(graph, klass, onDismiss = { adding = false }) { nb -> adding = false; book = nb }
}

@Composable
private fun finalLine(s: BookStudent, g: Gradebook): String =
    stringResource(R.string.gradebook_finalGrade) + " : " + (s.finalRounded?.let(Grader::num) ?: "—") + " / " + Grader.num(g.rules.scale)

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Kpis(b: Gradebook) {
    val s = b.summary
    // The redesign: four small figures in one row (average, validated, to grade, drafts).
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        online.kourassa.app.ui.kit.StatTile(s.classAverage?.let { Grader.num(Grader.round2(it)) } ?: "—", stringResource(R.string.gradebook_kpi_average), Modifier.weight(1f), Tone.Brand)
        online.kourassa.app.ui.kit.StatTile("${s.validated}/${s.withFinal}", stringResource(R.string.gradebook_kpi_validated), Modifier.weight(1f), Tone.Success)
        online.kourassa.app.ui.kit.StatTile(s.toGrade.toString(), stringResource(R.string.gradebook_kpi_toGrade), Modifier.weight(1f), Tone.Warning)
        online.kourassa.app.ui.kit.StatTile(s.drafts.toString(), stringResource(R.string.gradebook_kpi_drafts), Modifier.weight(1f))
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ColumnCard(col: BookColumn, readOnly: Boolean, modifier: Modifier, onOpen: () -> Unit, onAct: (String) -> Unit) {
    val c = KTheme.colors
    KCard(modifier, contentPadding = PaddingValues(14.dp), onClick = onOpen, onClickLabel = col.title) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(col.title, Modifier.weight(1f), style = MaterialTheme.typography.titleMedium, color = c.fg)
            StatusChip(stringResource(if (col.publishedAt != null) R.string.gradebook_phone_published else R.string.gradebook_phone_draft), if (col.publishedAt != null) Tone.Success else Tone.Neutral)
        }
        val kind = stringResource(
            when {
                col.kind == "quiz" -> R.string.gradebook_quiz
                col.labId != null -> R.string.gradebook_lab
                col.presentation -> R.string.gradebook_kind_presentation
                col.replacesId != null -> R.string.gradebook_kind_rattrapage
                else -> R.string.gradebook_kind_manual
            },
        )
        val meta = listOfNotNull(kind, "/ ${Grader.num(col.maxPoints)}", col.mean?.let { tr(R.string.gradebook_mean, "mean" to Grader.num(Grader.round2(it))) }, if (col.toGrade > 0) tr(R.string.gradebook_phone_toGrade, "count" to col.toGrade) else null).joinToString(" · ")
        val finalText = stringResource(if (col.finalAt != null) R.string.gradebook_final_final else R.string.gradebook_final_provisional)
        Text(
            androidx.compose.ui.text.buildAnnotatedString {
                append("$meta · ")
                pushStyle(androidx.compose.ui.text.SpanStyle(fontWeight = androidx.compose.ui.text.font.FontWeight.Bold, color = if (col.finalAt != null) c.successFg else c.warningFg))
                append(finalText)
                pop()
            },
            style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 4.dp),
        )
        if (!readOnly) {
            Row(Modifier.padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (col.publishedAt == null) online.kourassa.app.ui.kit.PrimaryButton(stringResource(R.string.gradebook_phone_publishColumn), onClick = { onAct("publish") }, modifier = Modifier.weight(1f))
                else SecondaryButton(stringResource(R.string.gradebook_publish_withdraw), onClick = { onAct("unpublish") }, modifier = Modifier.weight(1f))
                if (col.finalAt == null) SecondaryButton(stringResource(R.string.gradebook_final_switch), onClick = { onAct("finalize") }, modifier = Modifier.weight(1f))
                else SecondaryButton(stringResource(R.string.gradebook_final_remove), onClick = { onAct("unfinalize") }, modifier = Modifier.weight(1f))
            }
        }
    }
}

@Composable
private fun CellRow(label: String, cell: BookCell?, modifier: Modifier, onClick: (() -> Unit)?) {
    val c = KTheme.colors
    KCard(modifier, contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp), onClick = onClick, onClickLabel = label) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(label, Modifier.weight(1f), style = MaterialTheme.typography.bodyLarge, color = c.fg)
            cell?.points?.let { Text("(${Grader.num(it)})", style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
            Text(cellText(cell), style = MaterialTheme.typography.titleMedium, color = if ((cell?.value ?: 20.0) < 10 && cell?.status == "graded") c.dangerFg else c.fg)
        }
        cell?.reason?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
    }
}

/** The grid: names down, columns across (scrolls sideways), the final at the end. */
@Composable
private fun Grid(b: Gradebook, readOnly: Boolean, onCell: (BookStudent, BookColumn) -> Unit) {
    val c = KTheme.colors
    val h = rememberScrollState()
    LazyColumn(Modifier.fillMaxSize().padding(horizontal = 8.dp)) {
        item(key = "head") {
            Row(Modifier.horizontalScroll(h)) {
                GridCell(stringResource(R.string.qres_students_title), 140, true)
                for (col in b.columns) GridCell(col.title, 84, true)
                GridCell(stringResource(R.string.gradebook_final), 84, true)
            }
        }
        items(b.students, key = { it.memberId }) { s ->
            Row(Modifier.horizontalScroll(h)) {
                GridCell(s.name, 140, false)
                b.columns.forEachIndexed { j, col ->
                    val cell = s.cells.getOrNull(j)
                    GridCell(cellText(cell), 84, false, if (readOnly) null else ({ onCell(s, col) }), alert = cell?.status == "graded" && (cell.value ?: 20.0) < 10)
                }
                GridCell(s.finalRounded?.let(Grader::num) ?: "—", 84, true, alert = s.passed == false)
            }
        }
    }
}

@Composable
private fun GridCell(text: String, width: Int, strong: Boolean, onClick: (() -> Unit)? = null, alert: Boolean = false) {
    val c = KTheme.colors
    var m = Modifier.width(width.dp).height(44.dp).border(0.5.dp, c.border)
    if (onClick != null) m = m.clickable(role = Role.Button, onClick = onClick)
    Box(m.padding(horizontal = 6.dp), contentAlignment = Alignment.CenterStart) {
        Text(
            text, maxLines = 2, overflow = TextOverflow.Ellipsis, textAlign = TextAlign.Start,
            style = if (strong) MaterialTheme.typography.labelMedium else MaterialTheme.typography.bodySmall,
            color = if (alert) c.dangerFg else c.fg,
        )
    }
}

private sealed interface CellOp {
    data class Grade(val value: Double?) : CellOp
    data class Override(val input: OverrideInput) : CellOp
    data object Remove : CellOp
}

@Composable
private fun CellDialog(s: BookStudent, col: BookColumn, cell: BookCell?, onDismiss: () -> Unit, onDone: (CellOp) -> Unit) {
    val c = KTheme.colors
    val canType = col.typed && cell?.overridden != true
    var override by remember { mutableStateOf(!canType) }
    var entry by remember { mutableStateOf(cell?.points?.let(Grader::num).orEmpty()) }
    var excused by remember { mutableStateOf(cell?.status == "excused" && cell.overridden) }
    var value by remember { mutableStateOf(if (cell?.overridden == true) cell.value?.let(Grader::num).orEmpty() else "") }
    var reason by remember { mutableStateOf(cell?.reason.orEmpty()) }
    val num = KeyboardOptions(keyboardType = KeyboardType.Decimal)
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(if (override) tr(R.string.gradebook_override_title, "name" to s.name, "column" to col.title) else tr(R.string.gradebook_entry, "name" to s.name, "column" to col.title, "max" to Grader.num(col.maxPoints))) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                if (canType) Segmented(listOf(false to stringResource(R.string.gradebook_kind_manual), true to stringResource(R.string.gradebook_override_open)), override, { override = it })
                if (!override) {
                    val bad = Grader.entryOf(entry, col.maxPoints)?.isNaN() == true
                    KTextField(entry, { entry = it.take(7) }, tr(R.string.grader_points, "max" to Grader.num(col.maxPoints)), error = if (bad) tr(R.string.gradebook_error_entry, "max" to Grader.num(col.maxPoints)) else null, keyboardOptions = num)
                } else {
                    Segmented(listOf(false to stringResource(R.string.gradebook_override_modeValue), true to stringResource(R.string.gradebook_override_modeExcused)), excused, { excused = it })
                    if (!excused) KTextField(value, { value = it.take(7) }, tr(R.string.gradebook_override_value, "max" to "20"), keyboardOptions = num)
                    KTextField(reason, { reason = it.take(500) }, stringResource(R.string.gradebook_override_reason), hint = stringResource(R.string.gradebook_override_reasonHint), singleLine = false)
                    if (cell?.overridden == true) GhostButton(stringResource(R.string.gradebook_override_remove), onClick = { onDone(CellOp.Remove) })
                }
            }
        },
        confirmButton = {
            if (!override) {
                val e = Grader.entryOf(entry, col.maxPoints)
                PrimaryButton(stringResource(R.string.common_save), enabled = e?.isNaN() != true, onClick = { onDone(CellOp.Grade(e)) })
            } else {
                val v = Grader.entryOf(value, 20.0)
                PrimaryButton(stringResource(R.string.common_save), enabled = reason.isNotBlank() && (excused || (v != null && !v.isNaN())), onClick = {
                    onDone(CellOp.Override(OverrideInput(if (excused) null else v, excused, reason.trim())))
                })
            }
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = c.surface,
    )
}

@Composable
private fun AddColumnDialog(graph: AppGraph, klass: SchoolClass, onDismiss: () -> Unit, onAdded: (Gradebook) -> Unit) {
    val scope = rememberCoroutineScope()
    var title by remember { mutableStateOf("") }
    var points by remember { mutableStateOf("20") }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.gradebook_column_addTitle)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                ErrorText.text(failure, GradebookApi.ERRORS)?.let { Banner(it, Tone.Danger) }
                KTextField(title, { title = it.take(200) }, stringResource(R.string.gradebook_column_title), hint = stringResource(R.string.gradebook_column_titlePlaceholder))
                KTextField(points, { points = it.take(7) }, stringResource(R.string.gradebook_column_points), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal))
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(R.string.common_create), enabled = title.isNotBlank() && Grader.numberOf(points) != null, onClick = {
                scope.launch {
                    when (val r = graph.gradebookApi.createColumn(klass.id, ColumnInput(title.trim(), null, Grader.numberOf(points) ?: 20.0, null))) {
                        is ApiResult.Ok -> onAdded(r.value)
                        else -> failure = r
                    }
                }
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}
