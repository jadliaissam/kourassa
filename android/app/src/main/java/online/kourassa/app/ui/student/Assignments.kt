package online.kourassa.app.ui.student

import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.background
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
import online.kourassa.app.api.FilesApi
import online.kourassa.app.api.MyAssignment
import online.kourassa.app.api.StudentFile
import online.kourassa.app.api.SubmissionBody
import online.kourassa.app.i18n.tr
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
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.kit.autoMirror
import online.kourassa.app.ui.markdown.Markdown
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private const val MAX_FILES = 5
private const val MAX_TEXT = 50_000

private val SUBMISSION_ERRORS = mapOf(
    "invalid_submission" to R.string.assignments_error_submission,
    "too_many_files" to R.string.assignments_error_tooManyFiles,
    "invalid_file_id" to R.string.assignments_error_file,
    "upload_missing" to R.string.assignments_error_file,
    "upload_mismatch" to R.string.assignments_error_file,
    "upload_refused" to R.string.assignments_error_file,
    "file_too_large" to R.string.assignments_error_tooLarge,
    "assignment_closed" to R.string.assignments_error_closed,
    "submission_changed" to R.string.assignments_error_changed,
    "not_found" to R.string.assignments_error_gone,
)

/** The class's assignments (web StudentAssignments): a list, and one to read and hand in. */
@Composable
fun AssignmentsTab(graph: AppGraph, classId: String, zone: String?, live: Int, readOnly: Boolean) {
    var open by rememberSaveable(classId) { mutableStateOf<String?>(null) }
    val list = rememberLoaded(classId, refresh = live) { graph.studentApi.assignments(classId) }
    val current = open?.let { id -> list.value?.firstOrNull { it.id == id } }
    if (current != null) {
        BackHandler { open = null }
        AssignmentScreen(graph, classId, current, zone, readOnly, onBack = { open = null }, onSaved = { list.reload() })
        return
    }
    LoadedContent(list) { items ->
        if (items.isEmpty()) {
            EmptyState(stringResource(R.string.assignments_empty), icon = R.drawable.ic_list)
        } else {
            LazyColumn(Modifier.widthIn(max = 720.dp).fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                item(key = "list") {
                    GroupCard(items) { a ->
                        KRow(
                            a.title,
                            subtitle = Dates.parse(a.endsAt)?.let { tr(R.string.assignments_dueOn, "date" to Dates.dateTime(it, zone)) },
                            icon = R.drawable.ic_list,
                            tone = if (a.submission != null) Tone.Success else Tone.Brand,
                            onClick = { open = a.id },
                        ) {
                            if (a.submission != null) StatusChip(stringResource(R.string.assignments_submitted), Tone.Success)
                            else StatusChip(stringResource(R.string.assignments_noSubmission), Tone.Neutral)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun AssignmentScreen(graph: AppGraph, classId: String, a: MyAssignment, zone: String?, readOnly: Boolean, onBack: () -> Unit, onSaved: () -> Unit) {
    val c = KTheme.colors
    val context = LocalContext.current
    val openFile = online.kourassa.app.ui.common.rememberFileOpener(graph)
    val scope = rememberCoroutineScope()
    var text by rememberSaveable(a.id) { mutableStateOf(a.submission?.textMd.orEmpty()) }
    val files = remember(a.id) { mutableStateListOf<StudentFile>().apply { addAll(a.submission?.files.orEmpty()) } }
    var rev by remember(a.id) { mutableStateOf(a.submission?.rev ?: 0) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var saved by remember { mutableStateOf(false) }
    val ends = Dates.parse(a.endsAt)
    val closed = ends != null && ends.time < System.currentTimeMillis()
    val canEdit = !closed && !readOnly
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        val room = MAX_FILES - files.size
        if (uris.isEmpty() || room <= 0) return@rememberLauncherForActivityResult
        busy = true
        scope.launch {
            for (uri in uris.take(room)) {
                val p = graph.filesApi.describe(uri) ?: continue
                if (p.size > FilesApi.MAX_SUBMISSION_BYTES) {
                    failure = ApiResult.HttpError(400, "file_too_large", "")
                    continue
                }
                when (val r = graph.filesApi.upload("assignment_submission", p)) {
                    is ApiResult.Ok -> files += StudentFile(r.value.id, r.value.name, r.value.mime, r.value.size, r.value.url)
                    else -> failure = r
                }
            }
            busy = false
        }
    }
    Column(Modifier.fillMaxSize()) {
        online.kourassa.app.ui.kit.ScreenHeader(a.title, subtitle = ends?.let { tr(R.string.assignments_dueOn, "date" to Dates.dateTime(it, zone)) }, onBack = onBack)
        Column(Modifier.weight(1f).widthIn(max = 720.dp).fillMaxWidth().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            val ext = Dates.parse(a.extensionUntil)
            if (ext != null && a.extensionUntil == a.endsAt) Banner(tr(R.string.assignments_extension_notice, "date" to Dates.dateTime(ext, zone)), Tone.Brand)
            if (closed) Banner(stringResource(R.string.assignments_closed), Tone.Neutral)
            if (a.bodyMd.isNotBlank()) KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(14.dp)) { Markdown(a.bodyMd) }
            if (saved) Banner(stringResource(R.string.assignments_saved), Tone.Success)
            ErrorText.text(failure, SUBMISSION_ERRORS)?.let { Banner(it, Tone.Danger) }
            KTextField(
                value = text,
                onValueChange = { if (it.length <= MAX_TEXT) text = it },
                label = stringResource(R.string.assignments_yourText),
                modifier = Modifier.fillMaxWidth(),
                enabled = canEdit,
                singleLine = false,
                minLines = 6,
            )
            if (files.isNotEmpty()) online.kourassa.app.ui.kit.GroupCard(files.toList()) { f ->
                online.kourassa.app.ui.kit.KRow(
                    f.name,
                    subtitle = f.size.takeIf { it > 0 }?.let { android.text.format.Formatter.formatShortFileSize(context, it) },
                    icon = R.drawable.ic_download,
                    onClick = if (f.url.isNotEmpty()) ({ openFile(f.url, f.name, f.mime) }) else null,
                ) { if (canEdit) GhostButton(stringResource(R.string.assignments_removeFile), onClick = { files.remove(f) }) }
            }
            if (canEdit && files.size < MAX_FILES) SecondaryButton(stringResource(R.string.assignments_addFile), onClick = { picker.launch(arrayOf("*/*")) }, icon = R.drawable.ic_link, modifier = Modifier.fillMaxWidth())
            a.submission?.updatedAt?.let { Dates.parse(it) }?.let { Text(tr(R.string.assignments_lastSaved, "date" to Dates.dateTime(it, zone)), style = MaterialTheme.typography.labelSmall, color = c.fgMuted) }
        }
        if (canEdit) {
            // The redesign's footer: the submit button pinned under the form.
            androidx.compose.material3.HorizontalDivider(color = c.border)
            Box(Modifier.fillMaxWidth().background(c.surface).padding(horizontal = 16.dp, vertical = 10.dp).navigationBarsPadding()) {
                PrimaryButton(
                    stringResource(R.string.assignments_submit),
                    onClick = {
                        busy = true
                        saved = false
                        scope.launch {
                            val r = graph.studentApi.saveSubmission(classId, a.id, SubmissionBody(rev, text, files.map { it.id }))
                            busy = false
                            if (r is ApiResult.Ok) {
                                rev = r.value.rev
                                saved = true
                                failure = null
                                onSaved()
                            } else {
                                failure = r
                            }
                        }
                    },
                    modifier = Modifier.fillMaxWidth(),
                    enabled = !busy && (text.isNotBlank() || files.isNotEmpty()),
                    loading = busy,
                )
            }
        }
    }
}
