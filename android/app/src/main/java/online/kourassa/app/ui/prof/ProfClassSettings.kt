package online.kourassa.app.ui.prof

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.provider.OpenableColumns
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.ClassEmail
import online.kourassa.app.api.ClassExtras
import online.kourassa.app.api.ClassSettingsApi
import online.kourassa.app.api.ClassSettingsBody
import online.kourassa.app.api.ProfApi
import online.kourassa.app.api.RiskAbsences
import online.kourassa.app.api.RiskDeadlines
import online.kourassa.app.api.RiskGrades
import online.kourassa.app.api.RiskRuleSet
import online.kourassa.app.api.RiskSettings
import online.kourassa.app.api.RiskSilence
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

// The class settings the web's Settings tab has beyond the phone's first form
// (web pages/ClassesPages.tsx SettingsTab: SettingsForm's grade release and
// hours, ClassMedia, ClassEmailSettings, ClassAbsenceLimit, ClassAiSettings,
// ClassEngagement, ClassRisk), with the attendance auto-open
// (attendance/AutoOpenCard.tsx) and the materials notify switch
// (ClassMaterials.tsx). Saved card by card, as the web.

private val SAVE_ERRORS = ProfApi.CLASS_ERRORS + mapOf(
    "invalid_allocated_cours_minutes" to R.string.class_error_hours,
    "invalid_allocated_td_minutes" to R.string.class_error_hours,
    "invalid_allocated_tp_minutes" to R.string.class_error_hours,
)

private val READ_ONLY_ERRORS = mapOf("class_read_only" to R.string.class_error_readOnly)

private val LIMIT_ERRORS = mapOf(
    "invalid_absence_limit" to R.string.classEmail_error_absenceLimit,
    "class_read_only" to R.string.class_error_readOnly,
)

private val ENGAGEMENT_ERRORS = mapOf(
    "invalid_rules" to R.string.engagement_error_rules,
    "invalid_settings" to R.string.engagement_error_settings,
    "class_read_only" to R.string.class_error_readOnly,
)

private val RISK_ERRORS = mapOf(
    "invalid_rules" to R.string.risk_error_rules,
    "invalid_settings" to R.string.risk_error_settings,
    "class_read_only" to R.string.class_error_readOnly,
)

/** The browser's refusals and the server's codes for a slot's image (web MediaCard errorKeys). */
private fun mediaErrors(slot: String) = mapOf(
    "invalid_size" to R.string.files_error_invalid_size,
    "invalid_name" to R.string.files_error_invalid_name,
    "type_not_allowed" to R.string.files_error_type_not_allowed,
    "file_too_large" to R.string.files_error_file_too_large,
    "files_not_configured" to R.string.files_error_files_not_configured,
    "upload_refused" to R.string.files_error_upload_refused,
    "upload_missing" to R.string.files_error_upload_missing,
    "upload_mismatch" to R.string.files_error_upload_mismatch,
    "source_too_large" to R.string.media_error_source_too_large,
    "media_too_small" to if (slot == "logo") R.string.media_error_too_small_logo else R.string.media_error_too_small_banner,
    "image_dimensions" to if (slot == "logo") R.string.media_error_dimensions_logo else R.string.media_error_dimensions_banner,
    "invalid_image" to R.string.media_error_invalid_image,
    "invalid_file_id" to R.string.media_error_invalid_file_id,
    "forbidden" to R.string.media_error_forbidden,
    "not_found" to R.string.media_error_not_found,
    "org_archived" to R.string.media_error_org_archived,
    "class_read_only" to R.string.class_error_readOnly,
)

/**
 * The class's further settings, as cards in a column (no scroll of its own:
 * it sits inside the Settings tab's scrolling column).
 */
@Composable
fun ClassMoreSettings(graph: AppGraph, klass: SchoolClass, readOnly: Boolean, onSaved: () -> Unit) {
    val api = remember(graph) { ClassSettingsApi(graph.http) }
    val loaded = rememberLoaded(klass.id) { api.klass(klass.id) }
    var extras by remember(klass.id) { mutableStateOf<ClassExtras?>(null) }
    LaunchedEffect(loaded.value) { loaded.value?.let { extras = it } }
    val impersonating = graph.session.account?.impersonating == true
    Column(Modifier.fillMaxWidth().testTag("class-more-settings"), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        GradeAndHoursCard(api, klass, readOnly, onSaved)
        LoadedContent(loaded) { first ->
            val x = extras ?: first
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                for (slot in listOf("logo", "banner")) MediaCard(api, klass, x, slot, readOnly, impersonating) { extras = it }
                EmailCard(api, klass, x, readOnly) { extras = it }
                AbsenceLimitCard(api, klass, x, readOnly) { extras = it; onSaved() }
                AutoOpenCard(api, klass, x, readOnly) { extras = it; onSaved() }
                NotifyOnReleaseCard(api, klass, x, readOnly) { on -> extras = x.copy(notifyOnRelease = on) }
                AiCard(graph, api, klass, x, readOnly, impersonating) { extras = it }
            }
        }
        EngagementCard(api, klass, readOnly)
        RiskCard(api, klass, readOnly, impersonating)
    }
}

/** A switch with its label and hint, the row a 48 dp target. */
@Composable
private fun HintSwitch(label: String, hint: String?, on: Boolean, enabled: Boolean, onChange: (Boolean) -> Unit) {
    val c = KTheme.colors
    Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Column(Modifier.weight(1f)) {
            Text(label, style = MaterialTheme.typography.bodyMedium, color = c.fg)
            if (hint != null) Text(hint, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        }
        Switch(checked = on, onCheckedChange = onChange, enabled = enabled)
    }
}

/** One choice among a few, as radio rows. */
@Composable
private fun ChoiceRows(options: List<Pair<String, String>>, selected: String, enabled: Boolean, onSelect: (String) -> Unit) {
    Column(Modifier.selectableGroup()) {
        for ((value, label) in options) {
            Row(
                Modifier.fillMaxWidth().heightIn(min = 48.dp)
                    .selectable(selected = value == selected, enabled = enabled, role = Role.RadioButton, onClick = { onSelect(value) }),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                RadioButton(selected = value == selected, onClick = null, enabled = enabled)
                Text(label, style = MaterialTheme.typography.bodyMedium, color = KTheme.colors.fg)
            }
        }
    }
}

@Composable
private fun Muted(text: String, modifier: Modifier = Modifier) =
    Text(text, style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fgMuted, modifier = modifier)

/** A tinted note panel (the web's bg-surface-muted lines). */
@Composable
private fun Note(lines: List<String>, firstStrong: Boolean = false) {
    val c = KTheme.colors
    Column(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).background(c.surfaceSunken).padding(horizontal = 12.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        lines.forEachIndexed { i, l ->
            Text(l, style = if (i == 0 && firstStrong) MaterialTheme.typography.labelLarge else MaterialTheme.typography.bodySmall, color = c.fg)
        }
    }
}

private val NUMBER = KeyboardOptions(keyboardType = KeyboardType.Number)
private val DECIMAL = KeyboardOptions(keyboardType = KeyboardType.Decimal)

/** The settings form's grade release and teaching hours (web SettingsForm, HoursFields). */
@Composable
private fun GradeAndHoursCard(api: ClassSettingsApi, klass: SchoolClass, readOnly: Boolean, onSaved: () -> Unit) {
    val scope = rememberCoroutineScope()
    val comma = LocalConfiguration.current.locales[0].language == "fr"
    var release by remember(klass) { mutableStateOf(klass.gradeRelease) }
    // The hours as typed; an untouched field keeps the stored minutes.
    var typed by remember(klass) { mutableStateOf<Map<String, String>>(emptyMap()) }
    var invalid by remember(klass) { mutableStateOf<Set<String>>(emptySet()) }
    var result by remember { mutableStateOf<ApiResult<*>?>(null) }
    var busy by remember { mutableStateOf(false) }
    val stored = mapOf("cours" to klass.allocatedCoursMinutes, "td" to klass.allocatedTdMinutes, "tp" to klass.allocatedTpMinutes)
    val minutes = stored.mapValues { (k, v) -> typed[k]?.let { ClassSettingsApi.parseHours(it) } ?: if (typed[k] != null) null else v }
    val bad = stored.keys.filter { typed[it] != null && ClassSettingsApi.parseHours(typed[it]!!) == ClassSettingsApi.INVALID }
    val dirty = release != klass.gradeRelease || bad.isNotEmpty() || stored.keys.any { minutes[it] != stored[it] }
    val serverField = (result as? ApiResult.HttpError)?.code?.removePrefix("invalid_allocated_")?.removeSuffix("_minutes")?.takeIf { it in stored.keys }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.class_field_grade_release))
        ChoiceRows(
            listOf("manual" to stringResource(R.string.class_gradeRelease_manual), "auto" to stringResource(R.string.class_gradeRelease_auto)),
            release, !readOnly,
        ) { release = it; result = null }
        SectionTitle(stringResource(R.string.class_hours_title))
        Muted(stringResource(R.string.class_hours_hint), Modifier.padding(bottom = 6.dp))
        for ((key, label) in listOf("cours" to R.string.class_field_allocated_cours_minutes, "td" to R.string.class_field_allocated_td_minutes, "tp" to R.string.class_field_allocated_tp_minutes)) {
            KTextField(
                typed[key] ?: ClassSettingsApi.hoursText(stored[key], comma),
                { typed = typed + (key to it.take(12)); invalid = invalid - key; result = null },
                stringResource(label),
                Modifier.fillMaxWidth().padding(bottom = 6.dp),
                error = if (key in invalid || serverField == key) stringResource(R.string.class_error_hours) else null,
                enabled = !readOnly,
                keyboardOptions = DECIMAL,
            )
        }
        when (val r = result) {
            null -> {}
            is ApiResult.Ok -> Banner(stringResource(R.string.class_saved), Tone.Success)
            else -> if (serverField == null) ErrorText.text(r, SAVE_ERRORS)?.let { Banner(it, Tone.Danger) }
        }
        if (!readOnly) {
            Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                PrimaryButton(stringResource(R.string.common_save), loading = busy, enabled = dirty && !busy, onClick = {
                    if (bad.isNotEmpty()) {
                        invalid = bad.toSet()
                        return@PrimaryButton
                    }
                    busy = true
                    scope.launch {
                        val body = ClassSettingsBody.of(klass).copy(
                            gradeRelease = release,
                            allocatedCoursMinutes = minutes["cours"],
                            allocatedTdMinutes = minutes["td"],
                            allocatedTpMinutes = minutes["tp"],
                        )
                        val r = api.updateSettings(klass.id, body)
                        result = r
                        busy = false
                        if (r is ApiResult.Ok) onSaved()
                    }
                })
                GhostButton(stringResource(R.string.common_cancel), enabled = dirty && !busy, onClick = {
                    release = klass.gradeRelease
                    typed = emptyMap()
                    invalid = emptySet()
                    result = null
                })
            }
        }
    }
}

private fun emailLabel(c: String) = when (c) {
    "announcements" -> R.string.classEmail_announcements to R.string.classEmail_announcementsHint
    "grades" -> R.string.classEmail_grades to R.string.classEmail_gradesHint
    "absence" -> R.string.classEmail_absence to R.string.classEmail_absenceHint
    "activity" -> R.string.classEmail_activity to R.string.classEmail_activityHint
    else -> R.string.classEmail_joinDecisions to R.string.classEmail_joinDecisionsHint
}

/** The emails to the class's students, one switch per category, saved on each change (web ClassEmailSettings). */
@Composable
private fun EmailCard(api: ClassSettingsApi, klass: SchoolClass, x: ClassExtras, readOnly: Boolean, onChanged: (ClassExtras) -> Unit) {
    val scope = rememberCoroutineScope()
    var shown by remember(x.email) { mutableStateOf(x.email) }
    // Only the latest change's answer is applied.
    var latest by remember { mutableIntStateOf(0) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.classEmail_title))
        Muted(stringResource(if (readOnly) R.string.classEmail_readOnly else R.string.classEmail_hint), Modifier.padding(bottom = 4.dp))
        for (cat in ClassEmail.CATEGORIES) {
            val (label, hint) = emailLabel(cat)
            HintSwitch(stringResource(label), stringResource(hint), shown.of(cat), !readOnly) { on ->
                shown = shown.with(cat, on)
                failure = null
                val seq = latest + 1
                latest = seq
                scope.launch {
                    val r = api.setEmail(klass.id, cat, on)
                    if (r is ApiResult.Ok) {
                        if (seq == latest) onChanged(r.value)
                    } else {
                        failure = r
                        shown = x.email
                    }
                }
            }
        }
        ErrorText.text(failure, READ_ONLY_ERRORS)?.let { Banner(it, Tone.Danger, Modifier.padding(top = 6.dp)) }
    }
}

/** The absence alerts' limit (web ClassAbsenceLimit): 1 to 50, empty is off. */
@Composable
private fun AbsenceLimitCard(api: ClassSettingsApi, klass: SchoolClass, x: ClassExtras, readOnly: Boolean, onChanged: (ClassExtras) -> Unit) {
    val scope = rememberCoroutineScope()
    val current = x.absenceLimit
    var draft by remember(current) { mutableStateOf<String?>(null) }
    var error by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var saved by remember { mutableStateOf<Int?>(null) }
    var busy by remember { mutableStateOf(false) }
    val value = if (readOnly || draft == null) current?.toString() ?: "" else draft!!
    // null: empty (off); -1: not a whole number in range.
    val parsed: Int? = if (value.isBlank()) null else ClassSettingsApi.parseWhole(value, 1, 50) ?: -1
    val dirty = !readOnly && draft != null && parsed != current
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.classEmail_absenceLimitTitle))
        Muted(stringResource(if (readOnly) R.string.classEmail_absenceLimitReadOnly else R.string.classEmail_absenceLimitIntro), Modifier.padding(bottom = 6.dp))
        Note(
            listOf(
                when (current) {
                    null -> stringResource(R.string.classEmail_absenceLimitOff)
                    1 -> stringResource(R.string.classEmail_absenceLimitOne)
                    else -> tr(R.string.classEmail_absenceLimitOn, "warning" to (current ?: 0) - 1, "limit" to current)
                },
            ),
        )
        KTextField(
            value, { draft = it.take(6); error = false; failure = null; saved = null },
            stringResource(R.string.classEmail_absenceLimit),
            Modifier.fillMaxWidth().padding(top = 8.dp),
            hint = stringResource(R.string.classEmail_absenceLimitHint),
            error = if (error) stringResource(R.string.classEmail_error_absenceLimit) else null,
            enabled = !readOnly,
            keyboardOptions = NUMBER,
        )
        ErrorText.text(failure, LIMIT_ERRORS)?.let { Banner(it, Tone.Danger) }
        saved?.let { Banner(stringResource(if (it == 0) R.string.classEmail_absenceLimitOffSaved else R.string.classEmail_absenceLimitSaved), Tone.Success) }
        if (!readOnly) {
            SecondaryButton(stringResource(R.string.classEmail_absenceLimitSave), enabled = dirty && !busy, modifier = Modifier.padding(top = 8.dp), onClick = {
                if (parsed == -1) {
                    error = true
                    return@SecondaryButton
                }
                busy = true
                scope.launch {
                    when (val r = api.setAbsenceLimit(klass.id, parsed)) {
                        is ApiResult.Ok -> {
                            draft = null
                            failure = null
                            saved = if (r.value.absenceLimit == null) 0 else 1
                            onChanged(r.value)
                        }
                        else -> failure = r
                    }
                    busy = false
                }
            })
        }
    }
}

/** "Ouverture automatique" (web AutoOpenCard): a planned session opens at its start. */
@Composable
private fun AutoOpenCard(api: ClassSettingsApi, klass: SchoolClass, x: ClassExtras, readOnly: Boolean, onChanged: (ClassExtras) -> Unit) {
    val scope = rememberCoroutineScope()
    var pending by remember { mutableStateOf<Boolean?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.attendance_auto_title))
        HintSwitch(stringResource(R.string.attendance_auto_label), stringResource(R.string.attendance_auto_hint), pending ?: x.attendanceAutoOpen, !readOnly && pending == null) { on ->
            pending = on
            failure = null
            scope.launch {
                val r = api.setAutoOpen(klass.id, on)
                if (r is ApiResult.Ok) onChanged(r.value) else failure = r
                pending = null
            }
        }
        Muted(stringResource(R.string.attendance_auto_close), Modifier.padding(top = 4.dp))
        ErrorText.text(failure, SAVE_ERRORS)?.let { Banner(it, Tone.Danger, Modifier.padding(top = 6.dp)) }
    }
}

/** The materials' publication switch (web ClassMaterials "Publication"). */
@Composable
private fun NotifyOnReleaseCard(api: ClassSettingsApi, klass: SchoolClass, x: ClassExtras, readOnly: Boolean, onChanged: (Boolean) -> Unit) {
    val scope = rememberCoroutineScope()
    var pending by remember { mutableStateOf<Boolean?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.materials_publication_title))
        HintSwitch(stringResource(R.string.materials_notify_label), stringResource(R.string.materials_notify_hint), pending ?: x.notifyOnRelease, !readOnly && pending == null) { on ->
            pending = on
            failure = null
            scope.launch {
                val r = api.setNotifyOnRelease(klass.id, on)
                if (r is ApiResult.Ok) onChanged(r.value) else failure = r
                pending = null
            }
        }
        ErrorText.text(failure, READ_ONLY_ERRORS)?.let { Banner(it, Tone.Danger, Modifier.padding(top = 6.dp)) }
    }
}

/**
 * The AI comment language and the class's own prompt (web ClassAiSettings):
 * hidden when AI is not set up on the server (ai_unavailable).
 */
@Composable
private fun AiCard(graph: AppGraph, api: ClassSettingsApi, klass: SchoolClass, x: ClassExtras, readOnly: Boolean, impersonating: Boolean, onChanged: (ClassExtras) -> Unit) {
    val scope = rememberCoroutineScope()
    val keys = rememberLoaded(Unit) { if (impersonating) ApiResult.Ok(emptyList<online.kourassa.app.api.AiKey>()) else graph.accountApi.aiKeys() }
    var shown by remember(x.aiLanguage) { mutableStateOf(x.aiLanguage) }
    var latest by remember { mutableIntStateOf(0) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    // Until the keys answer, nothing: on a server without AI the card would flash.
    if (keys.value == null && keys.failure == null) return
    if ((keys.failure as? ApiResult.HttpError)?.code == "ai_unavailable") return
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.classAi_title))
        Muted(stringResource(if (readOnly) R.string.classAi_readOnly else R.string.classAi_hint), Modifier.padding(bottom = 6.dp))
        Text(stringResource(R.string.classAi_languageLabel), style = MaterialTheme.typography.labelLarge, color = KTheme.colors.fg)
        Muted(stringResource(R.string.classAi_languageHint))
        ChoiceRows(
            listOf("fr" to stringResource(R.string.classAi_language_fr), "ar" to stringResource(R.string.classAi_language_ar), "en" to stringResource(R.string.classAi_language_en)),
            shown, !readOnly,
        ) { lang ->
            if (lang == shown) return@ChoiceRows
            shown = lang
            failure = null
            val seq = latest + 1
            latest = seq
            scope.launch {
                val r = api.setAiLanguage(klass.id, lang)
                if (r is ApiResult.Ok) {
                    if (seq == latest) onChanged(r.value)
                } else {
                    failure = r
                    shown = x.aiLanguage
                }
            }
        }
        ErrorText.text(failure, READ_ONLY_ERRORS)?.let { Banner(it, Tone.Danger, Modifier.padding(top = 6.dp)) }
    }
    if (!impersonating) {
        online.kourassa.app.ui.me.PromptCard(
            graph,
            path = "app/classes/${Uri.encode(klass.id)}/ai/prompt",
            title = R.string.aiPrompt_class_label,
            label = R.string.aiPrompt_class_label,
            hint = R.string.aiPrompt_class_hint,
            readOnly = readOnly,
        )
    }
}

private fun engagementLabel(k: String) = when (k) {
    "attendance_present" -> R.string.engagement_rule_attendance_present to R.string.engagement_ruleHint_attendance_present
    "attendance_late" -> R.string.engagement_rule_attendance_late to R.string.engagement_ruleHint_attendance_late
    "quiz_submitted" -> R.string.engagement_rule_quiz_submitted to R.string.engagement_ruleHint_quiz_submitted
    "quiz_pass" -> R.string.engagement_rule_quiz_pass to R.string.engagement_ruleHint_quiz_pass
    "lab_on_time" -> R.string.engagement_rule_lab_on_time to R.string.engagement_ruleHint_lab_on_time
    "assignment_on_time" -> R.string.engagement_rule_assignment_on_time to R.string.engagement_ruleHint_assignment_on_time
    "material_done" -> R.string.engagement_rule_material_done to R.string.engagement_ruleHint_material_done
    "participation_plus" -> R.string.engagement_rule_participation_plus to R.string.engagement_ruleHint_participation_plus
    else -> R.string.engagement_rule_participation_minus to R.string.engagement_ruleHint_participation_minus
}

private data class EngagementDraft(val enabled: Boolean, val leaderboard: Boolean, val rules: Map<String, String>)

/**
 * The class's points (web ClassEngagement): a switch and, when on, each
 * event's points (0 to 100) and the leaderboard switch. A draft until saved.
 */
@Composable
private fun EngagementCard(api: ClassSettingsApi, klass: SchoolClass, readOnly: Boolean) {
    val scope = rememberCoroutineScope()
    val settings = rememberLoaded(klass.id) { api.engagement(klass.id) }
    var savedOverride by remember(klass.id) { mutableStateOf<online.kourassa.app.api.EngagementSettings?>(null) }
    var draft by remember(klass.id) { mutableStateOf<EngagementDraft?>(null) }
    var invalid by remember { mutableStateOf<Set<String>>(emptySet()) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<Int?>(null) }
    var busy by remember { mutableStateOf(false) }
    val kinds = ClassSettingsApi.ENGAGEMENT_KINDS
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.engagement_title))
        Muted(stringResource(if (readOnly) R.string.engagement_readOnly else R.string.engagement_intro), Modifier.padding(bottom = 6.dp))
        Note(listOf(stringResource(R.string.engagement_neverGrades), stringResource(R.string.engagement_history)), firstStrong = true)
        LoadedContent(settings) { read ->
            val saved = savedOverride ?: read.engagement
            val preset = read.preset.ifEmpty { ClassSettingsApi.ENGAGEMENT_PRESET }
            fun asText(r: Map<String, Int>) = kinds.associateWith { (r[it] ?: preset[it] ?: 0).toString() }
            val shown = if (readOnly || draft == null) EngagementDraft(saved.enabled, saved.leaderboard, asText(saved.rules)) else draft!!
            val typed = kinds.associateWith { ClassSettingsApi.parseWhole(shown.rules[it] ?: "", 0, 100) }
            val rulesChanged = kinds.any { typed[it] != (saved.rules[it] ?: preset[it]) }
            val d = draft
            val dirty = !readOnly && d != null && (d.enabled != saved.enabled || (d.enabled && (rulesChanged || d.leaderboard != saved.leaderboard)))
            fun edit(next: EngagementDraft) {
                if (readOnly) return
                draft = next
                failure = null
                notice = null
            }
            Column(Modifier.padding(top = 6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                HintSwitch(stringResource(R.string.engagement_switchLabel), stringResource(R.string.engagement_switchHint), shown.enabled, !readOnly) { edit(shown.copy(enabled = it)) }
                if (shown.enabled) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(stringResource(R.string.engagement_rulesTitle), style = MaterialTheme.typography.titleSmall, color = KTheme.colors.fg)
                            Muted(stringResource(R.string.engagement_rulesHint))
                        }
                    }
                    if (!readOnly) GhostButton(stringResource(R.string.engagement_preset), onClick = { edit(shown.copy(rules = asText(preset))) })
                    for (k in kinds) {
                        val (label, hint) = engagementLabel(k)
                        KTextField(
                            shown.rules[k] ?: "",
                            { edit(shown.copy(rules = shown.rules + (k to it.take(6)))); invalid = invalid - k },
                            stringResource(label),
                            Modifier.fillMaxWidth(),
                            hint = stringResource(hint),
                            error = if (k in invalid) stringResource(R.string.engagement_error_points) else null,
                            enabled = !readOnly,
                            keyboardOptions = NUMBER,
                        )
                    }
                    HintSwitch(stringResource(R.string.engagement_leaderboard_label), stringResource(R.string.engagement_leaderboard_hint), shown.leaderboard, !readOnly) { edit(shown.copy(leaderboard = it)) }
                    Banner(stringResource(R.string.engagement_studentsSee), Tone.Brand)
                }
                ErrorText.text(failure, ENGAGEMENT_ERRORS)?.let { Banner(it, Tone.Danger) }
                notice?.let { Banner(stringResource(it), Tone.Success) }
                if (!readOnly) {
                    PrimaryButton(stringResource(R.string.common_save), loading = busy, enabled = dirty && !busy, onClick = {
                        val dr = draft ?: return@PrimaryButton
                        val bad = kinds.filter { typed[it] == null }
                        if (dr.enabled && bad.isNotEmpty()) {
                            invalid = bad.toSet()
                            return@PrimaryButton
                        }
                        invalid = emptySet()
                        busy = true
                        scope.launch {
                            val r = api.saveEngagement(
                                klass.id,
                                enabled = if (dr.enabled != saved.enabled) dr.enabled else null,
                                leaderboard = if (dr.enabled && dr.leaderboard != saved.leaderboard) dr.leaderboard else null,
                                rules = if (dr.enabled && rulesChanged) kinds.associateWith { typed[it]!! } else null,
                            )
                            when (r) {
                                is ApiResult.Ok -> {
                                    savedOverride = r.value
                                    draft = null
                                    failure = null
                                    notice = if (r.value.enabled) R.string.engagement_saved else R.string.engagement_savedOff
                                }
                                else -> failure = r
                            }
                            busy = false
                        }
                    })
                }
            }
        }
    }
}

private val RISK_RULES = listOf("absences", "deadlines", "grades", "silence")

/** The thresholds each rule takes, with the server's inclusive ranges (web RISK_FIELDS). */
private val RISK_FIELDS: Map<String, List<Triple<String, Int, Int>>> = mapOf(
    "absences" to listOf(Triple("count", 1, 50), Triple("rate", 0, 100)),
    "deadlines" to listOf(Triple("count", 1, 50)),
    "grades" to listOf(Triple("drop", 0, 20)),
    "silence" to listOf(Triple("days", 1, 180)),
)

private fun riskOn(r: RiskRuleSet, rule: String) = when (rule) {
    "absences" -> r.absences.on
    "deadlines" -> r.deadlines.on
    "grades" -> r.grades.on
    else -> r.silence.on
}

private fun riskValue(r: RiskRuleSet, rule: String, field: String): Int = when ("$rule.$field") {
    "absences.count" -> r.absences.count
    "absences.rate" -> r.absences.rate
    "deadlines.count" -> r.deadlines.count
    "grades.drop" -> r.grades.drop
    else -> r.silence.days
}

private fun riskTitle(rule: String) = when (rule) {
    "absences" -> R.string.risk_rule_absences to R.string.risk_ruleText_absences
    "deadlines" -> R.string.risk_rule_deadlines to R.string.risk_ruleText_deadlines
    "grades" -> R.string.risk_rule_grades to R.string.risk_ruleText_grades
    else -> R.string.risk_rule_silence to R.string.risk_ruleText_silence
}

private fun riskFieldLabel(rule: String, field: String) = when ("$rule.$field") {
    "absences.count" -> R.string.risk_field_absences_count
    "absences.rate" -> R.string.risk_field_absences_rate
    "deadlines.count" -> R.string.risk_field_deadlines_count
    "grades.drop" -> R.string.risk_field_grades_drop
    else -> R.string.risk_field_silence_days
}

private data class RiskDraft(val enabled: Boolean, val on: Map<String, Boolean>, val values: Map<String, String>)

private fun riskDraft(s: RiskSettings) = RiskDraft(
    s.enabled,
    RISK_RULES.associateWith { riskOn(s.rules, it) },
    RISK_RULES.flatMap { rule -> RISK_FIELDS.getValue(rule).map { (f, _, _) -> "$rule-$f" to riskValue(s.rules, rule, f).toString() } }.toMap(),
)

/**
 * The at-risk rules (web ClassRisk): a class switch, and per rule its switch
 * and thresholds. The whole set is saved at once; only what changed is sent.
 */
@Composable
private fun RiskCard(api: ClassSettingsApi, klass: SchoolClass, readOnly: Boolean, impersonating: Boolean) {
    val scope = rememberCoroutineScope()
    val settings = rememberLoaded(klass.id) { api.riskRules(klass.id) }
    var savedOverride by remember(klass.id) { mutableStateOf<RiskSettings?>(null) }
    var draft by remember(klass.id) { mutableStateOf<RiskDraft?>(null) }
    var invalid by remember { mutableStateOf<Set<String>>(emptySet()) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<Int?>(null) }
    var busy by remember { mutableStateOf(false) }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.risk_title))
        Muted(stringResource(if (impersonating) R.string.errors_readOnlyImpersonation else if (readOnly) R.string.risk_readOnly else R.string.risk_intro), Modifier.padding(bottom = 6.dp))
        Note(listOf(stringResource(R.string.risk_professorOnly), stringResource(R.string.risk_noScore)), firstStrong = true)
        LoadedContent(settings) { first ->
            val saved = savedOverride ?: first
            val shown = if (readOnly || draft == null) riskDraft(saved) else draft!!
            val typed: Map<String, Int?> = RISK_RULES.flatMap { rule ->
                RISK_FIELDS.getValue(rule).map { (f, min, max) -> "$rule-$f" to ClassSettingsApi.parseWhole(shown.values["$rule-$f"] ?: "", min, max) }
            }.toMap()
            val bad = typed.filterValues { it == null }.keys
            val rulesChanged = RISK_RULES.any { rule ->
                shown.on[rule] != riskOn(saved.rules, rule) || RISK_FIELDS.getValue(rule).any { (f, _, _) -> typed["$rule-$f"] != riskValue(saved.rules, rule, f) }
            }
            val d = draft
            val dirty = !readOnly && d != null && (d.enabled != saved.enabled || (d.enabled && rulesChanged))
            fun edit(next: RiskDraft) {
                if (readOnly) return
                draft = next
                failure = null
                notice = null
            }
            Column(Modifier.padding(top = 6.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                HintSwitch(stringResource(R.string.risk_switchLabel), stringResource(R.string.risk_switchHint), shown.enabled, !readOnly) { edit(shown.copy(enabled = it)) }
                if (shown.enabled) {
                    for (rule in RISK_RULES) {
                        val (title, text) = riskTitle(rule)
                        val ruleOn = shown.on[rule] == true
                        Column(
                            Modifier.fillMaxWidth().border(1.dp, KTheme.colors.border, RoundedCornerShape(12.dp)).padding(12.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            Text(stringResource(title), style = MaterialTheme.typography.titleSmall, color = KTheme.colors.fg)
                            HintSwitch(stringResource(R.string.risk_ruleOn), stringResource(text), ruleOn, !readOnly) { edit(shown.copy(on = shown.on + (rule to it))) }
                            for ((f, min, max) in RISK_FIELDS.getValue(rule)) {
                                val key = "$rule-$f"
                                KTextField(
                                    shown.values[key] ?: "",
                                    { edit(shown.copy(values = shown.values + (key to it.take(6)))); invalid = invalid - key },
                                    tr(riskFieldLabel(rule, f), "min" to min, "max" to max),
                                    Modifier.fillMaxWidth(),
                                    error = if (key in invalid) tr(R.string.risk_error_range, "min" to min, "max" to max) else null,
                                    enabled = !readOnly && ruleOn,
                                    keyboardOptions = NUMBER,
                                )
                            }
                        }
                    }
                }
                ErrorText.text(failure, RISK_ERRORS)?.let { Banner(it, Tone.Danger) }
                notice?.let { Banner(stringResource(it), Tone.Success) }
                if (!readOnly) {
                    PrimaryButton(stringResource(R.string.common_save), loading = busy, enabled = dirty && !busy, onClick = {
                        val dr = draft ?: return@PrimaryButton
                        if (dr.enabled && bad.isNotEmpty()) {
                            invalid = bad.toSet()
                            return@PrimaryButton
                        }
                        invalid = emptySet()
                        val rules = if (dr.enabled && rulesChanged) {
                            fun v(k: String) = typed.getValue(k)!!
                            RiskRuleSet(
                                absences = RiskAbsences(dr.on["absences"] == true, v("absences-count"), v("absences-rate")),
                                deadlines = RiskDeadlines(dr.on["deadlines"] == true, v("deadlines-count")),
                                grades = RiskGrades(dr.on["grades"] == true, v("grades-drop")),
                                silence = RiskSilence(dr.on["silence"] == true, v("silence-days")),
                            )
                        } else null
                        busy = true
                        scope.launch {
                            when (val r = api.saveRiskRules(klass.id, if (dr.enabled != saved.enabled) dr.enabled else null, rules)) {
                                is ApiResult.Ok -> {
                                    savedOverride = r.value
                                    draft = null
                                    failure = null
                                    notice = if (r.value.enabled) R.string.risk_saved else R.string.risk_savedOff
                                }
                                else -> failure = r
                            }
                            busy = false
                        }
                    })
                }
            }
        }
    }
}

/** A presigned image, decoded; null until loaded or when it fails. */
@Composable
private fun rememberUrlImage(api: ClassSettingsApi, url: String?): ImageBitmap? {
    var image by remember(url) { mutableStateOf<ImageBitmap?>(null) }
    LaunchedEffect(url) {
        if (url.isNullOrEmpty()) return@LaunchedEffect
        val bytes = api.image(url) ?: return@LaunchedEffect
        image = withContext(Dispatchers.Default) { runCatching { BitmapFactory.decodeByteArray(bytes, 0, bytes.size)?.asImageBitmap() }.getOrNull() }
    }
    return image
}

/**
 * The class's own logo or banner (web ClassMedia, MediaCard): preview,
 * choose or replace, remove. Without one, the course's shows. A read-only
 * class only lets an image be removed.
 */
@Composable
private fun MediaCard(api: ClassSettingsApi, klass: SchoolClass, x: ClassExtras, slot: String, readOnly: Boolean, impersonating: Boolean, onChanged: (ClassExtras) -> Unit) {
    val c = KTheme.colors
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val logo = slot == "logo"
    val own = if (logo) x.logoUrl else x.bannerUrl
    val inherited = if ((if (logo) x.media.logoFrom else x.media.bannerFrom) == "course") (if (logo) x.media.logoUrl else x.media.bannerUrl) else null
    val shownUrl = own ?: inherited
    val image = rememberUrlImage(api, shownUrl)
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<Int?>(null) }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        busy = true
        failure = null
        notice = null
        scope.launch {
            when (val p = processMedia(context, uri, slot)) {
                is ProcessedMedia.Refused -> failure = ApiResult.HttpError(0, p.code, "")
                is ProcessedMedia.Ready -> when (val r = api.setMedia(klass.id, slot, p.name, p.mime, p.bytes)) {
                    is ApiResult.Ok -> { onChanged(r.value); notice = if (logo) R.string.media_saved_logo else R.string.media_saved_banner }
                    else -> failure = r
                }
            }
            busy = false
        }
    }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(if (logo) R.string.media_slot_logo else R.string.media_slot_banner))
        val box = if (logo) Modifier.size(96.dp) else Modifier.fillMaxWidth().aspectRatio(3f)
        Box(
            box.clip(RoundedCornerShape(12.dp)).border(1.dp, if (shownUrl != null) c.border else c.borderStrong, RoundedCornerShape(12.dp))
                .background(if (logo && image != null) androidx.compose.ui.graphics.Color.White else c.surfaceSunken),
            contentAlignment = Alignment.Center,
        ) {
            if (image != null) {
                Image(
                    image,
                    contentDescription = tr(if (logo) R.string.media_alt_logo else R.string.media_alt_banner, "name" to (if (own != null) x.title else x.courseTitle)),
                    contentScale = if (logo) ContentScale.Fit else ContentScale.Crop,
                    modifier = Modifier.fillMaxSize(),
                )
            } else if (shownUrl == null) {
                Muted(stringResource(if (logo) R.string.media_empty_logo else R.string.media_empty_banner), Modifier.padding(horizontal = 8.dp))
            }
        }
        if (own == null && inherited != null) Muted(stringResource(if (logo) R.string.media_inherited_logo else R.string.media_inherited_banner), Modifier.padding(top = 6.dp))
        Muted(stringResource(if (logo) R.string.media_hint_logo else R.string.media_hint_banner), Modifier.padding(top = 6.dp))
        if (readOnly && !impersonating) Muted(stringResource(R.string.media_classReadOnly), Modifier.padding(top = 4.dp))
        ErrorText.text(failure, mediaErrors(slot))?.let { Banner(it, Tone.Danger, Modifier.padding(top = 6.dp)) }
        notice?.let { Banner(stringResource(it), Tone.Success, Modifier.padding(top = 6.dp)) }
        if (!impersonating) {
            Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (!readOnly) SecondaryButton(
                    stringResource(if (own != null) R.string.media_replace else R.string.media_choose),
                    enabled = !busy,
                    onClick = { picker.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) },
                )
                if (own != null) GhostButton(stringResource(R.string.media_remove), enabled = !busy, onClick = {
                    busy = true
                    failure = null
                    notice = null
                    scope.launch {
                        when (val r = api.removeMedia(klass.id, slot)) {
                            is ApiResult.Ok -> { onChanged(r.value); notice = if (logo) R.string.media_removed_logo else R.string.media_removed_banner }
                            else -> failure = r
                        }
                        busy = false
                    }
                })
            }
        }
    }
}

internal sealed interface ProcessedMedia {
    class Ready(val bytes: ByteArray, val mime: String, val name: String) : ProcessedMedia
    class Refused(val code: String) : ProcessedMedia
}

private const val MEDIA_SOURCE_MAX = 20L * 1024 * 1024
private const val LOGO_MAX_BYTES = 512 * 1024
private const val BANNER_MAX_BYTES = 1024 * 1024

/**
 * The file to upload for a slot (web api/media-image.ts processMedia): a
 * logo fits inside 512 x 512 without cropping (PNG: transparency kept); a
 * banner is centre-cropped to 3:1, 900 to 1500 px wide (JPEG on white).
 * Re-encoding drops the camera's metadata.
 */
internal suspend fun processMedia(context: Context, uri: Uri, slot: String): ProcessedMedia = withContext(Dispatchers.IO) {
    val resolver = context.contentResolver
    val type = resolver.getType(uri).orEmpty()
    var size = -1L
    runCatching {
        resolver.query(uri, arrayOf(OpenableColumns.SIZE), null, null, null)?.use { cur -> if (cur.moveToFirst() && !cur.isNull(0)) size = cur.getLong(0) }
    }
    if (size == 0L) return@withContext ProcessedMedia.Refused("invalid_size")
    if (type == "image/svg+xml" || type == "image/gif" || (type.isNotEmpty() && !type.startsWith("image/"))) return@withContext ProcessedMedia.Refused("type_not_allowed")
    if (size > MEDIA_SOURCE_MAX) return@withContext ProcessedMedia.Refused("source_too_large")
    try {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        resolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, bounds) }
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return@withContext ProcessedMedia.Refused("invalid_image")
        val orientation = runCatching {
            resolver.openInputStream(uri)?.use { android.media.ExifInterface(it).getAttributeInt(android.media.ExifInterface.TAG_ORIENTATION, android.media.ExifInterface.ORIENTATION_NORMAL) }
        }.getOrNull() ?: android.media.ExifInterface.ORIENTATION_NORMAL
        val degrees = when (orientation) {
            android.media.ExifInterface.ORIENTATION_ROTATE_90, android.media.ExifInterface.ORIENTATION_TRANSPOSE -> 90
            android.media.ExifInterface.ORIENTATION_ROTATE_180 -> 180
            android.media.ExifInterface.ORIENTATION_ROTATE_270, android.media.ExifInterface.ORIENTATION_TRANSVERSE -> 270
            else -> 0
        }
        val sw = if (degrees % 180 == 0) bounds.outWidth else bounds.outHeight
        val sh = if (degrees % 180 == 0) bounds.outHeight else bounds.outWidth
        val logo = slot == "logo"
        var sample = 1
        if (logo) {
            if (minOf(sw, sh) < 64) return@withContext ProcessedMedia.Refused("media_too_small")
            while (maxOf(sw, sh) / (sample * 2) >= 512) sample *= 2
        } else {
            val cw = minOf(sw.toDouble(), sh * 3.0)
            if (cw < 900) return@withContext ProcessedMedia.Refused("media_too_small")
            while (cw / (sample * 2) >= 1500) sample *= 2
        }
        val decoded = resolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, BitmapFactory.Options().apply { inSampleSize = sample }) }
            ?: return@withContext ProcessedMedia.Refused("invalid_image")
        val bmp = if (degrees == 0) decoded else Bitmap.createBitmap(decoded, 0, 0, decoded.width, decoded.height, android.graphics.Matrix().apply { postRotate(degrees.toFloat()) }, true)
        if (logo) logoOf(bmp) else bannerOf(bmp)
    } catch (e: OutOfMemoryError) {
        ProcessedMedia.Refused("source_too_large")
    } catch (e: Exception) {
        ProcessedMedia.Refused("invalid_image")
    }
}

private fun logoOf(bmp: Bitmap): ProcessedMedia {
    var scale = minOf(1.0, 512.0 / maxOf(bmp.width, bmp.height))
    while (true) {
        val w = Math.round(bmp.width * scale).toInt()
        val h = Math.round(bmp.height * scale).toInt()
        // A very elongated source: its short side would fall under the server's bound.
        if (minOf(w, h) < 32) return ProcessedMedia.Refused("image_dimensions")
        val out = if (w == bmp.width && h == bmp.height) bmp else Bitmap.createScaledBitmap(bmp, w, h, true)
        val bytes = java.io.ByteArrayOutputStream().use { s -> out.compress(Bitmap.CompressFormat.PNG, 100, s); s.toByteArray() }
        if (bytes.size <= LOGO_MAX_BYTES) return ProcessedMedia.Ready(bytes, "image/png", "logo.png")
        // PNG has no quality setting: a smaller image until it fits.
        if (minOf(w, h) * 0.8 < 32) return ProcessedMedia.Refused("file_too_large")
        scale *= 0.8
    }
}

private fun bannerOf(bmp: Bitmap): ProcessedMedia {
    val cw = minOf(bmp.width.toDouble(), bmp.height * 3.0)
    val ch = cw / 3
    if (cw < 900) return ProcessedMedia.Refused("media_too_small")
    val w = minOf(1500, Math.floor(cw).toInt())
    val h = Math.round(w / 3.0).toInt()
    val out = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
    val canvas = android.graphics.Canvas(out)
    // JPEG has no transparency: painted on white.
    canvas.drawColor(android.graphics.Color.WHITE)
    val left = ((bmp.width - cw) / 2).toFloat()
    val top = ((bmp.height - ch) / 2).toFloat()
    val src = android.graphics.Rect(left.toInt(), top.toInt(), (left + cw).toInt().coerceAtMost(bmp.width), (top + ch).toInt().coerceAtMost(bmp.height))
    canvas.drawBitmap(bmp, src, android.graphics.Rect(0, 0, w, h), android.graphics.Paint(android.graphics.Paint.FILTER_BITMAP_FLAG))
    for (quality in listOf(85, 70, 55, 40)) {
        val bytes = java.io.ByteArrayOutputStream().use { s -> out.compress(Bitmap.CompressFormat.JPEG, quality, s); s.toByteArray() }
        if (bytes.size <= BANNER_MAX_BYTES) return ProcessedMedia.Ready(bytes, "image/jpeg", "banner.jpg")
    }
    return ProcessedMedia.Refused("file_too_large")
}

/**
 * "Réutiliser" for an archived class (web ClassesPages ReuseClassModal): a
 * title and a semester; the server copies the settings, groups and grade
 * categories into a new class.
 */
@Composable
fun ReuseClassButton(graph: AppGraph, klass: SchoolClass, onCreated: (id: String, title: String) -> Unit) {
    if (graph.session.account?.impersonating == true) return
    var open by remember { mutableStateOf(false) }
    SecondaryButton(stringResource(R.string.classesList_reuse), onClick = { open = true }, icon = R.drawable.ic_sync, modifier = Modifier.testTag("class-reuse"))
    if (open) ReuseDialog(graph, klass, onDismiss = { open = false }, onCreated = { id, title -> open = false; onCreated(id, title) })
}

@Composable
private fun ReuseDialog(graph: AppGraph, klass: SchoolClass, onDismiss: () -> Unit, onCreated: (String, String) -> Unit) {
    val scope = rememberCoroutineScope()
    val api = remember(graph) { ClassSettingsApi(graph.http) }
    val years = rememberLoaded(Unit) { graph.profApi.years() }
    var title by remember { mutableStateOf(klass.title) }
    var semester by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val semesterChoices = years.value.orEmpty().flatMap { y -> y.semesters.map { online.kourassa.app.api.Choice(it.id, "${y.label} · ${it.label}") } }
    val ready = title.isNotBlank() && semester.isNotEmpty()
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.classesList_reuse_title)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                ErrorText.text(failure, ProfApi.CLASS_ERRORS)?.let { Banner(it, Tone.Danger) }
                KTextField(title, { title = it.take(200); failure = null }, stringResource(R.string.class_field_title))
                if (years.value != null && semesterChoices.isEmpty()) Muted(stringResource(R.string.class_field_noSemester))
                else online.kourassa.app.ui.student.Picker(stringResource(R.string.class_field_semester), semesterChoices, semester, stringResource(R.string.class_field_semesterPick), true) { semester = it; failure = null }
                Muted(stringResource(R.string.classesList_reuse_hint))
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(R.string.classesList_reuse_submit), loading = busy, enabled = ready && !busy, onClick = {
                busy = true
                scope.launch {
                    when (val r = api.reuse(klass.id, title.trim(), semester)) {
                        is ApiResult.Ok -> onCreated(r.value.id, r.value.title)
                        else -> failure = r
                    }
                    busy = false
                }
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}
