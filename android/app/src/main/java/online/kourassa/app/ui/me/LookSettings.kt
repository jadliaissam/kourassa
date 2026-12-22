package online.kourassa.app.ui.me

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import online.kourassa.app.R
import online.kourassa.app.ui.dev.PresetPicker
import online.kourassa.app.ui.kit.Segmented
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.ThemeMode
import online.kourassa.app.ui.theme.ThemePreset

/** Theme mode, language and colours: device settings (D8), shown on the account page. */
@Composable
fun LookSettings(
    mode: ThemeMode,
    locale: String,
    presetId: String,
    defaultPreset: ThemePreset,
    onMode: (ThemeMode) -> Unit,
    onLocale: (String) -> Unit,
    onPreset: (String) -> Unit,
) {
    val c = KTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Text(stringResource(R.string.mobile_settings_theme), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
        Segmented(
            listOf(
                ThemeMode.System to stringResource(R.string.mobile_settings_theme_system),
                ThemeMode.Light to stringResource(R.string.mobile_settings_theme_light),
                ThemeMode.Dark to stringResource(R.string.mobile_settings_theme_dark),
            ),
            mode, onMode, Modifier.fillMaxWidth(),
        )
        Text(stringResource(R.string.mobile_settings_language), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
        Segmented(
            listOf("fr" to stringResource(R.string.mobile_settings_language_fr), "ar" to stringResource(R.string.mobile_settings_language_ar)),
            locale, onLocale, Modifier.fillMaxWidth(),
        )
        Text(stringResource(R.string.mobile_settings_colors), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
        PresetPicker(presetId, defaultPreset, onPreset)
    }
}
