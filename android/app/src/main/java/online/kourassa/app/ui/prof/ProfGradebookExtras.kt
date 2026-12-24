package online.kourassa.app.ui.prof

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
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
import online.kourassa.app.api.BookColumn
import online.kourassa.app.api.ClassDataApi
import online.kourassa.app.api.Choice
import online.kourassa.app.api.ColumnForm
import online.kourassa.app.api.Gradebook
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.grade.Grader
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.DangerButton
import online.kourassa.app.ui.kit.FilterPill
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionHeader
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.student.Picker
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private fun readinessLabel(r: String) = when (r) {
    "ready" -> R.string.gradebook_readiness_ready
    "check" -> R.string.gradebook_readiness_check
    "empty" -> R.string.gradebook_readiness_empty
    "to_grade" -> R.string.gradebook_readiness_to_grade
    else -> R.string.gradebook_readiness_pending
}

private fun readinessTone(r: String) = when (r) {
    "ready" -> Tone.Success
    "check" -> Tone.Warning
    "to_grade" -> Tone.Brand
    else -> Tone.Neutral
}

/** A column's points as typed (web pointsOf): over 0, at most 1000, two decimals at most; null otherwise. */
private fun columnPoints(text: String): Double? {
    val n = Grader.numberOf(text) ?: return null
    return if (n > 0 && n <= 1000 && kotlin.math.abs(n * 100 - Math.round(n * 100)) < 1e-6) n else null
}

/** The columns that can take a rattrapage (web replaceable): a manual column or a closed quiz, not a rattrapage, without one yet. */
private fun replaceableOf(columns: List<BookColumn>): List<BookColumn> {
    val taken = columns.mapNotNull { it.replacesId }.toSet()
    return columns.filter { it.replacesId == null && it.id !in taken && (it.kind == "manual" || it.state == "closed") }
}

/** Midnight of [day] (`YYYY-MM-DD`) in [zone], as the instant the server takes; null when not a date. */
private fun dayStartIso(day: String, zone: String?): String? {
    if (!Regex("""\d{4}-\d{2}-\d{2}""").matches(day)) return null
    val tz = zone?.let { java.util.TimeZone.getTimeZone(it) } ?: java.util.TimeZone.getDefault()
    val d = runCatching { java.text.SimpleDateFormat("yyyy-MM-dd", java.util.Locale.ROOT).apply { timeZone = tz; isLenient = false }.parse(day) }.getOrNull() ?: return null
    return java.text.SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss'Z'", java.util.Locale.ROOT).apply { timeZone = java.util.TimeZone.getTimeZone("UTC") }.format(d)
}

/** What the gradebook extras just did, for the banner. */
private sealed interface BookNotice {
    data class Published(val count: Int, val students: Int) : BookNotice
    data class Message(@androidx.annotation.StringRes val res: Int, val title: String = "") : BookNotice
}

/**
 * The gradebook actions ProfGradebookTab lacks (web Gradebook.tsx): publish
 * or count several columns at once (with the readiness of each and the
 * ungraded work to confirm), withdraw a publication or take a column out of
 * the gradebook after a confirmation, leave a column out of the averages,
 * edit or delete a manual column, and add a column as the rattrapage of
 * another. [onChanged] tells the tab to read the gradebook again.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ProfGradebookExtras(graph: AppGraph, klass: SchoolClass, readOnly: Boolean, onChanged: () -> Unit, live: Int = 0) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val api = remember(graph) { ClassDataApi(graph.http) }
    val zone = graph.session.account?.activeOrgTimezone
    var tick by remember { mutableIntStateOf(0) }
    val loaded = rememberLoaded(klass.id, refresh = live + tick) { graph.gradebookApi.book(klass.id) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<BookNotice?>(null) }
    var bulk by remember { mutableStateOf<String?>(null) }
    var acting by remember { mutableStateOf<BookColumn?>(null) }
    var confirm by remember { mutableStateOf<Pair<String, BookColumn>?>(null) }
    var form by remember { mutableStateOf<BookColumn?>(null) }
    var adding by remember { mutableStateOf(false) }
    val book = loaded.value
    fun changed(n: BookNotice?) {
        failure = null
        notice = n
        tick++
        onChanged()
    }
    fun perform(block: suspend () -> ApiResult<*>, n: BookNotice?) {
        scope.launch {
            val r = block()
            if (r is ApiResult.Ok) changed(n) else { failure = r; tick++ }
        }
    }
    if (book == null) return
    KCard(Modifier.fillMaxWidth().testTag("prof-gradebook-extras")) {
        SectionHeader(stringResource(R.string.classdata_gradebook_columns))
        ErrorText.text(failure, ClassDataApi.GRADEBOOK_ERRORS)?.let { Banner(it, Tone.Danger, Modifier.padding(top = 6.dp), onDismiss = { failure = null }) }
        notice?.let { n ->
            val text = when (n) {
                is BookNotice.Published -> trp(R.plurals.gradebook_publish_done, n.count, "students" to n.students)
                is BookNotice.Message -> tr(n.res, "title" to n.title)
            }
            Banner(text, Tone.Success, Modifier.padding(top = 6.dp), onDismiss = { notice = null })
        }
        if (!readOnly) {
            val drafts = book.columns.count { it.publishedAt == null }
            val provisional = book.columns.count { it.finalAt == null }
            FlowRow(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                PrimaryButton(stringResource(R.string.gradebook_publish_open), onClick = { bulk = "publish" }, enabled = drafts > 0, icon = R.drawable.ic_send)
                SecondaryButton(stringResource(R.string.gradebook_final_open), onClick = { bulk = "finalize" }, enabled = provisional > 0, icon = R.drawable.ic_check)
                GhostButton(stringResource(R.string.gradebook_addColumn), onClick = { adding = true })
            }
            if (drafts > 0) Text(trp(R.plurals.gradebook_publish_count, drafts), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 4.dp))
        }
        for (col in book.columns) {
            online.kourassa.app.ui.kit.KRow(
                col.title,
                subtitle = listOfNotNull(
                    col.replacesId?.let { r -> book.columns.firstOrNull { it.id == r }?.let { tr(R.string.gradebook_column_replacedIs, "title" to it.title) } },
                    if (col.excluded) stringResource(R.string.gradebook_excludedHint) else null,
                ).joinToString(" · ").ifEmpty { null },
                onClick = if (readOnly) null else ({ acting = col }),
            ) {
                StatusChip(stringResource(if (col.publishedAt != null) R.string.gradebook_publish_published else R.string.gradebook_publish_draft), if (col.publishedAt != null) Tone.Success else Tone.Neutral)
                StatusChip(stringResource(if (col.finalAt != null) R.string.gradebook_final_final else R.string.gradebook_final_provisional), if (col.finalAt != null) Tone.Neutral else Tone.Warning)
            }
        }
    }
    acting?.let { col ->
        val editable = col.kind == "manual" && col.labId == null
        AlertDialog(
            onDismissRequest = { acting = null },
            title = { Text(col.title) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (editable) SecondaryButton(stringResource(R.string.gradebook_column_editTitle), onClick = { acting = null; form = col }, modifier = Modifier.fillMaxWidth())
                    if (col.replacesId == null) {
                        SecondaryButton(
                            stringResource(if (col.excluded) R.string.classdata_gradebook_include else R.string.gradebook_exclude),
                            onClick = {
                                acting = null
                                val to = !col.excluded
                                perform({ api.setExcluded(klass.id, col.id, to) }, BookNotice.Message(if (to) R.string.gradebook_excludeDone else R.string.gradebook_includeDone, col.title))
                            },
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                    if (col.publishedAt != null) GhostButton(stringResource(R.string.gradebook_publish_withdraw), onClick = { acting = null; confirm = "unpublish" to col })
                    if (col.finalAt != null) GhostButton(stringResource(R.string.gradebook_final_remove), onClick = { acting = null; confirm = "unfinalize" to col })
                }
            },
            confirmButton = { GhostButton(stringResource(R.string.common_close), onClick = { acting = null }) },
            containerColor = c.surface,
        )
    }
    confirm?.let { (action, col) ->
        val withdraw = action == "unpublish"
        AlertDialog(
            onDismissRequest = { confirm = null },
            title = { Text(tr(if (withdraw) R.string.gradebook_publish_withdrawTitle else R.string.gradebook_final_removeTitle, "title" to col.title)) },
            text = { Text(stringResource(if (withdraw) R.string.gradebook_publish_withdrawBody else R.string.gradebook_final_removeBody)) },
            confirmButton = {
                DangerButton(stringResource(if (withdraw) R.string.gradebook_publish_withdraw else R.string.gradebook_final_remove), onClick = {
                    confirm = null
                    perform({ api.act(klass.id, action, listOf(col.id)) }, BookNotice.Message(if (withdraw) R.string.gradebook_publish_withdrawn else R.string.gradebook_final_removed))
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { confirm = null }) },
            containerColor = c.surface,
        )
    }
    bulk?.let { mode ->
        BulkDialog(mode, book, onDismiss = { bulk = null }) { ids, confirmed ->
            scope.launch {
                when (val r = api.act(klass.id, mode, ids, confirmed)) {
                    is ApiResult.Ok -> {
                        bulk = null
                        changed(if (mode == "publish") BookNotice.Published(r.value.published, r.value.notified) else BookNotice.Message(R.string.gradebook_final_added))
                    }
                    else -> { bulk = null; failure = r; tick++ }
                }
            }
        }
    }
    if (adding || form != null) {
        ColumnDialog(book, form, zone, onDismiss = { adding = false; form = null }, onDelete = { col ->
            adding = false
            form = null
            perform({ api.deleteColumn(klass.id, col.id) }, null)
        }) { input ->
            val editing = form
            scope.launch {
                val r = if (editing != null) api.updateColumn(klass.id, editing.id, input) else api.createColumn(klass.id, input)
                if (r is ApiResult.Ok) { adding = false; form = null; changed(null) } else failure = r
            }
        }
    }
}

/**
 * Publish (to the students) or count (into the averages) several columns
 * (web PublishDialog): the drafts or provisional columns, all ticked, a
 * "ready only" filter, and the work still to grade to confirm first.
 */
@Composable
private fun BulkDialog(mode: String, book: Gradebook, onDismiss: () -> Unit, onSubmit: (List<String>, Boolean) -> Unit) {
    val c = KTheme.colors
    val fin = mode == "finalize"
    val drafts = book.columns.filter { if (fin) it.finalAt == null else it.publishedAt == null }
    var readyOnly by remember { mutableStateOf(false) }
    val picked = remember { mutableStateMapOf<String, Boolean>().apply { drafts.forEach { put(it.id, true) } } }
    var confirmed by remember { mutableStateOf(false) }
    val shown = if (readyOnly) drafts.filter { it.readiness == "ready" } else drafts
    val ids = shown.filter { picked[it.id] == true }.map { it.id }
    val waiting = shown.filter { picked[it.id] == true && it.toGrade > 0 }
    val blocked = waiting.isNotEmpty() && !confirmed
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(if (fin) R.string.gradebook_final_open else R.string.gradebook_publish_title)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(if (fin) R.string.gradebook_final_lead else R.string.gradebook_publish_lead), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                if (!fin) Text(stringResource(R.string.gradebook_publish_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    FilterPill("${stringResource(R.string.gradebook_publish_filterReady)} ${drafts.count { it.readiness == "ready" }}", readyOnly, { readyOnly = true })
                    FilterPill("${stringResource(R.string.gradebook_publish_filterAll)} ${drafts.size}", !readyOnly, { readyOnly = false })
                }
                if (shown.isEmpty()) Text(stringResource(R.string.gradebook_publish_noneReady), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
                for (col in shown) {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        Checkbox(checked = picked[col.id] == true, onCheckedChange = { picked[col.id] = it })
                        Column(Modifier.weight(1f)) {
                            Text(col.title, style = MaterialTheme.typography.bodyMedium, color = c.fg)
                            val hint = trp(R.plurals.gradebook_publish_graded, col.graded) + if (col.toGrade > 0) " · " + trp(R.plurals.gradebook_publish_toGrade, col.toGrade) else ""
                            Text(hint, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        }
                        StatusChip(stringResource(readinessLabel(col.readiness)), readinessTone(col.readiness))
                    }
                }
                if (waiting.isNotEmpty()) {
                    Banner(trp(R.plurals.gradebook_publish_toGrade, waiting.sumOf { it.toGrade }) + " — " + stringResource(R.string.gradebook_publish_ungraded), Tone.Warning)
                    for (col in waiting) Text("${col.title} : " + trp(R.plurals.gradebook_publish_toGrade, col.toGrade), style = MaterialTheme.typography.bodySmall, color = c.fg)
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(checked = confirmed, onCheckedChange = { confirmed = it })
                        Text(stringResource(if (fin) R.string.gradebook_final_confirmUngraded else R.string.gradebook_publish_confirmUngraded), style = MaterialTheme.typography.bodyMedium, color = c.fg)
                    }
                }
            }
        },
        confirmButton = {
            PrimaryButton(
                if (fin) stringResource(R.string.gradebook_final_open) else trp(R.plurals.gradebook_publish_submit, ids.size),
                onClick = { onSubmit(ids, waiting.isNotEmpty() && confirmed) },
                enabled = ids.isNotEmpty() && !blocked,
            )
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = c.surface,
    )
}

/** A manual column's form (web ColumnDialog): a new one (possibly a rattrapage), or an existing one with its delete. */
@Composable
private fun ColumnDialog(book: Gradebook, column: BookColumn?, zone: String?, onDismiss: () -> Unit, onDelete: (BookColumn) -> Unit, onSave: (ColumnForm) -> Unit) {
    val c = KTheme.colors
    var title by remember { mutableStateOf(column?.title.orEmpty()) }
    var category by remember { mutableStateOf(column?.categoryId.orEmpty()) }
    var points by remember { mutableStateOf(Grader.num(column?.maxPoints ?: 20.0)) }
    var day by remember { mutableStateOf(Dates.parse(column?.closesAt)?.let { wallClock(it, zone).first }.orEmpty()) }
    var replaces by remember { mutableStateOf(column?.replacesId.orEmpty()) }
    var tried by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf(false) }
    val rattrapage = replaces.isNotEmpty()
    val candidates = if (column == null) replaceableOf(book.columns) else emptyList()
    val max = columnPoints(points)
    val closes = if (rattrapage || day.isBlank()) null else dayStartIso(day.trim(), zone)
    val badDay = !rattrapage && day.isNotBlank() && closes == null
    val tz = zone ?: java.util.TimeZone.getDefault().id
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(if (column != null) R.string.gradebook_column_editTitle else R.string.gradebook_column_addTitle)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                KTextField(title, { title = it.take(200) }, stringResource(R.string.gradebook_column_title), hint = stringResource(R.string.gradebook_column_titlePlaceholder), error = if (tried && title.isBlank()) stringResource(R.string.gradebook_error_title) else null)
                if (column == null && candidates.isNotEmpty()) {
                    Picker(stringResource(R.string.gradebook_column_replaces), candidates.map { Choice(it.id, it.title) }, replaces, stringResource(R.string.gradebook_column_replacesNone), enabled = true) { replaces = it }
                }
                if (!rattrapage) {
                    Picker(stringResource(R.string.quizzes_field_category), book.categories.map { Choice(it.id, it.name) }, category, stringResource(R.string.quizzes_field_categoryUnset), enabled = true) { category = it }
                    if (category.isEmpty()) Text(stringResource(R.string.gradebook_column_noCategoryHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                }
                KTextField(points, { points = it.take(7) }, stringResource(R.string.gradebook_column_points), error = if (tried && max == null) stringResource(R.string.gradebook_error_points) else null, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal))
                if (!rattrapage) {
                    KTextField(day, { day = it.take(10) }, tr(R.string.gradebook_column_date, "zone" to tz), hint = if (badDay) null else stringResource(R.string.gradebook_column_dateHint), error = if (badDay) stringResource(R.string.gradebook_error_date) else null)
                }
                if (column == null) Text(stringResource(R.string.gradebook_column_draftNote), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                if (column != null) DangerButton(stringResource(R.string.common_delete), onClick = { deleting = true })
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(if (column != null) R.string.common_save else R.string.gradebook_addColumn), onClick = {
                tried = true
                if (title.isNotBlank() && max != null && !badDay) {
                    onSave(ColumnForm(title.trim(), if (rattrapage) null else category.ifEmpty { null }, max, closes, if (column == null && rattrapage) replaces else null))
                }
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = c.surface,
    )
    if (deleting && column != null) {
        AlertDialog(
            onDismissRequest = { deleting = false },
            title = { Text(tr(R.string.gradebook_column_deleteTitle, "title" to column.title)) },
            text = { Text(stringResource(R.string.gradebook_column_deleteBody)) },
            confirmButton = { DangerButton(stringResource(R.string.common_delete), onClick = { deleting = false; onDelete(column) }) },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { deleting = false }) },
            containerColor = c.surface,
        )
    }
}
