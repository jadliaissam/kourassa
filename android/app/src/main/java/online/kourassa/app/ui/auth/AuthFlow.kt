package online.kourassa.app.ui.auth

import android.app.Activity
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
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
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.BuildConfig
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.JoinClass
import online.kourassa.app.api.NativeGoogleBody
import online.kourassa.app.api.SignupBody
import online.kourassa.app.api.valueOrNull
import online.kourassa.app.auth.GoogleSignIn
import online.kourassa.app.auth.GoogleToken
import online.kourassa.app.i18n.AppLocale
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.theme.Motion
import online.kourassa.app.ui.theme.Radii
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone
import online.kourassa.app.ui.theme.rememberReducedMotion

/** Where a signed-out visitor is (a small saved stack; no navigation library). */
sealed interface AuthStep {
    data object Login : AuthStep

    data object Forgot : AuthStep

    data class Reset(val token: String) : AuthStep

    data class Join(val code: String = "") : AuthStep

    data class Signup(val code: String) : AuthStep
}

/** A deep link's entry into the signed-out flow (see MainActivity). */
fun authStepOf(link: DeepLink?): AuthStep? = when (link) {
    is DeepLink.Join -> AuthStep.Signup(link.code)
    is DeepLink.Reset -> AuthStep.Reset(link.token)
    else -> null
}

const val PASSWORD_MIN = 10

/**
 * Signed-out screens: sign in (email and password, Google), forgot and reset
 * password, and a student's signup from a class code, as the web's /login,
 * /forgot, /reset, /join and /signup.
 */
@Composable
fun AuthFlow(graph: AppGraph, start: AuthStep?, notice: String? = null) {
    val stack = remember { mutableStateListOf<AuthStep>(AuthStep.Login).also { s -> start?.let { if (it != AuthStep.Login) s.add(it) } } }
    LaunchedEffect(start) { if (start != null && start != stack.last()) stack.add(start) }
    val step = stack.last()
    val push: (AuthStep) -> Unit = { stack.add(it) }
    val back: () -> Unit = { if (stack.size > 1) stack.removeAt(stack.lastIndex) }
    BackHandler(enabled = stack.size > 1, onBack = back)
    val reduced = rememberReducedMotion()
    var resetDone by rememberSaveable { mutableStateOf(false) }
    AnimatedContent(
        targetState = step,
        transitionSpec = {
            if (reduced) EnterTransition.None togetherWith ExitTransition.None
            else fadeIn(Motion.spec(false, Motion.BASE_MS)) togetherWith fadeOut(Motion.spec(false, Motion.FAST_MS))
        },
        label = "auth",
    ) { s ->
        when (s) {
            AuthStep.Login -> LoginScreen(graph, notice = if (resetDone) tr(R.string.login_resetDone) else notice, onForgot = { push(AuthStep.Forgot) }, onSignup = { push(AuthStep.Join()) })
            AuthStep.Forgot -> ForgotScreen(graph, onBack = back)
            is AuthStep.Reset -> ResetScreen(graph, s.token, onBack = back, onDone = {
                resetDone = true
                stack.clear()
                stack.add(AuthStep.Login)
            }, onAgain = { stack.removeAt(stack.lastIndex); push(AuthStep.Forgot) })
            is AuthStep.Join -> JoinCodeScreen(graph, s.code, onBack = back, onFound = { push(AuthStep.Signup(it)) })
            is AuthStep.Signup -> SignupScreen(graph, s.code, onBack = back, onLogin = { stack.clear(); stack.add(AuthStep.Login) })
        }
    }
}

// ----------------------------------------------------------------- sign in

@Composable
private fun LoginScreen(graph: AppGraph, notice: String?, onForgot: () -> Unit, onSignup: () -> Unit) {
    val scope = rememberCoroutineScope()
    var email by rememberSaveable { mutableStateOf("") }
    var password by rememberSaveable { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var googleOn by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        val p = graph.authApi.providers()
        googleOn = p is ApiResult.Ok && p.value.googleNative && BuildConfig.GOOGLE_SERVER_CLIENT_ID.isNotBlank()
    }
    val submit = {
        if (!busy && email.isNotBlank() && password.isNotEmpty()) {
            busy = true
            scope.launch {
                val r = graph.session.login(email.trim(), password)
                failure = r.takeIf { it !is ApiResult.Ok }
                busy = false
            }
        }
    }
    AuthScaffold(
        title = stringResource(R.string.login_title),
        version = graph.version,
        modifier = Modifier.testTag("login"),
    ) {
        // The redesign's order: fields, sign in, forgot, "ou", Google, create an account.
        if (notice != null) Banner(notice, Tone.Brand)
        ErrorText.text(failure)?.let { Banner(it, Tone.Danger) }
        EmailField(email, { email = it })
        PasswordField(password, { password = it }, stringResource(R.string.login_password), onDone = submit)
        PrimaryButton(stringResource(R.string.login_submit), onClick = submit, modifier = Modifier.fillMaxWidth(), loading = busy, enabled = email.isNotBlank() && password.isNotEmpty())
        GhostButton(stringResource(R.string.login_forgot), onForgot, Modifier.fillMaxWidth())
        OrDivider()
        if (googleOn) GoogleButton(graph, onResult = { failure = it.takeIf { r -> r !is ApiResult.Ok } })
        online.kourassa.app.ui.kit.TonalButton(stringResource(R.string.student_createAccount), onSignup, Modifier.fillMaxWidth())
    }
}

@Composable
private fun OrDivider() {
    val c = KTheme.colors
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        HorizontalDivider(Modifier.weight(1f), color = c.borderStrong)
        Text(stringResource(R.string.login_or), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        HorizontalDivider(Modifier.weight(1f), color = c.borderStrong)
    }
}

/**
 * "Continue with Google" (Google's branding: its G on a neutral button). Gets
 * a nonce from the server, the ID token from Credential Manager, then signs in
 * (or signs up with [joinCode]).
 */
@Composable
fun GoogleButton(graph: AppGraph, onResult: (ApiResult<*>) -> Unit, joinCode: String? = null) {
    val c = KTheme.colors
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    OutlinedButton(
        onClick = {
            if (busy) return@OutlinedButton
            busy = true
            scope.launch {
                onResult(googleSignIn(graph, context as? Activity ?: context, joinCode))
                busy = false
            }
        },
        enabled = !busy,
        modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("google"),
        shape = Radii.Control,
        border = androidx.compose.foundation.BorderStroke(1.dp, c.border),
        colors = ButtonDefaults.outlinedButtonColors(containerColor = c.surface, contentColor = c.fg),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            Image(painterResource(R.drawable.ic_google), contentDescription = null, modifier = Modifier.size(18.dp))
            Text(stringResource(R.string.login_google), style = MaterialTheme.typography.labelLarge, color = c.fg)
        }
    }
}

private suspend fun googleSignIn(graph: AppGraph, context: android.content.Context, joinCode: String?): ApiResult<*> {
    val nonce = when (val n = graph.authApi.googleNonce()) {
        is ApiResult.Ok -> n.value
        else -> return n
    }
    return when (val t = GoogleSignIn.idToken(context, BuildConfig.GOOGLE_SERVER_CLIENT_ID, nonce)) {
        is GoogleToken.Ok -> graph.session.google(NativeGoogleBody(t.idToken, nonce, joinCode = joinCode, locale = AppLocale.effective(AppLocale.stored(context))))
        GoogleToken.Cancelled -> ApiResult.HttpError(0, "google_cancelled", "")
        GoogleToken.Unavailable, GoogleToken.Failed -> ApiResult.HttpError(0, "google_failed", "")
    }
}

// ----------------------------------------------------------------- forgot / reset

@Composable
private fun ForgotScreen(graph: AppGraph, onBack: () -> Unit) {
    val scope = rememberCoroutineScope()
    var email by rememberSaveable { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var result by remember { mutableStateOf<ApiResult<Unit>?>(null) }
    AuthScaffold(stringResource(R.string.forgot_title), graph.version, subtitle = stringResource(R.string.forgot_subtitle), onBack = onBack) {
        if (result is ApiResult.Ok) {
            Banner(stringResource(R.string.forgot_sent), Tone.Success)
            GhostButton(stringResource(R.string.forgot_back), onBack)
            return@AuthScaffold
        }
        ErrorText.text(result)?.let { Banner(it, Tone.Danger) }
        val submit = {
            if (!busy && email.isNotBlank()) {
                busy = true
                scope.launch { result = graph.authApi.forgot(email.trim()); busy = false }
            }
        }
        EmailField(email, { email = it }, imeAction = ImeAction.Done)
        PrimaryButton(stringResource(R.string.forgot_submit), onClick = submit, modifier = Modifier.fillMaxWidth(), loading = busy, enabled = email.isNotBlank())
    }
}

@Composable
private fun ResetScreen(graph: AppGraph, token: String, onBack: () -> Unit, onDone: () -> Unit, onAgain: () -> Unit) {
    val scope = rememberCoroutineScope()
    var password by rememberSaveable { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var result by remember { mutableStateOf<ApiResult<Unit>?>(null) }
    val specific = mapOf(
        "reset_expired" to R.string.reset_error_expired,
        "reset_not_found" to R.string.reset_error_not_found,
        "reset_used" to R.string.reset_error_used,
    )
    AuthScaffold(stringResource(R.string.reset_title), graph.version, subtitle = stringResource(R.string.reset_intro), onBack = onBack) {
        val r = result
        ErrorText.text(r, specific)?.let { Banner(it, Tone.Danger) }
        if (r is ApiResult.HttpError && r.status in 400..499 && r.code != "weak_password" && r.code != "rate_limited") {
            PrimaryButton(stringResource(R.string.reset_again), onClick = onAgain, modifier = Modifier.fillMaxWidth())
            return@AuthScaffold
        }
        val ok = password.length >= PASSWORD_MIN
        val submit = {
            if (!busy && ok) {
                busy = true
                scope.launch {
                    val res = graph.authApi.reset(token, password)
                    busy = false
                    if (res is ApiResult.Ok) {
                        onDone()
                    } else {
                        result = res
                    }
                }
            }
        }
        PasswordField(password, { password = it }, stringResource(R.string.reset_password), hint = trp(R.plurals.student_passwordHint, PASSWORD_MIN, "count" to PASSWORD_MIN), onDone = submit)
        PrimaryButton(stringResource(R.string.reset_submit), onClick = submit, modifier = Modifier.fillMaxWidth(), loading = busy, enabled = ok)
    }
}

// ----------------------------------------------------------------- student signup

/** Normalises a class code as the web does (upper case, no spaces). */
fun normalizeCode(s: String): String = s.uppercase().filter { !it.isWhitespace() && it != '-' }

private val CODE = Regex("^[A-HJ-NP-Z2-9]{8}$")

@Composable
private fun JoinCodeScreen(graph: AppGraph, initial: String, onBack: () -> Unit, onFound: (String) -> Unit) {
    var code by rememberSaveable { mutableStateOf(initial) }
    val valid = CODE.matches(normalizeCode(code))
    AuthScaffold(stringResource(R.string.student_signupTitle), graph.version, subtitle = stringResource(R.string.join_noCode), onBack = onBack) {
        KTextField(
            value = code,
            onValueChange = { code = it.take(12) },
            label = stringResource(R.string.join_codeLabel),
            modifier = Modifier.fillMaxWidth(),
            hint = stringResource(R.string.join_codeFormat),
            keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Characters, autoCorrectEnabled = false, imeAction = ImeAction.Go),
            keyboardActions = KeyboardActions(onGo = { if (valid) onFound(normalizeCode(code)) }),
        )
        PrimaryButton(stringResource(R.string.mobile_join_next), onClick = { onFound(normalizeCode(code)) }, modifier = Modifier.fillMaxWidth(), enabled = valid)
    }
}

@Composable
private fun SignupScreen(graph: AppGraph, code: String, onBack: () -> Unit, onLogin: () -> Unit) {
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    var klass by remember { mutableStateOf<ApiResult<JoinClass>?>(null) }
    LaunchedEffect(code) { klass = graph.authApi.lookupClass(code) }
    var first by rememberSaveable { mutableStateOf("") }
    var last by rememberSaveable { mutableStateOf("") }
    var firstAr by rememberSaveable { mutableStateOf("") }
    var lastAr by rememberSaveable { mutableStateOf("") }
    var email by rememberSaveable { mutableStateOf("") }
    var password by rememberSaveable { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val found = klass?.valueOrNull()
    AuthScaffold(
        stringResource(R.string.student_signupTitle),
        graph.version,
        subtitle = found?.let { "${it.classTitle} · ${it.orgName}" } ?: stringResource(R.string.student_signupSubtitle),
        onBack = onBack,
        footer = {
            Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) { GhostButton(stringResource(R.string.student_haveAccount), onLogin) }
        },
    ) {
        val k = klass
        when {
            k == null -> Text(stringResource(R.string.mobile_app_loading), color = KTheme.colors.fgMuted)
            k !is ApiResult.Ok -> {
                Banner(ErrorText.text(k) ?: "", Tone.Danger)
                GhostButton(stringResource(R.string.forgot_back), onBack)
            }
            else -> {
                ErrorText.text(failure)?.let { Banner(it, Tone.Danger) }
                if (BuildConfig.GOOGLE_SERVER_CLIENT_ID.isNotBlank()) {
                    GoogleButton(graph, onResult = { failure = it.takeIf { r -> r !is ApiResult.Ok } }, joinCode = code)
                    OrDivider()
                }
                KTextField(first, { first = it }, stringResource(R.string.names_first), Modifier.fillMaxWidth(), hint = stringResource(R.string.names_latinHint),
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Words, imeAction = ImeAction.Next))
                KTextField(last, { last = it }, stringResource(R.string.names_last), Modifier.fillMaxWidth(),
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Words, imeAction = ImeAction.Next))
                KTextField(firstAr, { firstAr = it }, stringResource(R.string.names_firstAr), Modifier.fillMaxWidth(), hint = stringResource(R.string.names_arabicHint),
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Next))
                KTextField(lastAr, { lastAr = it }, stringResource(R.string.names_lastAr), Modifier.fillMaxWidth(),
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Next))
                EmailField(email, { email = it })
                val ok = first.isNotBlank() && last.isNotBlank() && email.isNotBlank() && password.length >= PASSWORD_MIN
                val submit = {
                    if (!busy && ok) {
                        busy = true
                        scope.launch {
                            val r = graph.session.signup(
                                SignupBody(
                                    code = code,
                                    firstName = first.trim(),
                                    lastName = last.trim(),
                                    firstNameAr = firstAr.trim().ifEmpty { null },
                                    lastNameAr = lastAr.trim().ifEmpty { null },
                                    email = email.trim(),
                                    password = password,
                                    locale = AppLocale.effective(AppLocale.stored(context)),
                                ),
                            )
                            failure = r.takeIf { it !is ApiResult.Ok }
                            busy = false
                        }
                    }
                }
                PasswordField(password, { password = it }, stringResource(R.string.login_password), hint = trp(R.plurals.student_passwordHint, PASSWORD_MIN, "count" to PASSWORD_MIN), onDone = submit)
                PrimaryButton(stringResource(R.string.student_createAccount), onClick = submit, modifier = Modifier.fillMaxWidth(), loading = busy, enabled = ok)
            }
        }
    }
}
