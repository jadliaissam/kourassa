package online.kourassa.app.ui.student

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.clickable
import androidx.compose.foundation.border
import online.kourassa.app.ui.kit.KRow
import online.kourassa.app.ui.kit.GroupCard
import android.content.Intent
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.Choice
import online.kourassa.app.api.FilesApi
import online.kourassa.app.api.HelpBody
import online.kourassa.app.api.LabAnswerBody
import online.kourassa.app.api.LabExercise
import online.kourassa.app.api.MyLab
import online.kourassa.app.api.StudentFile
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.kit.autoMirror
import online.kourassa.app.ui.markdown.Markdown
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private const val LAB_FILES = 5
private const val LAB_TEXT = 50_000
private const val HELP_NOTE = 280

private val LAB_ERRORS = mapOf(
    "invalid_answer" to R.string.assignments_error_submission,
    "too_many_files" to R.string.assignments_error_tooManyFiles,
    "invalid_file_id" to R.string.labs_error_file,
    "file_too_large" to R.string.labs_answerFileTooLarge,
    "lab_closed" to R.string.labs_error_closed,
    "submission_changed" to R.string.labs_answerChanged,
    "not_found" to R.string.labs_missing,
    "help_pending" to R.string.student_help_errorPending,
    "help_limit" to R.string.student_help_errorLimit,
    "not_present" to R.string.labs_notPresent,
)

/** The class's labs (web StudentLabs): the list, then one lab with its exercises and answers. */
@Composable
fun LabsTab(graph: AppGraph, classId: String, zone: String?, live: Int, readOnly: Boolean) {
    var open by rememberSaveable(classId) { mutableStateOf<String?>(null) }
    val list = rememberLoaded(classId, refresh = live) { graph.labsApi.list(classId) }
    open?.let { id ->
        BackHandler { open = null; list.reload() }
        LabScreen(graph, classId, id, zone, live, readOnly, onBack = { open = null; list.reload() })
        return
    }
    val c = KTheme.colors
    LoadedContent(list) { labs ->
        if (labs.isEmpty()) {
            EmptyState(stringResource(R.string.class_tab_labs), icon = R.drawable.ic_list)
            return@LoadedContent
        }
        LazyColumn(Modifier.widthIn(max = 720.dp).fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            item(key = "list") {
                GroupCard(labs) { l ->
                    val due = Dates.parse(l.extensionUntil ?: l.closesAt)?.let { tr(R.string.labs_dueOn, "date" to Dates.dateTime(it, zone)) }
                    KRow(
                        l.title,
                        subtitle = listOfNotNull(trp(R.plurals.labs_exercisesCount, l.exercises), due).joinToString(" · "),
                        icon = R.drawable.ic_school,
                        tone = if (l.kind == "live") Tone.Warning else Tone.Brand,
                        onClick = { open = l.id },
                    ) {
                        when {
                            l.kind == "live" && l.state != "closed" -> StatusChip(stringResource(R.string.labs_kind_live), Tone.Warning)
                            l.extensionUntil != null && l.state == "closed" -> StatusChip(stringResource(R.string.labs_extension_openForYou), Tone.Brand)
                            l.state == "closed" -> StatusChip(stringResource(R.string.labs_state_closed), Tone.Neutral)
                            else -> StatusChip(stringResource(R.string.labs_state_open), Tone.Success)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun LabScreen(graph: AppGraph, classId: String, labId: String, zone: String?, live: Int, readOnly: Boolean, onBack: () -> Unit) {
    val c = KTheme.colors
    val loaded = rememberLoaded(classId, labId, refresh = live) { graph.labsApi.get(classId, labId) }
    Column(Modifier.fillMaxSize()) {
        val lab = loaded.value
        online.kourassa.app.ui.kit.ScreenHeader(
            lab?.title.orEmpty(),
            subtitle = lab?.let { l -> Dates.parse(l.extensionUntil ?: l.closesAt)?.let { tr(R.string.labs_dueOn, "date" to Dates.dateTime(it, zone)) } },
            onBack = onBack,
        )
        LoadedContent(loaded) { lab -> LabBody(graph, classId, lab, zone, readOnly, onChanged = { loaded.reload() }) }
    }
}

@Composable
private fun LabBody(graph: AppGraph, classId: String, lab: MyLab, zone: String?, readOnly: Boolean, onChanged: () -> Unit) {
    val c = KTheme.colors
    val openFile = online.kourassa.app.ui.common.rememberFileOpener(graph)
    val extended = lab.extensionUntil != null && lab.state == "closed"
    val closed = lab.state == "closed" && !extended
    val canAnswer = !readOnly && !closed && lab.present != false
    Column(Modifier.widthIn(max = 720.dp).fillMaxWidth().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        if (extended) Dates.parse(lab.extensionUntil)?.let { Banner(tr(R.string.labs_extension_notice, "date" to Dates.dateTime(it, zone)), Tone.Brand) }
        if (closed) Banner(stringResource(R.string.labs_studentClosed), Tone.Neutral)
        if (lab.present == false) Banner(stringResource(R.string.labs_notPresent), Tone.Warning)
        lab.roomMessage?.takeIf { it.text.isNotBlank() }?.let { Banner(stringResource(R.string.student_lab_roomMessage) + " : " + it.text, Tone.Brand) }
        if (lab.kind == "live" && !closed && !readOnly) HelpCard(graph, classId, lab, onChanged)
        if (lab.bodyMd.isNotBlank()) KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(14.dp)) { Markdown(lab.bodyMd) }
        if (lab.files.isNotEmpty()) {
            online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.labs_files))
            online.kourassa.app.ui.kit.GroupCard(lab.files) { f -> online.kourassa.app.ui.kit.KRow(f.name, icon = R.drawable.ic_download, onClick = if (f.url.isNotEmpty()) ({ openFile(f.url, f.name, f.mime) }) else null) }
        }
        if (lab.exercises.isEmpty() && lab.kind == "live") Text(stringResource(R.string.labs_liveWaiting), color = c.fgMuted)
        for (e in lab.exercises.sortedBy { it.position }) {
            ExerciseCard(graph, classId, lab.id, e, zone, canAnswer, onConflict = onChanged)
        }
    }
}


@Composable
private fun FileRow(graph: AppGraph, f: StudentFile, onOpen: () -> Unit, onRemove: (() -> Unit)? = null) {
    val c = KTheme.colors
    // The redesign's file row: a bordered inner card with the file bubble, its name and an action.
    Row(
        Modifier.fillMaxWidth().border(1.dp, c.border, online.kourassa.app.ui.theme.Radii.Control)
            .then(if (f.url.isNotEmpty()) Modifier.clickable(onClickLabel = f.name, onClick = onOpen) else Modifier)
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        online.kourassa.app.ui.kit.IconTile(R.drawable.ic_download, Tone.Brand, size = 32)
        Text(f.name, style = MaterialTheme.typography.titleSmall, color = c.fg, modifier = Modifier.weight(1f))
        onRemove?.let { GhostButton(stringResource(R.string.labs_answerFileRemove), onClick = it) }
    }
}

@Composable
private fun ExerciseCard(graph: AppGraph, classId: String, labId: String, e: LabExercise, zone: String?, canAnswer: Boolean, onConflict: () -> Unit) {
    val c = KTheme.colors
    val openFile = online.kourassa.app.ui.common.rememberFileOpener(graph)
    val scope = rememberCoroutineScope()
    var text by rememberSaveable(e.id) { mutableStateOf(e.answer?.textMd.orEmpty()) }
    val files = remember(e.id) { mutableStateListOf<StudentFile>().apply { addAll(e.answer?.files.orEmpty()) } }
    var rev by remember(e.id, e.answer?.rev) { mutableStateOf(e.answer?.rev ?: 0) }
    var savedAt by remember(e.id) { mutableStateOf(e.answer?.updatedAt) }
    var busy by remember { mutableStateOf(false) }
    var saved by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        val room = LAB_FILES - files.size
        if (uris.isEmpty() || room <= 0) return@rememberLauncherForActivityResult
        busy = true
        scope.launch {
            for (uri in uris.take(room)) {
                val p = graph.filesApi.describe(uri) ?: continue
                if (p.size > FilesApi.MAX_SUBMISSION_BYTES) { failure = ApiResult.HttpError(400, "file_too_large", ""); continue }
                when (val r = graph.filesApi.upload("lab_submission", p)) {
                    is ApiResult.Ok -> files += StudentFile(r.value.id, r.value.name, r.value.mime, r.value.size, r.value.url)
                    else -> failure = r
                }
            }
            busy = false
        }
    }
    val fb = e.answer?.feedback?.takeIf { !it.cleared && it.status.isNotEmpty() }
    KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(14.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(
                tr(R.string.labs_exerciseNumber, "n" to e.position) + if (e.title.isNotBlank()) " · " + e.title else "",
                style = MaterialTheme.typography.titleSmall,
                color = c.fg,
                modifier = Modifier.weight(1f).semantics { heading() },
            )
            if (fb != null) StatusChip(stringResource(if (fb.status == "redo") R.string.labs_feedback_redo else R.string.labs_feedback_ok), if (fb.status == "redo") Tone.Warning else Tone.Success)
        }
        if (e.bodyMd.isNotBlank()) Markdown(e.bodyMd, Modifier.padding(top = 6.dp))
        e.file?.let { f -> Box(Modifier.padding(top = 8.dp)) { FileRow(graph, f, onOpen = { openFile(f.url, f.name, f.mime) }) } }
        if (fb != null) {
            val words = listOf(stringResource(R.string.labs_feedback_title) + " : " + fb.comment.ifBlank { stringResource(if (fb.status == "redo") R.string.labs_feedback_redo else R.string.labs_feedback_ok) }, if (fb.status == "redo") stringResource(R.string.labs_feedback_redoHint) else "").filter { it.isNotBlank() }.joinToString(" ")
            Banner(words, if (fb.status == "redo") Tone.Warning else Tone.Success, Modifier.padding(top = 8.dp))
        }
        Column(Modifier.padding(top = 10.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            ErrorText.text(failure, LAB_ERRORS)?.let { Banner(it, if ((failure as? ApiResult.HttpError)?.code == "submission_changed") Tone.Warning else Tone.Danger) }
            if (canAnswer) {
                KTextField(
                    value = text,
                    onValueChange = { if (it.length <= LAB_TEXT) { text = it; saved = false } },
                    label = stringResource(R.string.labs_answer),
                    modifier = Modifier.fillMaxWidth(),
                    singleLine = false,
                    minLines = 4,
                    enabled = !busy,
                )
            } else {
                Text(stringResource(R.string.labs_answer), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                if (text.isBlank() && files.isEmpty()) Text(stringResource(R.string.labs_answerNone), color = c.fgMuted) else if (text.isNotBlank()) Markdown(text)
            }
            for (f in files.toList()) FileRow(graph, f, onOpen = { openFile(f.url, f.name, f.mime) }, onRemove = if (canAnswer) ({ files.remove(f); saved = false }) else null)
            if (canAnswer) Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (files.size < LAB_FILES) SecondaryButton(stringResource(R.string.labs_answerFileAdd), onClick = { picker.launch(arrayOf("*/*")) }, enabled = !busy, icon = R.drawable.ic_link, modifier = Modifier.weight(1f))
                PrimaryButton(stringResource(R.string.labs_answerSave), loading = busy, enabled = !busy && (text.isNotBlank() || files.isNotEmpty()), modifier = Modifier.weight(2f), onClick = {
                    busy = true
                    failure = null
                    scope.launch {
                        val r = graph.labsApi.save(classId, labId, e.id, LabAnswerBody(rev, text, files.map { it.id }))
                        busy = false
                        when {
                            r is ApiResult.Ok -> { rev = r.value.rev; savedAt = r.value.updatedAt; saved = true }
                            r is ApiResult.HttpError && r.code == "submission_changed" -> { failure = r; onConflict() }
                            else -> failure = r
                        }
                    }
                })
            }
            if (saved) Text(stringResource(R.string.labs_answerSavedNow), style = MaterialTheme.typography.labelMedium, color = c.successFg)
            else Dates.parse(savedAt)?.let { Text(tr(R.string.labs_answerSaved, "date" to Dates.dateTime(it, zone)), style = MaterialTheme.typography.labelSmall, color = c.fgMuted) }
        }
    }
}

@Composable
private fun HelpCard(graph: AppGraph, classId: String, lab: MyLab, onChanged: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var asking by remember { mutableStateOf(false) }
    var note by remember { mutableStateOf("") }
    var exercise by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val help = lab.help?.takeIf { it.state == "open" || it.state == "taken" }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.student_help_title))
        ErrorText.text(failure, LAB_ERRORS)?.let { Banner(it, Tone.Danger, Modifier.padding(vertical = 6.dp)) }
        when {
            help != null -> {
                Text(stringResource(if (help.takenAt != null) R.string.student_help_taken else R.string.student_help_waiting), style = MaterialTheme.typography.bodyMedium, color = c.fg)
                GhostButton(stringResource(R.string.student_help_withdraw), enabled = !busy, onClick = {
                    busy = true
                    scope.launch {
                        val r = graph.labsApi.withdrawHelp(classId, lab.id)
                        busy = false
                        if (r is ApiResult.Ok) onChanged() else failure = r
                    }
                })
            }
            asking -> Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(R.string.student_help_dialogHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                if (lab.exercises.isNotEmpty()) {
                    Picker(
                        stringResource(R.string.student_help_exercise),
                        lab.exercises.sortedBy { it.position }.map { Choice(it.id, tr(R.string.labs_exerciseNumber, "n" to it.position) + if (it.title.isNotBlank()) " · " + it.title else "") },
                        exercise,
                        stringResource(R.string.student_help_exerciseNone),
                        !busy,
                    ) { exercise = it }
                }
                KTextField(
                    value = note,
                    onValueChange = { if (it.length <= HELP_NOTE && '\n' !in it) note = it },
                    label = stringResource(R.string.student_help_note),
                    hint = stringResource(R.string.student_help_noteHint),
                    modifier = Modifier.fillMaxWidth(),
                    enabled = !busy,
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    PrimaryButton(stringResource(R.string.student_help_send), loading = busy, enabled = !busy, onClick = {
                        busy = true
                        failure = null
                        scope.launch {
                            val r = graph.labsApi.askHelp(classId, lab.id, HelpBody(exercise.ifEmpty { null }, note.trim()))
                            busy = false
                            if (r is ApiResult.Ok) { asking = false; onChanged() } else failure = r
                        }
                    })
                    GhostButton(stringResource(R.string.common_cancel), onClick = { asking = false }, enabled = !busy)
                }
            }
            else -> {
                Text(stringResource(R.string.student_help_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                SecondaryButton(stringResource(R.string.student_help_ask), onClick = { asking = true }, modifier = Modifier.padding(top = 6.dp))
            }
        }
    }
}
