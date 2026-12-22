package online.kourassa.app.ui.admin

import androidx.compose.foundation.clickable
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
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
import androidx.compose.material3.RadioButton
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
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.AccountLogins
import online.kourassa.app.api.AdminApi
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.ImpersonationInput
import online.kourassa.app.api.LoginEmail
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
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
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private val REAUTH_ERRORS = mapOf(
    "wrong_password" to R.string.merge_error_wrongPassword,
    "reauth_required" to R.string.merge_error_reauth,
)

/**
 * A step that needs the admin's password again (merge, read-only view): the
 * server checks it (`/app/auth/reauth`) right before [action]. An account
 * without a password (Google) is not asked. [action] answers null when done.
 */
@Composable
internal fun ReauthDialog(
    graph: AppGraph,
    title: String,
    body: String,
    confirm: String,
    onDismiss: () -> Unit,
    ready: Boolean = true,
    extra: @Composable () -> Unit = {},
    action: suspend () -> ApiResult<*>?,
) {
    val scope = rememberCoroutineScope()
    val needsPassword = graph.session.account?.hasPassword != false
    var password by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                ErrorText.text(failure, REAUTH_ERRORS + AdminApi.MERGE_ERRORS)?.let { Banner(it, Tone.Danger) }
                Text(body, style = MaterialTheme.typography.bodyMedium, color = KTheme.colors.fg)
                extra()
                if (needsPassword) KTextField(
                    password, { password = it.take(200) }, stringResource(R.string.impersonation_password),
                    hint = stringResource(R.string.impersonation_password_hint),
                    visualTransformation = PasswordVisualTransformation(),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                )
            }
        },
        confirmButton = {
            PrimaryButton(confirm, loading = busy, enabled = ready && (!needsPassword || password.isNotEmpty()) && !busy, onClick = {
                busy = true
                scope.launch {
                    val auth = if (needsPassword) graph.adminApi.reauth(password) else ApiResult.Ok(Unit)
                    password = ""
                    if (auth !is ApiResult.Ok) failure = auth
                    else {
                        val r = action()
                        if (r == null) onDismiss() else failure = r
                    }
                    busy = false
                }
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

/** Starts a read-only view of [accountId] in [orgs] (id to name), with a reason, after the password. */
@Composable
internal fun ImpersonateDialog(graph: AppGraph, accountId: String, name: String, orgs: List<Pair<String, String>>, onDismiss: () -> Unit, onStarted: () -> Unit) {
    var org by remember { mutableStateOf(orgs.firstOrNull()?.first.orEmpty()) }
    var reason by remember { mutableStateOf("") }
    ReauthDialog(
        graph, stringResource(R.string.impersonation_start_title), tr(R.string.impersonation_start_body, "name" to name), stringResource(R.string.impersonation_start),
        onDismiss = onDismiss, ready = org.isNotEmpty() && reason.isNotBlank(),
        extra = {
            if (orgs.size > 1) for ((id, n) in orgs) Row(verticalAlignment = Alignment.CenterVertically) {
                RadioButton(selected = org == id, onClick = { org = id })
                Text(n, style = MaterialTheme.typography.bodyMedium, color = KTheme.colors.fg)
            }
            KTextField(reason, { reason = it.take(500) }, stringResource(R.string.impersonation_reason), hint = stringResource(R.string.impersonation_reason_hint), singleLine = false)
        },
    ) {
        when (val r = graph.adminApi.startImpersonation(ImpersonationInput(accountId, org, reason.trim()))) {
            is ApiResult.Ok -> { graph.session.signedIn(r.value); onStarted(); null }
            else -> r
        }
    }
}

private fun loginStatus(e: LoginEmail) = when {
    !e.verified -> R.string.logins_status_proposed
    e.pending || !e.hasPassword -> R.string.logins_status_pending
    else -> R.string.logins_status_ready
}

/** A student's or professor's sign-in addresses: change the primary one, add or remove others, send a password link. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun AccountLoginsScreen(graph: AppGraph, accountId: String, name: String, orgId: String?, onBack: () -> Unit, onImpersonated: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var refresh by remember { mutableIntStateOf(0) }
    val logins = rememberLoaded(accountId, refresh = refresh) { graph.adminApi.logins(accountId) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var add by remember { mutableStateOf("") }
    var changing by remember { mutableStateOf(false) }
    var removing by remember { mutableStateOf<LoginEmail?>(null) }
    var viewing by remember { mutableStateOf(false) }
    val sentText = stringResource(R.string.logins_linkSent)
    val addedText = stringResource(R.string.logins_added)
    val removedText = stringResource(R.string.logins_removed)
    fun run(done: String, call: suspend () -> ApiResult<*>) = scope.launch {
        when (val r = call()) { is ApiResult.Ok -> { failure = null; notice = done; refresh++ }; else -> failure = r }
    }
    Column(Modifier.fillMaxSize()) {
        BackHeader(name, stringResource(R.string.logins_title), onBack)
        LoadedContent(logins) { l: AccountLogins ->
            Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                Column(ADMIN_COLUMN, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    ErrorText.text(failure, AdminApi.LOGIN_ERRORS)?.let { Banner(it, Tone.Danger) }
                    notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
                    if (l.account.googleLinked) Banner(stringResource(R.string.logins_googleNote), Tone.Neutral)
                    // The redesign: the main address with its actions, each extra address in its own card, then the add form.
                    online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.logins_primary))
                    KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
                        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            Text(l.account.email, style = MaterialTheme.typography.titleSmall, color = c.fg)
                            Text(stringResource(R.string.logins_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                            SecondaryButton(stringResource(R.string.logins_change), onClick = { changing = true }, modifier = Modifier.fillMaxWidth())
                            SecondaryButton(stringResource(R.string.logins_sendReset), onClick = { run(sentText) { graph.adminApi.sendReset(accountId, null) } }, modifier = Modifier.fillMaxWidth())
                        }
                    }
                    online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.logins_emails), Modifier.padding(top = 4.dp))
                    if (l.emails.isEmpty()) Text(stringResource(R.string.logins_none), color = c.fgMuted)
                    for (e in l.emails) {
                        KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
                            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                    Text(e.email, style = MaterialTheme.typography.titleSmall, color = c.fg, modifier = Modifier.weight(1f))
                                    StatusChip(stringResource(loginStatus(e)), if (loginStatus(e) == R.string.logins_status_ready) Tone.Success else Tone.Warning)
                                }
                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    SecondaryButton(stringResource(R.string.logins_resendLink), onClick = { run(sentText) { graph.adminApi.sendReset(accountId, e.id) } }, modifier = Modifier.weight(1f))
                                    online.kourassa.app.ui.kit.DangerButton(stringResource(R.string.logins_remove), onClick = { removing = e }, modifier = Modifier.weight(1f))
                                }
                            }
                        }
                    }
                    if (l.emails.size < 5) KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
                        KTextField(add, { add = it.take(254) }, stringResource(R.string.logins_add_label), hint = stringResource(R.string.logins_add_hint), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email))
                        PrimaryButton(stringResource(R.string.logins_add_submit), enabled = add.contains('@'), modifier = Modifier.padding(top = 10.dp).fillMaxWidth(), onClick = {
                            val e = add.trim()
                            run(addedText) { graph.adminApi.addLoginEmail(accountId, e).also { if (it is ApiResult.Ok) add = "" } }
                        })
                    } else Text(tr(R.string.logins_full, "n" to 5), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    if (orgId != null && l.account.status == "active" && graph.session.account?.impersonating != true) {
                        PrimaryButton(stringResource(R.string.impersonation_start), onClick = { viewing = true }, modifier = Modifier.fillMaxWidth())
                    }
                }
            }
            if (changing) {
                var email by remember { mutableStateOf("") }
                var reset by remember { mutableStateOf(true) }
                val changed = stringResource(if (reset) R.string.logins_changedReset else R.string.logins_changed)
                AlertDialog(
                    onDismissRequest = { changing = false },
                    title = { Text(stringResource(R.string.logins_change_title)) },
                    text = {
                        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Text(tr(R.string.logins_change_body, "email" to l.account.email), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                            KTextField(email, { email = it.take(254) }, stringResource(R.string.logins_change_label), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email))
                            SwitchRow(stringResource(R.string.logins_change_sendReset), reset, true) { reset = it }
                        }
                    },
                    confirmButton = {
                        PrimaryButton(stringResource(R.string.logins_change_submit), enabled = email.contains('@'), onClick = {
                            changing = false
                            run(changed) { graph.adminApi.changePrimaryEmail(accountId, email.trim(), reset) }
                        })
                    },
                    dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { changing = false }) },
                    containerColor = c.surface,
                )
            }
            if (viewing && orgId != null) ImpersonateDialog(graph, accountId, name, listOf(orgId to ""), onDismiss = { viewing = false }, onStarted = onImpersonated)
        }
    }
    removing?.let { e ->
        AdminConfirm(stringResource(R.string.logins_remove_title), tr(R.string.logins_remove_body, "email" to e.email), stringResource(R.string.logins_remove), { removing = null }) {
            run(removedText) { graph.adminApi.removeLoginEmail(accountId, e.id) }
        }
    }
}

private fun professorStatusLabel(s: String) = when (s) {
    "disabled" -> R.string.professors_status_disabled
    "pending_deletion" -> R.string.professors_status_pending_deletion
    else -> R.string.professors_status_active
}

/** Every professor account (web /admin/professors): search, status, and one professor's screen. */
@Composable
fun AdminProfessors(graph: AppGraph, onImpersonated: () -> Unit) {
    val c = KTheme.colors
    var q by rememberSaveable { mutableStateOf("") }
    var status by rememberSaveable { mutableStateOf("all") }
    var query by remember { mutableStateOf("") }
    var open by rememberSaveable { mutableStateOf<String?>(null) }
    LaunchedEffect(q) { delay(300); query = q.trim() }
    val list = rememberLoaded(query, status) { graph.adminApi.professors(query, status) }
    open?.let { id ->
        BackHandler { open = null; list.reload() }
        ProfessorScreen(graph, id, onBack = { open = null; list.reload() }, onImpersonated = onImpersonated)
        return
    }
    Column(Modifier.fillMaxSize().testTag("admin-professors"), horizontalAlignment = Alignment.CenterHorizontally) {
        Column(ADMIN_COLUMN.padding(horizontal = 16.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            KTextField(q, { q = it.take(100) }, stringResource(R.string.professors_search))
            Segmented(
                listOf("all" to stringResource(R.string.professors_filter_all), "active" to stringResource(R.string.professors_filter_active), "disabled" to stringResource(R.string.professors_filter_disabled)),
                status, { status = it },
            )
        }
        LoadedContent(list) { page ->
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                if (page.items.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.professors_empty), icon = R.drawable.ic_groups) }
                if (page.items.isNotEmpty()) item(key = "list") {
                    online.kourassa.app.ui.kit.GroupCard(page.items, ADMIN_COLUMN) { p ->
                        Row(
                            Modifier.fillMaxWidth().clickable(onClickLabel = p.displayName) { open = p.id }.padding(horizontal = 14.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            online.kourassa.app.ui.kit.Avatar(p.displayName.ifBlank { p.email }, size = 36.dp)
                            Column(Modifier.weight(1f)) {
                                Text(p.displayName.ifBlank { p.email }, style = MaterialTheme.typography.titleSmall, color = c.fg, maxLines = 1)
                                Text(
                                    "${p.email} · ${stringResource(R.string.professors_col_lastSeen)} ${Dates.parse(p.lastSeenAt)?.let { Dates.day(it, null) } ?: stringResource(R.string.professors_never)}",
                                    style = MaterialTheme.typography.bodySmall, color = c.fgMuted, maxLines = 1,
                                    overflow = androidx.compose.ui.text.style.TextOverflow.Ellipsis,
                                )
                            }
                            StatusChip(stringResource(professorStatusLabel(p.status)), if (p.status == "active") Tone.Success else Tone.Neutral)
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ProfessorScreen(graph: AppGraph, id: String, onBack: () -> Unit, onImpersonated: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var refresh by remember { mutableIntStateOf(0) }
    val detail = rememberLoaded(id, refresh = refresh) { graph.adminApi.professor(id) }
    val grants = rememberLoaded(id, refresh = refresh) { graph.adminApi.professorGrants(id) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var deactivating by remember { mutableStateOf(false) }
    var viewing by remember { mutableStateOf(false) }
    var logins by rememberSaveable { mutableStateOf(false) }
    var mcp by rememberSaveable { mutableStateOf(false) }
    val d = detail.value
    if (mcp) {
        BackHandler { mcp = false }
        AdminProfessorMcpLimits(graph, id, onBack = { mcp = false; refresh++ })
        return
    }
    if (logins && d != null) {
        BackHandler { logins = false }
        AccountLoginsScreen(graph, id, d.professor.displayName, null, onBack = { logins = false }, onImpersonated = onImpersonated)
        return
    }
    val resetText = stringResource(R.string.professor_resetSent)
    val reactivated = stringResource(R.string.professor_reactivated)
    val deactivated = stringResource(R.string.professor_deactivated)
    fun run(done: String?, call: suspend () -> ApiResult<*>) = scope.launch {
        when (val r = call()) { is ApiResult.Ok -> { failure = null; notice = done; refresh++ }; else -> failure = r }
    }
    Column(Modifier.fillMaxSize()) {
        BackHeader(d?.professor?.displayName ?: stringResource(R.string.professors_title), d?.professor?.email, onBack) {
            d?.professor?.let { StatusChip(stringResource(professorStatusLabel(it.status)), if (it.status == "active") Tone.Success else Tone.Neutral) }
        }
        LoadedContent(detail) { x ->
            val p = x.professor
            Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                Column(ADMIN_COLUMN, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    ErrorText.text(failure, REAUTH_ERRORS)?.let { Banner(it, Tone.Danger) }
                    notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
                    online.kourassa.app.ui.kit.GroupCard(
                        listOf(
                            stringResource(R.string.professor_created) to (Dates.parse(p.createdAt)?.let { Dates.day(it, null) } ?: ""),
                            stringResource(R.string.professors_col_lastSeen) to (Dates.parse(p.lastSeenAt)?.let { Dates.dateTime(it, null) } ?: stringResource(R.string.professors_never)),
                        ),
                        dividerStart = 14.dp,
                    ) { (label, v) -> online.kourassa.app.ui.kit.KeyValueRow(label, v) }
                    if (graph.session.account?.impersonating != true) {
                        val activeOrgs = x.orgs.filter { it.status == "active" && !it.orgArchived }
                        if (p.status == "active" && activeOrgs.isNotEmpty()) PrimaryButton(stringResource(R.string.impersonation_start), onClick = { viewing = true }, modifier = Modifier.fillMaxWidth())
                        SecondaryButton(stringResource(R.string.logins_title), onClick = { logins = true }, modifier = Modifier.fillMaxWidth())
                        SecondaryButton(stringResource(R.string.professor_sendReset), onClick = { run(resetText) { graph.adminApi.professorReset(id) } }, modifier = Modifier.fillMaxWidth())
                    }
                    AdminProfessorMcpCard(graph, id, onOpen = { mcp = true })
                    online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.professor_orgs), Modifier.padding(top = 6.dp))
                    if (x.orgs.isEmpty()) Text(stringResource(R.string.professor_noOrgs), color = c.fgMuted)
                    else online.kourassa.app.ui.kit.GroupCard(x.orgs) { m ->
                        online.kourassa.app.ui.kit.KRow(m.orgName, subtitle = "${stringResource(if (m.status == "active") R.string.professor_member else R.string.professor_memberDisabled)} · ${stringResource(R.string.professor_since)} ${Dates.parse(m.since)?.let { Dates.day(it, null) } ?: ""}", icon = R.drawable.ic_domain, tone = if (m.status == "active") Tone.Brand else Tone.Neutral)
                    }
                    if (x.invites.isNotEmpty()) {
                        online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.professor_invites), Modifier.padding(top = 6.dp))
                        online.kourassa.app.ui.kit.GroupCard(x.invites) { i -> online.kourassa.app.ui.kit.KRow(i.orgName, subtitle = Dates.parse(i.expiresAt)?.let { Dates.day(it, null) }, icon = R.drawable.ic_inbox, tone = Tone.Warning) }
                    }
                    online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.mcp_grants_title), Modifier.padding(top = 6.dp))
                    val gs = grants.value.orEmpty()
                    if (gs.isEmpty()) Text(stringResource(R.string.mcp_grants_empty), color = c.fgMuted)
                    else online.kourassa.app.ui.kit.GroupCard(gs) { g ->
                        online.kourassa.app.ui.kit.KRow(
                            listOf(g.client.name, g.provider.name).filter { it.isNotBlank() }.distinct().joinToString(" · "),
                            subtitle = g.org.name,
                            icon = R.drawable.ic_link,
                            tone = Tone.Warning,
                        ) { GhostButton(stringResource(R.string.mcp_grants_revoke), onClick = { run(null) { graph.adminApi.revokeProfessorGrant(id, g.id) } }) }
                    }
                    if (graph.session.account?.impersonating != true) {
                        if (p.status == "active") online.kourassa.app.ui.kit.DangerButton(stringResource(R.string.professor_deactivate), onClick = { deactivating = true }, modifier = Modifier.fillMaxWidth().padding(top = 6.dp))
                        else if (p.status == "disabled") SecondaryButton(stringResource(R.string.professor_reactivate), onClick = { run(reactivated) { graph.adminApi.setProfessorActive(id, true) } }, modifier = Modifier.fillMaxWidth().padding(top = 6.dp))
                    }
                }
            }
            if (viewing) ImpersonateDialog(
                graph, id, p.displayName,
                x.orgs.filter { it.status == "active" && !it.orgArchived }.map { it.orgId to it.orgName },
                onDismiss = { viewing = false }, onStarted = onImpersonated,
            )
        }
    }
    if (deactivating) AdminConfirm(stringResource(R.string.professor_deactivate_title), stringResource(R.string.professor_deactivate_body), stringResource(R.string.professor_deactivate), { deactivating = false }) {
        run(deactivated) { graph.adminApi.setProfessorActive(id, false) }
    }
}
