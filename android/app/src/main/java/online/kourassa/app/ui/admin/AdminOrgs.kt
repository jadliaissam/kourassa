package online.kourassa.app.ui.admin

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.AdminApi
import online.kourassa.app.api.AdminOrg
import online.kourassa.app.api.AdminSemester
import online.kourassa.app.api.AdminYear
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.MergePreview
import online.kourassa.app.api.NewOrgInput
import online.kourassa.app.api.OrgSettingsInput
import online.kourassa.app.api.OrgStudent
import online.kourassa.app.api.PeriodInput
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.DangerButton
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.ListRow
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.Segmented
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.prof.BackHeader
import online.kourassa.app.ui.prof.SwitchRow
import online.kourassa.app.ui.student.DateTimeField
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

internal val ORG_ERRORS = mapOf(
    "invalid_name" to R.string.org_error_invalid_name,
    "invalid_slug" to R.string.org_error_invalid_slug,
    "invalid_timezone" to R.string.org_error_invalid_timezone,
    "slug_taken" to R.string.org_error_slug_taken,
    "invalid_upload_max_bytes" to R.string.org_error_invalid_upload_max_bytes,
    "invalid_upload_types" to R.string.org_error_invalid_upload_types,
)

@Composable
internal fun AdminTabs(tabs: List<Pair<Int, String>>, tab: Int, onTab: (Int) -> Unit) {
    online.kourassa.app.ui.kit.UnderlineTabs(tabs, tab, onTab)
}

@Composable
internal fun AdminConfirm(title: String, body: String, confirm: String, onDismiss: () -> Unit, onConfirm: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = { Text(body) },
        confirmButton = { DangerButton(confirm, onClick = { onDismiss(); onConfirm() }) },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

/** The institutions (web /admin/orgs): by status, new, and one institution's screen. */
@Composable
fun AdminOrgs(graph: AppGraph, onImpersonated: () -> Unit) {
    val c = KTheme.colors
    var status by rememberSaveable { mutableStateOf("active") }
    var open by rememberSaveable { mutableStateOf<String?>(null) }
    var creating by remember { mutableStateOf(false) }
    val list = rememberLoaded(status) { graph.adminApi.orgs(status) }
    open?.let { id ->
        BackHandler { open = null; list.reload() }
        OrgScreen(graph, id, onBack = { open = null; list.reload() }, onImpersonated = onImpersonated)
        return
    }
    Column(Modifier.fillMaxSize().testTag("admin-orgs"), horizontalAlignment = Alignment.CenterHorizontally) {
        Segmented(
            listOf("active" to stringResource(R.string.orgs_status_active), "archived" to stringResource(R.string.orgs_status_archived), "all" to stringResource(R.string.orgs_status_all)),
            status, { status = it }, ADMIN_COLUMN.padding(horizontal = 16.dp, vertical = 8.dp),
        )
        LoadedContent(list) { page ->
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                item(key = "new") { PrimaryButton(stringResource(R.string.orgs_new), onClick = { creating = true }, modifier = ADMIN_COLUMN) }
                if (page.items.isEmpty()) item(key = "empty") {
                    EmptyState(stringResource(if (status == "archived") R.string.orgs_emptyArchived_title else R.string.orgs_empty_title), body = stringResource(R.string.orgs_empty_description), icon = R.drawable.ic_domain)
                }
                if (page.items.isNotEmpty()) item(key = "list") {
                    online.kourassa.app.ui.kit.GroupCard(page.items, ADMIN_COLUMN) { o ->
                        online.kourassa.app.ui.kit.KRow(
                            o.name,
                            subtitle = "${o.slug} · ${o.timezone} · ${o.localeDefault.uppercase()}",
                            icon = R.drawable.ic_domain,
                            tone = if (o.archived) Tone.Neutral else Tone.Brand,
                            onClick = { open = o.id },
                        ) { StatusChip(stringResource(if (o.archived) R.string.orgs_badge_archived else R.string.orgs_badge_active), if (o.archived) Tone.Neutral else Tone.Success) }
                    }
                }
            }
        }
    }
    if (creating) NewOrgDialog(graph, onDismiss = { creating = false }) { creating = false; open = it.id }
}

@Composable
private fun NewOrgDialog(graph: AppGraph, onDismiss: () -> Unit, onCreated: (AdminOrg) -> Unit) {
    val scope = rememberCoroutineScope()
    var name by remember { mutableStateOf("") }
    var slug by remember { mutableStateOf("") }
    var slugEdited by remember { mutableStateOf(false) }
    var zone by remember { mutableStateOf("Africa/Casablanca") }
    var locale by remember { mutableStateOf("fr") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.org_create_title)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                ErrorText.text(failure, ORG_ERRORS)?.let { Banner(it, Tone.Danger) }
                KTextField(name, { name = it.take(200); if (!slugEdited) slug = AdminApi.slugify(it) }, stringResource(R.string.org_field_name))
                KTextField(slug, { slug = it.take(63); slugEdited = true }, stringResource(R.string.org_field_slug), hint = stringResource(R.string.org_field_slugHint))
                KTextField(zone, { zone = it.take(64) }, stringResource(R.string.org_field_timezone), hint = stringResource(R.string.org_field_timezoneHint))
                Text(stringResource(R.string.org_field_locale), style = MaterialTheme.typography.labelMedium, color = KTheme.colors.fgMuted)
                Segmented(listOf("fr" to "Français", "ar" to "العربية"), locale, { locale = it })
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(R.string.org_create_submit), loading = busy, enabled = name.isNotBlank() && slug.isNotBlank() && !busy, onClick = {
                busy = true
                scope.launch {
                    when (val r = graph.adminApi.createOrg(NewOrgInput(name.trim(), slug.trim(), zone.trim(), locale))) { is ApiResult.Ok -> onCreated(r.value); else -> failure = r }
                    busy = false
                }
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

@Composable
private fun OrgScreen(graph: AppGraph, id: String, onBack: () -> Unit, onImpersonated: () -> Unit) {
    var refresh by remember { mutableIntStateOf(0) }
    val org = rememberLoaded(id, refresh = refresh) { graph.adminApi.org(id) }
    var tab by rememberSaveable(id) { mutableIntStateOf(0) }
    val o = org.value
    Column(Modifier.fillMaxSize()) {
        BackHeader(o?.name ?: stringResource(R.string.orgs_title), o?.slug, onBack)
        AdminTabs(
            listOf(
                0 to stringResource(R.string.org_section_general), 1 to stringResource(R.string.invites_title), 2 to stringResource(R.string.years_title),
                3 to stringResource(R.string.studentLogins_link), 4 to stringResource(R.string.merge_title), 5 to stringResource(R.string.ai_usage_orgTitle),
            ),
            tab,
        ) { tab = it }
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
            LoadedContent(org) { x ->
                when (tab) {
                    0 -> OrgGeneral(graph, x) { refresh++ }
                    1 -> OrgInvitesPane(graph, x)
                    2 -> OrgYearsPane(graph, x)
                    3 -> OrgStudentsPane(graph, x, onImpersonated)
                    4 -> OrgMergePane(graph, x)
                    else -> AdminOrgAiPane(graph, x.id)
                }
            }
        }
    }
}

@Composable
private fun OrgGeneral(graph: AppGraph, o: AdminOrg, onChanged: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var name by remember(o) { mutableStateOf(o.name) }
    var slug by remember(o) { mutableStateOf(o.slug) }
    var zone by remember(o) { mutableStateOf(o.timezone) }
    var locale by remember(o) { mutableStateOf(o.localeDefault) }
    var gradeEmail by remember(o) { mutableStateOf(o.gradeEmailEnabled) }
    var uploadMb by remember(o) { mutableStateOf(o.uploadMaxBytes?.let { (it / (1024 * 1024)).toString() }.orEmpty()) }
    var uploadTypes by remember(o) { mutableStateOf(o.uploadTypes?.joinToString(", ").orEmpty()) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var archiving by remember { mutableStateOf(false) }
    var disablingSurveys by remember { mutableStateOf(false) }
    val saved = stringResource(R.string.org_saved)
    fun run(done: String?, call: suspend () -> ApiResult<*>) = scope.launch {
        when (val r = call()) { is ApiResult.Ok -> { failure = null; notice = done; onChanged() }; else -> failure = r }
    }
    val mb = uploadMb.toLongOrNull()
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Column(ADMIN_COLUMN, verticalArrangement = Arrangement.spacedBy(10.dp)) {
            ErrorText.text(failure, ORG_ERRORS)?.let { Banner(it, Tone.Danger) }
            notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
            if (o.archived) Banner(tr(R.string.org_archivedOn, "date" to (Dates.parse(o.archivedAt)?.let { Dates.day(it, o.timezone) } ?: "")), Tone.Neutral)
            // The redesign: the fields grouped in cards, save full width, archive as a danger button at the end.
            KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    KTextField(name, { name = it.take(200) }, stringResource(R.string.org_field_name))
                    KTextField(slug, { slug = it.take(63) }, stringResource(R.string.org_field_slug), hint = stringResource(R.string.org_field_slugHint))
                    KTextField(zone, { zone = it.take(64) }, stringResource(R.string.org_field_timezone), hint = stringResource(R.string.org_field_timezoneHint))
                    Text(stringResource(R.string.org_field_locale), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                    Segmented(listOf("fr" to "Français", "ar" to "العربية"), locale, { locale = it })
                }
            }
            KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.org_section_uploads))
                    KTextField(uploadMb, { uploadMb = it.filter(Char::isDigit).take(4) }, stringResource(R.string.org_field_uploadMax), hint = stringResource(R.string.org_field_uploadMaxHint), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
                    KTextField(uploadTypes, { uploadTypes = it.take(500) }, stringResource(R.string.org_field_uploadTypes), hint = stringResource(R.string.org_field_uploadTypesHint))
                }
            }
            KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(horizontal = 14.dp, vertical = 4.dp)) {
                SwitchRow(stringResource(R.string.org_field_gradeEmail), gradeEmail, true) { gradeEmail = it }
            }
            PrimaryButton(stringResource(R.string.org_save), modifier = Modifier.fillMaxWidth(), enabled = name.isNotBlank() && slug.isNotBlank() && (uploadMb.isEmpty() || mb in 1L..1024L), onClick = {
                val types = uploadTypes.split(',', ' ', ';').map { it.trim().trimStart('.').lowercase() }.filter { it.isNotEmpty() }.ifEmpty { null }
                run(saved) { graph.adminApi.updateOrg(o.id, OrgSettingsInput(name.trim(), slug.trim(), zone.trim(), locale, mb?.let { it * 1024 * 1024 }, types, gradeEmail)) }
            })
            KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
                val on = stringResource(R.string.org_publicSurveys_enabled)
                SwitchRow(stringResource(R.string.org_publicSurveys_label), o.publicSurveysEnabled, !o.archived) { v ->
                    if (v) run(on) { graph.adminApi.setPublicSurveys(o.id, true) } else disablingSurveys = true
                }
                Text(stringResource(R.string.org_publicSurveys_body), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
            if (o.archived) SecondaryButton(stringResource(R.string.org_unarchive), onClick = { run(null) { graph.adminApi.setOrgArchived(o.id, false) } }, modifier = Modifier.fillMaxWidth())
            else online.kourassa.app.ui.kit.DangerButton(stringResource(R.string.org_archive), onClick = { archiving = true }, modifier = Modifier.fillMaxWidth())
        }
    }
    if (archiving) AdminConfirm(stringResource(R.string.org_archive_title), stringResource(R.string.org_archive_body), stringResource(R.string.org_archive), { archiving = false }) {
        run(null) { graph.adminApi.setOrgArchived(o.id, true) }
    }
    if (disablingSurveys) {
        val off = stringResource(R.string.org_publicSurveys_disabled)
        AdminConfirm(stringResource(R.string.org_publicSurveys_confirm_title), stringResource(R.string.org_publicSurveys_confirm_body), stringResource(R.string.org_publicSurveys_confirm_submit), { disablingSurveys = false }) {
            run(off) { graph.adminApi.setPublicSurveys(o.id, false) }
        }
    }
}

private fun inviteStatusLabel(s: String) = when (s) {
    "accepted" -> R.string.invite_status_accepted
    "expired" -> R.string.invite_status_expired
    "revoked" -> R.string.invite_status_revoked
    else -> R.string.invite_status_pending
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun OrgInvitesPane(graph: AppGraph, o: AdminOrg) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var all by rememberSaveable { mutableStateOf(false) }
    var refresh by remember { mutableIntStateOf(0) }
    val list = rememberLoaded(o.id, all, refresh = refresh) { graph.adminApi.invites(o.id, all) }
    var email by remember { mutableStateOf("") }
    var locale by remember { mutableStateOf(o.localeDefault) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var revoking by remember { mutableStateOf<online.kourassa.app.api.OrgInvite?>(null) }
    val sent = stringResource(R.string.invite_sent)
    val resent = stringResource(R.string.invite_resent)
    val revoked = stringResource(R.string.invite_revoked)
    fun run(done: String, call: suspend () -> ApiResult<*>) = scope.launch {
        when (val r = call()) { is ApiResult.Ok -> { failure = null; notice = done; refresh++ }; else -> failure = r }
    }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        item(key = "form") {
            KCard(ADMIN_COLUMN, contentPadding = PaddingValues(14.dp)) {
                online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.invite_create_title), Modifier.padding(bottom = 6.dp))
                ErrorText.text(failure, AdminApi.INVITE_ERRORS)?.let { Banner(it, Tone.Danger) }
                notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
                KTextField(email, { email = it.take(254) }, stringResource(R.string.invite_field_email), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email), enabled = !o.archived)
                Text(stringResource(R.string.invite_field_locale), Modifier.padding(top = 6.dp), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                Segmented(listOf("fr" to "Français", "ar" to "العربية"), locale, { locale = it })
                PrimaryButton(stringResource(R.string.invite_send), enabled = email.contains('@') && !o.archived, modifier = Modifier.padding(top = 10.dp).fillMaxWidth(), onClick = {
                    val e = email.trim()
                    run(sent) { graph.adminApi.invite(o.id, e, locale).also { if (it is ApiResult.Ok) email = "" } }
                })
            }
        }
        item(key = "filter") {
            Row(ADMIN_COLUMN, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                online.kourassa.app.ui.kit.FilterPill(stringResource(R.string.invites_filter_open), !all, onClick = { all = false })
                online.kourassa.app.ui.kit.FilterPill(stringResource(R.string.invites_filter_all), all, onClick = { all = true })
            }
        }
        val invites = list.value.orEmpty()
        if (list.value != null && invites.isEmpty()) item(key = "empty") { EmptyState(stringResource(if (all) R.string.invites_empty_all else R.string.invites_empty_open), icon = R.drawable.ic_inbox) }
        items(invites, key = { it.id }) { i ->
            KCard(ADMIN_COLUMN, contentPadding = PaddingValues(14.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    online.kourassa.app.ui.kit.IconTile(R.drawable.ic_inbox, if (i.status == "accepted") Tone.Success else if (i.status == "pending") Tone.Brand else Tone.Neutral)
                    Text(i.email, Modifier.weight(1f), style = MaterialTheme.typography.titleSmall, color = c.fg)
                    StatusChip(stringResource(inviteStatusLabel(i.status)), if (i.status == "accepted") Tone.Success else if (i.status == "pending") Tone.Brand else Tone.Neutral)
                }
                Dates.parse(i.expiresAt)?.let { Text("${stringResource(R.string.invites_col_expires)} ${Dates.day(it, o.timezone)}", style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
                if (i.status == "pending" || i.status == "expired") FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    GhostButton(stringResource(R.string.invite_resend), onClick = { run(resent) { graph.adminApi.inviteAction(o.id, i.id, "resend") } })
                    if (i.status == "pending") GhostButton(stringResource(R.string.invite_revoke), onClick = { revoking = i })
                }
            }
        }
    }
    revoking?.let { i ->
        AdminConfirm(stringResource(R.string.invite_revoke_title), tr(R.string.invite_revoke_body, "email" to i.email), stringResource(R.string.invite_revoke), { revoking = null }) {
            run(revoked) { graph.adminApi.inviteAction(o.id, i.id, "revoke") }
        }
    }
}

@Composable
private fun PeriodDialog(title: String, initial: PeriodInput?, labelHint: String, onDismiss: () -> Unit, onSave: (PeriodInput) -> Unit) {
    var label by remember { mutableStateOf(initial?.label.orEmpty()) }
    var starts by remember { mutableStateOf(initial?.startsOn.orEmpty()) }
    var ends by remember { mutableStateOf(initial?.endsOn.orEmpty()) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                KTextField(label, { label = it.take(100) }, stringResource(R.string.period_label), hint = labelHint)
                Text(stringResource(R.string.period_starts), style = MaterialTheme.typography.labelMedium, color = KTheme.colors.fgMuted)
                DateTimeField("date", starts, true) { starts = it }
                Text(stringResource(R.string.period_ends), style = MaterialTheme.typography.labelMedium, color = KTheme.colors.fgMuted)
                DateTimeField("date", ends, true) { ends = it }
            }
        },
        confirmButton = { PrimaryButton(stringResource(R.string.common_save), enabled = label.isNotBlank() && starts.isNotEmpty() && ends.isNotEmpty(), onClick = { onSave(PeriodInput(label.trim(), starts, ends)) }) },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun OrgYearsPane(graph: AppGraph, o: AdminOrg) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var refresh by remember { mutableIntStateOf(0) }
    val list = rememberLoaded(o.id, refresh = refresh) { graph.adminApi.years(o.id) }
    var editingYear by remember { mutableStateOf<Pair<AdminYear?, Boolean>?>(null) }
    var editingSemester by remember { mutableStateOf<Pair<AdminYear, AdminSemester?>?>(null) }
    var deleting by remember { mutableStateOf<Pair<AdminYear, AdminSemester?>?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    fun run(call: suspend () -> ApiResult<*>) = scope.launch { when (val r = call()) { is ApiResult.Ok -> { failure = null; refresh++ }; else -> failure = r } }
    LoadedContent(list) { years ->
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            failure?.let { f -> item(key = "err") { Banner(ErrorText.text(f, AdminApi.PERIOD_ERRORS) ?: "", Tone.Danger, ADMIN_COLUMN) } }
            item(key = "new") { PrimaryButton(stringResource(R.string.years_new), onClick = { editingYear = null to true }, modifier = ADMIN_COLUMN, enabled = !o.archived) }
            if (years.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.years_empty_title), body = stringResource(R.string.years_empty_description), icon = R.drawable.ic_calendar) }
            items(years, key = { it.id }) { y ->
                KCard(ADMIN_COLUMN, contentPadding = PaddingValues(vertical = 12.dp)) {
                    Row(Modifier.padding(horizontal = 14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        online.kourassa.app.ui.kit.IconTile(R.drawable.ic_calendar, Tone.Brand)
                        Column {
                            Text(y.label, style = MaterialTheme.typography.titleSmall, color = c.fg)
                            Text("${y.startsOn} → ${y.endsOn}", style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        }
                    }
                    for (s in y.semesters) ListRow(s.label, subtitle = "${s.startsOn} → ${s.endsOn}", onClick = if (o.archived) null else ({ editingSemester = y to s }))
                    if (!o.archived) FlowRow(Modifier.padding(horizontal = 12.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        GhostButton(stringResource(R.string.semester_create_title), onClick = { editingSemester = y to null })
                        GhostButton(stringResource(R.string.projects_edit), onClick = { editingYear = y to true })
                        GhostButton(stringResource(R.string.common_delete), onClick = { deleting = y to null })
                    }
                }
            }
        }
    }
    editingYear?.let { (y, _) ->
        PeriodDialog(stringResource(if (y == null) R.string.year_create_title else R.string.projects_edit), y?.let { PeriodInput(it.label, it.startsOn, it.endsOn) }, stringResource(R.string.year_labelHint), onDismiss = { editingYear = null }) { p ->
            editingYear = null; run { graph.adminApi.saveYear(o.id, y?.id, p) }
        }
    }
    editingSemester?.let { (y, s) ->
        PeriodDialog(stringResource(if (s == null) R.string.semester_create_title else R.string.projects_edit), s?.let { PeriodInput(it.label, it.startsOn, it.endsOn) }, stringResource(R.string.semester_labelHint), onDismiss = { editingSemester = null }) { p ->
            editingSemester = null; run { graph.adminApi.saveSemester(o.id, y.id, s?.id, p) }
        }
    }
    deleting?.let { (y, s) ->
        AdminConfirm(
            stringResource(if (s == null) R.string.year_delete_title else R.string.semester_delete_title),
            stringResource(if (s == null) R.string.year_delete_body else R.string.semester_delete_body),
            stringResource(R.string.common_delete), { deleting = null },
        ) { run { if (s == null) graph.adminApi.deleteYear(o.id, y.id) else graph.adminApi.deleteSemester(o.id, y.id, s.id) } }
    }
}

/** Search the institution's students (2 characters at least), 300 ms after typing. */
@Composable
internal fun rememberStudentSearch(graph: AppGraph, orgId: String, q: String): List<OrgStudent>? {
    var hits by remember(orgId) { mutableStateOf<List<OrgStudent>?>(null) }
    LaunchedEffect(orgId, q) {
        if (q.trim().length < 2) { hits = null; return@LaunchedEffect }
        delay(300)
        hits = (graph.adminApi.students(orgId, q.trim()) as? ApiResult.Ok)?.value.orEmpty()
    }
    return hits
}

@Composable
private fun OrgStudentsPane(graph: AppGraph, o: AdminOrg, onImpersonated: () -> Unit) {
    var q by rememberSaveable { mutableStateOf("") }
    var open by rememberSaveable { mutableStateOf<Pair<String, String>?>(null) }
    open?.let { (id, name) ->
        BackHandler { open = null }
        AccountLoginsScreen(graph, id, name, o.id, onBack = { open = null }, onImpersonated = onImpersonated)
        return
    }
    val hits = rememberStudentSearch(graph, o.id, q)
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        item(key = "q") {
            Column(ADMIN_COLUMN) {
                Text(stringResource(R.string.studentLogins_description), style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fgMuted)
                KTextField(q, { q = it.take(100) }, stringResource(R.string.merge_search_label), hint = stringResource(R.string.merge_search_hint))
            }
        }
        if (hits != null && hits.isEmpty()) item(key = "none") { EmptyState(stringResource(R.string.merge_search_empty), icon = R.drawable.ic_person) }
        items(hits.orEmpty(), key = { it.id }) { s ->
            KCard(ADMIN_COLUMN, contentPadding = PaddingValues(vertical = 4.dp)) {
                ListRow(s.displayName, subtitle = listOfNotNull(s.email, s.institutionalId).joinToString(" · "), onClick = { open = s.id to s.displayName })
            }
        }
    }
}

@Composable
private fun OrgMergePane(graph: AppGraph, o: AdminOrg) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var keep by remember { mutableStateOf<OrgStudent?>(null) }
    var absorb by remember { mutableStateOf<OrgStudent?>(null) }
    var preview by remember { mutableStateOf<MergePreview?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var confirming by remember { mutableStateOf(false) }
    var done by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(keep?.id, absorb?.id) {
        preview = null
        val k = keep
        val a = absorb
        if (k != null && a != null) when (val r = graph.adminApi.mergePreview(o.id, k.id, a.id)) { is ApiResult.Ok -> { preview = r.value; failure = null }; else -> failure = r }
    }
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Column(ADMIN_COLUMN, verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(stringResource(R.string.merge_description), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            ErrorText.text(failure, AdminApi.MERGE_ERRORS)?.let { Banner(it, Tone.Danger) }
            done?.let { Banner(it, Tone.Success, onDismiss = { done = null }) }
            MergeSide(graph, o.id, stringResource(R.string.merge_keep_title), stringResource(R.string.merge_keep_hint), keep, absorb?.id) { keep = it }
            MergeSide(graph, o.id, stringResource(R.string.merge_absorb_title), stringResource(R.string.merge_absorb_hint), absorb, keep?.id) { absorb = it }
            if (keep != null && absorb != null) GhostButton(stringResource(R.string.merge_swap), onClick = { val k = keep; keep = absorb; absorb = k })
            preview?.let { p ->
                KCard(Modifier.fillMaxWidth()) {
                    SectionTitle(stringResource(R.string.merge_preview_title))
                    if (p.conflicts.isNotEmpty()) {
                        Banner(stringResource(R.string.merge_conflicts_title), Tone.Danger)
                        Text(stringResource(R.string.merge_conflicts_body), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        for (cf in p.conflicts) Text("${cf.title} · ${tr(R.string.merge_conflicts_statuses, "keep" to cf.keepStatus, "absorb" to cf.absorbStatus)}", style = MaterialTheme.typography.bodySmall, color = c.fg)
                    } else {
                        Text(stringResource(R.string.merge_moves_title), style = MaterialTheme.typography.labelLarge, color = c.fgMuted)
                        val moved = p.counts.filterValues { it > 0 }
                        if (moved.isEmpty()) Text(stringResource(R.string.merge_moves_empty), color = c.fgMuted)
                        for ((k, n) in moved) Text("${mergeCountLabel(k)?.let { stringResource(it) } ?: k} : $n", style = MaterialTheme.typography.bodyMedium, color = c.fg)
                        Text(stringResource(R.string.merge_goes_body), Modifier.padding(top = 6.dp), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        DangerButton(stringResource(R.string.merge_start), onClick = { confirming = true }, modifier = Modifier.padding(top = 8.dp))
                    }
                }
            }
        }
    }
    if (confirming) {
        val doneText = stringResource(R.string.merge_done_toast)
        val k = keep
        val a = absorb
        if (k != null && a != null) ReauthDialog(
            graph, stringResource(R.string.merge_confirm_title),
            "${tr(R.string.merge_confirm_body, "absorb" to a.displayName, "keep" to k.displayName)}\n\n${stringResource(R.string.merge_confirm_irreversible)}",
            stringResource(R.string.merge_confirm_submit), onDismiss = { confirming = false },
        ) {
            when (val r = graph.adminApi.merge(o.id, k.id, a.id)) {
                is ApiResult.Ok -> { done = doneText; keep = null; absorb = null; failure = null; null }
                else -> r
            }
        }
    }
}

@Composable
private fun MergeSide(graph: AppGraph, orgId: String, title: String, hint: String, picked: OrgStudent?, otherId: String?, onPick: (OrgStudent?) -> Unit) {
    val c = KTheme.colors
    var q by remember { mutableStateOf("") }
    val hits = rememberStudentSearch(graph, orgId, q)
    KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(vertical = 12.dp)) {
        Column(Modifier.padding(horizontal = 20.dp)) {
            SectionTitle(title)
            Text(hint, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        }
        if (picked != null) {
            ListRow(picked.displayName, subtitle = listOfNotNull(picked.email, picked.institutionalId).joinToString(" · "), trailing = { GhostButton(stringResource(R.string.merge_change), onClick = { onPick(null) }) })
        } else {
            Column(Modifier.padding(horizontal = 20.dp)) { KTextField(q, { q = it.take(100) }, stringResource(R.string.merge_search_label), hint = stringResource(R.string.merge_search_hint)) }
            if (hits != null && hits.isEmpty()) Text(stringResource(R.string.merge_search_empty), Modifier.padding(20.dp), color = c.fgMuted)
            for (s in hits.orEmpty().take(8)) ListRow(
                s.displayName,
                subtitle = listOfNotNull(s.email, s.institutionalId, if (s.id == otherId) stringResource(R.string.merge_pick_other) else null).joinToString(" · "),
                onClick = if (s.id == otherId) null else ({ onPick(s) }),
            )
        }
    }
}

private fun mergeCountLabel(k: String) = when (k) {
    "memberships" -> R.string.merge_count_memberships
    "attendance" -> R.string.merge_count_attendance
    "participation" -> R.string.merge_count_participation
    "justifications" -> R.string.merge_count_justifications
    "attempts" -> R.string.merge_count_attempts
    "grades" -> R.string.merge_count_grades
    "submissions" -> R.string.merge_count_submissions
    "lab_answers" -> R.string.merge_count_lab_answers
    "chat_messages" -> R.string.merge_count_chat_messages
    "notifications" -> R.string.merge_count_notifications
    "files" -> R.string.merge_count_files
    else -> null
}

@Composable
private fun OrgAiPane(graph: AppGraph, o: AdminOrg) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var refresh by remember { mutableIntStateOf(0) }
    val usage = rememberLoaded(o.id, refresh = refresh) { graph.adminApi.orgAiUsage(o.id, null) }
    var budget by remember { mutableStateOf<String?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    val savedText = stringResource(R.string.ai_usage_budgetSaved)
    LoadedContent(usage) { u ->
        val b = budget ?: u.monthlyTokens.toString()
        val n = b.toLongOrNull()
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            item(key = "budget") {
                KCard(ADMIN_COLUMN) {
                    Text(stringResource(R.string.ai_usage_orgHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    ErrorText.text(failure)?.let { Banner(it, Tone.Danger) }
                    notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
                    KTextField(b, { budget = it.filter(Char::isDigit).take(13) }, stringResource(R.string.ai_usage_budget), hint = stringResource(R.string.ai_usage_budgetHint),
                        error = if (n == null) stringResource(R.string.ai_usage_budgetInvalid) else null, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
                    PrimaryButton(stringResource(R.string.ai_usage_budgetSave), enabled = n != null, modifier = Modifier.padding(top = 8.dp), onClick = {
                        scope.launch { when (val r = graph.adminApi.setAiBudget(o.id, n ?: 0)) { is ApiResult.Ok -> { failure = null; notice = savedText; budget = null; refresh++ }; else -> failure = r } }
                    })
                }
            }
            item(key = "totals") {
                KCard(ADMIN_COLUMN) {
                    SectionTitle("${stringResource(R.string.ai_usage_month)} ${u.month}")
                    Text("${stringResource(R.string.ai_usage_requests)} : ${u.requests} · ${stringResource(R.string.ai_usage_tokensIn)} : ${u.tokensIn} · ${stringResource(R.string.ai_usage_tokensOut)} : ${u.tokensOut}", style = MaterialTheme.typography.bodyMedium, color = c.fg)
                }
            }
            if (u.rows.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.ai_usage_orgEmpty), icon = R.drawable.ic_inbox) }
            items(u.rows.size) { i ->
                val r = u.rows[i]
                KCard(ADMIN_COLUMN, contentPadding = PaddingValues(vertical = 4.dp)) {
                    ListRow(r.professorName, subtitle = "${r.provider} · ${stringResource(R.string.ai_usage_requests)} ${r.requests} · ${stringResource(R.string.ai_usage_tokens)} ${r.tokensIn + r.tokensOut}")
                }
            }
        }
    }
}
