package online.kourassa.app.ui.dev

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.R
import online.kourassa.app.ui.kit.Avatar
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.DangerButton
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.LogoTile
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.Segmented
import online.kourassa.app.ui.kit.Skeleton
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.kit.VersionCorner
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Radii
import online.kourassa.app.ui.theme.ThemeMode
import online.kourassa.app.ui.theme.ThemePreset
import online.kourassa.app.ui.theme.DefaultPreset
import online.kourassa.app.ui.theme.ThemePresets
import online.kourassa.app.ui.theme.Tone

/** The kit and the look settings, as the web's /dev/kit. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun KitGallery(
    version: String,
    mode: ThemeMode,
    presetId: String,
    locale: String,
    onMode: (ThemeMode) -> Unit,
    onPreset: (String) -> Unit,
    onLocale: (String) -> Unit,
    defaultPreset: ThemePreset = DefaultPreset,
) {
    val c = KTheme.colors
    val snackbar = remember { SnackbarHostState() }
    val scope = rememberCoroutineScope()
    val toast = stringResource(R.string.mobile_kit_toast)
    Box(Modifier.fillMaxSize().background(c.canvas)) {
        Column(
            Modifier.fillMaxSize().systemBarsPadding().verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp, vertical = 12.dp).testTag("kit-gallery"),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                LogoTile()
                Text(stringResource(R.string.app_name), style = MaterialTheme.typography.headlineMedium, color = c.fg)
            }
            KCard(Modifier.fillMaxWidth().widthIn(max = 640.dp)) {
                SectionTitle(stringResource(R.string.mobile_settings_theme))
                Segmented(
                    listOf(
                        ThemeMode.System to stringResource(R.string.mobile_settings_theme_system),
                        ThemeMode.Light to stringResource(R.string.mobile_settings_theme_light),
                        ThemeMode.Dark to stringResource(R.string.mobile_settings_theme_dark),
                    ),
                    mode, onMode, Modifier.fillMaxWidth(),
                )
                Spacer(Modifier.height(8.dp))
                SectionTitle(stringResource(R.string.mobile_settings_language))
                Segmented(
                    listOf("fr" to stringResource(R.string.mobile_settings_language_fr), "ar" to stringResource(R.string.mobile_settings_language_ar)),
                    locale, onLocale, Modifier.fillMaxWidth(),
                )
                Spacer(Modifier.height(8.dp))
                SectionTitle(stringResource(R.string.mobile_settings_colors))
                PresetPicker(presetId, defaultPreset, onPreset)
            }
            KCard(Modifier.fillMaxWidth()) {
                SectionTitle(stringResource(R.string.mobile_kit_buttons))
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    PrimaryButton(stringResource(R.string.mobile_kit_primary), { scope.launch { snackbar.showSnackbar(toast) } })
                    SecondaryButton(stringResource(R.string.mobile_kit_secondary), {})
                    GhostButton(stringResource(R.string.mobile_kit_ghost), {})
                    DangerButton(stringResource(R.string.mobile_kit_danger), {})
                    PrimaryButton(stringResource(R.string.mobile_kit_primary), {}, loading = true)
                    SecondaryButton(stringResource(R.string.mobile_kit_secondary), {}, enabled = false)
                }
                SectionTitle(stringResource(R.string.mobile_kit_badges))
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    for (t in Tone.entries) StatusChip(t.name, t)
                    Avatar("Aïcha Benali")
                    Avatar("كريم العلوي")
                }
            }
            KCard(Modifier.fillMaxWidth()) {
                SectionTitle(stringResource(R.string.mobile_kit_inputs))
                var email by remember { mutableStateOf("") }
                KTextField(email, { email = it }, stringResource(R.string.mobile_kit_email), Modifier.fillMaxWidth(), hint = stringResource(R.string.mobile_kit_email_hint))
                Spacer(Modifier.height(4.dp))
                Banner(stringResource(R.string.mobile_app_offline), Tone.Warning, onDismiss = {})
            }
            KCard(Modifier.fillMaxWidth()) {
                SectionTitle(stringResource(R.string.mobile_kit_states))
                Skeleton(Modifier.fillMaxWidth(0.8f))
                Spacer(Modifier.height(8.dp))
                Skeleton(Modifier.fillMaxWidth(0.5f))
                EmptyState(stringResource(R.string.mobile_kit_empty_title), body = stringResource(R.string.mobile_kit_empty_body))
            }
            VersionCorner(version, Modifier.align(Alignment.End))
        }
        SnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).systemBarsPadding())
    }
}

@Composable
internal fun PresetPicker(selected: String, default: ThemePreset, onPreset: (String) -> Unit) {
    val c = KTheme.colors
    val names = mapOf(
        "" to stringResource(R.string.mobile_preset_default),
        "indigo" to stringResource(R.string.mobile_preset_indigo),
        "ocean" to stringResource(R.string.mobile_preset_ocean),
        "emerald" to stringResource(R.string.mobile_preset_emerald),
        "rose" to stringResource(R.string.mobile_preset_rose),
    )
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        // "": the default colours (Remote Config, else seeds.json); then the presets.
        for (p in listOf(default.copy(id = "")) + ThemePresets) {
            val on = p.id == selected || (p.id.isEmpty() && ThemePresets.none { it.id == selected })
            Row(
                Modifier.fillMaxWidth().clip(Radii.Control)
                    .border(if (on) 2.dp else 1.dp, if (on) c.focusRing else c.border, Radii.Control)
                    .selectable(selected = on, role = Role.RadioButton, onClick = { onPreset(p.id) })
                    .padding(12.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Swatch(p)
                Text(names[p.id] ?: p.id, style = MaterialTheme.typography.bodyLarge, color = c.fg)
            }
        }
    }
}

@Composable
private fun Swatch(p: ThemePreset) {
    Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        Box(Modifier.size(22.dp).clip(Radii.Pill).background(p.brand.s600))
        Box(Modifier.size(22.dp).clip(Radii.Pill).background(p.accent.s600))
    }
}

