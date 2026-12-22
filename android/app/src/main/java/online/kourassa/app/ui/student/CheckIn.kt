package online.kourassa.app.ui.student

import android.content.Context
import android.util.Base64
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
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
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import com.google.mlkit.vision.barcode.common.Barcode
import com.google.mlkit.vision.codescanner.GmsBarcodeScannerOptions
import com.google.mlkit.vision.codescanner.GmsBarcodeScanning
import java.security.SecureRandom
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.CheckIn
import online.kourassa.app.api.CheckInBody
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.auth.DeepLink
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.theme.Tone

private val CODE = Regex("^[A-HJ-KM-NP-Z2-9]{6}$")

fun normalizeCheckInCode(s: String) = s.replace(Regex("[\\s-]"), "").uppercase()

/** This phone's random id (the professor's "same device" flag; advisory, the server keeps its hash). */
fun checkInDevice(context: Context): String {
    val prefs = context.getSharedPreferences("checkin", Context.MODE_PRIVATE)
    prefs.getString("device", null)?.let { return it }
    val b = ByteArray(16).also { SecureRandom().nextBytes(it) }
    val id = Base64.encodeToString(b, Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP)
    prefs.edit().putString("device", id).apply()
    return id
}

private val CHECK_IN_ERRORS = mapOf(
    "wrong_code" to R.string.checkIn_error_wrongCode,
    "invalid_check_in" to R.string.checkIn_error_wrongCode,
    "code_expired" to R.string.checkIn_error_codeExpired,
    "ticket_expired" to R.string.checkIn_error_ticketExpired,
    "invalid_ticket" to R.string.checkIn_error_ticketExpired,
    "not_on_roster" to R.string.checkIn_error_notOnRoster,
    "membership_pending" to R.string.checkIn_error_pending,
    "not_in_group" to R.string.checkIn_error_notInGroup,
    "session_closed" to R.string.checkIn_error_closed,
    "session_cancelled" to R.string.checkIn_error_cancelled,
    "session_not_open" to R.string.checkIn_error_notOpen,
    "class_read_only" to R.string.checkIn_error_readOnly,
    "not_found" to R.string.checkIn_error_notFound,
    "network" to R.string.checkIn_error_offline,
)

/**
 * The check-in (web StudentCheckIn): scan the projector's QR code (Google's
 * code scanner, no camera permission) or type the 6-character code. With
 * [link] (the QR opened as a link), it checks in at once.
 */
@Composable
fun CheckInPanel(graph: AppGraph, sessionId: String?, link: DeepLink.CheckIn? = null, onDone: (CheckIn) -> Unit = {}) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var code by rememberSaveable { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var foreign by remember { mutableStateOf(false) }
    var done by remember { mutableStateOf<CheckIn?>(null) }
    fun send(body: CheckInBody) {
        if (busy) return
        busy = true
        foreign = false
        scope.launch {
            val r = graph.studentApi.checkIn(body.copy(device = checkInDevice(context)))
            busy = false
            if (r is ApiResult.Ok) {
                done = r.value
                failure = null
                onDone(r.value)
            } else {
                failure = r
            }
        }
    }
    LaunchedEffect(link) { if (link != null) send(CheckInBody(link.sessionId, token = link.token)) }
    Column(Modifier.fillMaxWidth().testTag("check-in"), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        val d = done
        if (d != null) {
            val text = when {
                d.source == "professor" -> tr(R.string.checkIn_setByProfessor, "status" to stringResource(statusLabel(d.status)))
                d.status == "late" -> stringResource(R.string.checkIn_doneLate)
                else -> stringResource(R.string.checkIn_donePresent)
            }
            // The redesign's confirmation: a big green (or amber) check, the outcome and the time.
            val tone = if (d.status == "late") Tone.Warning else Tone.Success
            online.kourassa.app.ui.kit.KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 16.dp, vertical = 30.dp)) {
                Column(Modifier.fillMaxWidth(), horizontalAlignment = androidx.compose.ui.Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    online.kourassa.app.ui.kit.IconTile(R.drawable.ic_check, tone, size = 76)
                    Text(text, style = MaterialTheme.typography.headlineSmall, color = online.kourassa.app.ui.theme.KTheme.colors.fg, textAlign = androidx.compose.ui.text.style.TextAlign.Center)
                    val at = online.kourassa.app.ui.common.Dates.parse(d.checkedInAt)?.let { online.kourassa.app.ui.common.Dates.time(it, null) }
                    Text(listOfNotNull(stringResource(statusLabel(d.status)), at).joinToString(" · "), style = MaterialTheme.typography.bodyMedium, color = online.kourassa.app.ui.theme.KTheme.colors.fgMuted)
                }
            }
            return@Column
        }
        if (busy) Text(stringResource(R.string.checkIn_running), style = MaterialTheme.typography.bodyMedium)
        if (foreign) Banner(stringResource(R.string.checkIn_foreignQr), Tone.Warning)
        val f = failure
        if (f != null) {
            val wait = (f as? ApiResult.HttpError)?.takeIf { it.status == 429 }?.let { it.retryAfterSeconds ?: 60 }
            Banner(if (wait != null) tr(R.string.checkIn_error_tooMany, "seconds" to wait) else ErrorText.text(f, CHECK_IN_ERRORS) ?: "", Tone.Danger)
        }
        if (sessionId == null && link == null) return@Column
        PrimaryButton(stringResource(R.string.checkIn_scan), onClick = {
            val options = GmsBarcodeScannerOptions.Builder().setBarcodeFormats(Barcode.FORMAT_QR_CODE).build()
            GmsBarcodeScanning.getClient(context, options).startScan()
                .addOnSuccessListener { b ->
                    val parsed = DeepLink.parseCheckIn(b.rawValue.orEmpty())
                    if (parsed == null) foreign = true else send(CheckInBody(parsed.sessionId, token = parsed.token))
                }
        }, modifier = Modifier.fillMaxWidth(), icon = R.drawable.ic_qr)
        val sid = sessionId ?: link?.sessionId
        if (sid != null) {
            Text(stringResource(R.string.login_or), style = MaterialTheme.typography.bodySmall, color = online.kourassa.app.ui.theme.KTheme.colors.fgMuted, modifier = Modifier.fillMaxWidth(), textAlign = androidx.compose.ui.text.style.TextAlign.Center)
            val ok = CODE.matches(normalizeCheckInCode(code))
            KTextField(
                value = code,
                onValueChange = { code = it.take(9) },
                label = stringResource(R.string.checkIn_codeLabel),
                modifier = Modifier.fillMaxWidth(),
                hint = stringResource(R.string.checkIn_codeHint),
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Characters, autoCorrectEnabled = false, imeAction = ImeAction.Done),
                keyboardActions = KeyboardActions(onDone = { if (ok) send(CheckInBody(sid, code = normalizeCheckInCode(code))) }),
            )
            SecondaryButton(stringResource(R.string.checkIn_submit), onClick = { send(CheckInBody(sid, code = normalizeCheckInCode(code))) }, modifier = Modifier.fillMaxWidth(), enabled = ok && !busy)
        }
    }
}

fun statusLabel(status: String): Int = when (status) {
    "late" -> R.string.checkIn_status_late
    "absent" -> R.string.checkIn_status_absent
    "excused" -> R.string.checkIn_status_excused
    else -> R.string.checkIn_status_present
}
