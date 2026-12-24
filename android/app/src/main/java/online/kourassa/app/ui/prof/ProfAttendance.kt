package online.kourassa.app.ui.prof

import androidx.compose.foundation.border
import androidx.compose.ui.draw.clip
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.horizontalScroll
import android.graphics.Bitmap
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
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
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.google.zxing.BarcodeFormat
import com.google.zxing.EncodeHintType
import com.google.zxing.qrcode.QRCodeWriter
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiJson
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.AttendanceSession
import online.kourassa.app.api.GroupInfo
import online.kourassa.app.api.ProfApi
import online.kourassa.app.api.ProjectorState
import online.kourassa.app.api.ProjectorTick
import online.kourassa.app.api.RosterRow
import online.kourassa.app.api.RosterState
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.api.SessionInput
import online.kourassa.app.api.SocketAnswer
import online.kourassa.app.api.Choice
import online.kourassa.app.i18n.tr
import online.kourassa.app.realtime.RealtimeEvent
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
import online.kourassa.app.ui.kit.Segmented
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.kit.autoMirror
import online.kourassa.app.ui.student.Picker
import online.kourassa.app.ui.student.statusLabel
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private val COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

internal fun sessionTone(status: String) = when (status) {
    "open" -> Tone.Success
    "planned" -> Tone.Brand
    "cancelled" -> Tone.Danger
    else -> Tone.Neutral
}

internal fun sessionStatusLabel(status: String) = when (status) {
    "open" -> R.string.attendance_status_open
    "planned" -> R.string.attendance_status_planned
    "cancelled" -> R.string.attendance_status_cancelled
    else -> R.string.attendance_status_closed
}

/** A back button, a title and an optional line under it (the redesign's screen header). */
@Composable
internal fun BackHeader(title: String, subtitle: String?, onBack: () -> Unit, actions: @Composable () -> Unit = {}) {
    online.kourassa.app.ui.kit.ScreenHeader(title, subtitle = subtitle, onBack = onBack) { actions() }
}

/**
 * The class's attendance (web: the Attendance tab): the open and planned
 * sessions with their actions, a new session, and the past ones. A tap on an
 * open session opens its live roster.
 */
@Composable
fun ProfAttendanceTab(graph: AppGraph, klass: SchoolClass, groups: List<GroupInfo>, live: Int, readOnly: Boolean) {
    val scope = rememberCoroutineScope()
    var liveSession by rememberSaveable(klass.id) { mutableStateOf<String?>(null) }
    var projector by rememberSaveable(klass.id) { mutableStateOf<String?>(null) }
    var dataView by rememberSaveable(klass.id) { mutableStateOf<String?>(null) }
    when (dataView) {
        "grid" -> { BackHandler { dataView = null }; ProfAttendanceGrid(graph, klass, groups, onBack = { dataView = null }); return }
        "stats" -> { BackHandler { dataView = null }; ProfAttendanceStats(graph, klass, groups, onBack = { dataView = null }); return }
    }
    val current = rememberLoaded(klass.id, refresh = live) { graph.profApi.currentSessions(klass.id) }
    val past = rememberLoaded(klass.id, refresh = live) { graph.profApi.pastSessions(klass.id) }
    var starting by remember { mutableStateOf(false) }
    var closing by remember { mutableStateOf<AttendanceSession?>(null) }
    var cancelling by remember { mutableStateOf<AttendanceSession?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    projector?.let { id ->
        BackHandler { projector = null }
        ProjectorScreen(graph, id, onBack = { projector = null })
        return
    }
    liveSession?.let { id ->
        BackHandler { liveSession = null }
        LiveRoster(graph, klass, id, readOnly, onProjector = { projector = id }, onBack = { liveSession = null; current.reload(); past.reload() })
        return
    }
    fun act(block: suspend () -> ApiResult<*>) {
        scope.launch {
            val r = block()
            failure = if (r is ApiResult.Ok) null else r
            current.reload()
            past.reload()
        }
    }
    LoadedContent(current) { sessions ->
        LazyColumn(
            Modifier.fillMaxSize().testTag("prof-attendance"),
            contentPadding = PaddingValues(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            if (!readOnly) {
                item(key = "start") { PrimaryButton(stringResource(R.string.attendance_startNow), onClick = { starting = true }, modifier = COLUMN.fillMaxWidth(), icon = R.drawable.ic_qr) }
            }
            item(key = "views") {
                androidx.compose.foundation.layout.Row(COLUMN, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    online.kourassa.app.ui.kit.SecondaryButton(stringResource(R.string.attendance_view_grid), onClick = { dataView = "grid" }, modifier = Modifier.weight(1f))
                    online.kourassa.app.ui.kit.SecondaryButton(stringResource(R.string.attendance_view_stats), onClick = { dataView = "stats" }, modifier = Modifier.weight(1f))
                }
            }
            item(key = "err") { ErrorText.text(failure, ProfApi.SESSION_ERRORS)?.let { Banner(it, Tone.Danger, COLUMN) } }
            if (sessions.isEmpty()) {
                item(key = "none") { EmptyState(stringResource(R.string.attendance_none), body = stringResource(R.string.attendance_noneHint), icon = R.drawable.ic_calendar) }
            }
            items(sessions, key = { it.id }) { s ->
                SessionCard(
                    s, readOnly, COLUMN,
                    onLive = { liveSession = s.id },
                    onProjector = { projector = s.id },
                    onOpen = { act { graph.profApi.openSession(klass.id, s.id) } },
                    onClose = { closing = s },
                    onCancel = { cancelling = s },
                    onDelete = { act { graph.profApi.deleteSession(klass.id, s.id) } },
                )
            }
            val old = past.value?.sessions.orEmpty()
            if (old.isNotEmpty()) {
                item(key = "past-title") { online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.attendance_past), COLUMN.padding(top = 8.dp)) }
                item(key = "past") {
                    online.kourassa.app.ui.kit.GroupCard(old, COLUMN) { s ->
                        val at = Dates.parse(s.openedAt ?: s.plannedFor)
                        val counts = if (s.status == "closed") tr(R.string.attendance_pastCounts, "present" to s.present, "late" to s.late, "absent" to s.absent, "excused" to s.excused) else s.cancelReason
                        online.kourassa.app.ui.kit.KRow(
                            listOfNotNull(at?.let { Dates.shortDay(it, null) }, s.groupName.ifEmpty { null }).joinToString(" · ").ifEmpty { stringResource(R.string.attendance_wholeClass) },
                            subtitle = counts,
                            icon = R.drawable.ic_calendar,
                            tone = sessionTone(s.status),
                            onClick = if (s.status == "closed") ({ liveSession = s.id }) else null,
                        ) { StatusChip(stringResource(sessionStatusLabel(s.status)), sessionTone(s.status)) }
                    }
                }
            }
        }
    }
    if (starting) {
        StartDialog(klass, groups, onDismiss = { starting = false }) { input ->
            scope.launch {
                when (val r = graph.profApi.startSession(klass.id, input)) {
                    is ApiResult.Ok -> {
                        starting = false
                        failure = null
                        current.reload()
                        if (r.value.status == "open") liveSession = r.value.id
                    }
                    else -> failure = r
                }
            }
        }
    }
    closing?.let { s ->
        AlertDialog(
            onDismissRequest = { closing = null },
            title = { Text(stringResource(R.string.attendance_close)) },
            text = { Text(stringResource(R.string.attendance_closeBody)) },
            confirmButton = { PrimaryButton(stringResource(R.string.attendance_close), onClick = { closing = null; act { graph.profApi.closeSession(klass.id, s.id) } }) },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { closing = null }) },
            containerColor = KTheme.colors.surface,
        )
    }
    cancelling?.let { s ->
        var reason by remember(s.id) { mutableStateOf("") }
        AlertDialog(
            onDismissRequest = { cancelling = null },
            title = { Text(stringResource(R.string.attendance_cancel_action)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(stringResource(R.string.attendance_cancel_body), color = KTheme.colors.fgMuted)
                    KTextField(reason, { reason = it.take(300) }, stringResource(R.string.attendance_cancel_reason), hint = tr(R.string.attendance_cancel_reasonHint, "max" to 300), singleLine = false, minLines = 2)
                }
            },
            confirmButton = {
                DangerButton(stringResource(R.string.attendance_cancel_action), onClick = { cancelling = null; act { graph.profApi.cancelSession(klass.id, s.id, reason.trim()) } }, enabled = reason.isNotBlank())
            },
            dismissButton = { GhostButton(stringResource(R.string.attendance_cancel_keep), onClick = { cancelling = null }) },
            containerColor = KTheme.colors.surface,
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SessionCard(
    s: AttendanceSession,
    readOnly: Boolean,
    modifier: Modifier,
    onLive: () -> Unit,
    onProjector: () -> Unit = {},
    onOpen: () -> Unit = {},
    onClose: () -> Unit = {},
    onCancel: () -> Unit = {},
    onDelete: () -> Unit = {},
) {
    val c = KTheme.colors
    KCard(modifier, onClick = if (s.status == "open" || s.status == "closed") onLive else null, onClickLabel = stringResource(R.string.live_open)) {
        val start = Dates.parse(s.openedAt ?: s.plannedFor)
        val end = Dates.parse(s.endsAt)
        val time = listOfNotNull(start?.let { Dates.shortDay(it, null) + " · " + Dates.time(it, null) }, end?.let { Dates.time(it, null) }).joinToString(" – ")
        val meta = listOfNotNull(time.ifEmpty { null }, s.room?.ifEmpty { null }, if (s.lateAfterMinutes > 0) tr(R.string.attendance_lateAfter, "minutes" to s.lateAfterMinutes) else null).joinToString(" · ")
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            online.kourassa.app.ui.kit.IconTile(R.drawable.ic_calendar, sessionTone(s.status), size = 40)
            Column(Modifier.weight(1f)) {
                Text(s.groupName.ifEmpty { stringResource(R.string.attendance_wholeClass) }, style = MaterialTheme.typography.titleMedium, color = c.fg)
                Text(meta, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
            StatusChip(stringResource(sessionStatusLabel(s.status)), sessionTone(s.status))
        }
        when (s.status) {
            "open" -> Text(tr(R.string.attendance_live_counts, "present" to s.present, "late" to s.late), style = MaterialTheme.typography.bodyMedium, color = c.successFg, modifier = Modifier.padding(top = 4.dp))
            "closed" -> Text(tr(R.string.attendance_pastCounts, "present" to s.present, "late" to s.late, "absent" to s.absent, "excused" to s.excused), style = MaterialTheme.typography.bodySmall, color = c.fg, modifier = Modifier.padding(top = 4.dp))
            "cancelled" -> s.cancelReason?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 4.dp)) }
        }
        if (!readOnly && (s.status == "open" || s.status == "planned")) {
            FlowRow(Modifier.padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (s.status == "open") {
                    PrimaryButton(stringResource(R.string.live_open), onClick = onLive)
                    SecondaryButton(stringResource(R.string.projector_open), onClick = onProjector)
                    SecondaryButton(stringResource(R.string.attendance_close), onClick = onClose)
                } else {
                    PrimaryButton(stringResource(R.string.attendance_openNow), onClick = onOpen)
                    GhostButton(stringResource(R.string.common_delete), onClick = onDelete)
                }
                GhostButton(stringResource(R.string.attendance_cancel_action), onClick = onCancel)
            }
        }
    }
}

@Composable
private fun StartDialog(klass: SchoolClass, groups: List<GroupInfo>, onDismiss: () -> Unit, onStart: (SessionInput) -> Unit) {
    var group by remember { mutableStateOf("") }
    var minutes by remember { mutableStateOf(klass.defaultSessionMinutes.toString()) }
    var late by remember { mutableStateOf(klass.defaultLateAfterMinutes.toString()) }
    val kinds = mapOf("cours" to stringResource(R.string.students_kind_cours), "td" to stringResource(R.string.students_kind_td), "tp" to stringResource(R.string.students_kind_tp))
    val options = groups.map { Choice(it.id, "${kinds[it.kind] ?: it.kind} · ${it.name}") }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.attendance_startNow)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                if (options.isNotEmpty()) Picker(stringResource(R.string.attendance_group), options, group, stringResource(R.string.attendance_wholeClass), true) { group = it }
                KTextField(minutes, { minutes = it.filter(Char::isDigit).take(3) }, stringResource(R.string.attendance_minutes), keyboardOptions = androidx.compose.foundation.text.KeyboardOptions(keyboardType = androidx.compose.ui.text.input.KeyboardType.Number))
                KTextField(late, { late = it.filter(Char::isDigit).take(3) }, stringResource(R.string.class_field_default_late_after_minutes), keyboardOptions = androidx.compose.foundation.text.KeyboardOptions(keyboardType = androidx.compose.ui.text.input.KeyboardType.Number))
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(R.string.attendance_startNow), onClick = {
                onStart(SessionInput(groupId = group.ifEmpty { null }, minutes = minutes.toIntOrNull(), lateAfterMinutes = late.toIntOrNull()))
            }, enabled = (minutes.toIntOrNull() ?: 0) > 0)
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

private enum class RosterFilter { All, Present, Late, Missing }

/** Pure roster rules: counts and filters (unit-tested). */
object RosterLogic {
    fun counts(rows: List<RosterRow>): Map<String, Int> = mapOf(
        "present" to rows.count { it.status == "present" },
        "late" to rows.count { it.status == "late" },
        "excused" to rows.count { it.status == "excused" },
        "absent" to rows.count { it.status == "absent" },
        "missing" to rows.count { it.status == null },
    )

    /** [state] with [row] merged in (the name stays the roster's). */
    fun patch(state: RosterState, row: RosterRow): RosterState =
        state.copy(members = state.members.map { if (it.memberId == row.memberId) row.copy(name = it.name) else it })

    fun matches(row: RosterRow, query: String): Boolean {
        val q = query.trim()
        if (q.isEmpty()) return true
        return java.text.Normalizer.normalize(row.name, java.text.Normalizer.Form.NFD).replace(Regex("\\p{M}"), "").contains(
            java.text.Normalizer.normalize(q, java.text.Normalizer.Form.NFD).replace(Regex("\\p{M}"), ""), ignoreCase = true,
        )
    }
}

/** The live roster (web /workspace/classes/{id}/attendance/{session}): who is in, by hand marks and corrections. */
@Composable
private fun LiveRoster(graph: AppGraph, klass: SchoolClass, sessionId: String, readOnly: Boolean, onProjector: () -> Unit, onBack: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var state by remember(sessionId) { mutableStateOf<RosterState?>(null) }
    var refused by remember(sessionId) { mutableStateOf<String?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var filter by rememberSaveable(sessionId) { mutableStateOf(RosterFilter.All) }
    var query by rememberSaveable(sessionId) { mutableStateOf("") }
    var editing by remember { mutableStateOf<RosterRow?>(null) }
    var tick by remember { mutableStateOf(0) }
    LaunchedEffect(sessionId, tick) {
        graph.realtime.connected.collect { up ->
            if (up) {
                when (val r = graph.profApi.roster(sessionId)) {
                    is SocketAnswer.Ok -> { state = r.value; refused = null }
                    is SocketAnswer.Refused -> refused = r.code
                }
            }
        }
    }
    LaunchedEffect(sessionId) {
        graph.realtime.events.collect { e ->
            if (e is RealtimeEvent.Message && e.type == "attendance.roster_update" && e.data.str("session_id") == sessionId) {
                val row = runCatching { ApiJson.decodeFromJsonElement(RosterRow.serializer(), e.data) }.getOrNull() ?: return@collect
                state = state?.let { RosterLogic.patch(it, row) }
            } else if (e is RealtimeEvent.Reconnected || e is RealtimeEvent.Resync) {
                tick++
            } else if (e is RealtimeEvent.Message && e.type.startsWith("attendance.session")) {
                tick++
            }
        }
    }
    DisposableEffect(sessionId) { onDispose { graph.scope.launch { graph.profApi.leave("attendance.roster_leave") } } }
    val s = state
    Column(Modifier.fillMaxSize().testTag("prof-live")) {
        BackHeader(stringResource(R.string.live_title), s?.groupName?.ifEmpty { null } ?: klass.title, onBack) {
            if (s?.status == "open") {
                StatusChip(stringResource(sessionStatusLabel("open")), Tone.Success)
                online.kourassa.app.ui.kit.CircleIconButton(R.drawable.ic_qr, stringResource(R.string.projector_open), onProjector)
            }
        }
        if (s == null) {
            if (refused != null) {
                EmptyState(stringResource(if (refused == "not_found") R.string.projector_notFound else R.string.projector_error), icon = R.drawable.ic_alert)
            } else {
                Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { Text(stringResource(R.string.mobile_app_loading), color = c.fgMuted) }
            }
            return@Column
        }
        val counts = RosterLogic.counts(s.members)
        // The redesign: the present count large, the rate, and one bar split present / late / missing.
        val present = counts.getValue("present")
        val late = counts.getValue("late")
        val missing = counts.getValue("missing") + counts.getValue("absent")
        val total = s.members.size
        Column(COLUMN.padding(horizontal = 16.dp, vertical = 6.dp).semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }) {
            Row(verticalAlignment = Alignment.Bottom) {
                Text(present.toString(), style = MaterialTheme.typography.displaySmall, color = c.successFg)
                Text(" / $total ${stringResource(R.string.live_count_present).lowercase()}", style = MaterialTheme.typography.titleMedium.copy(fontWeight = androidx.compose.ui.text.font.FontWeight.SemiBold), color = c.fgMuted, modifier = Modifier.padding(bottom = 4.dp).weight(1f))
                if (total > 0) Text("${(present + late) * 100 / total} %", style = MaterialTheme.typography.labelMedium, color = c.fgMuted, modifier = Modifier.padding(bottom = 6.dp))
            }
            if (total > 0) Row(Modifier.fillMaxWidth().padding(top = 6.dp).height(8.dp), horizontalArrangement = Arrangement.spacedBy(3.dp)) {
                for ((n, col) in listOf(present to c.success, late to c.warning, missing to c.borderStrong)) {
                    if (n > 0) Box(Modifier.weight(n.toFloat()).fillMaxHeight().clip(androidx.compose.foundation.shape.RoundedCornerShape(4.dp)).background(col))
                }
            }
            if (counts.getValue("excused") > 0) Text("${stringResource(R.string.live_count_excused)} : ${counts.getValue("excused")}", style = MaterialTheme.typography.labelSmall, color = c.fgMuted, modifier = Modifier.padding(top = 4.dp))
        }
        if (s.readOnly.isNotEmpty() || readOnly) Banner(stringResource(R.string.projector_readOnly), Tone.Neutral, COLUMN.padding(horizontal = 12.dp))
        ErrorText.text(failure, ProfApi.SESSION_ERRORS)?.let { Banner(it, Tone.Danger, COLUMN.padding(horizontal = 12.dp)) }
        Row(COLUMN.horizontalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 6.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            for ((f, label, n) in listOf(
                Triple(RosterFilter.All, stringResource(R.string.live_filter_all), total),
                Triple(RosterFilter.Present, stringResource(R.string.live_filter_present), present),
                Triple(RosterFilter.Late, stringResource(R.string.live_filter_late), late),
                Triple(RosterFilter.Missing, stringResource(R.string.live_filter_missing), missing),
            )) online.kourassa.app.ui.kit.FilterPill("$label $n", filter == f, onClick = { filter = f })
        }
        KTextField(query, { query = it }, stringResource(R.string.live_search), COLUMN.padding(horizontal = 16.dp))
        val rows = s.members.filter {
            when (filter) {
                RosterFilter.All -> true
                RosterFilter.Present -> it.status == "present"
                RosterFilter.Late -> it.status == "late"
                RosterFilter.Missing -> it.status == null || it.status == "absent"
            } && RosterLogic.matches(it, query)
        }
        val canEdit = !readOnly && s.readOnly.isEmpty()
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            if (rows.isEmpty()) item(key = "none") { Text(stringResource(if (s.members.isEmpty()) R.string.live_noStudents else R.string.live_noMatch), color = c.fgMuted) }
            items(rows, key = { it.memberId }) { r ->
                RosterLine(r, canEdit && s.status == "open", canEdit, COLUMN,
                    onMark = {
                        scope.launch {
                            when (val res = graph.profApi.markPresent(klass.id, sessionId, r.memberId)) {
                                is ApiResult.Ok -> { state = state?.let { st -> RosterLogic.patch(st, res.value) }; failure = null }
                                else -> failure = res
                            }
                        }
                    },
                    onEdit = { editing = r },
                )
            }
        }
    }
    editing?.let { r ->
        CorrectDialog(r, onDismiss = { editing = null }) { status, reason ->
            editing = null
            scope.launch {
                when (val res = graph.profApi.correctRecord(klass.id, sessionId, r.memberId, status, reason)) {
                    is ApiResult.Ok -> { state = state?.let { st -> RosterLogic.patch(st, res.value) }; failure = null }
                    else -> failure = res
                }
            }
        }
    }
}

private fun JsonObject.str(key: String): String? = (this[key] as? kotlinx.serialization.json.JsonPrimitive)?.content

@Composable
private fun CountTile(label: String, n: Int, color: Color, modifier: Modifier) {
    KCard(modifier, contentPadding = PaddingValues(10.dp)) {
        Text(n.toString(), style = MaterialTheme.typography.titleLarge, color = color)
        Text(label, style = MaterialTheme.typography.labelSmall, color = KTheme.colors.fgMuted, maxLines = 1)
    }
}

@Composable
private fun RosterLine(r: RosterRow, canMark: Boolean, canEdit: Boolean, modifier: Modifier, onMark: () -> Unit, onEdit: () -> Unit) {
    val c = KTheme.colors
    val status = r.status
    val tone = when (status) {
        "present" -> Tone.Success
        "late" -> Tone.Warning
        "absent" -> Tone.Danger
        "excused" -> Tone.Neutral
        else -> null
    }
    KCard(modifier, contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp), onClick = if (canEdit && status != null) onEdit else null, onClickLabel = stringResource(R.string.live_step_statuses)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            Column(Modifier.weight(1f)) {
                Text(r.name, style = MaterialTheme.typography.bodyLarge, color = c.fg)
                val at = Dates.parse(r.checkedInAt)?.let { Dates.time(it, null) }
                val src = when (r.source) {
                    "qr" -> stringResource(R.string.live_source_qr)
                    "code" -> stringResource(R.string.live_source_code)
                    "manual" -> stringResource(R.string.live_manual)
                    else -> null
                }
                val meta = listOfNotNull(at, src).joinToString(" · ")
                if (meta.isNotEmpty()) Text(meta, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
            when {
                tone != null && status != null -> StatusChip(stringResource(statusLabel(status)), tone)
                canMark -> SecondaryButton(stringResource(R.string.live_markPresent), onClick = onMark)
                else -> StatusChip(stringResource(R.string.live_notYet), Tone.Neutral)
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun CorrectDialog(r: RosterRow, onDismiss: () -> Unit, onSave: (String, String) -> Unit) {
    var status by remember { mutableStateOf(r.status ?: "present") }
    var reason by remember { mutableStateOf("") }
    val reasons = listOf(R.string.live_step_reason_late, R.string.live_step_reason_absent, R.string.live_step_reason_left, R.string.live_step_reason_proof, R.string.live_step_reason_error).map { stringResource(it) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(r.name) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(stringResource(R.string.live_step_statuses), style = MaterialTheme.typography.labelLarge, color = KTheme.colors.fgMuted)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    for (st in listOf("present", "late", "absent", "excused")) {
                        if (st == status) PrimaryButton(stringResource(statusLabel(st)), onClick = {}) else SecondaryButton(stringResource(statusLabel(st)), onClick = { status = st })
                    }
                }
                Text(stringResource(R.string.live_step_reasons), style = MaterialTheme.typography.labelLarge, color = KTheme.colors.fgMuted)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    for (txt in reasons) GhostButton(txt, onClick = { reason = txt })
                }
                KTextField(reason, { reason = it.take(300) }, tr(R.string.live_step_reasonTitle, "status" to stringResource(statusLabel(status))), singleLine = false, minLines = 2)
            }
        },
        confirmButton = { PrimaryButton(stringResource(R.string.common_save), onClick = { onSave(status, reason.trim()) }, enabled = reason.isNotBlank() && status != r.status) },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

/** A QR code drawn by ZXing as a black-on-white bitmap (no margin; the caller pads it). */
internal fun qrBitmap(text: String, size: Int = 512): Bitmap? = runCatching {
    val m = QRCodeWriter().encode(text, BarcodeFormat.QR_CODE, size, size, mapOf(EncodeHintType.MARGIN to 1))
    val px = IntArray(m.width * m.height) { i -> if (m.get(i % m.width, i / m.width)) android.graphics.Color.BLACK else android.graphics.Color.WHITE }
    Bitmap.createBitmap(px, m.width, m.height, Bitmap.Config.ARGB_8888)
}.getOrNull()

/**
 * The projector (web /workspace/…/projector): the rotating QR and code for
 * check-in, the counts and the latest arrivals. Hold the phone up, or cast it.
 */
@Composable
private fun ProjectorScreen(graph: AppGraph, sessionId: String, onBack: () -> Unit) {
    val c = KTheme.colors
    var state by remember(sessionId) { mutableStateOf<ProjectorState?>(null) }
    var fetchedAt by remember { mutableStateOf(0L) }
    var refused by remember { mutableStateOf<String?>(null) }
    var now by remember { mutableStateOf(System.currentTimeMillis()) }
    var tick by remember { mutableStateOf(0) }
    LaunchedEffect(sessionId, tick) {
        graph.realtime.connected.collect { up ->
            if (up) {
                when (val r = graph.profApi.projector(sessionId)) {
                    is SocketAnswer.Ok -> { state = r.value; fetchedAt = System.currentTimeMillis(); refused = null }
                    is SocketAnswer.Refused -> { refused = r.code; if (r.code != "not_found") { delay(3_000); tick++ } }
                }
            }
        }
    }
    LaunchedEffect(sessionId) {
        graph.realtime.events.collect { e ->
            if (e is RealtimeEvent.Message && e.type == "attendance.checked_in" && e.data.str("session_id") == sessionId) {
                val t = runCatching { ApiJson.decodeFromJsonElement(ProjectorTick.serializer(), e.data["tick"] as JsonObject) }.getOrNull() ?: return@collect
                state = state?.let { p -> p.copy(present = p.present + if (t.status == "present") 1 else 0, late = p.late + if (t.status == "late") 1 else 0, ticker = (listOf(t) + p.ticker).take(30)) }
            } else if (e is RealtimeEvent.Reconnected || (e is RealtimeEvent.Message && e.type.startsWith("attendance.session"))) {
                tick++
            }
        }
    }
    // The code rotates: fetch again when it expires (server time, as the web's nextRefreshMs).
    LaunchedEffect(state?.code?.validUntil) {
        val p = state ?: return@LaunchedEffect
        val code = p.code ?: return@LaunchedEffect
        val serverNow = (Dates.parse(p.now)?.time ?: fetchedAt) + (System.currentTimeMillis() - fetchedAt)
        val wait = ((Dates.parse(code.validUntil)?.time ?: serverNow) - serverNow + 250).coerceAtLeast(1_000)
        delay(wait)
        tick++
    }
    LaunchedEffect(Unit) { while (true) { delay(1_000); now = System.currentTimeMillis() } }
    DisposableEffect(sessionId) { onDispose { graph.scope.launch { graph.profApi.leave("attendance.projector_leave") } } }
    KeepScreenOn()
    val p = state
    Column(Modifier.fillMaxSize().testTag("prof-projector")) {
        BackHeader(stringResource(R.string.projector_heading), p?.let { listOf(it.classTitle, it.groupName).filter(String::isNotEmpty).joinToString(" · ") }, onBack)
        if (p == null) {
            EmptyState(stringResource(if (refused == "not_found") R.string.projector_notFound else if (refused != null) R.string.projector_error else R.string.mobile_app_loading), icon = R.drawable.ic_qr)
            return@Column
        }
        Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(14.dp)) {
            val url = p.url
            val code = p.code
            when {
                p.status == "closed" -> Banner(stringResource(R.string.projector_closed), Tone.Neutral, COLUMN)
                p.status == "cancelled" -> Banner(stringResource(R.string.projector_cancelled), Tone.Danger, COLUMN)
                p.status == "planned" -> Banner(stringResource(R.string.projector_notStarted), Tone.Neutral, COLUMN)
                url != null && code != null -> {
                    // The redesign's code card: the prompt, the QR, the code large, and the time left as a bar.
                    KCard(COLUMN, contentPadding = PaddingValues(horizontal = 16.dp, vertical = 20.dp)) {
                        Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(12.dp)) {
                            Text(stringResource(R.string.projector_scan), style = MaterialTheme.typography.titleLarge, color = c.fg, textAlign = TextAlign.Center)
                            val bmp = remember(url) { qrBitmap(url) }
                            if (bmp != null) {
                                Box(Modifier.widthIn(max = 420.dp).fillMaxWidth().aspectRatio(1f).background(Color.White, RoundedCornerShape(16.dp)).border(1.dp, c.border, RoundedCornerShape(16.dp)).padding(14.dp)) {
                                    Image(bmp.asImageBitmap(), stringResource(R.string.projector_qrLabel), Modifier.fillMaxSize(), filterQuality = FilterQuality.None)
                                }
                            }
                            Text(stringResource(R.string.projector_codeLabel), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                            Text(code.code, style = MaterialTheme.typography.displayMedium.copy(letterSpacing = 6.sp), color = c.fg, modifier = Modifier.semantics { contentDescription = code.code.toCharArray().joinToString(" ") })
                            val serverNow = (Dates.parse(p.now)?.time ?: fetchedAt) + (now - fetchedAt)
                            val until = Dates.parse(code.validUntil)?.time ?: serverNow
                            val left = ((until - serverNow) / 1000).coerceAtLeast(0)
                            val span = code.stepSeconds.coerceAtLeast(1).toLong()
                            Box(Modifier.fillMaxWidth().height(8.dp).clip(RoundedCornerShape(4.dp)).background(c.surfaceHover)) {
                                Box(Modifier.fillMaxWidth((left.toFloat() / span).coerceIn(0f, 1f)).fillMaxHeight().clip(RoundedCornerShape(4.dp)).background(c.primary))
                            }
                            Text(tr(R.string.projector_qrIn, "seconds" to left), style = MaterialTheme.typography.titleSmall, color = c.primary)
                        }
                    }
                }
            }
            Row(COLUMN, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                online.kourassa.app.ui.kit.StatTile(p.present.toString(), stringResource(R.string.projector_present), Modifier.weight(1f), Tone.Success)
                online.kourassa.app.ui.kit.StatTile(p.late.toString(), stringResource(R.string.projector_late), Modifier.weight(1f), Tone.Warning)
            }
            online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.projector_ticker), COLUMN)
            if (!p.showNames) Text(stringResource(R.string.projector_namesHidden), color = c.fgMuted, style = MaterialTheme.typography.bodySmall, modifier = COLUMN)
            if (p.ticker.isEmpty()) Text(stringResource(R.string.projector_tickerEmpty), color = c.fgMuted, modifier = COLUMN)
            else online.kourassa.app.ui.kit.GroupCard(p.ticker, COLUMN) { t ->
                Row(Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 9.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    online.kourassa.app.ui.kit.Avatar(t.name ?: "•", size = 36.dp)
                    Column(Modifier.weight(1f)) {
                        Text(t.name ?: "•", style = MaterialTheme.typography.titleSmall, color = c.fg)
                        Dates.parse(t.at)?.let { Text(Dates.time(it, null), color = c.fgMuted, style = MaterialTheme.typography.bodySmall) }
                    }
                    StatusChip(stringResource(statusLabel(t.status)), if (t.status == "late") Tone.Warning else Tone.Success)
                }
            }
        }
    }
}

/** Keeps the screen on while shown (the projector is held up for minutes). */
@Composable
internal fun KeepScreenOn() {
    val view = androidx.compose.ui.platform.LocalView.current
    DisposableEffect(view) {
        view.keepScreenOn = true
        onDispose { view.keepScreenOn = false }
    }
}
