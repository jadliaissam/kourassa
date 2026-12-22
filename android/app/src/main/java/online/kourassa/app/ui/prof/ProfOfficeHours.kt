package online.kourassa.app.ui.prof

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import java.text.SimpleDateFormat
import java.util.Locale
import java.util.TimeZone
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.OfficeHour
import online.kourassa.app.api.OfficeHourInput
import online.kourassa.app.api.OfficeHoursApi
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

// The professor's office hours ("Permanences de bureau", backend
// internal/calendar/office_hours.go; web app/calendar-api.ts OfficeHour):
// list, create, edit and delete, each shown to the classes chosen.

private val COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

private val OFFICE_HOUR_ERRORS = mapOf(
    "invalid_office_hour" to R.string.tools_officeHours_error_invalid,
    "unknown_class" to R.string.tools_officeHours_error_unknownClass,
    "too_many_office_hours" to R.string.tools_officeHours_error_tooMany,
    "not_found" to R.string.tools_officeHours_error_notFound,
)

/** Every class of the professor in the active org, not archived (all pages). */
private suspend fun activeClasses(graph: AppGraph): ApiResult<List<SchoolClass>> {
    val out = mutableListOf<SchoolClass>()
    var cursor = ""
    repeat(20) {
        when (val r = graph.profApi.classes(cursor)) {
            is ApiResult.Ok -> {
                out += r.value.classes.filter { !it.archived }
                if (r.value.next.isEmpty()) return ApiResult.Ok(out)
                cursor = r.value.next
            }
            is ApiResult.HttpError -> return r
            is ApiResult.NetworkError -> return r
        }
    }
    return ApiResult.Ok(out)
}

private fun utcDay(s: String) = runCatching { SimpleDateFormat("yyyy-MM-dd", Locale.ROOT).apply { timeZone = TimeZone.getTimeZone("UTC") }.parse(s) }.getOrNull()

private fun weekdayName(d: java.util.Date): String = SimpleDateFormat("EEEE", Locale.getDefault()).apply { timeZone = TimeZone.getTimeZone("UTC") }.format(d)

/** "Chaque mardi, 10:00 – 12:00" or "Mardi 23 décembre, 10:00 – 12:00". */
@Composable
private fun officeHourWhen(o: OfficeHour): String {
    val d = utcDay(o.date)
    return if (o.weekly) {
        val weekday = d?.let { weekdayName(it) }.orEmpty()
        val base = tr(R.string.tools_officeHours_weeklyOn, "weekday" to weekday, "start" to o.startTime, "end" to o.endTime)
        val until = o.until?.let { utcDay(it) }
        if (until != null) "$base · ${tr(R.string.tools_officeHours_untilDate, "date" to Dates.shortDay(until, "UTC"))}" else base
    } else {
        tr(R.string.tools_officeHours_once, "date" to (d?.let { Dates.day(it, "UTC") } ?: o.date), "start" to o.startTime, "end" to o.endTime)
    }
}

/**
 * The professor's office hours in the active org: the list, a new one, a tap
 * to edit or delete. Read-only under impersonation (the server refuses the
 * writes too).
 */
@Composable
fun ProfOfficeHoursScreen(graph: AppGraph, onBack: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val api = remember(graph) { OfficeHoursApi(graph.http) }
    val readOnly = graph.session.account?.impersonating == true
    val list = rememberLoaded(Unit) { api.list() }
    val classes = rememberLoaded(Unit) { activeClasses(graph) }
    var editing by remember { mutableStateOf<OfficeHour?>(null) }
    var creating by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf<OfficeHour?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    BackHandler(onBack = onBack)
    Column(Modifier.fillMaxSize().testTag("prof-office-hours")) {
        BackHeader(stringResource(R.string.tools_officeHours_title), null, onBack)
        online.kourassa.app.ui.kit.FabBox(
            if (readOnly) null else stringResource(R.string.tools_officeHours_new),
            onFab = { creating = true },
            modifier = Modifier.weight(1f),
        ) {
            val err = ErrorText.text(failure, OFFICE_HOUR_ERRORS)
            LoadedContent(list) { items ->
                val titles = classes.value.orEmpty().associate { it.id to it.title }
                LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 8.dp, bottom = 96.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    item(key = "hint") { Text(stringResource(R.string.tools_officeHours_hint), COLUMN, style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
                    if (err != null) item(key = "error") { Banner(err, Tone.Danger, COLUMN, onDismiss = { failure = null }) }
                    if (items.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.tools_officeHours_empty), icon = R.drawable.ic_calendar) }
                    else item(key = "list") {
                        online.kourassa.app.ui.kit.GroupCard(items, COLUMN) { o ->
                            val shown = o.classIds.mapNotNull { titles[it] }
                            online.kourassa.app.ui.kit.KRow(
                                o.room,
                                subtitle = listOf(officeHourWhen(o), if (shown.isEmpty()) stringResource(R.string.tools_officeHours_noClasses) else shown.joinToString(", ")).joinToString("\n"),
                                icon = R.drawable.ic_calendar,
                                tone = if (o.weekly) Tone.Brand else Tone.Accent,
                                onClick = if (readOnly) null else ({ editing = o }),
                            ) {
                                if (o.weekly) online.kourassa.app.ui.kit.StatusChip(stringResource(R.string.tools_officeHours_weekly), Tone.Brand)
                            }
                        }
                    }
                }
            }
        }
    }
    if (creating || editing != null) {
        OfficeHourDialog(
            api = api,
            existing = editing,
            classes = classes.value.orEmpty(),
            onDelete = { o -> editing = null; deleting = o },
            onDismiss = { creating = false; editing = null },
            onSaved = { creating = false; editing = null; failure = null; list.reload() },
        )
    }
    deleting?.let { o ->
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text(stringResource(R.string.tools_officeHours_deleteTitle)) },
            text = { Text(stringResource(R.string.tools_officeHours_deleteBody)) },
            confirmButton = {
                online.kourassa.app.ui.kit.DangerButton(stringResource(R.string.common_delete), onClick = {
                    deleting = null
                    scope.launch {
                        val r = api.delete(o.id)
                        failure = if (r is ApiResult.Ok) null else r
                        list.reload()
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { deleting = null }) },
            containerColor = c.surface,
        )
    }
}

/** Create ([existing] null) or edit an office hour; the checks mirror the server's. */
@Composable
private fun OfficeHourDialog(
    api: OfficeHoursApi,
    existing: OfficeHour?,
    classes: List<SchoolClass>,
    onDelete: (OfficeHour) -> Unit,
    onDismiss: () -> Unit,
    onSaved: () -> Unit,
) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var room by remember { mutableStateOf(existing?.room.orEmpty()) }
    var date by remember { mutableStateOf(existing?.date.orEmpty()) }
    var start by remember { mutableStateOf(existing?.startTime ?: "10:00") }
    var end by remember { mutableStateOf(existing?.endTime ?: "12:00") }
    var weekly by remember { mutableStateOf(existing?.weekly ?: true) }
    var hasUntil by remember { mutableStateOf(existing?.until != null) }
    var until by remember { mutableStateOf(existing?.until.orEmpty()) }
    // Classes no longer listed (archived since) are kept: the server drops none on its own.
    var picked by remember { mutableStateOf(existing?.classIds.orEmpty().toSet()) }
    var tried by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val roomBad = !OfficeHoursApi.isRoom(room)
    val dateBad = !OfficeHoursApi.isDay(date)
    val timesBad = !OfficeHoursApi.isClock(start) || !OfficeHoursApi.isClock(end) || end <= start
    val untilBad = weekly && hasUntil && (!OfficeHoursApi.isDay(until) || (!dateBad && until < date))
    val invalid = roomBad || dateBad || timesBad || untilBad
    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        title = { Text(stringResource(if (existing == null) R.string.tools_officeHours_new else R.string.tools_officeHours_edit)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()).testTag("office-hour-dialog"), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                KTextField(room, { room = it.replace("\n", " ").take(OfficeHoursApi.MAX_ROOM) }, stringResource(R.string.tools_officeHours_room),
                    error = if (tried && roomBad) stringResource(R.string.tools_officeHours_error_room) else null)
                Text(stringResource(if (weekly) R.string.tools_officeHours_firstDay else R.string.tools_officeHours_date), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                online.kourassa.app.ui.student.DateTimeField("date", date, !busy) { date = it }
                if (tried && dateBad) Text(stringResource(R.string.tools_officeHours_error_date), style = MaterialTheme.typography.bodySmall, color = c.dangerFg)
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(stringResource(R.string.tools_officeHours_start), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                        online.kourassa.app.ui.student.DateTimeField("time", start, !busy) { start = it }
                    }
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(stringResource(R.string.tools_officeHours_end), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                        online.kourassa.app.ui.student.DateTimeField("time", end, !busy) { end = it }
                    }
                }
                if (tried && timesBad) Text(stringResource(R.string.tools_officeHours_error_times), style = MaterialTheme.typography.bodySmall, color = c.dangerFg)
                SwitchRow(stringResource(R.string.tools_officeHours_weekly), weekly, !busy) { weekly = it }
                if (weekly) {
                    SwitchRow(stringResource(R.string.tools_officeHours_hasUntil), hasUntil, !busy) { hasUntil = it }
                    if (hasUntil) {
                        online.kourassa.app.ui.student.DateTimeField("date", until, !busy) { until = it }
                        if (tried && untilBad) Text(stringResource(R.string.tools_officeHours_error_until), style = MaterialTheme.typography.bodySmall, color = c.dangerFg)
                    }
                }
                Text(stringResource(R.string.tools_officeHours_classes), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                Text(stringResource(R.string.tools_officeHours_classesHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                if (classes.isEmpty()) Text(stringResource(R.string.tools_officeHours_noClassList), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                for (k in classes) {
                    val on = k.id in picked
                    Row(
                        Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable(enabled = !busy, role = Role.Checkbox) { picked = if (on) picked - k.id else picked + k.id },
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Checkbox(checked = on, onCheckedChange = null, enabled = !busy)
                        Text(k.title, Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium, color = c.fg)
                    }
                }
                ErrorText.text(failure, OFFICE_HOUR_ERRORS)?.let { Banner(it, Tone.Danger) }
                if (existing != null) GhostButton(stringResource(R.string.common_delete), onClick = { onDelete(existing) }, enabled = !busy)
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(R.string.common_save), loading = busy, enabled = !busy, onClick = {
                tried = true
                if (invalid) return@PrimaryButton
                busy = true
                val input = OfficeHourInput(
                    room = room.trim(),
                    date = date,
                    startTime = start,
                    endTime = end,
                    weekly = weekly,
                    until = if (weekly && hasUntil) until else null,
                    classIds = picked.toList().take(OfficeHoursApi.MAX_CLASSES),
                )
                scope.launch {
                    val r = if (existing == null) api.create(input) else api.replace(existing.id, input)
                    busy = false
                    if (r is ApiResult.Ok) onSaved() else failure = r
                }
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss, enabled = !busy) },
        containerColor = c.surface,
    )
}

/**
 * One office hour on a calendar (kind `office_hour` of /app/me/calendar and
 * /app/calendar): the room, the time in the org's zone and the classes it is
 * shown to. For the calendar's row when it draws office hours.
 */
@Composable
fun OfficeHourCalendarRow(start: String, end: String?, timezone: String, room: String, classes: List<String>, modifier: Modifier = Modifier) {
    val c = KTheme.colors
    val s = Dates.parse(start)
    val e = Dates.parse(end)
    Row(modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        online.kourassa.app.ui.kit.IconTile(R.drawable.ic_person, Tone.Neutral)
        Column(Modifier.weight(1f)) {
            Text("${stringResource(R.string.tools_officeHours_kind)} · $room", style = MaterialTheme.typography.titleSmall, color = c.fg)
            val time = listOfNotNull(s?.let { "${Dates.shortDay(it, timezone)} ${Dates.time(it, timezone)}" }, e?.let { Dates.time(it, timezone) }).joinToString(" – ")
            Text(
                listOf(time, classes.joinToString(", ")).filter { it.isNotEmpty() }.joinToString(" · "),
                style = MaterialTheme.typography.bodySmall,
                color = c.fgMuted,
                modifier = Modifier.padding(top = 1.dp),
            )
        }
    }
}
