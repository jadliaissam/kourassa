package online.kourassa.app.ui.student

import androidx.compose.ui.unit.sp
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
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
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.FilesApi
import online.kourassa.app.api.Justifiable
import online.kourassa.app.api.JustifyBody
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private const val NOTE_MAX = 1000
private const val FILE_MAX = 5L * 1024 * 1024
private val FILE_TYPES = arrayOf("application/pdf", "image/png", "image/jpeg", "image/webp")

private val JUSTIFY_ERRORS = mapOf(
    "empty_justification" to R.string.justify_error_empty,
    "invalid_note" to R.string.justify_error_note,
    "not_justifiable" to R.string.justify_error_notJustifiable,
    "justification_pending" to R.string.justify_error_pending,
    "file_too_large" to R.string.justify_error_fileTooLarge,
    "type_not_allowed" to R.string.justify_error_fileType,
    "invalid_file_id" to R.string.justify_error_fileType,
)

/** The student's absences and lates with their justification (web: "Mes absences et retards"). */
@Composable
fun JustificationsSection(graph: AppGraph, classId: String, zone: String?, live: Int, readOnly: Boolean) {
    val list = rememberLoaded(classId, refresh = live) { graph.studentApi.justifiable(classId) }
    val records = list.value.orEmpty()
    if (records.isEmpty()) return
    var open by remember { mutableStateOf<String?>(null) }
    var sent by remember { mutableStateOf(false) }
    online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.justify_mine), Modifier.padding(top = 8.dp))
    if (sent) Banner(stringResource(R.string.justify_sent), Tone.Success, onDismiss = { sent = false })
    // The redesign: one grouped card, a row per absence or late, its decision as a pill or a "Justifier" button.
    online.kourassa.app.ui.kit.GroupCard(records) { r ->
        val canJustify = !readOnly && r.status in setOf("absent", "late") && r.justification?.status != "pending" && r.justification?.status != "approved"
        val day = Dates.parse(r.openedAt)?.let { Dates.shortDay(it, zone) }
        val note = r.justification?.decisionNote?.takeIf { it.isNotBlank() }
        online.kourassa.app.ui.kit.KRow(
            listOfNotNull(day, r.groupName.ifEmpty { stringResource(R.string.attendance_wholeClass) }).joinToString(" · "),
            subtitle = listOfNotNull(stringResource(statusLabel(r.status)), note).joinToString(" · "),
            icon = if (r.status == "late") R.drawable.ic_timer else R.drawable.ic_calendar,
            tone = when (r.status) { "late" -> Tone.Warning; "excused" -> Tone.Success; else -> Tone.Danger },
        ) {
            val j = r.justification
            if (j != null && !(canJustify && j.status == "rejected")) {
                val (label, tone) = when (j.status) {
                    "approved" -> R.string.justify_status_approved to Tone.Success
                    "rejected" -> R.string.justify_status_rejected to Tone.Danger
                    else -> R.string.justify_status_pending to Tone.Neutral
                }
                StatusChip(stringResource(label), tone)
            } else if (canJustify) {
                SecondaryButton(stringResource(R.string.justify_action), onClick = { open = r.sessionId; sent = false })
            } else if (r.status == "excused") {
                StatusChip(stringResource(statusLabel(r.status)), Tone.Success)
            }
        }
    }
    records.firstOrNull { it.sessionId == open }?.let { r -> JustifySheet(graph, classId, r, zone, onCancel = { open = null }, onSent = { open = null; sent = true; list.reload() }) }
}

/** The justification form as the redesign's bottom sheet. */
@OptIn(androidx.compose.material3.ExperimentalMaterial3Api::class)
@Composable
private fun JustifySheet(graph: AppGraph, classId: String, r: Justifiable, zone: String?, onCancel: () -> Unit, onSent: () -> Unit) {
    val c = KTheme.colors
    androidx.compose.material3.ModalBottomSheet(
        onDismissRequest = onCancel,
        sheetState = androidx.compose.material3.rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = c.canvas,
        shape = online.kourassa.app.ui.theme.Radii.Sheet,
    ) {
        Column(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, bottom = 24.dp).navigationBarsPadding().imePadding()) {
            val day = Dates.parse(r.openedAt)?.let { Dates.shortDay(it, zone) }
            Text(listOfNotNull(day, r.groupName.ifEmpty { stringResource(R.string.attendance_wholeClass) }, stringResource(statusLabel(r.status))).joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            JustifyForm(graph, classId, r, onCancel, onSent)
        }
    }
}

@Composable
private fun JustifyForm(graph: AppGraph, classId: String, r: Justifiable, onCancel: () -> Unit, onSent: () -> Unit) {
    val scope = rememberCoroutineScope()
    var note by remember { mutableStateOf("") }
    var fileName by remember { mutableStateOf<String?>(null) }
    var fileId by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        val p = graph.filesApi.describe(uri) ?: return@rememberLauncherForActivityResult
        if (p.size > FILE_MAX) {
            failure = ApiResult.HttpError(400, "file_too_large", "")
            return@rememberLauncherForActivityResult
        }
        busy = true
        scope.launch {
            when (val up = graph.filesApi.upload("justification", p)) {
                is ApiResult.Ok -> { fileId = up.value.id; fileName = up.value.name; failure = null }
                else -> failure = up
            }
            busy = false
        }
    }
    Column(Modifier.padding(top = 8.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(stringResource(R.string.justify_title), style = MaterialTheme.typography.titleLarge.copy(fontSize = 19.sp), color = KTheme.colors.fg)
        ErrorText.text(failure, JUSTIFY_ERRORS)?.let { Banner(it, Tone.Danger) }
        KTextField(
            value = note,
            onValueChange = { if (it.length <= NOTE_MAX) note = it },
            label = stringResource(R.string.justify_note),
            hint = tr(R.string.justify_noteHint, "max" to NOTE_MAX),
            modifier = Modifier.fillMaxWidth(),
            singleLine = false,
            minLines = 3,
            enabled = !busy,
        )
        SecondaryButton(stringResource(R.string.justify_file), onClick = { picker.launch(FILE_TYPES) }, enabled = !busy, icon = R.drawable.ic_link, modifier = Modifier.fillMaxWidth())
        Text(fileName ?: stringResource(R.string.justify_fileHint), style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fgMuted)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            SecondaryButton(stringResource(R.string.common_cancel), onClick = onCancel, enabled = !busy, modifier = Modifier.weight(1f))
            PrimaryButton(modifier = Modifier.weight(1f), text = stringResource(R.string.justify_submit), loading = busy, enabled = !busy && (note.isNotBlank() || fileId != null), onClick = {
                busy = true
                scope.launch {
                    val res = graph.studentApi.justify(classId, JustifyBody(r.sessionId, note.trim(), fileId))
                    busy = false
                    if (res is ApiResult.Ok) onSent() else failure = res
                }
            })
        }
    }
}
