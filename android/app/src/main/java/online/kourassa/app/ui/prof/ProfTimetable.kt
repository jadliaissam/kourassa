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
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import java.text.DateFormat
import java.text.DateFormatSymbols
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.Choice
import online.kourassa.app.api.ClassSettingsApi
import online.kourassa.app.api.GroupInfo
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.api.SlotSaved
import online.kourassa.app.api.TimetableSlot
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.DangerButton
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.FabBox
import online.kourassa.app.ui.kit.FilterPill
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.GroupCard
import online.kourassa.app.ui.kit.GroupLabel
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KRow
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.student.Picker
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

// The class's weekly timetable (web pages/ClassTimetable.tsx, workspace/timetable-api.ts):
// the slots in the org's zone that plan the next 14 days' sessions; add, edit, delete.

/** The server's limit per class (409 too_many_slots beyond). */
private const val MAX_SLOTS = 50
/** A room's limit, in characters. */
private const val MAX_ROOM = 60

/** The field a slot error belongs to (null: the whole form), as the web's slotError. */
private val SLOT_ERRORS: Map<String, Pair<Int, String?>> = mapOf(
    "invalid_weekday" to (R.string.timetable_error_weekday to "weekday"),
    "invalid_starts_local" to (R.string.timetable_error_startsLocal to "starts_local"),
    "invalid_minutes" to (R.string.attendance_error_minutes to "minutes"),
    "invalid_group" to (R.string.attendance_error_group to "group_id"),
    "invalid_room" to (R.string.timetable_error_room to "room"),
    "invalid_active_from" to (R.string.timetable_error_activeFrom to "active_from"),
    "invalid_active_to" to (R.string.timetable_error_activeTo to "active_to"),
    "too_many_slots" to (R.string.timetable_error_tooMany to null),
    "class_read_only" to (R.string.class_error_readOnly to null),
    "not_found" to (R.string.timetable_error_gone to null),
)

private val SLOT_MESSAGES: Map<String, Int> = SLOT_ERRORS.mapValues { it.value.first }

/** The local checks' messages, per field. */
private val LOCAL_ERRORS = mapOf(
    "weekday" to R.string.timetable_error_weekday,
    "starts_local" to R.string.timetable_error_startsLocal,
    "minutes" to R.string.attendance_error_minutes,
    "group_id" to R.string.attendance_error_group,
    "room" to R.string.timetable_error_room,
    "active_from" to R.string.timetable_error_activeFrom,
    "active_to" to R.string.timetable_error_activeTo,
)

/** An ISO weekday's name (1 Monday … 7 Sunday) in the app's language. */
private fun weekdayName(iso: Int, short: Boolean = false): String {
    val sym = DateFormatSymbols.getInstance(Locale.getDefault())
    val names = if (short) sym.shortWeekdays else sym.weekdays
    return names[iso % 7 + 1].replaceFirstChar { it.titlecase(Locale.getDefault()) }
}

/** A `YYYY-MM-DD` day as the language writes it. */
private fun dayText(iso: String): String = runCatching {
    val utc = TimeZone.getTimeZone("UTC")
    val d = SimpleDateFormat("yyyy-MM-dd", Locale.ROOT).apply { timeZone = utc }.parse(iso)!!
    DateFormat.getDateInstance(DateFormat.MEDIUM, Locale.getDefault()).apply { timeZone = utc }.format(d)
}.getOrDefault(iso)

@Composable
private fun groupName(groups: List<GroupInfo>, id: String?): String {
    if (id == null) return stringResource(R.string.attendance_wholeClass)
    val g = groups.firstOrNull { it.id == id } ?: return "…"
    return "${stringResource(kindLabel(g.kind))} ${g.name}"
}

/** The timetable tab: the slots by weekday, a tap edits one, the add button plans a new one. */
@Composable
fun ProfTimetableTab(graph: AppGraph, klass: SchoolClass, groups: List<GroupInfo>, readOnly: Boolean) {
    val c = KTheme.colors
    val api = remember(graph) { ClassSettingsApi(graph.http) }
    val timetable = rememberLoaded(klass.id) { api.timetable(klass.id) }
    var editing by remember { mutableStateOf<TimetableSlot?>(null) }
    var adding by remember { mutableStateOf(false) }
    var notice by remember { mutableStateOf<String?>(null) }
    val column = Modifier.widthIn(max = 720.dp).fillMaxWidth()
    LoadedContent(timetable) { t ->
        val slots = t.slots.sortedWith(compareBy<TimetableSlot> { it.weekday }.thenBy { it.startsLocal })
        val full = slots.size >= MAX_SLOTS
        FabBox(if (!readOnly && !full) stringResource(R.string.timetable_add) else null, { adding = true }) {
            LazyColumn(
                Modifier.fillMaxSize().testTag("prof-timetable"),
                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 96.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                item(key = "head") {
                    Column(column) {
                        SectionTitle(stringResource(R.string.timetable_title))
                        Text(tr(R.string.timetable_zone, "zone" to t.timezone), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        if (!readOnly && full) Text(tr(R.string.timetable_full, "max" to MAX_SLOTS), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 4.dp))
                    }
                }
                notice?.let { n -> item(key = "notice") { Banner(n, Tone.Success, column, onDismiss = { notice = null }) } }
                if (slots.isEmpty()) {
                    item(key = "empty") {
                        EmptyState(stringResource(R.string.timetable_none), body = stringResource(if (readOnly) R.string.timetable_noneReadOnly else R.string.timetable_noneHint), icon = R.drawable.ic_calendar)
                    }
                }
                for ((day, daySlots) in slots.groupBy { it.weekday }) {
                    item(key = "day-$day") {
                        Column(column, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            GroupLabel(weekdayName(day))
                            GroupCard(daySlots) { s ->
                                val meta = listOfNotNull(
                                    groupName(groups, s.groupId),
                                    s.room.takeIf { it.isNotEmpty() }?.let { tr(R.string.timetable_room, "room" to it) },
                                    if (s.activeTo != null) tr(R.string.timetable_activeBetween, "from" to dayText(s.activeFrom), "to" to dayText(s.activeTo))
                                    else tr(R.string.timetable_activeFrom, "from" to dayText(s.activeFrom)),
                                ).joinToString(" · ")
                                KRow(
                                    tr(R.string.timetable_when, "start" to s.startsLocal, "end" to s.end, "minutes" to s.minutes),
                                    subtitle = meta,
                                    icon = R.drawable.ic_calendar,
                                    tone = Tone.Accent,
                                    onClick = if (readOnly) null else ({ editing = s }),
                                )
                            }
                        }
                    }
                }
            }
        }
        if (adding || editing != null) {
            SlotDialog(
                api, klass, editing, groups, t.timezone, graph.session.account?.activeOrgTimezone ?: t.timezone,
                onDismiss = { adding = false; editing = null },
                onSaved = { text ->
                    adding = false
                    editing = null
                    notice = text
                    timetable.reload()
                },
                onGone = { timetable.reload() },
            )
        }
    }
}

/** Adds a slot ([slot] null) or edits one; only the changed fields are sent on an edit. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SlotDialog(
    api: ClassSettingsApi,
    klass: SchoolClass,
    slot: TimetableSlot?,
    groups: List<GroupInfo>,
    zone: String,
    orgZone: String,
    onDismiss: () -> Unit,
    onSaved: (String) -> Unit,
    onGone: () -> Unit,
) {
    val scope = rememberCoroutineScope()
    val today = remember { wallClock(Date(), orgZone).first }
    var weekday by remember(slot) { mutableStateOf(slot?.weekday ?: 1) }
    var start by remember(slot) { mutableStateOf(slot?.startsLocal ?: "") }
    var minutes by remember(slot) { mutableStateOf((slot?.minutes ?: klass.defaultSessionMinutes).toString()) }
    var group by remember(slot) { mutableStateOf(slot?.groupId ?: "") }
    var room by remember(slot) { mutableStateOf(slot?.room ?: "") }
    var from by remember(slot) { mutableStateOf(slot?.activeFrom ?: today) }
    var to by remember(slot) { mutableStateOf(slot?.activeTo ?: "") }
    var local by remember { mutableStateOf<String?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var busy by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf(false) }
    val serverField = (failure as? ApiResult.HttpError)?.code?.let { SLOT_ERRORS[it]?.second }
    val localMessage = local?.let { stringResource(LOCAL_ERRORS.getValue(it)) }
    val serverMessage = ErrorText.text(failure, SLOT_MESSAGES)
    fun fieldError(f: String): String? = when {
        local == f -> localMessage
        serverField == f -> serverMessage
        else -> null
    }
    val savedText = stringResource(if (slot == null) R.string.timetable_added else R.string.timetable_saved)
    val countsTemplate = stringResource(R.string.timetable_counts)
    val countsRemovedTemplate = stringResource(R.string.timetable_countsRemoved)
    val deletedText = stringResource(R.string.timetable_deleted)
    val num = KeyboardOptions(keyboardType = KeyboardType.Number)
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(if (slot == null) R.string.timetable_addTitle else R.string.timetable_editTitle)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(tr(R.string.timetable_zone, "zone" to zone), style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fgMuted)
                Text(stringResource(R.string.timetable_weekday), style = MaterialTheme.typography.labelMedium, color = KTheme.colors.fgMuted)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    for (d in 1..7) FilterPill(weekdayName(d, short = true), weekday == d, { weekday = d; local = null })
                }
                fieldError("weekday")?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = KTheme.colors.dangerFg) }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    KTextField(start, { start = it.take(5); local = null }, stringResource(R.string.timetable_start), Modifier.weight(1f), hint = "HH:MM", error = fieldError("starts_local"))
                    KTextField(minutes, { minutes = it.filter(Char::isDigit).take(3); local = null }, stringResource(R.string.attendance_minutes), Modifier.weight(1f), error = fieldError("minutes"), keyboardOptions = num)
                }
                Picker(stringResource(R.string.attendance_group), groups.map { Choice(it.id, "${stringResource(kindLabel(it.kind))} · ${it.name}") }, group, stringResource(R.string.attendance_wholeClass), true) { group = it; local = null }
                fieldError("group_id")?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = KTheme.colors.dangerFg) }
                KTextField(room, { room = it.take(80); local = null }, stringResource(R.string.timetable_roomLabel), Modifier.fillMaxWidth(), hint = tr(R.string.timetable_roomHint, "max" to MAX_ROOM), error = fieldError("room"))
                KTextField(from, { from = it.take(10); local = null }, stringResource(R.string.timetable_from), Modifier.fillMaxWidth(), hint = "YYYY-MM-DD", error = fieldError("active_from"))
                KTextField(to, { to = it.take(10); local = null }, stringResource(R.string.timetable_to), Modifier.fillMaxWidth(), hint = stringResource(R.string.timetable_toHint), error = fieldError("active_to"))
                if (serverField == null) serverMessage?.let { Banner(it, Tone.Danger) }
                if (slot != null) DangerButton(stringResource(R.string.common_delete), enabled = !busy, onClick = { deleting = true })
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(if (slot == null) R.string.timetable_add else R.string.common_save), loading = busy, enabled = !busy, onClick = {
                val roomTrim = room.trim()
                val bad = when {
                    !Regex("""^([01]\d|2[0-3]):[0-5]\d$""").matches(start) -> "starts_local"
                    minutes.toIntOrNull()?.let { it in 10..480 } != true -> "minutes"
                    roomTrim.codePointCount(0, roomTrim.length) > MAX_ROOM -> "room"
                    !Regex("""^\d{4}-\d{2}-\d{2}$""").matches(from) -> "active_from"
                    to.isNotEmpty() && to < from -> "active_to"
                    else -> null
                }
                local = bad
                failure = null
                if (bad != null) return@PrimaryButton
                val full: Map<String, JsonElement> = mapOf(
                    "weekday" to JsonPrimitive(weekday),
                    "starts_local" to JsonPrimitive(start),
                    "minutes" to JsonPrimitive(minutes.toInt()),
                    "group_id" to (group.ifEmpty { null }?.let { JsonPrimitive(it) } ?: JsonNull),
                    "room" to JsonPrimitive(roomTrim),
                    "active_from" to JsonPrimitive(from),
                    "active_to" to (to.ifEmpty { null }?.let { JsonPrimitive(it) } ?: JsonNull),
                )
                val body = if (slot == null) full else {
                    // Only what changed (a room-only change regenerates nothing).
                    val changed = mutableSetOf<String>()
                    if (weekday != slot.weekday) changed += "weekday"
                    if (start != slot.startsLocal) changed += "starts_local"
                    if (minutes != slot.minutes.toString()) changed += "minutes"
                    if (group != (slot.groupId ?: "")) changed += "group_id"
                    if (roomTrim != slot.room) changed += "room"
                    if (from != slot.activeFrom) changed += "active_from"
                    if (to != (slot.activeTo ?: "")) changed += "active_to"
                    full.filterKeys { it in changed }
                }
                busy = true
                scope.launch {
                    val r = if (slot == null) api.createSlot(klass.id, JsonObject(body)) else api.updateSlot(klass.id, slot.id, JsonObject(body))
                    busy = false
                    when (r) {
                        is ApiResult.Ok -> {
                            val s: SlotSaved = r.value
                            val counts = if (s.removed > 0) online.kourassa.app.i18n.Strings.fill(countsRemovedTemplate, "created" to s.created, "removed" to s.removed)
                            else online.kourassa.app.i18n.Strings.fill(countsTemplate, "created" to s.created)
                            onSaved("$savedText $counts")
                        }
                        else -> {
                            failure = r
                            if ((r as? ApiResult.HttpError)?.code == "not_found") onGone()
                        }
                    }
                }
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
    if (deleting && slot != null) {
        AlertDialog(
            onDismissRequest = { deleting = false },
            title = { Text(stringResource(R.string.timetable_deleteTitle)) },
            text = { Text(stringResource(R.string.timetable_deleteBody)) },
            confirmButton = {
                DangerButton(stringResource(R.string.common_delete), loading = busy, onClick = {
                    busy = true
                    scope.launch {
                        val r = api.deleteSlot(klass.id, slot.id)
                        busy = false
                        deleting = false
                        when (r) {
                            is ApiResult.Ok -> onSaved(deletedText)
                            else -> {
                                failure = r
                                if ((r as? ApiResult.HttpError)?.code == "not_found") onGone()
                            }
                        }
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { deleting = false }) },
            containerColor = KTheme.colors.surface,
        )
    }
}
