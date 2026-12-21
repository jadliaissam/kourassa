package online.kourassa.app.settings

import android.content.Context
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import androidx.datastore.preferences.preferencesDataStore
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map
import online.kourassa.app.ui.theme.ThemeMode

private val Context.settingsStore: DataStore<Preferences> by preferencesDataStore(name = "settings")

/** Device settings: theme mode and colour preset (D8). */
class AppSettings(private val context: Context) {
    private val themeKey = stringPreferencesKey("theme_mode")
    private val presetKey = stringPreferencesKey("preset")

    val themeMode: Flow<ThemeMode> = context.settingsStore.data.map { p ->
        p[themeKey]?.let { runCatching { ThemeMode.valueOf(it) }.getOrNull() } ?: ThemeMode.System
    }

    /** The chosen preset's id; empty: seeds.json's colours. */
    val presetId: Flow<String> = context.settingsStore.data.map { it[presetKey].orEmpty() }

    suspend fun setThemeMode(mode: ThemeMode) {
        context.settingsStore.edit { it[themeKey] = mode.name }
    }

    suspend fun setPreset(id: String) {
        context.settingsStore.edit { it[presetKey] = id }
    }
}
