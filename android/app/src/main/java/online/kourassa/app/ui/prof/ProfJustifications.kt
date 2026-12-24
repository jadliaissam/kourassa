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
import androidx.compose.foundation.lazy.items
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
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.ClassJustification
import online.kourassa.app.api.ModerationApi
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberFileOpener
import online.kourassa.app.ui.common.rememberLiveRefresh
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.DangerButton
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.FilterPill
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

// The class's absence justifications for its professor (web Justifications.tsx
// JustificationsPanel, attendance/justifications-api.ts): by status, each with
// the student's note and file, accepted or refused with a note for the email.

private val DECIDE_ERRORS = mapOf("session_cancelled" to R.string.attendance_error_cancelled)

private val JUST_EVENTS = arrayOf("justification.*", "attendance.*", "membership.changed")

private fun justTone(status: String) = when (status) {
    "approved" -> R.string.justify_status_approved to Tone.Success
    "rejected" -> R.string.justify_status_rejected to Tone.Danger
    else -> R.string.justify_status_pending to Tone.Warning
}

private fun recordTone(status: String) = when (status) {
    "present" -> R.string.checkIn_status_present to Tone.Success
    "late" -> R.string.checkIn_status_late to Tone.Warning
    "excused" -> R.string.checkIn_status_excused to Tone.Brand
    else -> R.string.checkIn_status_absent to Tone.Danger
}

/**
 * The class's justifications (web JustificationsPanel): pending first by
 * default, then accepted, refused or all; accept or refuse a pending one with
 * the professor's note (joined to the student's email).
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ProfJustificationsTab(graph: AppGraph, klass: SchoolClass, readOnly: Boolean) {
    val c = KTheme.colors
    val api = remember(graph) { ModerationApi(graph.http) }
    val live = rememberLiveRefresh(graph, *JUST_EVENTS)
    val openFile = rememberFileOpener(graph)
    val zone = graph.session.account?.activeOrgTimezone
    var status by rememberSaveable(klass.id) { mutableStateOf("pending") }
    var tick by remember { mutableStateOf(0) }
    val list = rememberLoaded(klass.id, status, tick, refresh = live) { api.justifications(klass.id, status.ifEmpty { null }) }
    var deciding by remember { mutableStateOf<Pair<ClassJustification, Boolean>?>(null) }
    var done by remember { mutableStateOf<String?>(null) }
    Column(Modifier.widthIn(max = 720.dp).fillMaxSize().testTag("prof-justifications")) {
        FlowRow(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            listOf(
                "pending" to R.string.mod_justify_pending,
                "approved" to R.string.mod_justify_approved,
                "rejected" to R.string.mod_justify_rejected,
                "" to R.string.discussion_filter_all,
            ).forEach { (v, label) -> FilterPill(stringResource(label), status == v, onClick = { status = v }) }
        }
        done?.let { Banner(it, Tone.Success, Modifier.padding(horizontal = 16.dp), onDismiss = { done = null }) }
        LoadedContent(list) { rows ->
            if (rows.isEmpty()) {
                EmptyState(stringResource(R.string.mod_justify_empty), icon = R.drawable.ic_inbox)
            } else {
                LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    items(rows, key = { it.id }) { j ->
                        JustificationCard(
                            j, zone, readOnly,
                            onOpenFile = { url -> openFile(url, j.fileName ?: "file", "") },
                            onDecide = { approve -> deciding = j to approve },
                        )
                    }
                }
            }
        }
    }
    deciding?.let { (j, approve) ->
        DecideDialog(
            api, klass.id, j, approve,
            onDismiss = { deciding = null },
            onDone = { text -> deciding = null; done = text; tick++ },
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun JustificationCard(j: ClassJustification, zone: String?, readOnly: Boolean, onOpenFile: (String) -> Unit, onDecide: (Boolean) -> Unit) {
    val c = KTheme.colors
    val whenText = Dates.parse(j.openedAt)?.let { Dates.dateTime(it, zone) }.orEmpty()
    KCard(Modifier.fillMaxWidth().testTag("justification-${j.id}")) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Column(Modifier.weight(1f)) {
                Text(j.name, style = MaterialTheme.typography.titleSmall, color = c.fg)
                Text(listOf(whenText, j.groupName.ifEmpty { stringResource(R.string.attendance_wholeClass) }).filter { it.isNotEmpty() }.joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
        }
        FlowRow(Modifier.fillMaxWidth().padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            val (jl, jt) = justTone(j.status)
            StatusChip(stringResource(jl), jt)
            val (rl, rt) = recordTone(j.recordStatus)
            StatusChip(stringResource(rl), rt)
        }
        j.note?.takeIf { it.isNotBlank() }?.let { Text(it, style = MaterialTheme.typography.bodyMedium, color = c.fg, modifier = Modifier.padding(top = 8.dp)) }
        j.fileUrl?.let { url ->
            GhostButton(j.fileName ?: stringResource(R.string.justify_fileLink), onClick = { onOpenFile(url) }, modifier = Modifier.padding(top = 4.dp))
        }
        j.decisionNote?.takeIf { it.isNotBlank() }?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 6.dp)) }
        if (j.status == "pending" && !readOnly) {
            Row(Modifier.fillMaxWidth().padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                PrimaryButton(stringResource(R.string.justify_approve), onClick = { onDecide(true) })
                SecondaryButton(stringResource(R.string.justify_reject), onClick = { onDecide(false) })
            }
        }
    }
}

/** Accept or refuse (web DecideForm): the effect, an optional note for the email. */
@Composable
private fun DecideDialog(api: ModerationApi, classId: String, j: ClassJustification, approve: Boolean, onDismiss: () -> Unit, onDone: (String) -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var note by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val doneText = stringResource(if (approve) R.string.justify_approved else R.string.justify_rejected)
    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        title = { Text(tr(if (approve) R.string.justify_approveTitle else R.string.justify_rejectTitle, "name" to j.name)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(stringResource(if (approve) R.string.justify_approveEffect else R.string.justify_rejectEffect), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                KTextField(
                    note, { note = it.take(ModerationApi.DECISION_NOTE_MAX) }, stringResource(R.string.justify_decisionNote), Modifier.fillMaxWidth(),
                    hint = tr(R.string.justify_decisionNoteHint, "max" to ModerationApi.DECISION_NOTE_MAX), singleLine = false, minLines = 2, enabled = !busy,
                )
                ErrorText.text(failure, DECIDE_ERRORS)?.let { Text(it, color = c.dangerFg) }
            }
        },
        confirmButton = {
            val go = {
                busy = true
                scope.launch {
                    val r = api.decideJustification(classId, j.id, approve, note)
                    busy = false
                    if (r is ApiResult.Ok) onDone(doneText) else failure = r
                }
                Unit
            }
            if (approve) PrimaryButton(stringResource(R.string.justify_approve), onClick = go, loading = busy, enabled = !busy)
            else DangerButton(stringResource(R.string.justify_reject), onClick = go, loading = busy, enabled = !busy)
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss, enabled = !busy) },
        containerColor = c.surface,
    )
}
