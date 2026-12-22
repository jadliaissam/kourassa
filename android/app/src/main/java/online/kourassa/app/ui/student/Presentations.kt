package online.kourassa.app.ui.student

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
import online.kourassa.app.api.Presentation
import online.kourassa.app.api.PresentationStatusBody
import online.kourassa.app.api.PresentationsApi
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
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private val PRESENTATION_ERRORS = mapOf(
    "invalid_status" to R.string.presentations_error_status,
    "invalid_file_id" to R.string.presentations_error_file,
    "upload_missing" to R.string.presentations_error_file,
    "upload_mismatch" to R.string.presentations_error_file,
    "too_many_resources" to R.string.presentations_error_tooManyResources,
    "class_read_only" to R.string.presentations_error_readOnly,
    "not_found" to R.string.presentations_error_gone,
    "uploads_closed" to R.string.studentPresentations_error_uploadsClosed,
    "not_uploader" to R.string.studentPresentations_error_notUploader,
)

private val STATUS_LABEL = mapOf(
    "in_progress" to R.string.presentations_status_in_progress,
    "ready_to_present" to R.string.presentations_status_ready_to_present,
    "done" to R.string.presentations_status_done,
    "cancelled" to R.string.presentations_status_cancelled,
    "excused" to R.string.presentations_status_excused,
)

private fun statusTone(s: String) = when (s) {
    "done" -> Tone.Success
    "ready_to_present" -> Tone.Brand
    "cancelled" -> Tone.Danger
    "excused" -> Tone.Neutral
    else -> Tone.Warning
}

private fun num(x: Double) = if (x % 1.0 == 0.0) x.toLong().toString() else "%.2f".format(x).trimEnd('0').trimEnd('.', ',')

/** The presentations assigned to the student (web StudentPresentations): status, marks once published, files. */
@Composable
fun PresentationsTab(graph: AppGraph, classId: String, zone: String?, live: Int, readOnly: Boolean) {
    var open by rememberSaveable(classId) { mutableStateOf<String?>(null) }
    val list = rememberLoaded(classId, refresh = live) { graph.presentationsApi.list(classId) }
    val current = open?.let { id -> list.value?.firstOrNull { it.id == id } }
    if (current != null) {
        BackHandler { open = null }
        PresentationScreen(graph, classId, current, zone, readOnly, onBack = { open = null }, onChanged = { list.reload() })
        return
    }
    val c = KTheme.colors
    LoadedContent(list) { items ->
        if (items.isEmpty()) {
            EmptyState(stringResource(R.string.presentations_empty), icon = R.drawable.ic_list)
            return@LoadedContent
        }
        LazyColumn(Modifier.widthIn(max = 720.dp).fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            item(key = "list") {
                GroupCard(items) { p ->
                    KRow(
                        p.title,
                        subtitle = Dates.parse(p.scheduledAt)?.let { Dates.dateTime(it, p.timezone ?: zone) + (p.room?.let { r -> " · $r" } ?: "") },
                        icon = R.drawable.ic_person,
                        tone = Tone.Warning,
                        onClick = { open = p.id },
                    ) {
                        StatusChip(stringResource(STATUS_LABEL[p.status] ?: R.string.presentations_status_in_progress), statusTone(p.status))
                    }
                }
            }
        }
    }
}

@Composable
private fun PresentationScreen(graph: AppGraph, classId: String, p: Presentation, zone: String?, readOnly: Boolean, onBack: () -> Unit, onChanged: () -> Unit) {
    val c = KTheme.colors
    val openFile = online.kourassa.app.ui.common.rememberFileOpener(graph)
    val scope = rememberCoroutineScope()
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var note by remember { mutableStateOf<Int?>(null) }
    var busy by remember { mutableStateOf(false) }
    var next by remember(p.status) { mutableStateOf(p.status) }
    var motif by remember { mutableStateOf("") }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        val picked = graph.filesApi.describe(uri) ?: return@rememberLauncherForActivityResult
        busy = true
        scope.launch {
            val up = graph.filesApi.upload("presentation_resource", picked)
            val r = if (up is ApiResult.Ok) graph.presentationsApi.addResource(classId, p.id, up.value.id) else up
            busy = false
            if (r is ApiResult.Ok) { failure = null; note = R.string.presentations_resources_added; onChanged() } else failure = r
        }
    }
    Column(Modifier.fillMaxSize()) {
        Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 10.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = androidx.compose.foundation.layout.Arrangement.spacedBy(10.dp)) {
            online.kourassa.app.ui.kit.BackButton(onBack, stringResource(R.string.presentations_back))
            Text(p.title, style = MaterialTheme.typography.titleLarge, color = c.fg, modifier = Modifier.weight(1f).semantics { heading() })
        }
        Column(Modifier.widthIn(max = 720.dp).fillMaxWidth().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (readOnly) Banner(stringResource(R.string.presentations_readOnly), Tone.Neutral)
            ErrorText.text(failure, PRESENTATION_ERRORS)?.let { Banner(it, Tone.Danger, onDismiss = { failure = null }) }
            note?.let { Banner(stringResource(it), Tone.Success, onDismiss = { note = null }) }
            KCard(Modifier.fillMaxWidth()) {
                Dates.parse(p.scheduledAt)?.let { Text(Dates.dateTime(it, p.timezone ?: zone), style = MaterialTheme.typography.bodyMedium, color = c.fg) }
                val extra = listOfNotNull(p.durationMinutes?.let { "$it min" }, p.room)
                if (extra.isNotEmpty()) Text(extra.joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                if (p.description.isNotBlank()) Text(p.description, style = MaterialTheme.typography.bodyMedium, color = c.fg, modifier = Modifier.padding(top = 6.dp))
                Text(trp(R.plurals.presentations_group_title, p.assignees.size), style = MaterialTheme.typography.labelMedium, color = c.fgMuted, modifier = Modifier.padding(top = 10.dp))
                val meLabel = stringResource(R.string.studentPresentations_me)
                Text(p.assignees.joinToString(", ") { a -> if (a.me) "${a.name} ($meLabel)" else a.name }, style = MaterialTheme.typography.bodyMedium, color = c.fg)
            }
            KCard(Modifier.fillMaxWidth()) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    SectionTitle(stringResource(R.string.presentations_status_title))
                    StatusChip(stringResource(STATUS_LABEL[p.status] ?: R.string.presentations_status_in_progress), statusTone(p.status))
                }
                p.motif?.takeIf { it.isNotBlank() }?.let { Text(tr(R.string.presentations_status_motifShown, "motif" to it), style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
                if (!readOnly) {
                    Column(Modifier.padding(top = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Picker(
                            stringResource(R.string.presentations_status_label),
                            PresentationsApi.STATUSES.map { Choice(it, stringResource(STATUS_LABEL.getValue(it))) },
                            next,
                            stringResource(STATUS_LABEL.getValue(p.status)),
                            !busy,
                        ) { if (it.isNotEmpty()) next = it }
                        Text(stringResource(R.string.studentPresentations_statusHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        val needsMotif = next in PresentationsApi.MOTIF
                        if (needsMotif) {
                            KTextField(value = motif, onValueChange = { if (it.length <= 500) motif = it }, label = tr(R.string.presentations_status_motifShown, "motif" to "").trimEnd(' ', ':'), modifier = Modifier.fillMaxWidth(), singleLine = false, minLines = 2, enabled = !busy)
                        }
                        PrimaryButton(
                            stringResource(R.string.presentations_status_apply),
                            loading = busy,
                            enabled = !busy && (next != p.status || needsMotif) && (!needsMotif || motif.isNotBlank()),
                            onClick = {
                                busy = true
                                scope.launch {
                                    val r = graph.presentationsApi.setStatus(classId, p.id, PresentationStatusBody(next, if (needsMotif) motif.trim() else null))
                                    busy = false
                                    if (r is ApiResult.Ok) { failure = null; motif = ""; note = R.string.presentations_status_saved; onChanged() } else failure = r
                                }
                            },
                        )
                    }
                }
            }
            KCard(Modifier.fillMaxWidth()) {
                SectionTitle(stringResource(R.string.presentations_marks_title))
                val me = p.assignees.firstOrNull { it.me }?.memberId
                if (p.marksPublishedAt == null || me == null) {
                    Text(stringResource(R.string.studentPresentations_marksHidden), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
                } else {
                    for (cat in p.categories) {
                        val v = p.marks.firstOrNull { it.memberId == me && it.categoryId == cat.id }?.value
                        Row {
                            Text(cat.name, style = MaterialTheme.typography.bodyMedium, color = c.fg, modifier = Modifier.weight(1f))
                            Text("${v?.let { num(it) } ?: "—"} / ${num(cat.maxPoints)}", style = MaterialTheme.typography.titleSmall, color = c.fg)
                        }
                    }
                    p.totals.firstOrNull { it.memberId == me }?.total?.let { t ->
                        Text(tr(R.string.presentations_marks_total, "total" to num(t), "max" to num(p.maxTotal)), style = MaterialTheme.typography.titleMedium, color = c.fg, modifier = Modifier.padding(top = 8.dp))
                    }
                }
            }
            KCard(Modifier.fillMaxWidth()) {
                SectionTitle(trp(R.plurals.presentations_resources_title, p.resources.size))
                if (p.resources.isEmpty()) Text(stringResource(R.string.presentations_resources_empty), color = c.fgMuted)
                for (res in p.resources) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Column(Modifier.weight(1f)) {
                            Text(res.name, style = MaterialTheme.typography.bodyMedium, color = c.primaryFg)
                            if (res.byProfessor) Text(stringResource(R.string.presentations_resources_byProfessor), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                        }
                        if (res.url.isNotEmpty()) GhostButton(stringResource(R.string.mobile_open_web), onClick = { openFile(res.url, res.name, res.mime) })
                        if (res.mine && !readOnly && p.uploadsOpen) GhostButton(stringResource(R.string.assignments_removeFile), enabled = !busy, onClick = {
                            busy = true
                            scope.launch {
                                val r = graph.presentationsApi.removeResource(classId, p.id, res.id)
                                busy = false
                                if (r is ApiResult.Ok) { note = R.string.presentations_resources_removed; onChanged() } else failure = r
                            }
                        })
                    }
                }
                if (!readOnly) {
                    if (p.uploadsOpen) SecondaryButton(stringResource(R.string.presentations_resources_add), onClick = { picker.launch(arrayOf("*/*")) }, enabled = !busy, icon = R.drawable.ic_link, modifier = Modifier.padding(top = 8.dp))
                    else Text(stringResource(R.string.studentPresentations_uploadsClosed), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 8.dp))
                }
            }
        }
    }
}
