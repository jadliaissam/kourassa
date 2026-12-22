package online.kourassa.app.ui.prof

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.core.content.FileProvider
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.Choice
import online.kourassa.app.api.ExamInput
import online.kourassa.app.api.FeedbackInput
import online.kourassa.app.api.LabCell
import online.kourassa.app.api.LabCreate
import online.kourassa.app.api.PresMarkInput
import online.kourassa.app.api.ProfPresentation
import online.kourassa.app.api.ProfWorkApi
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.grade.Grader
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberFileOpener
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.DangerButton
import online.kourassa.app.ui.kit.EmptyState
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
import online.kourassa.app.ui.student.Picker
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone
import java.io.File

private val COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

private fun labStateLabel(s: String) = when (s) {
    "open" -> R.string.labs_state_open
    "closed" -> R.string.labs_state_closed
    else -> R.string.labs_state_draft
}

private fun labStateTone(s: String) = when (s) {
    "open" -> Tone.Success
    "closed" -> Tone.Warning
    else -> Tone.Neutral
}

/** The class's labs (web: the Labs tab): live or to hand in, their progress. */
@Composable
fun ProfLabsTab(graph: AppGraph, klass: SchoolClass, live: Int, readOnly: Boolean) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val list = rememberLoaded(klass.id, refresh = live) { graph.profWorkApi.labs(klass.id) }
    var open by rememberSaveable(klass.id) { mutableStateOf<String?>(null) }
    var creating by remember { mutableStateOf(false) }
    open?.let { id ->
        BackHandler { open = null; list.reload() }
        LabScreen(graph, klass, id, live, readOnly, onBack = { open = null; list.reload() })
        return
    }
    LoadedContent(list) { labs ->
        online.kourassa.app.ui.kit.FabBox(if (!readOnly) stringResource(R.string.labs_newTitle) else null, { creating = true }) {
        LazyColumn(Modifier.fillMaxSize().testTag("prof-labs"), contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 96.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            if (labs.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.labs_empty), body = stringResource(R.string.labs_emptyHint), icon = R.drawable.ic_list) }
            if (labs.isNotEmpty()) item(key = "list") {
                online.kourassa.app.ui.kit.GroupCard(labs, COLUMN) { l ->
                    val meta = listOfNotNull(
                        stringResource(if (l.kind == "live") R.string.labs_kind_live else R.string.labs_kind_normal),
                        trp(R.plurals.labs_exercisesCount, l.exercises),
                        Dates.parse(l.sessionAt ?: l.closesAt)?.let { Dates.dateTime(it, null) },
                        l.progress?.takeIf { it.students > 0 }?.let { p -> "${p.finished} / ${p.students}" },
                    ).joinToString(" · ")
                    online.kourassa.app.ui.kit.KRow(l.title, subtitle = meta, icon = R.drawable.ic_school, tone = labStateTone(l.state), onClick = { open = l.id }) {
                        StatusChip(stringResource(labStateLabel(l.state)), labStateTone(l.state))
                    }
                }
            }
        }
        }
    }
    if (creating) {
        val sessions = rememberLoaded(klass.id) { graph.profApi.currentSessions(klass.id) }
        var title by remember { mutableStateOf("") }
        var liveKind by remember { mutableStateOf(false) }
        var session by remember { mutableStateOf("") }
        var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
        AlertDialog(
            onDismissRequest = { creating = false },
            title = { Text(stringResource(R.string.labs_newTitle)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    ErrorText.text(failure)?.let { Banner(it, Tone.Danger) }
                    KTextField(title, { title = it.take(200) }, stringResource(R.string.labs_title), hint = stringResource(R.string.labs_newPlaceholder))
                    Segmented(listOf(false to stringResource(R.string.labs_kind_normal), true to stringResource(R.string.labs_kind_live)), liveKind, { liveKind = it })
                    if (liveKind) {
                        val options = sessions.value.orEmpty().filter { it.status == "planned" || it.status == "open" }.map { s ->
                            Choice(s.id, listOfNotNull(s.groupName.ifEmpty { null }, Dates.parse(s.openedAt ?: s.plannedFor)?.let { Dates.dateTime(it, null) }).joinToString(" · "))
                        }
                        if (options.isEmpty()) Text(stringResource(R.string.labs_sessionNone), color = c.fgMuted)
                        else Picker(stringResource(R.string.labs_session), options, session, stringResource(R.string.labs_sessionPick), true) { session = it }
                    }
                }
            },
            confirmButton = {
                PrimaryButton(stringResource(R.string.labs_new), enabled = title.isNotBlank() && (!liveKind || session.isNotEmpty()), onClick = {
                    scope.launch {
                        when (val r = graph.profWorkApi.createLab(klass.id, LabCreate(title.trim(), if (liveKind) "live" else "normal", session.ifEmpty { null }))) {
                            is ApiResult.Ok -> { creating = false; open = r.value.id }
                            else -> failure = r
                        }
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { creating = false }) },
            containerColor = c.surface,
        )
    }
}

/** One lab: open or close it, release exercises, help requests, the live grid with feedback. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun LabScreen(graph: AppGraph, klass: SchoolClass, id: String, live: Int, readOnly: Boolean, onBack: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val labLive = online.kourassa.app.ui.common.rememberLiveRefresh(graph, "lab.submission_updated", "lab.exercise_released", "lab.state_changed", "lab.feedback_set", "lab.extension_set", "lab.help_updated")
    val lab = rememberLoaded(id, refresh = live + labLive) { graph.profWorkApi.lab(klass.id, id) }
    val grid = rememberLoaded(id, refresh = live + labLive) { graph.profWorkApi.grid(klass.id, id) }
    val room = rememberLoaded(id, refresh = live + labLive) { graph.profWorkApi.room(klass.id, id) }
    // The lab's channel: pushes for this grid come only while watched (the web's watchGrid).
    androidx.compose.runtime.LaunchedEffect(id) {
        graph.realtime.connected.collect { up -> if (up) graph.realtime.request("lab.grid_watch", kotlinx.serialization.json.buildJsonObject { put("lab_id", kotlinx.serialization.json.JsonPrimitive(id)) }) }
    }
    androidx.compose.runtime.DisposableEffect(id) { onDispose { graph.scope.launch { graph.realtime.request("lab.grid_leave", kotlinx.serialization.json.buildJsonObject { }, 5_000) } } }
    var projecting by rememberSaveable(id) { mutableStateOf(false) }
    if (projecting) {
        BackHandler { projecting = false }
        ProfLabProjector(graph, klass.id, id, onBack = { projecting = false })
        return
    }
    var cell by remember { mutableStateOf<LabCell?>(null) }
    var confirmClose by remember { mutableStateOf(false) }
    var message by remember { mutableStateOf("") }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    fun act(block: suspend () -> ApiResult<*>) {
        scope.launch {
            val r = block()
            failure = if (r is ApiResult.Ok) null else r
            lab.reload(); grid.reload(); room.reload()
        }
    }
    Column(Modifier.fillMaxSize().testTag("prof-lab")) {
        BackHeader(lab.value?.title ?: "", lab.value?.let { stringResource(if (it.kind == "live") R.string.labs_kind_live else R.string.labs_kind_normal) }, onBack)
        LoadedContent(lab) { l ->
            Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    StatusChip(stringResource(labStateLabel(l.state)), labStateTone(l.state))
                }
                ErrorText.text(failure)?.let { Banner(it, Tone.Danger) }
                if (!readOnly) {
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        if (l.state == "draft") PrimaryButton(stringResource(R.string.labs_open), onClick = { act { graph.profWorkApi.setLabState(klass.id, id, "open") } })
                        if (l.state == "open") SecondaryButton(stringResource(R.string.labs_close), onClick = { confirmClose = true })
                        if (l.kind == "live" && l.state == "open") SecondaryButton(stringResource(R.string.lpage_live_project), onClick = { projecting = true })
                    }
                }
                val help = room.value?.help.orEmpty()
                if (help.isNotEmpty()) {
                    KCard(Modifier.fillMaxWidth()) {
                        SectionTitle(stringResource(R.string.lpage_live_help_title))
                        for (h in help) {
                            Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Column(Modifier.weight(1f)) {
                                    Text(h.name, style = MaterialTheme.typography.bodyLarge, color = c.fg)
                                    if (h.note.isNotBlank()) Text(h.note, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                                }
                                if (!readOnly) {
                                    if (h.state == "open") SecondaryButton(stringResource(R.string.lpage_live_help_take), onClick = { act { graph.profWorkApi.takeHelp(klass.id, id, h.id) } })
                                    else GhostButton(stringResource(R.string.lpage_live_help_done), onClick = { act { graph.profWorkApi.closeHelp(klass.id, id, h.id) } })
                                }
                            }
                        }
                    }
                }
                if (l.state == "open" && l.kind == "live" && !readOnly) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        KTextField(message, { message = it.take(200) }, stringResource(R.string.lpage_live_message), Modifier.weight(1f))
                        SecondaryButton(stringResource(R.string.chat_send), enabled = message.isNotBlank(), onClick = { val t = message.trim(); message = ""; act { graph.profWorkApi.roomMessage(klass.id, id, t) } })
                    }
                }
                SectionTitle(stringResource(R.string.labs_exercises))
                l.exercisesList.sortedBy { it.position }.forEachIndexed { i, e ->
                    KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Text(e.title.ifEmpty { tr(R.string.labs_exerciseNumber, "n" to (i + 1)) }, Modifier.weight(1f), style = MaterialTheme.typography.titleSmall, color = c.fg)
                            val rel = Dates.parse(e.releasedAt)
                            if (rel != null) Text(tr(R.string.labs_released, "date" to Dates.dateTime(rel, null)), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                            else if (!readOnly && l.state != "closed") SecondaryButton(stringResource(R.string.labs_release), onClick = { act { graph.profWorkApi.releaseExercise(klass.id, id, e.id) } })
                        }
                    }
                }
                val g = grid.value
                if (g != null && l.exercisesList.isNotEmpty()) {
                    SectionTitle(stringResource(R.string.labs_answers))
                    if (g.students.isEmpty()) Text(stringResource(R.string.labs_gridEmpty), color = c.fgMuted)
                    val ex = l.exercisesList.sortedBy { it.position }
                    val byCell = g.submissions.associateBy { "${it.memberId}|${it.exerciseId}" }
                    val h = rememberScrollState()
                    Column(Modifier.horizontalScroll(h)) {
                        Row {
                            LabGridCell(stringResource(R.string.labs_gridStudent), 140, null, null)
                            ex.forEachIndexed { i, _ -> LabGridCell("${i + 1}", 56, null, null) }
                        }
                        for (s in g.students) {
                            Row {
                                LabGridCell(s.name, 140, null, null)
                                for (e in ex) {
                                    val sub = byCell["${s.memberId}|${e.id}"]
                                    LabGridCell(
                                        when { sub == null -> "·"; sub.mark == "ok" -> "✓"; sub.mark == "redo" -> "↺"; else -> "●" },
                                        56,
                                        when { sub == null -> null; sub.mark == "ok" -> Tone.Success; sub.mark == "redo" -> Tone.Warning; else -> Tone.Brand },
                                        sub?.let { { cell = it } },
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
    cell?.let { s ->
        SubmissionDialog(graph, klass, id, s, readOnly, onDismiss = { cell = null }) { cell = null; grid.reload() }
    }
    if (confirmClose) {
        AlertDialog(
            onDismissRequest = { confirmClose = false },
            title = { Text(tr(R.string.labs_closeTitle, "title" to (lab.value?.title ?: ""))) },
            text = { Text(stringResource(R.string.labs_closeBody)) },
            confirmButton = { PrimaryButton(stringResource(R.string.labs_close), onClick = { confirmClose = false; act { graph.profWorkApi.setLabState(klass.id, id, "close") } }) },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { confirmClose = false }) },
            containerColor = c.surface,
        )
    }
}

@Composable
private fun LabGridCell(text: String, width: Int, tone: Tone?, onClick: (() -> Unit)?) {
    val c = KTheme.colors
    var m = Modifier.width(width.dp).height(40.dp).border(0.5.dp, c.border)
    if (onClick != null) m = m.clickable(role = Role.Button, onClick = onClick)
    Box(m.padding(horizontal = 6.dp), contentAlignment = Alignment.CenterStart) {
        Text(
            text, maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall,
            color = when (tone) { Tone.Success -> c.successFg; Tone.Warning -> c.warningFg; Tone.Brand -> c.primaryFg; else -> c.fg },
        )
    }
}

/** A student's answer to an exercise: the latest revision and the professor's OK or redo with a comment. */
@Composable
private fun SubmissionDialog(graph: AppGraph, klass: SchoolClass, labId: String, cell: LabCell, readOnly: Boolean, onDismiss: () -> Unit, onSaved: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val open = rememberFileOpener(graph)
    val sub = rememberLoaded(cell.id) { graph.profWorkApi.submission(klass.id, labId, cell.id) }
    var status by remember { mutableStateOf(cell.mark ?: "ok") }
    var comment by remember { mutableStateOf("") }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(cell.name) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                val s = sub.value
                val last = s?.revisions?.maxByOrNull { it.rev }
                if (s?.feedback != null && comment.isEmpty() && s.feedback.comment.isNotEmpty()) comment = s.feedback.comment
                if (last == null) Text(stringResource(R.string.labs_answerNone), color = c.fgMuted)
                else {
                    Text(tr(R.string.labs_answerRev, "rev" to last.rev), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                    if (last.textMd.isNotBlank()) Markdown(last.textMd)
                    for (f in last.files) ListRow(f.name, icon = R.drawable.ic_download, onClick = { open(f.url, f.name, f.mime) })
                }
                ErrorText.text(failure)?.let { Banner(it, Tone.Danger) }
                if (!readOnly && last != null) {
                    Segmented(listOf("ok" to stringResource(R.string.labs_feedback_ok), "redo" to stringResource(R.string.labs_feedback_redo)), status, { status = it })
                    KTextField(comment, { comment = it.take(500) }, stringResource(R.string.labs_feedback_comment), singleLine = false)
                    if (cell.mark != null) GhostButton(stringResource(R.string.labs_feedback_remove), onClick = { scope.launch { if (graph.profWorkApi.setFeedback(klass.id, labId, cell.id, null) is ApiResult.Ok) onSaved() } })
                }
            }
        },
        confirmButton = {
            val rev = sub.value?.revisions?.maxOfOrNull { it.rev }
            if (!readOnly && rev != null) PrimaryButton(stringResource(R.string.common_save), onClick = {
                scope.launch {
                    when (val r = graph.profWorkApi.setFeedback(klass.id, labId, cell.id, FeedbackInput(status, comment.trim(), rev))) {
                        is ApiResult.Ok -> onSaved()
                        else -> failure = r
                    }
                }
            }) else GhostButton(stringResource(R.string.common_close), onClick = onDismiss)
        },
        dismissButton = { if (!readOnly) GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = c.surface,
    )
}

/** A photo shrunk to [max] pixels on its long side, as JPEG in the cache (the web's resizeImage). */
internal suspend fun shrinkPhoto(context: android.content.Context, uri: Uri, max: Int = 2400): Uri? = withContext(Dispatchers.IO) {
    runCatching {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        context.contentResolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, bounds) }
        var sample = 1
        while (maxOf(bounds.outWidth, bounds.outHeight) / (sample * 2) >= max) sample *= 2
        val bmp = context.contentResolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, BitmapFactory.Options().apply { inSampleSize = sample }) } ?: return@runCatching null
        val scale = minOf(1f, max.toFloat() / maxOf(bmp.width, bmp.height))
        val out = if (scale < 1f) Bitmap.createScaledBitmap(bmp, (bmp.width * scale).toInt(), (bmp.height * scale).toInt(), true) else bmp
        val file = File(File(context.cacheDir, "scans").apply { mkdirs() }, "scan-${System.currentTimeMillis()}.jpg")
        file.outputStream().use { out.compress(Bitmap.CompressFormat.JPEG, 85, it) }
        FileProvider.getUriForFile(context, context.packageName + ".files", file)
    }.getOrNull()
}

/** The class's written exams (web: the Exams tab): create one, scan each student's copy with the camera. */
@Composable
fun ProfExamsTab(graph: AppGraph, klass: SchoolClass, live: Int, readOnly: Boolean) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val zone = graph.session.account?.activeOrgTimezone
    val list = rememberLoaded(klass.id, refresh = live) { graph.profWorkApi.exams(klass.id) }
    var open by rememberSaveable(klass.id) { mutableStateOf<String?>(null) }
    var creating by remember { mutableStateOf(false) }
    open?.let { id ->
        BackHandler { open = null; list.reload() }
        ExamScreen(graph, klass, id, readOnly, onBack = { open = null; list.reload() })
        return
    }
    LoadedContent(list) { exams ->
        online.kourassa.app.ui.kit.FabBox(if (!readOnly) stringResource(R.string.writtenExams_new) else null, { creating = true }) {
        LazyColumn(Modifier.fillMaxSize().testTag("prof-exams"), contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 96.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            if (exams.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.writtenExams_empty), body = stringResource(R.string.writtenExams_emptyHint), icon = R.drawable.ic_list) }
            if (exams.isNotEmpty()) item(key = "list") {
                online.kourassa.app.ui.kit.GroupCard(exams, COLUMN) { e ->
                    val published = e.publishedAt != null
                    val meta = listOf(Dates.parse(e.date)?.let { Dates.day(it, zone) } ?: stringResource(R.string.writtenExams_noDate), "/ ${Grader.num(e.maxPoints)}", trp(R.plurals.writtenExams_copiesCount, e.copiesCount)).joinToString(" · ")
                    online.kourassa.app.ui.kit.KRow(e.title, subtitle = meta, icon = R.drawable.ic_grades, tone = if (published) Tone.Success else Tone.Brand, onClick = { open = e.id }) {
                        StatusChip(stringResource(if (published) R.string.writtenExams_marksState_published else R.string.writtenExams_marksState_draft), if (published) Tone.Success else Tone.Neutral)
                    }
                }
            }
        }
        }
    }
    if (creating) {
        var title by remember { mutableStateOf("") }
        var points by remember { mutableStateOf("20") }
        var day by remember { mutableStateOf("") }
        var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
        AlertDialog(
            onDismissRequest = { creating = false },
            title = { Text(stringResource(R.string.writtenExams_form_createTitle)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    ErrorText.text(failure, ProfWorkApi.EXAM_ERRORS)?.let { Banner(it, Tone.Danger) }
                    KTextField(title, { title = it.take(200) }, stringResource(R.string.writtenExams_form_title), hint = stringResource(R.string.writtenExams_form_titlePlaceholder))
                    KTextField(points, { points = it.take(7) }, stringResource(R.string.writtenExams_form_points), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal))
                    KTextField(day, { day = it.take(10) }, tr(R.string.writtenExams_form_date, "zone" to (zone ?: java.util.TimeZone.getDefault().id)), hint = "YYYY-MM-DD")
                }
            },
            confirmButton = {
                PrimaryButton(stringResource(R.string.writtenExams_form_create), enabled = title.isNotBlank() && Grader.numberOf(points) != null, onClick = {
                    scope.launch {
                        val date = day.trim().ifEmpty { null }?.let { "${it}T08:00" }
                        when (val r = graph.profWorkApi.createExam(klass.id, ExamInput(title.trim(), null, Grader.numberOf(points) ?: 20.0, date))) {
                            is ApiResult.Ok -> { creating = false; open = r.value.id }
                            else -> failure = r
                        }
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { creating = false }) },
            containerColor = c.surface,
        )
    }
}

/** One written exam: each student with the pages of their copy; add a page by photo or file. Marks go in the gradebook. */
@Composable
private fun ExamScreen(graph: AppGraph, klass: SchoolClass, id: String, readOnly: Boolean, onBack: () -> Unit) {
    val c = KTheme.colors
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val open = rememberFileOpener(graph)
    val exam = rememberLoaded(id) { graph.profWorkApi.exam(klass.id, id) }
    val members = rememberLoaded(klass.id) { graph.profApi.allMembers(klass.id) }
    var target by rememberSaveable { mutableStateOf<String?>(null) }
    var photo by rememberSaveable { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    fun upload(uri: Uri, memberId: String, isPhoto: Boolean) {
        busy = true
        scope.launch {
            val ready = if (isPhoto) shrinkPhoto(context, uri) ?: uri else uri
            val picked = graph.filesApi.describe(ready)
            if (picked == null) { busy = false; return@launch }
            when (val up = graph.filesApi.upload("written_exam_copy", picked)) {
                is ApiResult.Ok -> when (val r = graph.profWorkApi.addCopy(klass.id, id, memberId, up.value.id)) {
                    is ApiResult.Ok -> { failure = null; exam.reload() }
                    else -> failure = r
                }
                else -> failure = up
            }
            busy = false
        }
    }
    val camera = rememberLauncherForActivityResult(ActivityResultContracts.TakePicture()) { ok ->
        val m = target
        val p = photo
        if (ok && m != null && p != null) upload(Uri.parse(p), m, true)
    }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        val m = target
        if (uri != null && m != null) upload(uri, m, false)
    }
    fun takePhoto(memberId: String) {
        val file = File(File(context.cacheDir, "scans").apply { mkdirs() }, "shot-${System.currentTimeMillis()}.jpg")
        val uri = FileProvider.getUriForFile(context, context.packageName + ".files", file)
        target = memberId
        photo = uri.toString()
        runCatching { camera.launch(uri) }
    }
    Column(Modifier.fillMaxSize().testTag("prof-exam")) {
        BackHeader(exam.value?.title ?: "", exam.value?.let { "/ ${Grader.num(it.maxPoints)} · " + trp(R.plurals.writtenExams_copiesCount, it.copiesCount) }, onBack)
        LoadedContent(exam) { e ->
            val byMember = e.copies.groupBy { it.memberId }
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                item(key = "err") { ErrorText.text(failure, ProfWorkApi.EXAM_ERRORS)?.let { Banner(it, Tone.Danger, COLUMN) } }
                if (busy) item(key = "busy") { androidx.compose.material3.LinearProgressIndicator(COLUMN) }
                val list = members.value.orEmpty()
                if (list.isEmpty()) item(key = "none") { Text(stringResource(R.string.writtenExams_students_empty), color = c.fgMuted) }
                items(list, key = { it.id }) { m ->
                    val pages = byMember[m.id].orEmpty()
                    // The redesign's copy card: the student, the page count and state, the pages, then photo / file.
                    KCard(COLUMN, contentPadding = PaddingValues(14.dp)) {
                        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                                online.kourassa.app.ui.kit.Avatar(m.displayName, size = 36.dp)
                                Column(Modifier.weight(1f)) {
                                    Text(m.displayName, style = MaterialTheme.typography.titleSmall, color = c.fg)
                                    Text(if (pages.isEmpty()) stringResource(R.string.mobile_exam_noPages) else androidx.compose.ui.res.pluralStringResource(R.plurals.mobile_exam_pages, pages.size, pages.size), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                                }
                            }
                            if (pages.isNotEmpty()) Column(Modifier.fillMaxWidth().border(1.dp, c.border, online.kourassa.app.ui.theme.Radii.Control)) {
                                pages.forEachIndexed { i, p ->
                                    if (i > 0) online.kourassa.app.ui.kit.RowDivider(start = 62.dp)
                                    online.kourassa.app.ui.kit.KRow(tr(R.string.writtenExams_copies_page, "n" to (i + 1)), icon = R.drawable.ic_download, onClick = { open(p.url, p.name.ifEmpty { "copie-${i + 1}" }, p.mime) }) {
                                        if (!readOnly) GhostButton(stringResource(R.string.common_delete), onClick = {
                                            scope.launch { val r = graph.profWorkApi.removeCopy(klass.id, id, p.id); failure = if (r is ApiResult.Ok) null else r; exam.reload() }
                                        })
                                    }
                                }
                            }
                            if (!readOnly) Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                if (pages.isEmpty()) online.kourassa.app.ui.kit.PrimaryButton(stringResource(R.string.writtenExams_copies_photo), onClick = { takePhoto(m.id) }, enabled = !busy, modifier = Modifier.weight(1f))
                                else SecondaryButton(stringResource(R.string.writtenExams_copies_photo), onClick = { takePhoto(m.id) }, enabled = !busy, modifier = Modifier.weight(1f))
                                SecondaryButton(stringResource(R.string.writtenExams_copies_file), onClick = { target = m.id; picker.launch(arrayOf("image/*", "application/pdf")) }, enabled = !busy, modifier = Modifier.weight(1f))
                            }
                        }
                    }
                }
            }
        }
    }
}

/** The class's presentations (web: the Presentations tab): status and marks by criterion. */
@Composable
fun ProfPresentationsTab(graph: AppGraph, klass: SchoolClass, live: Int, readOnly: Boolean) {
    val c = KTheme.colors
    val list = rememberLoaded(klass.id, refresh = live) { graph.profWorkApi.presentations(klass.id) }
    var open by rememberSaveable(klass.id) { mutableStateOf<String?>(null) }
    LoadedContent(list) { all ->
        val p = all.firstOrNull { it.id == open }
        if (p != null) {
            BackHandler { open = null }
            PresentationScreen(graph, klass, p, readOnly, onBack = { open = null }, onChanged = { list.reload() })
            return@LoadedContent
        }
        LazyColumn(Modifier.fillMaxSize().testTag("prof-presentations"), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            if (all.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.presentations_empty), body = stringResource(R.string.presentations_emptyHint), icon = R.drawable.ic_groups) }
            if (all.isNotEmpty()) item(key = "list") {
                online.kourassa.app.ui.kit.GroupCard(all, COLUMN) { x ->
                    val meta = listOfNotNull(Dates.parse(x.scheduledAt)?.let { Dates.dateTime(it, null) }, x.room, x.assignees.joinToString(", ") { it.name }.ifEmpty { null }).joinToString(" · ")
                    online.kourassa.app.ui.kit.KRow(x.title, subtitle = meta.ifEmpty { null }, icon = R.drawable.ic_groups, tone = Tone.Accent, onClick = { open = x.id }) {
                        StatusChip(stringResource(presStatus(x.status)), if (x.status == "done") Tone.Success else if (x.status == "cancelled") Tone.Danger else Tone.Neutral)
                    }
                }
            }
        }
    }
}

internal fun presStatus(s: String) = when (s) {
    "ready_to_present" -> R.string.presentations_status_ready_to_present
    "done" -> R.string.presentations_status_done
    "cancelled" -> R.string.presentations_status_cancelled
    "excused" -> R.string.presentations_status_excused
    else -> R.string.presentations_status_in_progress
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PresentationScreen(graph: AppGraph, klass: SchoolClass, p: ProfPresentation, readOnly: Boolean, onBack: () -> Unit, onChanged: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var marks by remember(p.id, p.marks) { mutableStateOf(p.marks.associate { "${it.memberId}|${it.categoryId}" to Grader.num(it.value) }) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var saved by remember { mutableStateOf(false) }
    var status by remember(p.status) { mutableStateOf(p.status) }
    var motif by remember(p.motif) { mutableStateOf(p.motif.orEmpty()) }
    Column(Modifier.fillMaxSize().testTag("prof-presentation")) {
        BackHeader(p.title, Dates.parse(p.scheduledAt)?.let { Dates.dateTime(it, null) }, onBack)
        Column(COLUMN.verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            ErrorText.text(failure)?.let { Banner(it, Tone.Danger) }
            if (saved) Banner(stringResource(R.string.presentations_marks_saved), Tone.Success)
            if (p.description.isNotBlank()) KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) { Markdown(p.description) }
            online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.presentations_status_title))
            KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
                val statuses = listOf("in_progress", "ready_to_present", "done", "cancelled", "excused")
                Picker(stringResource(R.string.presentations_status_label), statuses.map { Choice(it, stringResource(presStatus(it))) }, status, "—", !readOnly) { status = it }
                if (status == "cancelled" || status == "excused") KTextField(motif, { motif = it.take(500) }, stringResource(R.string.presentations_motif_label), enabled = !readOnly)
                if (!readOnly && (status != p.status || motif != p.motif.orEmpty())) {
                    PrimaryButton(stringResource(R.string.presentations_status_apply), modifier = Modifier.padding(top = 10.dp).fillMaxWidth(), onClick = {
                        scope.launch {
                            val r = graph.profWorkApi.setStatus(klass.id, p.id, status, motif.trim().ifEmpty { null })
                            failure = if (r is ApiResult.Ok) null else r
                            onChanged()
                        }
                    })
                }
            }
            online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.presentations_marks_title), Modifier.padding(top = 4.dp))
            when {
                p.assignees.isEmpty() -> Text(stringResource(R.string.presentations_marks_noStudents), color = c.fgMuted)
                p.categories.isEmpty() -> Text(stringResource(R.string.presentations_marks_noCategories), color = c.fgMuted)
                else -> {
                    for (a in p.assignees) {
                        KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
                            Row(Modifier.padding(bottom = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                                online.kourassa.app.ui.kit.Avatar(a.name, size = 36.dp)
                                Text(a.name, style = MaterialTheme.typography.titleSmall, color = c.fg, modifier = Modifier.weight(1f))
                                p.totals.firstOrNull { it.memberId == a.memberId }?.total?.let {
                                    Text("${Grader.num(Grader.round2(it))} / ${Grader.num(p.maxTotal)}", style = MaterialTheme.typography.titleMedium, color = c.primary)
                                }
                            }
                            for (cat in p.categories) {
                                val key = "${a.memberId}|${cat.id}"
                                val bad = Grader.entryOf(marks[key].orEmpty(), cat.maxPoints)?.isNaN() == true
                                KTextField(
                                    marks[key].orEmpty(), { v -> marks = marks + (key to v.take(7)); saved = false },
                                    "${cat.name} (/ ${Grader.num(cat.maxPoints)})",
                                    error = if (bad) stringResource(R.string.presentations_marks_cellError) else null,
                                    enabled = !readOnly,
                                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                                )
                            }
                        }
                    }
                    if (!readOnly) {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            val inputs = p.assignees.flatMap { a -> p.categories.map { cat -> val k = "${a.memberId}|${cat.id}"; PresMarkInput(a.memberId, cat.id, Grader.entryOf(marks[k].orEmpty(), cat.maxPoints)) } }
                            PrimaryButton(stringResource(R.string.presentations_marks_save), modifier = Modifier.weight(1f), enabled = inputs.none { it.value?.isNaN() == true }, onClick = {
                                scope.launch {
                                    val r = graph.profWorkApi.setMarks(klass.id, p.id, inputs)
                                    failure = if (r is ApiResult.Ok) null else r
                                    saved = r is ApiResult.Ok
                                    onChanged()
                                }
                            })
                            val published = p.marksPublishedAt != null
                            SecondaryButton(stringResource(if (published) R.string.presentations_marks_unpublish else R.string.presentations_marks_publish), modifier = Modifier.weight(1f), onClick = {
                                scope.launch {
                                    val r = graph.profWorkApi.publishMarks(klass.id, p.id, !published)
                                    failure = if (r is ApiResult.Ok) null else r
                                    onChanged()
                                }
                            })
                        }
                    }
                }
            }
        }
    }
}
