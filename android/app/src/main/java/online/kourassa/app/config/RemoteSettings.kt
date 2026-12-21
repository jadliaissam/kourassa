package online.kourassa.app.config

import android.content.Context
import android.util.Log
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import online.kourassa.app.BuildConfig
import online.kourassa.app.ui.theme.DefaultPreset
import online.kourassa.app.ui.theme.SeedScale
import online.kourassa.app.ui.theme.ThemePreset

/**
 * Values the owner changes from the Firebase console without a new release
 * (Remote Config, docs/specs/mobile.md):
 *
 * - `base_url`: the Kourassa server, `https://host`. Read once at start (the
 *   session cookie belongs to one host), so a new value applies on the next
 *   cold start.
 * - `primary_color`, `secondary_color`: `#RRGGBB`. They make the default
 *   theme (the one used when no preset is picked in Settings) and apply live.
 *
 * Values that are not valid, or colours whose text would not be readable
 * (WCAG AA, light and dark), are ignored and the built-in ones stay. The last
 * good values are kept on the device, so the app starts with them offline.
 * Without google-services.json (BuildConfig.FIREBASE false) the built-in
 * values are used.
 */
class RemoteSettings(private val context: Context) {
    private val prefs = context.getSharedPreferences("remote_settings", Context.MODE_PRIVATE)

    /** The server for this run (fixed until the app restarts). */
    val serverUrl: String = validUrl(prefs.getString(KEY_BASE_URL, null)) ?: BuildConfig.SERVER_URL

    private val _theme = MutableStateFlow(themeOf(prefs.getString(KEY_PRIMARY, null), prefs.getString(KEY_SECONDARY, null)))

    /** The default theme: Remote Config's colours, else the built-in default. */
    val defaultTheme: StateFlow<ThemePreset> = _theme.asStateFlow()

    /** Fetches and activates the latest values, then listens for live updates. Safe to call once at start. */
    fun start() {
        if (!BuildConfig.FIREBASE) return
        runCatching { FirebaseRemote.start(context) { u, p, s -> applyValues(u, p, s) } }
            .onFailure { Log.w(TAG, "Remote Config unavailable", it) }
    }

    /** Applies fetched values (strings may be empty: unset in the console). */
    internal fun applyValues(baseUrl: String, primary: String, secondary: String) {
        prefs.edit()
            .putOrRemove(KEY_BASE_URL, validUrl(baseUrl))
            .putOrRemove(KEY_PRIMARY, primary.takeIf { SeedScale.seedOf(it) != null })
            .putOrRemove(KEY_SECONDARY, secondary.takeIf { SeedScale.seedOf(it) != null })
            .apply()
        _theme.value = themeOf(primary, secondary)
    }

    private fun android.content.SharedPreferences.Editor.putOrRemove(key: String, value: String?) =
        if (value == null) remove(key) else putString(key, value)

    companion object {
        private const val TAG = "RemoteSettings"
        const val KEY_BASE_URL = "base_url"
        const val KEY_PRIMARY = "primary_color"
        const val KEY_SECONDARY = "secondary_color"

        /** `https://host[:port]` with nothing after the host, or null. */
        fun validUrl(value: String?): String? {
            val url = value?.trim()?.trimEnd('/')?.takeIf { it.isNotEmpty() }?.toHttpUrlOrNull() ?: return null
            if (!url.isHttps || url.encodedPath != "/" || url.query != null || url.fragment != null) return null
            if (url.username.isNotEmpty() || url.password.isNotEmpty()) return null
            return url.toString().trimEnd('/')
        }

        /** The theme for two colours; a missing or unusable one keeps the default's seed. */
        fun themeOf(primary: String?, secondary: String?): ThemePreset {
            val p = primary?.let(SeedScale::seedOf)
            val s = secondary?.let(SeedScale::seedOf)
            if (p == null && s == null) return DefaultPreset
            return SeedScale.preset("", p ?: DefaultPreset.primary, s ?: DefaultPreset.secondary) ?: DefaultPreset
        }
    }
}
