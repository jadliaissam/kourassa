package online.kourassa.app.ui.prof

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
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
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.AttendanceGrid
import online.kourassa.app.api.ClassDataApi
import online.kourassa.app.api.GridRow
import online.kourassa.app.api.GridSession
import online.kourassa.app.api.GroupInfo
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberFileOpener
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.FilterPill
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionHeader
import online.kourassa.app.ui.kit.StatTile
import online.kourassa.app.ui.student.statusLabel
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private val DATA_COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

/** A grid cell's letter as its record status (web attendance-api.ts CELL). */
private fun cellStatus(c: Char): String? = when (c) {
    'P' -> "present"
    'L' -> "late"
    'A' -> "absent"
    'E' -> "excused"
    else -> null
}

private fun statusLetter(status: String): Char = when (status) {
    "late" -> 'L'
    "absent" -> 'A'
    "excused" -> 'E'
    else -> 'P'
}

/** "22/12" in [zone] (the grid's column dates). */
private fun dayMonth(iso: String, zone: String?): String {
    val d = Dates.parse(iso) ?: return ""
    return java.text.SimpleDateFormat("dd/MM", java.util.Locale.getDefault()).apply { timeZone = zone?.let { java.util.TimeZone.getTimeZone(it) } ?: java.util.TimeZone.getDefault() }.format(d)
}

/** A rate (0 to 1) as "87 %", or a dash without any session (web attendance/rate.ts). */
internal fun ratePercent(r: Double?): String =
    if (r == null) "–" else java.text.NumberFormat.getPercentInstance(java.util.Locale.getDefault()).apply { maximumFractionDigits = 0 }.format(r)

/** The group pills of the attendance views: the whole class, then each group (web ClassAttendance.tsx group select). */
@Composable
private fun GroupPills(groups: List<GroupInfo>, group: String, onGroup: (String) -> Unit, modifier: Modifier = Modifier) {
    if (groups.isEmpty()) return
    Row(modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        FilterPill(stringResource(R.string.attendance_wholeClass), group.isEmpty(), { onGroup("") })
        for (g in groups) FilterPill("${stringResource(kindLabel(g.kind))} ${g.name}", group == g.id, { onGroup(g.id) })
    }
}

/** The exports of the grid (CSV, Excel), in the app's language, for the chosen group. */
@Composable
private fun AttendanceExports(graph: AppGraph, klass: SchoolClass, group: String) {
    val open = rememberFileOpener(graph)
    val api = remember(graph) { ClassDataApi(graph.http) }
    val lang = if (androidx.compose.ui.platform.LocalConfiguration.current.locales[0].language == "ar") "ar" else "fr"
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        SecondaryButton(stringResource(R.string.stats_exportXlsx), onClick = {
            open(api.attendanceExportPath(klass.id, "xlsx", group, lang), "${klass.title}.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
        }, icon = R.drawable.ic_download)
        GhostButton(stringResource(R.string.stats_exportCsv), onClick = { open(api.attendanceExportPath(klass.id, "csv", group, lang), "${klass.title}.csv", "text/csv") })
    }
}

/**
 * The students × sessions grid (web AttendanceGrid.tsx): one row per student,
 * one column per opened session (oldest first) with the counts under its
 * date; the names stay put while the sessions scroll sideways. A cell opens
 * the correction, and the cell updates at once.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun ProfAttendanceGrid(graph: AppGraph, klass: SchoolClass, groups: List<GroupInfo>, onBack: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val api = remember(graph) { ClassDataApi(graph.http) }
    val zone = graph.session.account?.activeOrgTimezone
    val readOnly = klass.archived || graph.session.account?.impersonating == true
    var group by rememberSaveable(klass.id) { mutableStateOf("") }
    val loaded = rememberLoaded(klass.id, group) { api.grid(klass.id, group) }
    var patched by remember(klass.id, group) { mutableStateOf<AttendanceGrid?>(null) }
    LaunchedEffect(loaded.value) { patched = null }
    var editing by remember { mutableStateOf<Pair<GridSession, GridRow>?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val h = rememberScrollState()
    Column(Modifier.fillMaxSize().testTag("prof-attendance-grid")) {
        BackHeader(stringResource(R.string.attendance_view_grid), klass.title, onBack)
        Column(DATA_COLUMN.padding(horizontal = 16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            GroupPills(groups, group, { group = it })
            AttendanceExports(graph, klass, group)
            ErrorText.text(failure, ClassDataApi.CORRECTION_ERRORS)?.let { Banner(it, Tone.Danger, onDismiss = { failure = null }) }
        }
        LoadedContent(loaded) { _ ->
            val g = patched ?: loaded.value ?: return@LoadedContent
            if (g.sessions.isEmpty() || g.students.isEmpty()) {
                EmptyState(stringResource(R.string.grid_empty), body = stringResource(R.string.grid_emptyHint), icon = R.drawable.ic_calendar)
                return@LoadedContent
            }
            val counts = g.sessions.indices.map { j ->
                var came = 0
                var expected = 0
                for (r in g.students) {
                    val ch = r.cells.getOrElse(j) { '.' }
                    if (ch == 'P' || ch == 'L') came++
                    if (ch != '.') expected++
                }
                came to expected
            }
            val label = stringResource(R.string.grid_label)
            LazyColumn(Modifier.fillMaxSize().padding(horizontal = 8.dp).semantics { contentDescription = label }, contentPadding = PaddingValues(top = 8.dp, bottom = 24.dp)) {
                if (g.truncated.sessions || g.truncated.students) {
                    item(key = "truncated") { Text(stringResource(R.string.grid_truncated), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(8.dp)) }
                }
                stickyHeader(key = "head") {
                    Row(Modifier.background(c.surface)) {
                        NameCell(stringResource(R.string.grid_student), strong = true, height = 56)
                        Row(Modifier.horizontalScroll(h)) {
                            g.sessions.forEachIndexed { j, s ->
                                Column(
                                    Modifier.width(48.dp).height(56.dp).border(0.5.dp, c.border).padding(2.dp),
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                    verticalArrangement = Arrangement.Center,
                                ) {
                                    Text(dayMonth(s.openedAt, zone), style = MaterialTheme.typography.labelSmall.copy(fontWeight = FontWeight.SemiBold), color = c.fg, maxLines = 1)
                                    Text(s.groupName.ifEmpty { "∗" }, style = MaterialTheme.typography.labelSmall, color = c.fgMuted, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                    Text("${counts[j].first}/${counts[j].second}", style = MaterialTheme.typography.labelSmall, color = c.fgMuted, maxLines = 1)
                                }
                            }
                        }
                    }
                }
                items(g.students, key = { it.memberId }) { r ->
                    Row {
                        NameCell(r.name, strong = false, height = 44)
                        Row(Modifier.horizontalScroll(h)) {
                            g.sessions.forEachIndexed { j, s ->
                                val ch = r.cells.getOrElse(j) { '.' }
                                GridMark(ch, r.name, s, zone, enabled = !readOnly && ch != '.') { editing = s to r }
                            }
                        }
                    }
                }
                item(key = "legend") { Text(stringResource(R.string.grid_legend), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(8.dp)) }
            }
        }
    }
    editing?.let { (s, r) ->
        val j = (patched ?: loaded.value)?.sessions?.indexOfFirst { it.id == s.id } ?: -1
        val was = cellStatus(r.cells.getOrElse(j) { '.' })
        GridCorrectDialog(r.name, was, onDismiss = { editing = null }) { status, reason ->
            scope.launch {
                when (val res = graph.profApi.correctRecord(klass.id, s.id, r.memberId, status, reason)) {
                    is ApiResult.Ok -> {
                        editing = null
                        failure = null
                        val g = patched ?: loaded.value
                        if (g != null && j >= 0) {
                            patched = g.copy(students = g.students.map { x ->
                                if (x.memberId != r.memberId || j >= x.cells.length) x
                                else x.copy(cells = x.cells.substring(0, j) + statusLetter(status) + x.cells.substring(j + 1))
                            })
                        }
                    }
                    else -> { editing = null; failure = res }
                }
            }
        }
    }
}

@Composable
private fun NameCell(text: String, strong: Boolean, height: Int) {
    val c = KTheme.colors
    Box(Modifier.width(120.dp).height(height.dp).background(c.surface).border(0.5.dp, c.border).padding(horizontal = 6.dp), contentAlignment = Alignment.CenterStart) {
        Text(
            text, maxLines = 2, overflow = TextOverflow.Ellipsis,
            style = if (strong) MaterialTheme.typography.labelMedium else MaterialTheme.typography.bodySmall,
            color = if (strong) c.fgMuted else c.fg,
        )
    }
}

/** One cell: the record's letter on its tone (web TONE), a dot while expected, empty when not concerned. */
@Composable
private fun GridMark(ch: Char, name: String, s: GridSession, zone: String?, enabled: Boolean, onClick: () -> Unit) {
    val c = KTheme.colors
    val (bg, fg) = when (ch) {
        'P' -> c.successSubtle to c.successFg
        'L' -> c.warningSubtle to c.warningFg
        'A' -> c.dangerSubtle to c.dangerFg
        'E' -> c.accentSubtle to c.accentFg
        else -> Color.Transparent to c.fgMuted
    }
    val text = when (ch) {
        'P' -> stringResource(R.string.grid_letter_P)
        'L' -> stringResource(R.string.grid_letter_L)
        'A' -> stringResource(R.string.grid_letter_A)
        'E' -> stringResource(R.string.grid_letter_E)
        '-' -> "·"
        else -> ""
    }
    val status = when {
        ch == '.' -> stringResource(R.string.grid_notConcerned)
        cellStatus(ch) != null -> stringResource(statusLabel(cellStatus(ch)!!))
        else -> stringResource(R.string.live_notYet)
    }
    val date = Dates.parse(s.openedAt)?.let { Dates.dateTime(it, zone) }.orEmpty()
    val label = tr(R.string.grid_cell, "name" to name, "date" to date, "status" to status)
    var m = Modifier.width(48.dp).height(44.dp).border(0.5.dp, c.border)
    if (enabled) m = m.clickable(role = Role.Button, onClickLabel = label, onClick = onClick)
    Box(m.semantics { contentDescription = label }, contentAlignment = Alignment.Center) {
        Box(Modifier.size(32.dp).background(bg, online.kourassa.app.ui.theme.Radii.Small), contentAlignment = Alignment.Center) {
            Text(text, style = MaterialTheme.typography.labelMedium.copy(fontWeight = FontWeight.SemiBold), color = fg, textAlign = TextAlign.Center)
        }
    }
}

/** A correction (web CorrectionModal.tsx): any status with a required reason (audited). */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun GridCorrectDialog(name: String, was: String?, onDismiss: () -> Unit, onSave: (String, String) -> Unit) {
    var status by remember { mutableStateOf(was ?: "present") }
    var reason by remember { mutableStateOf("") }
    val same = status == was
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(tr(R.string.correction_title, "name" to name)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(stringResource(R.string.correction_status), style = MaterialTheme.typography.labelLarge, color = KTheme.colors.fgMuted)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    for (st in listOf("present", "late", "absent", "excused")) {
                        if (st == status) PrimaryButton(stringResource(statusLabel(st)), onClick = {}) else SecondaryButton(stringResource(statusLabel(st)), onClick = { status = st })
                    }
                }
                if (same) Text(stringResource(R.string.correction_error_sameStatus), style = MaterialTheme.typography.bodySmall, color = KTheme.colors.dangerFg)
                KTextField(reason, { reason = it.take(500) }, stringResource(R.string.correction_reason), singleLine = false, minLines = 2)
            }
        },
        confirmButton = { PrimaryButton(stringResource(R.string.common_save), onClick = { onSave(status, reason.trim()) }, enabled = reason.isNotBlank() && !same) },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

/**
 * Attendance stats (web AttendanceStats.tsx): the class's rate and each
 * group's, the absences of the latest closed sessions (bars or a table),
 * each student's totals sorted by name or rate, and the exports.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ProfAttendanceStats(graph: AppGraph, klass: SchoolClass, groups: List<GroupInfo>, onBack: () -> Unit) {
    val c = KTheme.colors
    val api = remember(graph) { ClassDataApi(graph.http) }
    val zone = graph.session.account?.activeOrgTimezone
    var group by rememberSaveable(klass.id) { mutableStateOf("") }
    var byRate by rememberSaveable(klass.id) { mutableStateOf(false) }
    var table by rememberSaveable(klass.id) { mutableStateOf(false) }
    val loaded = rememberLoaded(klass.id, group) { api.stats(klass.id, group) }
    Column(Modifier.fillMaxSize().testTag("prof-attendance-stats")) {
        BackHeader(stringResource(R.string.attendance_view_stats), klass.title, onBack)
        LoadedContent(loaded) { s ->
            val students = if (byRate) s.students.sortedWith(compareBy({ it.rate ?: 2.0 }, { it.name })) else s.students
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                item(key = "filters") {
                    Column(DATA_COLUMN, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        GroupPills(groups, group, { group = it })
                        AttendanceExports(graph, klass, group)
                    }
                }
                item(key = "rates") {
                    FlowRow(DATA_COLUMN, horizontalArrangement = Arrangement.spacedBy(10.dp), verticalArrangement = Arrangement.spacedBy(10.dp), maxItemsInEachRow = 2) {
                        StatTile(ratePercent(s.klass.rate), stringResource(R.string.stats_classRate), Modifier.weight(1f), tone = Tone.Brand)
                        for (gr in s.groups) StatTile(ratePercent(gr.rate), "${stringResource(kindLabel(gr.kind))} ${gr.name}", Modifier.weight(1f))
                        if (s.groups.size % 2 == 0) Box(Modifier.weight(1f))
                    }
                }
                item(key = "trend") {
                    KCard(DATA_COLUMN) {
                        SectionHeader(
                            stringResource(R.string.stats_trend),
                            action = if (s.trend.isNotEmpty()) stringResource(if (table) R.string.stats_chart else R.string.stats_table) else null,
                            onAction = { table = !table },
                        )
                        when {
                            s.trend.isEmpty() -> Text(stringResource(R.string.attendance_pastNone), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
                            !table && s.trend.all { it.absent == 0 } -> Text(trp(R.plurals.stats_noAbsence, s.trend.size), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
                            table -> {
                                for (p in s.trend) {
                                    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                        val at = Dates.parse(p.openedAt)?.let { Dates.dateTime(it, zone) }.orEmpty()
                                        Text("$at · ${p.groupName.ifEmpty { stringResource(R.string.attendance_wholeClass) }}", Modifier.weight(1f), style = MaterialTheme.typography.bodySmall, color = c.fg)
                                        Text(tr(R.string.stats_absentOf, "absent" to p.absent, "counted" to p.counted), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                                    }
                                }
                            }
                            else -> AbsenceBars(s.trend.map { it.absent }, s.trend.map { p ->
                                val at = Dates.parse(p.openedAt)?.let { Dates.dateTime(it, zone) }.orEmpty()
                                "$at · " + tr(R.string.stats_absentOf, "absent" to p.absent, "counted" to p.counted)
                            })
                        }
                    }
                }
                item(key = "students-head") {
                    SectionHeader(
                        stringResource(R.string.stats_students), DATA_COLUMN,
                        action = stringResource(if (byRate) R.string.stats_sortByName else R.string.stats_sortByRate),
                        onAction = { byRate = !byRate },
                    )
                }
                if (students.isEmpty()) {
                    item(key = "empty") { EmptyState(stringResource(R.string.grid_empty), body = stringResource(R.string.grid_emptyHint), icon = R.drawable.ic_calendar) }
                } else {
                    item(key = "students") {
                        online.kourassa.app.ui.kit.GroupCard(students, DATA_COLUMN, dividerStart = 14.dp) { x ->
                            Column(Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 10.dp)) {
                                Row(verticalAlignment = Alignment.CenterVertically) {
                                    Text(x.name, Modifier.weight(1f), style = MaterialTheme.typography.titleSmall, color = c.fg)
                                    Text(ratePercent(x.rate), style = MaterialTheme.typography.titleSmall, color = if ((x.rate ?: 1.0) < 0.7) c.dangerFg else c.fg)
                                }
                                Text(
                                    listOf(
                                        "${stringResource(R.string.stats_col_present)} ${x.present}",
                                        "${stringResource(R.string.stats_col_late)} ${x.late}",
                                        "${stringResource(R.string.stats_col_absent)} ${x.absent}",
                                        "${stringResource(R.string.stats_col_excused)} ${x.excused}",
                                    ).joinToString(" · "),
                                    style = MaterialTheme.typography.bodySmall, color = c.fgMuted,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

/** Absences per closed session, oldest first, as thin bars on a baseline (time runs left to right in both languages). */
@Composable
private fun AbsenceBars(values: List<Int>, labels: List<String>) {
    val c = KTheme.colors
    val max = maxOf(1, values.maxOrNull() ?: 0)
    androidx.compose.runtime.CompositionLocalProvider(androidx.compose.ui.platform.LocalLayoutDirection provides androidx.compose.ui.unit.LayoutDirection.Ltr) {
        Row(
            Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).height(124.dp).padding(top = 4.dp),
            horizontalArrangement = Arrangement.spacedBy(2.dp),
            verticalAlignment = Alignment.Bottom,
        ) {
            values.forEachIndexed { i, v ->
                val h = if (v > 0) maxOf(4f, v.toFloat() / max * 116f) else 0f
                Box(Modifier.width(14.dp).height(120.dp).semantics { contentDescription = labels[i] }, contentAlignment = Alignment.BottomCenter) {
                    if (h > 0f) Box(Modifier.width(14.dp).height(h.dp).background(c.accent, androidx.compose.foundation.shape.RoundedCornerShape(topStart = 4.dp, topEnd = 4.dp)))
                }
            }
        }
    }
    Box(Modifier.fillMaxWidth().height(1.dp).background(c.border))
}
