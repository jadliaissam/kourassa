package online.kourassa.app.ui.me

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Intent
import android.graphics.BitmapFactory
import android.net.Uri
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.Request
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.Account
import online.kourassa.app.api.AccountApi
import online.kourassa.app.api.AiKey
import online.kourassa.app.api.AiKeyInput
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.ContactBody
import online.kourassa.app.api.LoginEmail
import online.kourassa.app.api.Profile
import online.kourassa.app.api.map
import online.kourassa.app.api.valueOrNull
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Avatar
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.DangerButton
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.GroupCard
import online.kourassa.app.ui.kit.GroupLabel
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KRow
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.ScreenHeader
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.kit.TonalButton
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

/** The account page's sections (web /account; the phone shows them as rows that open one). */
enum class AccountSection { Profile, Security, Devices, Notifications, CalendarFeed, Ai }

/** Which sections [account] has, in the web's order. */
fun accountSections(account: Account): List<AccountSection> = buildList {
    add(AccountSection.Profile)
    if (!account.impersonating) add(AccountSection.Security)
    add(AccountSection.Devices)
    if (!account.isAdmin) {
        add(AccountSection.Notifications)
        add(AccountSection.CalendarFeed)
    }
    if (account.isProfessor && !account.impersonating) add(AccountSection.Ai)
}

private fun AccountSection.label(): Int = when (this) {
    AccountSection.Profile -> R.string.account_nav_profile
    AccountSection.Security -> R.string.account_nav_security
    AccountSection.Devices -> R.string.account_nav_devices
    AccountSection.Notifications -> R.string.account_nav_notifications
    AccountSection.CalendarFeed -> R.string.account_nav_ical
    AccountSection.Ai -> R.string.account_nav_ai
}

private fun AccountSection.icon(): Int = when (this) {
    AccountSection.Profile -> R.drawable.ic_person
    AccountSection.Security -> R.drawable.ic_visibility_off
    AccountSection.Devices -> R.drawable.ic_settings
    AccountSection.Notifications -> R.drawable.ic_notifications
    AccountSection.CalendarFeed -> R.drawable.ic_calendar
    AccountSection.Ai -> R.drawable.ic_sync
}

/** The rows of the account page, grouped as the web's phone list (Compte, Préférences, Assistant IA). */
@Composable
fun AccountLinks(account: Account, onOpen: (AccountSection) -> Unit) {
    val sections = accountSections(account)
    val groups = listOf(
        R.string.account_phone_groupAccount to sections.filter { it == AccountSection.Profile || it == AccountSection.Security || it == AccountSection.Devices },
        R.string.account_phone_groupPrefs to sections.filter { it == AccountSection.Notifications || it == AccountSection.CalendarFeed },
        R.string.account_phone_groupAi to sections.filter { it == AccountSection.Ai },
    ).filter { it.second.isNotEmpty() }
    Column(Modifier.fillMaxWidth().testTag("account-links"), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        for ((title, rows) in groups) {
            GroupLabel(stringResource(title))
            GroupCard(rows) { s ->
                KRow(stringResource(s.label()), icon = s.icon(), onClick = { onOpen(s) }, modifier = Modifier.testTag("account-row-${s.name.lowercase()}"))
            }
        }
    }
}

private val COLUMN = Modifier.widthIn(max = 640.dp).fillMaxWidth()

/** One section, full screen, with back to the account page. */
@Composable
fun AccountSectionScreen(graph: AppGraph, account: Account, section: AccountSection, onBack: () -> Unit) {
    BackHandler(onBack = onBack)
    Column(Modifier.fillMaxSize().testTag("account-section-${section.name.lowercase()}")) {
        ScreenHeader(stringResource(section.label()), onBack = onBack)
        Column(
            Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(start = 16.dp, end = 16.dp, bottom = 24.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Column(COLUMN, verticalArrangement = Arrangement.spacedBy(12.dp)) {
                when (section) {
                    AccountSection.Profile -> if (account.isStudent) StudentProfileSection(graph) else NameSection(graph, account)
                    AccountSection.Security -> SecuritySection(graph, account)
                    AccountSection.Devices -> DevicesSection(graph)
                    AccountSection.Notifications -> EmailPrefsSection(graph, account)
                    AccountSection.CalendarFeed -> CalendarFeedSection(graph, account)
                    AccountSection.Ai -> AiSection(graph)
                }
            }
        }
    }
}

// ---------------------------------------------------------------- profile

/** The four name parts, as the web's NameFields. */
@Composable
private fun NameFields(first: String, last: String, firstAr: String, lastAr: String, onChange: (String, String, String, String) -> Unit, enabled: Boolean) {
    KTextField(first, { onChange(it, last, firstAr, lastAr) }, stringResource(R.string.names_first), Modifier.fillMaxWidth(), hint = stringResource(R.string.names_latinHint), enabled = enabled)
    KTextField(last, { onChange(first, it, firstAr, lastAr) }, stringResource(R.string.names_last), Modifier.fillMaxWidth(), enabled = enabled)
    KTextField(firstAr, { onChange(first, last, it, lastAr) }, stringResource(R.string.names_firstAr), Modifier.fillMaxWidth(), hint = stringResource(R.string.names_arabicHint), enabled = enabled)
    KTextField(lastAr, { onChange(first, last, firstAr, it) }, stringResource(R.string.names_lastAr), Modifier.fillMaxWidth(), enabled = enabled)
}

/** The stored parts, else a split of the full name (web namePartsOf). */
private fun partsOf(full: String, first: String?, last: String?): Pair<String, String> {
    if (!first.isNullOrBlank() && !last.isNullOrBlank()) return first to last
    val tokens = full.trim().split(Regex("\\s+")).filter { it.isNotEmpty() }
    return when (tokens.size) {
        0 -> "" to ""
        1 -> tokens[0] to ""
        else -> tokens.dropLast(1).joinToString(" ") to tokens.last()
    }
}

/** A professor's or admin's name (`PUT /app/me/name`); the header follows. */
@Composable
private fun NameSection(graph: AppGraph, account: Account) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val (f0, l0) = partsOf(account.displayName, account.firstName, account.lastName)
    val (fa0, la0) = partsOf(account.displayNameAr ?: "", account.firstNameAr, account.lastNameAr)
    var first by remember(account.id) { mutableStateOf(f0) }
    var last by remember(account.id) { mutableStateOf(l0) }
    var firstAr by remember(account.id) { mutableStateOf(fa0) }
    var lastAr by remember(account.id) { mutableStateOf(la0) }
    var busy by remember { mutableStateOf(false) }
    var saved by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val readOnly = account.impersonating
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.account_profile_title))
        Text(stringResource(R.string.account_profile_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(bottom = 8.dp))
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            NameFields(first, last, firstAr, lastAr, { a, b, cc, d -> first = a; last = b; firstAr = cc; lastAr = d; saved = false; failure = null }, enabled = !readOnly)
            ErrorText.text(failure)?.let { Banner(it, Tone.Danger) }
            if (saved) Banner(stringResource(R.string.account_profile_saved), Tone.Success)
            if (!readOnly) PrimaryButton(stringResource(R.string.account_profile_save), loading = busy, enabled = first.isNotBlank() && last.isNotBlank() && !busy, onClick = {
                busy = true
                scope.launch {
                    val r = graph.accountApi.saveName(ContactBody(first.trim(), last.trim(), firstAr.trim(), lastAr.trim()))
                    if (r is ApiResult.Ok) { saved = true; failure = null; graph.session.refresh() } else failure = r
                    busy = false
                }
            })
        }
    }
}

private val PROFILE_ERRORS = mapOf(
    "invalid_phone" to R.string.profile_error_phone,
    "invalid_institutional_id" to R.string.profile_error_id,
    "invalid_email" to R.string.profile_error_email,
    "wrong_code" to R.string.student_error_wrongCode,
    "verify_expired" to R.string.student_error_codeExpired,
    "verify_locked" to R.string.profile_error_locked,
    "rate_limited" to R.string.student_error_resendWait,
    "institutional_email_taken" to R.string.profile_error_emailTaken,
    "type_not_allowed" to R.string.profile_error_photoType,
    "file_too_large" to R.string.profile_error_photoSize,
    "codes_exhausted" to R.string.profile_error_codesExhausted,
)

/** A student's profile (web StudentProfile): photo, names and phone, then the institutional identity. */
@Composable
private fun StudentProfileSection(graph: AppGraph) {
    val profile = rememberLoaded(Unit) { graph.accountApi.profile() }
    var current by remember { mutableStateOf<Profile?>(null) }
    LaunchedEffect(profile.value) { profile.value?.let { current = it } }
    LoadedContent(profile) { loaded ->
        val p = current ?: loaded
        val readOnly = graph.session.account?.impersonating == true
        PhotoCard(graph, p, readOnly) { current = it }
        ContactCard(graph, p, readOnly) { current = it }
        IdentityCard(graph, p, readOnly) { current = it }
    }
}

/** A Kourassa image (`/app/files/{id}`), read with the session; null until loaded or when it fails. */
@Composable
internal fun rememberRemoteImage(graph: AppGraph, fileId: String?): ImageBitmap? {
    var image by remember(fileId) { mutableStateOf<ImageBitmap?>(null) }
    LaunchedEffect(fileId) {
        if (fileId.isNullOrEmpty()) return@LaunchedEffect
        image = withContext(Dispatchers.IO) {
            runCatching {
                val url = graph.serverUrl.trimEnd('/') + "/app/files/" + Uri.encode(fileId)
                graph.http.client.newCall(Request.Builder().url(url).build()).execute().use { res ->
                    if (!res.isSuccessful) null else res.body.bytes().let { b -> BitmapFactory.decodeByteArray(b, 0, b.size)?.asImageBitmap() }
                }
            }.getOrNull()
        }
    }
    return image
}

@Composable
internal fun PhotoOrInitials(graph: AppGraph, fileId: String?, name: String, size: Dp) {
    val img = rememberRemoteImage(graph, fileId)
    if (img != null) {
        Image(img, contentDescription = null, contentScale = ContentScale.Crop, modifier = Modifier.size(size).clip(CircleShape))
    } else {
        Avatar(name, size = size)
    }
}

@Composable
private fun PhotoCard(graph: AppGraph, p: Profile, readOnly: Boolean, onSaved: (Profile) -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        busy = true
        scope.launch {
            val small = online.kourassa.app.ui.prof.shrinkPhoto(context, uri, 256) ?: uri
            val picked = graph.filesApi.describe(small)
            val up = if (picked == null) null else graph.filesApi.upload("profile_photo", picked)
            when {
                up == null -> failure = ApiResult.HttpError(0, "type_not_allowed", "")
                up !is ApiResult.Ok -> failure = up
                else -> when (val r = graph.accountApi.setPhoto(up.value.id)) {
                    is ApiResult.Ok -> { failure = null; onSaved(r.value) }
                    else -> failure = r
                }
            }
            busy = false
        }
    }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.profile_photo))
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            PhotoOrInitials(graph, p.photoFileId, p.displayName, 64.dp)
            if (!readOnly) Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                SecondaryButton(
                    stringResource(if (p.photoFileId != null) R.string.profile_photoReplace else R.string.profile_photoChoose),
                    enabled = !busy,
                    onClick = { picker.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) },
                )
                if (p.photoFileId != null) GhostButton(stringResource(R.string.profile_photoRemove), enabled = !busy, onClick = {
                    busy = true
                    scope.launch {
                        val r = graph.accountApi.removePhoto()
                        if (r is ApiResult.Ok) { failure = null; onSaved(r.value) } else failure = r
                        busy = false
                    }
                })
            }
        }
        ErrorText.text(failure, PROFILE_ERRORS)?.let { Banner(it, Tone.Danger, Modifier.padding(top = 8.dp)) }
    }
}

@Composable
private fun ContactCard(graph: AppGraph, p: Profile, readOnly: Boolean, onSaved: (Profile) -> Unit) {
    val scope = rememberCoroutineScope()
    val (f0, l0) = partsOf(p.displayName, p.firstName, p.lastName)
    val (fa0, la0) = partsOf(p.displayNameAr ?: "", p.firstNameAr, p.lastNameAr)
    var first by remember { mutableStateOf(f0) }
    var last by remember { mutableStateOf(l0) }
    var firstAr by remember { mutableStateOf(fa0) }
    var lastAr by remember { mutableStateOf(la0) }
    var phone by remember { mutableStateOf(p.phone ?: "") }
    var busy by remember { mutableStateOf(false) }
    var saved by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.profile_title))
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            if (p.nameReview) Banner(stringResource(R.string.names_review), Tone.Warning)
            NameFields(first, last, firstAr, lastAr, { a, b, cc, d -> first = a; last = b; firstAr = cc; lastAr = d; saved = false }, enabled = !readOnly)
            KTextField(phone, { phone = it; saved = false }, stringResource(R.string.profile_phone), Modifier.fillMaxWidth(), hint = stringResource(R.string.profile_phoneHint),
                enabled = !readOnly, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Phone))
            ErrorText.text(failure, PROFILE_ERRORS)?.let { Banner(it, Tone.Danger) }
            if (saved) Banner(stringResource(R.string.profile_saved), Tone.Success)
            if (!readOnly) PrimaryButton(stringResource(R.string.profile_save), loading = busy, enabled = first.isNotBlank() && last.isNotBlank() && !busy, onClick = {
                busy = true
                scope.launch {
                    val r = graph.accountApi.saveContact(ContactBody(first.trim(), last.trim(), firstAr.trim(), lastAr.trim(), phone.trim()))
                    if (r is ApiResult.Ok) { saved = true; failure = null; onSaved(r.value); graph.session.refresh() } else failure = r
                    busy = false
                }
            })
        }
    }
}

@Composable
private fun IdentityCard(graph: AppGraph, p: Profile, readOnly: Boolean, onSaved: (Profile) -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var id by remember(p.institutionalId) { mutableStateOf(p.institutionalId ?: "") }
    var email by remember { mutableStateOf("") }
    var code by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var note by remember { mutableStateOf<String?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val reviewSent = stringResource(R.string.profile_reviewSent)
    val savedText = stringResource(R.string.profile_saved)
    fun run(call: suspend () -> ApiResult<Profile>, done: (Profile) -> Unit = {}) {
        busy = true
        scope.launch {
            val r = call()
            if (r is ApiResult.Ok) { failure = null; onSaved(r.value); done(r.value) } else failure = r
            busy = false
        }
    }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.profile_identity))
        Text(stringResource(R.string.profile_identityHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(bottom = 8.dp))
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            KTextField(id, { id = it.take(32); note = null }, stringResource(R.string.profile_id), Modifier.fillMaxWidth(), enabled = !readOnly)
            if (p.institutionalIdConfirmed) StatusChip(stringResource(R.string.profile_idConfirmed), Tone.Success)
            p.review?.let { rv ->
                Banner(rv.newInstitutionalId?.let { tr(R.string.profile_reviewPending, "id" to it) } ?: stringResource(R.string.profile_reviewRemoval), Tone.Neutral)
            }
            if (!readOnly && id.trim() != (p.institutionalId ?: "")) PrimaryButton(stringResource(R.string.profile_save), loading = busy, enabled = !busy, onClick = {
                run({ graph.accountApi.saveInstitutionalId(id.trim()) }) { saved -> note = if (saved.review != null) reviewSent else savedText }
            })
            note?.let { Banner(it, Tone.Success) }

            // The institutional address: verified, waiting for its code, or none.
            val verified = p.institutionalEmail
            val pending = p.pendingEmail
            when {
                pending != null -> {
                    Text(tr(R.string.profile_codeSent, "email" to pending), style = MaterialTheme.typography.bodyMedium, color = c.fg)
                    KTextField(code, { v -> code = v.filter { it.isDigit() }.take(6) }, stringResource(R.string.student_code), Modifier.fillMaxWidth(),
                        enabled = !readOnly, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword))
                    if (!readOnly) Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        PrimaryButton(stringResource(R.string.profile_verify), loading = busy, enabled = code.length == 6 && !busy, onClick = { run({ graph.accountApi.verifyInstitutionalEmail(code) }) { code = "" } })
                        GhostButton(stringResource(R.string.student_resend), enabled = !busy, onClick = { run({ graph.accountApi.sendInstitutionalCode(pending) }) })
                        GhostButton(stringResource(R.string.profile_cancel), enabled = !busy, onClick = { run({ graph.accountApi.cancelInstitutionalCode() }) })
                    }
                }
                verified != null -> {
                    KRow(verified, subtitle = stringResource(R.string.profile_email), trailing = { StatusChip(stringResource(R.string.profile_emailVerified), Tone.Success) })
                    if (!readOnly) GhostButton(stringResource(R.string.profile_remove), enabled = !busy, onClick = { run({ graph.accountApi.removeInstitutionalEmail() }) })
                }
                else -> {
                    KTextField(email, { email = it.trim() }, stringResource(R.string.profile_email), Modifier.fillMaxWidth(), hint = stringResource(R.string.profile_emailHint),
                        enabled = !readOnly, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email))
                    if (!readOnly) SecondaryButton(stringResource(R.string.profile_sendCode), enabled = email.contains('@') && !busy, onClick = { run({ graph.accountApi.sendInstitutionalCode(email) }) })
                }
            }
            ErrorText.text(failure, PROFILE_ERRORS)?.let { Banner(it, Tone.Danger) }
        }
    }
}

// ---------------------------------------------------------------- security

private val PASSWORD_ERRORS = mapOf(
    "wrong_password" to R.string.account_password_wrong,
    "invalid_password" to R.string.account_password_invalid,
    "reauth_locked" to R.string.account_password_locked,
    "password_changed" to R.string.account_password_changedElsewhere,
    "no_password" to R.string.account_password_none,
)

private val LOGIN_ERRORS = PASSWORD_ERRORS + mapOf(
    "not_found" to R.string.logins_error_notFound,
    "password_not_set" to R.string.logins_error_passwordNotSet,
    "email_pending" to R.string.logins_error_pending,
)

@Composable
private fun PasswordField(value: String, onChange: (String) -> Unit, label: String, hint: String? = null, error: String? = null) {
    KTextField(value, onChange, label, Modifier.fillMaxWidth(), hint = hint, error = error,
        visualTransformation = PasswordVisualTransformation(), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password))
}

/** The password (change it, or set a first one for a Google-only account), the login emails and Google. */
@Composable
private fun SecuritySection(graph: AppGraph, account: Account) {
    if (account.hasPassword) ChangePasswordCard(graph) else SetPasswordCard(graph)
    if (!account.isAdmin) {
        LoginEmailsCard(graph)
        GoogleCard(graph, account)
    }
}

@Composable
private fun ChangePasswordCard(graph: AppGraph) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var current by remember { mutableStateOf("") }
    var next by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var done by remember { mutableStateOf<Int?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val short = next.isNotEmpty() && next.length < AccountApi.MIN_PASSWORD
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.account_password_title))
        Text(stringResource(R.string.account_password_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(bottom = 8.dp))
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            PasswordField(current, { current = it; failure = null; done = null }, stringResource(R.string.account_password_current))
            PasswordField(next, { next = it; failure = null; done = null }, stringResource(R.string.account_password_new),
                hint = tr(R.string.account_password_rule, "min" to AccountApi.MIN_PASSWORD), error = if (short) stringResource(R.string.account_password_tooShort) else null)
            ErrorText.text(failure, PASSWORD_ERRORS)?.let { Banner(it, Tone.Danger) }
            done?.let { n -> Banner(if (n == 0) stringResource(R.string.account_password_changedAlone) else trp(R.plurals.account_password_changed, n, "count" to n), Tone.Success) }
            PrimaryButton(stringResource(R.string.account_password_submit), loading = busy, enabled = current.isNotEmpty() && next.length >= AccountApi.MIN_PASSWORD && !busy, onClick = {
                busy = true
                scope.launch {
                    val r = graph.accountApi.changePassword(current, next)
                    if (r is ApiResult.Ok) { done = r.value.sessionsEnded; current = ""; next = ""; failure = null } else failure = r
                    busy = false
                }
            })
        }
    }
}

@Composable
private fun SetPasswordCard(graph: AppGraph) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var next by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.account_password_title))
        Text(stringResource(R.string.google_setPasswordHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(bottom = 8.dp))
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            PasswordField(next, { next = it; failure = null }, stringResource(R.string.account_password_new), hint = tr(R.string.account_password_rule, "min" to AccountApi.MIN_PASSWORD))
            ErrorText.text(failure, PASSWORD_ERRORS)?.let { Banner(it, Tone.Danger) }
            PrimaryButton(stringResource(R.string.google_setPassword), loading = busy, enabled = next.length >= AccountApi.MIN_PASSWORD && !busy, onClick = {
                busy = true
                scope.launch {
                    val r = graph.accountApi.setFirstPassword(next)
                    if (r is ApiResult.Ok) { next = ""; failure = null; graph.session.refresh() } else failure = r
                    busy = false
                }
            })
        }
    }
}

@Composable
private fun LoginEmailsCard(graph: AppGraph) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val mine = rememberLoaded(Unit) { graph.accountApi.myEmails() }
    var editing by remember { mutableStateOf<LoginEmail?>(null) }
    var removing by remember { mutableStateOf<LoginEmail?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var note by remember { mutableStateOf<Int?>(null) }
    val data = mine.value ?: return
    if (data.emails.isEmpty()) return
    KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(vertical = 12.dp)) {
        Column(Modifier.padding(horizontal = 16.dp)) {
            SectionTitle(stringResource(R.string.logins_mine_title))
            Text(stringResource(R.string.logins_mine_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            ErrorText.text(failure, LOGIN_ERRORS)?.let { Banner(it, Tone.Danger, Modifier.padding(top = 8.dp)) }
            note?.let { Banner(stringResource(it), Tone.Success, Modifier.padding(top = 8.dp)) }
        }
        KRow(data.primary, trailing = { StatusChip(stringResource(R.string.logins_primary), Tone.Neutral) })
        for (e in data.emails) {
            KRow(
                e.email,
                subtitle = when {
                    e.pending -> stringResource(R.string.logins_mine_proposed)
                    !e.hasPassword -> stringResource(R.string.logins_mine_pending)
                    else -> null
                },
            )
            Row(Modifier.padding(horizontal = 14.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (e.pending) TonalButton(stringResource(R.string.logins_mine_accept), onClick = {
                    scope.launch {
                        val r = graph.accountApi.acceptEmail(e.id)
                        if (r is ApiResult.Ok) { failure = null; note = R.string.logins_mine_accepted; mine.reload() } else failure = r
                    }
                })
                if (e.hasPassword && !e.pending) SecondaryButton(stringResource(R.string.account_password_submit), onClick = { editing = e })
                GhostButton(stringResource(if (e.pending) R.string.logins_mine_refuse else R.string.logins_remove), onClick = { removing = e })
            }
        }
    }
    removing?.let { e ->
        ConfirmDialog(
            title = stringResource(if (e.pending) R.string.logins_mine_refuse else R.string.logins_remove_title),
            body = tr(if (e.pending) R.string.logins_mine_refuseBody else R.string.logins_mine_removeBody, "email" to e.email),
            confirm = stringResource(if (e.pending) R.string.logins_mine_refuse else R.string.logins_remove),
            onDismiss = { removing = null },
            onConfirm = {
                removing = null
                scope.launch {
                    val r = graph.accountApi.removeEmail(e.id)
                    if (r is ApiResult.Ok) { failure = null; note = R.string.logins_removed; mine.reload() } else failure = r
                }
            },
        )
    }
    editing?.let { e ->
        var current by remember(e.id) { mutableStateOf("") }
        var next by remember(e.id) { mutableStateOf("") }
        var busy by remember(e.id) { mutableStateOf(false) }
        var err by remember(e.id) { mutableStateOf<ApiResult<*>?>(null) }
        AlertDialog(
            onDismissRequest = { editing = null },
            title = { Text(stringResource(R.string.logins_mine_passwordTitle)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text(e.email, style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
                    PasswordField(current, { current = it }, stringResource(R.string.account_password_current))
                    PasswordField(next, { next = it }, stringResource(R.string.account_password_new), hint = tr(R.string.account_password_rule, "min" to AccountApi.MIN_PASSWORD))
                    ErrorText.text(err, LOGIN_ERRORS)?.let { Banner(it, Tone.Danger) }
                }
            },
            confirmButton = {
                PrimaryButton(stringResource(R.string.account_password_submit), loading = busy, enabled = current.isNotEmpty() && next.length >= AccountApi.MIN_PASSWORD && !busy, onClick = {
                    busy = true
                    scope.launch {
                        val r = graph.accountApi.changeEmailPassword(e.id, current, next)
                        busy = false
                        if (r is ApiResult.Ok) { editing = null; note = R.string.account_password_changedAlone } else err = r
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { editing = null }) },
            containerColor = c.surface,
        )
    }
}

/** Google: unlink here; linking goes through Google's pages, on the site. */
@Composable
private fun GoogleCard(graph: AppGraph, account: Account) {
    val c = KTheme.colors
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.google_title))
        Text(stringResource(if (account.googleLinked) R.string.google_linked else R.string.google_notLinked), style = MaterialTheme.typography.bodyMedium, color = c.fg)
        ErrorText.text(failure)?.let { Banner(it, Tone.Danger, Modifier.padding(top = 8.dp)) }
        Row(Modifier.padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (account.googleLinked) {
                if (!account.hasPassword) Text(stringResource(R.string.google_noPassword), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                else SecondaryButton(stringResource(R.string.google_unlink), enabled = !busy, onClick = {
                    busy = true
                    scope.launch {
                        val r = graph.accountApi.unlinkGoogle()
                        if (r is ApiResult.Ok) { failure = null; graph.session.refresh() } else failure = r
                        busy = false
                    }
                })
            } else {
                SecondaryButton(stringResource(R.string.google_link), icon = R.drawable.ic_link, onClick = {
                    runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, "${graph.serverUrl}/account#securite".toUri())) }
                })
            }
        }
    }
}

// ---------------------------------------------------------------- devices

@Composable
private fun DevicesSection(graph: AppGraph) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val devices = rememberLoaded(Unit) { graph.accountApi.devices() }
    var confirmAll by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var note by remember { mutableStateOf<String?>(null) }
    val revokedText = stringResource(R.string.account_devices_revoked)
    Text(stringResource(R.string.account_devices_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
    ErrorText.text(failure)?.let { Banner(it, Tone.Danger) }
    note?.let { Banner(it, Tone.Success) }
    LoadedContent(devices) { list ->
        val unknown = stringResource(R.string.account_devices_unknown)
        GroupCard(list) { d ->
            KRow(
                AccountApi.describeAgent(d.userAgent).ifEmpty { unknown },
                subtitle = listOfNotNull(
                    Dates.parse(d.lastUsedAt)?.let { tr(R.string.account_devices_lastUsed, "when" to Dates.dateTime(it, null)) },
                    d.ip.ifEmpty { null },
                ).joinToString(" · "),
                icon = R.drawable.ic_home,
                trailing = {
                    if (d.current) StatusChip(stringResource(R.string.account_devices_current), Tone.Success)
                    else GhostButton(stringResource(R.string.account_devices_revoke), onClick = {
                        scope.launch {
                            val r = graph.accountApi.revokeDevice(d.id)
                            if (r is ApiResult.Ok) { failure = null; note = revokedText; devices.reload() } else failure = r
                        }
                    })
                },
            )
        }
        val others = list.count { !it.current }
        SecondaryButton(stringResource(R.string.account_devices_revokeOthers), enabled = others > 0, onClick = { confirmAll = true }, modifier = Modifier.fillMaxWidth().padding(top = 12.dp))
        if (confirmAll) {
            val doneTemplate = R.plurals.account_devices_revokedOthers
            val res = androidx.compose.ui.platform.LocalResources.current
            ConfirmDialog(
                title = stringResource(R.string.account_devices_confirmTitle),
                body = trp(R.plurals.account_devices_confirmBody, others, "count" to others),
                confirm = stringResource(R.string.account_devices_revokeOthers),
                onDismiss = { confirmAll = false },
                onConfirm = {
                    confirmAll = false
                    scope.launch {
                        val r = graph.accountApi.revokeOthers()
                        if (r is ApiResult.Ok) {
                            failure = null
                            val n = r.value.revoked
                            note = online.kourassa.app.i18n.Strings.fill(res.getQuantityString(doneTemplate, n), "count" to n)
                            devices.reload()
                        } else failure = r
                    }
                },
            )
        }
    }
}

// ---------------------------------------------------------------- preferences

private val PREF_LABELS = mapOf(
    "announcements" to (R.string.emailPrefs_announcements to R.string.emailPrefs_announcementsHint),
    "grades" to (R.string.emailPrefs_grades to R.string.emailPrefs_gradesHint),
    "absence" to (R.string.emailPrefs_absence to R.string.emailPrefs_absenceHint),
    "activity" to (R.string.emailPrefs_activity to R.string.emailPrefs_activityHint),
    "join_decisions" to (R.string.emailPrefs_joinDecisions to R.string.emailPrefs_joinDecisionsHint),
    "join_requests" to (R.string.emailPrefs_joinRequests to R.string.emailPrefs_joinRequestsHint),
    "weekly_summary" to (R.string.emailPrefs_weeklySummary to R.string.emailPrefs_weeklySummaryHint),
)

@Composable
private fun EmailPrefsSection(graph: AppGraph, account: Account) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val prefs = rememberLoaded(Unit) { graph.accountApi.emailPrefs() }
    var shown by remember { mutableStateOf<List<online.kourassa.app.api.EmailPref>?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var seq by remember { mutableStateOf(0) }
    LaunchedEffect(prefs.value) { prefs.value?.let { shown = it } }
    val readOnly = account.impersonating
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.emailPrefs_title))
        Text(
            stringResource(if (readOnly) R.string.emailPrefs_readOnly else if (account.isStudent) R.string.emailPrefs_hintStudent else R.string.emailPrefs_hint),
            style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(bottom = 8.dp),
        )
        ErrorText.text(failure)?.let { Banner(it, Tone.Danger) }
        LoadedContent(prefs) { _ ->
            for (p in shown.orEmpty()) {
                val l = PREF_LABELS[p.category] ?: continue
                Row(Modifier.fillMaxWidth().padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    Column(Modifier.weight(1f)) {
                        Text(stringResource(l.first), style = MaterialTheme.typography.titleSmall, color = c.fg)
                        Text(stringResource(l.second), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    }
                    Switch(checked = p.email, enabled = !readOnly, onCheckedChange = { on ->
                        shown = shown?.map { if (it.category == p.category) it.copy(email = on) else it }
                        val mine = ++seq
                        scope.launch {
                            val r = graph.accountApi.setEmailPref(p.category, on)
                            if (r is ApiResult.Ok) { failure = null; if (mine == seq) shown = r.value } else { failure = r; prefs.reload() }
                        }
                    })
                }
            }
        }
    }
}

@Composable
private fun CalendarFeedSection(graph: AppGraph, account: Account) {
    val c = KTheme.colors
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val feed = rememberLoaded(Unit) { graph.accountApi.calendarFeed().map { Holder(it) } }
    var url by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var confirm by remember { mutableStateOf<String?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var note by remember { mutableStateOf<String?>(null) }
    val readOnly = account.impersonating
    val created = stringResource(R.string.calendarFeed_created)
    val regenerated = stringResource(R.string.calendarFeed_regenerated)
    val turnedOff = stringResource(R.string.calendarFeed_turnedOff)
    val copied = stringResource(R.string.calendarFeed_copied)
    fun create() {
        busy = true
        scope.launch {
            val r = graph.accountApi.createCalendarFeed()
            if (r is ApiResult.Ok) { url = r.value.url; note = if (r.value.replaced) regenerated else created; failure = null; feed.reload() } else failure = r
            busy = false
        }
    }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.calendarFeed_title))
        Text(stringResource(R.string.calendarFeed_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(bottom = 8.dp))
        if (readOnly) Banner(stringResource(R.string.calendarFeed_readOnly), Tone.Neutral)
        ErrorText.text(failure)?.let { Banner(it, Tone.Danger) }
        note?.let { Banner(it, Tone.Success, Modifier.padding(bottom = 8.dp)) }
        LoadedContent(feed) { h ->
            val state = h.feed
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                StatusChip(stringResource(if (state != null) R.string.calendarFeed_on else R.string.calendarFeed_off), if (state != null) Tone.Success else Tone.Neutral)
                val link = url
                if (link != null) {
                    Text(stringResource(R.string.calendarFeed_urlLabel), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                    Text(link, style = MaterialTheme.typography.bodyMedium, color = c.fg)
                    Text(stringResource(R.string.calendarFeed_once), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    SecondaryButton(stringResource(R.string.calendarFeed_copy), icon = R.drawable.ic_link, onClick = {
                        runCatching { context.getSystemService(ClipboardManager::class.java)?.setPrimaryClip(ClipData.newPlainText("iCal", link)) }
                        note = copied
                    })
                    Text(stringResource(R.string.calendarFeed_howTo), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                } else if (state != null) {
                    Dates.parse(state.createdAt)?.let { Text(tr(R.string.calendarFeed_since, "date" to Dates.day(it, null)), style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
                    Text(stringResource(R.string.calendarFeed_hidden), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                }
                if (!readOnly) {
                    if (state == null) PrimaryButton(stringResource(R.string.calendarFeed_create), loading = busy, enabled = !busy, onClick = { create() })
                    else Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        SecondaryButton(stringResource(R.string.calendarFeed_regenerate), enabled = !busy, onClick = { confirm = "regen" })
                        GhostButton(stringResource(R.string.calendarFeed_turnOff), enabled = !busy, onClick = { confirm = "off" })
                    }
                }
            }
        }
    }
    confirm?.let { which ->
        ConfirmDialog(
            title = stringResource(if (which == "off") R.string.calendarFeed_confirmOffTitle else R.string.calendarFeed_confirmRegenerateTitle),
            body = stringResource(if (which == "off") R.string.calendarFeed_confirmOffBody else R.string.calendarFeed_confirmRegenerateBody),
            confirm = stringResource(if (which == "off") R.string.calendarFeed_turnOff else R.string.calendarFeed_regenerate),
            onDismiss = { confirm = null },
            onConfirm = {
                confirm = null
                if (which == "off") {
                    busy = true
                    scope.launch {
                        val r = graph.accountApi.deleteCalendarFeed()
                        if (r is ApiResult.Ok) { url = null; note = turnedOff; failure = null; feed.reload() } else failure = r
                        busy = false
                    }
                } else create()
            },
        )
    }
}

/** A nullable answer held in a value (the loader takes null for "not loaded yet"). */
private class Holder(val feed: online.kourassa.app.api.CalendarFeedState?)

// ---------------------------------------------------------------- AI

private val AI_KEY_ERRORS = mapOf(
    "conflict" to R.string.ai_keys_error_conflict,
    "invalid_base_url" to R.string.ai_keys_error_invalidBaseUrl,
    "invalid_key" to R.string.ai_keys_error_invalidKey,
    "invalid_label" to R.string.ai_keys_error_invalidLabel,
    "invalid_model" to R.string.ai_keys_error_invalidModel,
    "invalid_price_in_per_mtok" to R.string.ai_keys_error_invalidPrice,
    "invalid_price_out_per_mtok" to R.string.ai_keys_error_invalidPrice,
    "key_required" to R.string.ai_keys_error_keyRequired,
    "ai_unavailable" to R.string.ai_keys_unavailable,
)

private val AI_TEST_ERRORS = mapOf(
    "ai_key_rejected" to R.string.ai_test_error_keyRejected,
    "ai_key_unreadable" to R.string.ai_test_error_keyUnreadable,
    "ai_no_key" to R.string.ai_test_error_noKey,
    "ai_provider_busy" to R.string.ai_test_error_providerBusy,
    "ai_provider_error" to R.string.ai_test_error_providerError,
    "ai_timeout" to R.string.ai_test_error_timeout,
    "ai_bad_output" to R.string.ai_test_error_badOutput,
    "ai_address_refused" to R.string.ai_test_error_addressRefused,
    "ai_unsupported" to R.string.ai_test_error_unsupported,
)

internal fun providerName(p: String): Int = when (p) {
    "openai" -> R.string.ai_provider_openai
    "anthropic" -> R.string.ai_provider_anthropic
    else -> R.string.ai_provider_gemini
}

internal fun defaultModel(p: String): String = when (p) {
    "openai" -> "gpt-4.1-mini"
    "anthropic" -> "claude-sonnet-5-5"
    else -> "gemini-2.5-flash"
}

/** A price typed with a decimal comma or Arabic digits; null for empty, NaN when unreadable. */
internal fun parsePrice(raw: String): Double? {
    val s = raw.trim().map { if (it in '\u0660'..'\u0669') ('0' + (it - '\u0660')) else it }.joinToString("").replace(',', '.')
    if (s.isEmpty()) return null
    return s.toDoubleOrNull() ?: Double.NaN
}

@Composable
private fun AiSection(graph: AppGraph) {
    AiKeysCard(graph, org = null)
    PromptCard(graph)
    AiUsageCard(graph)
}

/** The AI keys of the professor ([org] null) or of an institution (the admin console). */
@Composable
internal fun AiKeysCard(graph: AppGraph, org: String?) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val keys = rememberLoaded(org) { graph.accountApi.aiKeys(org) }
    var editing by remember { mutableStateOf<String?>(null) }
    var deleting by remember { mutableStateOf<String?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var tests by remember { mutableStateOf<Map<String, String>>(emptyMap()) }
    val running = stringResource(R.string.ai_test_running)
    val ok = stringResource(R.string.ai_test_ok)
    val failedTemplate = stringResource(R.string.ai_test_failed)
    val generic = stringResource(R.string.ai_test_error_generic)
    val ctx = androidx.compose.ui.platform.LocalResources.current
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(if (org == null) R.string.ai_keys_title else R.string.ai_keys_orgTitle))
        Text(stringResource(if (org == null) R.string.ai_keys_hint else R.string.ai_keys_orgHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(bottom = 8.dp))
        ErrorText.text(failure, AI_KEY_ERRORS)?.let { Banner(it, Tone.Danger) }
        if ((keys.failure as? ApiResult.HttpError)?.code == "ai_unavailable") {
            Banner(stringResource(R.string.ai_keys_unavailable), Tone.Neutral)
            return@KCard
        }
        LoadedContent(keys) { list ->
            for (p in AccountApi.PROVIDERS) {
                val k = list.firstOrNull { it.provider == p }
                Column(Modifier.fillMaxWidth().padding(vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text(stringResource(providerName(p)), style = MaterialTheme.typography.titleSmall, color = c.fg)
                    if (k == null) {
                        Text(stringResource(R.string.ai_keys_none), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        SecondaryButton(stringResource(R.string.ai_keys_add), onClick = { editing = p })
                    } else {
                        Text(listOf(k.label, k.model, "•••• ${k.last4}").filter { it.isNotBlank() }.joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        Dates.parse(k.updatedAt)?.let { Text(tr(R.string.ai_keys_updated, "when" to Dates.day(it, null)), style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
                        tests[p]?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = c.fg) }
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            SecondaryButton(stringResource(R.string.ai_keys_edit), onClick = { editing = p })
                            TonalButton(stringResource(R.string.ai_test_button), enabled = tests[p] != running, onClick = {
                                tests = tests + (p to running)
                                scope.launch {
                                    val started = graph.accountApi.testAiKey(p, org)
                                    if (started !is ApiResult.Ok) {
                                        tests = tests - p
                                        failure = started
                                        return@launch
                                    }
                                    var state = graph.accountApi.aiRequest(started.value.id, admin = org != null).valueOrNull()
                                    var tries = 0
                                    while (state != null && !state.settled && tries < 40) {
                                        delay(1500)
                                        state = graph.accountApi.aiRequest(started.value.id, admin = org != null).valueOrNull()
                                        tries++
                                    }
                                    val reason = state?.errorCode?.let { code -> AI_TEST_ERRORS[code]?.let { ctx.getString(it) } } ?: generic
                                    tests = tests + (p to if (state?.status == "done") ok else online.kourassa.app.i18n.Strings.fill(failedTemplate, "reason" to reason))
                                }
                            })
                            GhostButton(stringResource(R.string.ai_keys_delete), onClick = { deleting = p })
                        }
                    }
                }
            }
            editing?.let { p ->
                AiKeyDialog(graph, org, p, list.firstOrNull { it.provider == p }, onDone = { saved -> editing = null; if (saved) keys.reload() })
            }
        }
    }
    deleting?.let { p ->
        val providerLabel = stringResource(providerName(p))
        ConfirmDialog(
            title = tr(R.string.ai_keys_confirmTitle, "provider" to providerLabel),
            body = stringResource(R.string.ai_keys_confirmBody),
            confirm = stringResource(R.string.ai_keys_delete),
            onDismiss = { deleting = null },
            onConfirm = {
                deleting = null
                scope.launch {
                    val r = graph.accountApi.deleteAiKey(p, org)
                    if (r is ApiResult.Ok) { failure = null; keys.reload() } else failure = r
                }
            },
        )
    }
}

@Composable
private fun AiKeyDialog(graph: AppGraph, org: String?, provider: String, existing: AiKey?, onDone: (Boolean) -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var key by remember { mutableStateOf("") }
    var label by remember { mutableStateOf(existing?.label ?: "") }
    var model by remember { mutableStateOf(existing?.model ?: defaultModel(provider)) }
    var baseUrl by remember { mutableStateOf(existing?.baseUrl ?: "") }
    var priceIn by remember { mutableStateOf(existing?.priceIn?.toString() ?: "") }
    var priceOut by remember { mutableStateOf(existing?.priceOut?.toString() ?: "") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val badPrice = parsePrice(priceIn)?.isNaN() == true || parsePrice(priceOut)?.isNaN() == true
    val providerLabel = stringResource(providerName(provider))
    AlertDialog(
        onDismissRequest = { onDone(false) },
        title = { Text(tr(if (existing == null) R.string.ai_keys_dialogAdd else R.string.ai_keys_dialogEdit, "provider" to providerLabel)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                PasswordField(key, { key = it.trim() }, stringResource(R.string.ai_keys_key),
                    hint = existing?.let { tr(R.string.ai_keys_keyKeep, "last4" to it.last4) } ?: stringResource(R.string.ai_keys_keyHint))
                KTextField(label, { label = it.take(60) }, stringResource(R.string.ai_keys_label), Modifier.fillMaxWidth())
                KTextField(model, { model = it.trim() }, stringResource(R.string.ai_keys_model), Modifier.fillMaxWidth(), hint = stringResource(R.string.ai_keys_modelHint))
                if (provider == "openai") KTextField(baseUrl, { baseUrl = it.trim() }, stringResource(R.string.ai_keys_baseUrl), Modifier.fillMaxWidth(),
                    hint = stringResource(R.string.ai_keys_baseUrlHint), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri))
                Text(stringResource(R.string.ai_keys_prices), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                Text(stringResource(R.string.ai_keys_pricesHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                KTextField(priceIn, { priceIn = it }, stringResource(R.string.ai_keys_priceIn), Modifier.fillMaxWidth(), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal))
                KTextField(priceOut, { priceOut = it }, stringResource(R.string.ai_keys_priceOut), Modifier.fillMaxWidth(), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                    error = if (badPrice) stringResource(R.string.ai_keys_error_invalidPrice) else null)
                ErrorText.text(failure, AI_KEY_ERRORS)?.let { Banner(it, Tone.Danger) }
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(R.string.ai_keys_save), loading = busy, enabled = !busy && model.isNotBlank() && !badPrice && (existing != null || key.isNotEmpty()), onClick = {
                busy = true
                scope.launch {
                    val input = AiKeyInput(
                        key = key.ifEmpty { null },
                        label = label.trim(),
                        model = model,
                        baseUrl = if (provider == "openai") baseUrl.ifEmpty { null } else null,
                        priceIn = parsePrice(priceIn),
                        priceOut = parsePrice(priceOut),
                    )
                    val r = graph.accountApi.putAiKey(provider, input, org)
                    busy = false
                    if (r is ApiResult.Ok) onDone(true) else failure = r
                }
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { onDone(false) }) },
        containerColor = c.surface,
    )
}

private val PROMPT_ERRORS = mapOf("prompt_too_long" to R.string.aiPrompt_error_tooLong, "invalid_prompt" to R.string.aiPrompt_error_invalid)

/** A prompt layer (the professor's, a class's or a section's): a text sent with every AI request. */
@Composable
internal fun PromptCard(graph: AppGraph, path: String = "app/ai/prompt", title: Int = R.string.aiPrompt_professor_title, label: Int = R.string.aiPrompt_professor_label, hint: Int = R.string.aiPrompt_professor_hint, readOnly: Boolean = false) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val prompt = rememberLoaded(path) { graph.accountApi.aiPrompt(path) }
    var text by remember(path) { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var saved by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    LaunchedEffect(prompt.value) { if (text == null) text = prompt.value }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(title))
        Text(stringResource(hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        Text(stringResource(R.string.aiPrompt_noStudentData), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(bottom = 8.dp))
        LoadedContent(prompt) { _ ->
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                KTextField(text ?: "", { text = it.take(4000); saved = false }, stringResource(label), Modifier.fillMaxWidth(), singleLine = false, minLines = 4, enabled = !readOnly)
                ErrorText.text(failure, PROMPT_ERRORS)?.let { Banner(it, Tone.Danger) }
                if (saved) Banner(stringResource(R.string.aiPrompt_saved), Tone.Success)
                if (!readOnly) PrimaryButton(stringResource(R.string.aiPrompt_save), loading = busy, enabled = !busy && text != prompt.value, onClick = {
                    busy = true
                    scope.launch {
                        val r = graph.accountApi.saveAiPrompt(text ?: "", path)
                        if (r is ApiResult.Ok) { saved = true; failure = null; text = r.value; prompt.reload() } else failure = r
                        busy = false
                    }
                })
            }
        }
    }
}

@Composable
private fun AiUsageCard(graph: AppGraph) {
    val c = KTheme.colors
    val usage = rememberLoaded(Unit) { graph.accountApi.aiUsage() }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.ai_usage_title))
        Text(stringResource(R.string.ai_usage_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(bottom = 8.dp))
        LoadedContent(usage) { u ->
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text("${stringResource(R.string.ai_usage_month)} : ${u.month}", style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                Text(
                    "${stringResource(R.string.ai_usage_requests)} : " + tr(R.string.ai_usage_ofLimit, "used" to u.requests, "limit" to u.monthlyRequestsLimit),
                    style = MaterialTheme.typography.titleSmall, color = c.fg,
                )
                if (u.monthlyRequestsLimit > 0 && u.requests >= u.monthlyRequestsLimit) Banner(stringResource(R.string.ai_usage_capReached), Tone.Warning)
                if (u.rows.isEmpty()) Text(stringResource(R.string.ai_usage_empty), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                for (row in u.rows) {
                    val source = stringResource(if (row.keySource == "org") R.string.ai_usage_orgKey else R.string.ai_usage_ownKey)
                    KRow(
                        "${stringResource(providerName(row.provider))} · $source",
                        subtitle = listOfNotNull(
                            "${stringResource(R.string.ai_usage_requests)} ${row.requests}",
                            "${stringResource(R.string.ai_usage_tokensIn)} ${row.tokensIn}",
                            "${stringResource(R.string.ai_usage_tokensOut)} ${row.tokensOut}",
                            row.estimateUsd?.let { "${stringResource(R.string.ai_usage_estimate)} ${"%.2f".format(it)} $" },
                        ).joinToString(" · "),
                    )
                }
                Text(tr(R.string.ai_usage_limits, "month" to u.monthlyRequestsLimit, "minute" to u.perMinuteLimit), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
        }
    }
}

// ---------------------------------------------------------------- shared

/** A confirmation dialog with a destructive confirm button. */
@Composable
internal fun ConfirmDialog(title: String, body: String, confirm: String, onDismiss: () -> Unit, onConfirm: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = { Text(body) },
        confirmButton = { DangerButton(confirm, onClick = onConfirm) },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}
