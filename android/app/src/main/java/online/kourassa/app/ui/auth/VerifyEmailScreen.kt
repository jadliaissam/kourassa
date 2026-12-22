package online.kourassa.app.ui.auth

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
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
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.Account
import online.kourassa.app.api.ApiResult
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.theme.Tone

/** A new student's 6-digit code (web /verify-email); the emailed link works too (deep link). */
@Composable
fun VerifyEmailScreen(graph: AppGraph, account: Account) {
    val scope = rememberCoroutineScope()
    var code by rememberSaveable { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var resent by remember { mutableStateOf(false) }
    val specific = mapOf("rate_limited" to R.string.student_error_resendWait)
    AuthScaffold(
        stringResource(R.string.student_verifyTitle),
        graph.version,
        modifier = Modifier.testTag("verify-email"),
        subtitle = tr(R.string.student_verifySubtitle, "email" to account.email),
    ) {
        if (resent) Banner(stringResource(R.string.student_resent), Tone.Success)
        ErrorText.text(failure, specific)?.let { Banner(it, Tone.Danger) }
        val ok = code.length == 6
        val submit = {
            if (!busy && ok) {
                busy = true
                scope.launch {
                    val r = graph.session.verifyCode(code)
                    failure = r.takeIf { it !is ApiResult.Ok }
                    busy = false
                }
            }
        }
        KTextField(
            value = code,
            onValueChange = { v -> code = v.filter(Char::isDigit).take(6) },
            label = stringResource(R.string.student_code),
            modifier = Modifier.fillMaxWidth(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword, imeAction = ImeAction.Done),
            keyboardActions = KeyboardActions(onDone = { submit() }),
        )
        PrimaryButton(stringResource(R.string.student_verifySubmit), onClick = submit, modifier = Modifier.fillMaxWidth(), loading = busy, enabled = ok)
        GhostButton(stringResource(R.string.student_resend), onClick = {
            scope.launch {
                val r = graph.authApi.resendVerification()
                resent = r is ApiResult.Ok
                failure = r.takeIf { it !is ApiResult.Ok }
            }
        }, modifier = Modifier.align(Alignment.CenterHorizontally))
        GhostButton(stringResource(R.string.session_logout), onClick = { scope.launch { graph.session.logout() } }, modifier = Modifier.align(Alignment.CenterHorizontally))
    }
}

/** Opens the emailed verification link: confirms it, then reloads the account if signed in. */
suspend fun confirmEmailLink(graph: AppGraph, token: String): ApiResult<Unit> {
    val r = graph.authApi.verifyLink(token)
    if (r is ApiResult.Ok && graph.session.account != null) graph.session.refresh()
    return r
}
