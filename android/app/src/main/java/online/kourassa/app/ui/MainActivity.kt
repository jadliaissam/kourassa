package online.kourassa.app.ui

import android.content.Context
import android.content.Intent
import android.content.pm.ActivityInfo
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.launch
import okhttp3.HttpUrl.Companion.toHttpUrl
import online.kourassa.app.CrashReport
import online.kourassa.app.appGraph
import online.kourassa.app.i18n.AppLocale
import online.kourassa.app.push.PushService
import online.kourassa.app.ui.auth.DeepLink
import online.kourassa.app.ui.me.LookSettings
import online.kourassa.app.ui.theme.KourassaTheme
import online.kourassa.app.ui.theme.isDark
import online.kourassa.app.ui.theme.presetOf

class MainActivity : ComponentActivity() {
    private var link by mutableStateOf<DeepLink?>(null)

    /** Opened from a push notification: show the bell's list. */
    private var openBell by mutableStateOf(false)

    override fun attachBaseContext(newBase: Context) {
        super.attachBaseContext(AppLocale.wrap(newBase))
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // The last crash's report first, before anything that could crash again.
        CrashReport.pending(this)?.let { CrashReport.show(this, it); return }
        enableEdgeToEdge()
        // Display P3 tokens on wide-gamut screens (API 29+, as smsgate).
        if (Build.VERSION.SDK_INT >= 29 && resources.configuration.isScreenWideColorGamut) {
            window.colorMode = ActivityInfo.COLOR_MODE_WIDE_COLOR_GAMUT
        }
        val graph = appGraph
        graph.remote.start()
        if (savedInstanceState == null) {
            link = linkOf(intent)
            openBell = fromPush(intent)
        }
        val locale = AppLocale.effective(AppLocale.stored(this))
        setContent {
            // Settings arrive from DataStore off the main thread; until then only
            // the window background (the canvas colour) shows, never a wrong theme.
            val mode by graph.appSettings.themeMode.collectAsStateWithLifecycle(initialValue = null)
            val presetId by graph.appSettings.presetId.collectAsStateWithLifecycle(initialValue = null)
            val remoteDefault by graph.remote.defaultTheme.collectAsStateWithLifecycle()
            val current = mode ?: return@setContent
            val pid = presetId ?: return@setContent
            val dark = current.isDark()
            val scope = rememberCoroutineScope()
            LaunchedEffect(dark) {
                val style = SystemBarStyle.auto(android.graphics.Color.TRANSPARENT, android.graphics.Color.TRANSPARENT) { dark }
                enableEdgeToEdge(statusBarStyle = style, navigationBarStyle = style)
            }
            val setLocale: (String) -> Unit = {
                if (it != locale) {
                    AppLocale.store(this, it)
                    if (graph.session.account != null) scope.launch { graph.authApi.setPreferences(locale = it) }
                    recreate()
                }
            }
            KourassaTheme(current, presetOf(pid, remoteDefault), arabic = locale == "ar") {
                AppRoot(
                    graph,
                    link,
                    onAccountLocale = { accountLocale ->
                        // The account's language applies until one is picked on this device.
                        if (AppLocale.stored(this).isEmpty() && accountLocale in AppLocale.Supported && accountLocale != locale) {
                            AppLocale.store(this, accountLocale)
                            recreate()
                        }
                    },
                    openBell = openBell,
                    onBellOpened = { openBell = false },
                    settings = {
                        LookSettings(
                            mode = current,
                            locale = locale,
                            presetId = pid,
                            defaultPreset = remoteDefault,
                            onMode = { scope.launch { graph.appSettings.setThemeMode(it) } },
                            onLocale = setLocale,
                            onPreset = { scope.launch { graph.appSettings.setPreset(it) } },
                        )
                    },
                )
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        linkOf(intent)?.let { link = it }
        if (fromPush(intent)) openBell = true
    }

    private fun fromPush(intent: Intent?): Boolean = intent?.getStringExtra(PushService.EXTRA_OPEN) == PushService.OPEN_NOTIFICATIONS

    private fun linkOf(intent: Intent?): DeepLink? =
        if (intent?.action == Intent.ACTION_VIEW) DeepLink.parse(intent.data, appGraph.serverUrl.toHttpUrl().host) else null
}
