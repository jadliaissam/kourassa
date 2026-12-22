package online.kourassa.app.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.valueOrNull
import online.kourassa.app.api.AndroidSettings
import online.kourassa.app.auth.Session
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.auth.AuthFlow
import online.kourassa.app.ui.auth.AuthScaffold
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.student.CheckInPanel
import androidx.compose.ui.res.stringResource
import online.kourassa.app.ui.auth.DeepLink
import online.kourassa.app.ui.auth.VerifyEmailScreen
import online.kourassa.app.ui.auth.authStepOf
import online.kourassa.app.ui.auth.confirmEmailLink
import online.kourassa.app.ui.common.UpdateRequired
import online.kourassa.app.ui.common.versionBelow
import online.kourassa.app.ui.kit.LogoTile
import online.kourassa.app.ui.shell.RoleShell
import online.kourassa.app.ui.theme.KTheme

/**
 * The app's top level: the update gate (server min_version), then the
 * signed-out flow, the email check for new students, or the space of the
 * signed-in account. [link] is a web link the app was opened with.
 */
@Composable
fun AppRoot(
    graph: AppGraph,
    link: DeepLink?,
    onAccountLocale: (String) -> Unit,
    settings: @Composable () -> Unit,
    openBell: Boolean = false,
    onBellOpened: () -> Unit = {},
) {
    val state by graph.session.state.collectAsStateWithLifecycle()
    var android by remember { mutableStateOf<AndroidSettings?>(null) }
    var verifyNotice by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(Unit) { graph.session.restore() }
    LaunchedEffect(Unit) { graph.authApi.androidSettings().valueOrNull()?.let { android = it } }
    val verified = tr(R.string.student_verified)
    LaunchedEffect(link) {
        if (link is DeepLink.VerifyEmail) {
            val r = confirmEmailLink(graph, link.token)
            verifyNotice = if (r is ApiResult.Ok) verified else null
        }
    }
    val a = android
    if (a != null && versionBelow(graph.version, a.minVersion)) {
        UpdateRequired(graph.version, a.downloadUrl.ifBlank { graph.downloadUrl })
        return
    }
    when (val s = state) {
        Session.Loading -> Splash()
        Session.SignedOut -> AuthFlow(graph, authStepOf(link), notice = verifyNotice)
        is Session.SignedIn -> {
            LaunchedEffect(s.account.id) {
                onAccountLocale(s.account.locale)
                if (!s.offline) graph.onSignedIn()
                // Signed in from the app: the web stops showing its download card to this account.
                if (!s.offline && !s.account.appInstalled && !s.account.impersonating) {
                    graph.authApi.setAppInstalled().valueOrNull()?.let { graph.session.signedIn(it) }
                }
            }
            var checkIn by remember(link) { mutableStateOf(link as? DeepLink.CheckIn) }
            val pendingCheckIn = checkIn
            if (s.account.isStudent && !s.account.emailVerified) {
                VerifyEmailScreen(graph, s.account)
            } else if (pendingCheckIn != null && s.account.isStudent && !s.account.impersonating) {
                AuthScaffold(stringResource(R.string.checkIn_title), graph.version, onBack = { checkIn = null }) {
                    CheckInPanel(graph, sessionId = null, link = pendingCheckIn)
                    GhostButton(stringResource(R.string.checkIn_myClasses), onClick = { checkIn = null })
                }
            } else {
                RoleShell(graph, s.account, s.offline, settings, openBell = openBell, onBellOpened = onBellOpened)
            }
        }
    }
}

@Composable
private fun Splash() {
    Box(Modifier.fillMaxSize().background(KTheme.colors.canvas).testTag("splash"), contentAlignment = Alignment.Center) {
        LogoTile(size = 56.dp)
    }
}
