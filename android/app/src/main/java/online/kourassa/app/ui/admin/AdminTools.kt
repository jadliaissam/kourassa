package online.kourassa.app.ui.admin

import androidx.activity.compose.BackHandler
import androidx.annotation.DrawableRes
import androidx.annotation.StringRes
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
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.AdminFeedback
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.McpProvider
import online.kourassa.app.api.McpSettings
import online.kourassa.app.api.ProviderInput
import online.kourassa.app.api.ProviderMatch
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberFileOpener
import online.kourassa.app.ui.common.rememberLiveRefresh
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
import online.kourassa.app.ui.prof.KpiTile
import online.kourassa.app.ui.prof.SwitchRow
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

/** The admin's tools reached from More. */
enum class AdminTool(@StringRes val label: Int, @DrawableRes val icon: Int) {
    Mcp(R.string.nav_mcp, R.drawable.ic_link),
    Feedback(R.string.nav_feedback, R.drawable.ic_chat),
    Storage(R.string.admin_home_storage_title, R.drawable.ic_inbox),
}

@Composable
fun AdminToolLinks(onOpen: (AdminTool) -> Unit) {
    online.kourassa.app.ui.kit.ToolGrid(
        stringResource(R.string.mobile_tools),
        AdminTool.entries.map { t -> online.kourassa.app.ui.kit.ToolItem(stringResource(t.label), t.icon, online.kourassa.app.ui.theme.Tone.Neutral) { onOpen(t) } },
    )
}

@Composable
fun AdminToolScreen(graph: AppGraph, tool: AdminTool, onBack: () -> Unit) {
    BackHandler(onBack = onBack)
    if (tool == AdminTool.Storage) {
        AdminFilesUsageScreen(graph, onBack)
        return
    }
    Column(Modifier.fillMaxSize()) {
        BackHeader(stringResource(tool.label), null, onBack)
        when (tool) {
            AdminTool.Mcp -> McpConsole(graph)
            AdminTool.Feedback -> FeedbackInbox(graph)
            AdminTool.Storage -> {}
        }
    }
}

@Composable
private fun McpConsole(graph: AppGraph) {
    var tab by rememberSaveable { mutableIntStateOf(0) }
    Column(Modifier.fillMaxSize()) {
        AdminTabs(
            listOf(0 to stringResource(R.string.mcp_tab_usage), 1 to stringResource(R.string.mcp_tab_alerts), 2 to stringResource(R.string.mcp_tab_settings), 3 to stringResource(R.string.mcp_tab_providers)),
            tab,
        ) { tab = it }
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
            when (tab) {
                0 -> McpUsagePane(graph)
                1 -> McpAlertsPane(graph)
                2 -> McpSettingsPane(graph)
                else -> McpProvidersPane(graph)
            }
        }
    }
}

/** The connector's use over the last 7 days, in Casablanca days, as the web's default range. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun McpUsagePane(graph: AppGraph) {
    val c = KTheme.colors
    val (from, to) = remember {
        val f = java.text.SimpleDateFormat("yyyy-MM-dd", java.util.Locale.ROOT).apply { timeZone = java.util.TimeZone.getTimeZone("Africa/Casablanca") }
        val now = System.currentTimeMillis()
        f.format(java.util.Date(now - 6 * 86_400_000L)) to f.format(java.util.Date(now))
    }
    val usage = rememberLoaded(from, to) { graph.adminApi.mcpUsage(from, to) }
    LoadedContent(usage) { u ->
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            item(key = "totals") {
                Column(ADMIN_COLUMN, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    SectionTitle("${stringResource(R.string.mcp_usage_totals)} · $from → $to")
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp), maxItemsInEachRow = 2) {
                        KpiTile(stringResource(R.string.mcp_usage_calls), u.totals.calls.toString(), null, Modifier.weight(1f))
                        KpiTile(stringResource(R.string.mcp_usage_writes), u.totals.writes.toString(), null, Modifier.weight(1f))
                        KpiTile(stringResource(R.string.mcp_usage_errors), u.totals.errors.toString(), null, Modifier.weight(1f))
                        KpiTile(stringResource(R.string.mcp_usage_refused), u.totals.refused.toString(), null, Modifier.weight(1f))
                    }
                    Text(tr(R.string.mcp_usage_connectedNote, "professors" to u.totals.connectedProfessors, "grants" to u.totals.activeGrants), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                }
            }
            if (u.totals.calls == 0L) item(key = "empty") { EmptyState(stringResource(R.string.mcp_usage_empty), icon = R.drawable.ic_link) }
            if (u.providers.isNotEmpty()) item(key = "providers") {
                KCard(ADMIN_COLUMN, contentPadding = PaddingValues(vertical = 12.dp)) {
                    SectionTitle(stringResource(R.string.mcp_usage_byProvider), Modifier.padding(horizontal = 20.dp))
                    for (p in u.providers) ListRow(p.name ?: stringResource(R.string.mcp_usage_providerGone), subtitle = "${stringResource(R.string.mcp_usage_calls)} ${p.calls} · ${stringResource(R.string.mcp_usage_refused)} ${p.refused}")
                }
            }
            if (u.professors.isNotEmpty()) item(key = "professors") {
                KCard(ADMIN_COLUMN, contentPadding = PaddingValues(vertical = 12.dp)) {
                    SectionTitle(stringResource(R.string.mcp_usage_professorsTitle), Modifier.padding(horizontal = 20.dp))
                    for (p in u.professors) ListRow(
                        p.name.ifBlank { p.email },
                        subtitle = listOfNotNull(
                            "${stringResource(R.string.mcp_usage_today)} ${p.callsToday}",
                            p.quotaPercent?.let { "${stringResource(R.string.mcp_usage_quota)} ${it.toInt()} %" },
                            "${stringResource(R.string.mcp_usage_callsRange)} ${p.callsRange}",
                            if (p.refusedToday > 0) "${stringResource(R.string.mcp_usage_refusedToday)} ${p.refusedToday}" else null,
                        ).joinToString(" · "),
                    )
                }
            }
        }
    }
}

private fun alertKindLabel(k: String) = when (k) {
    "reached" -> R.string.mcp_alerts_kind_reached
    "repeated" -> R.string.mcp_alerts_kind_repeated
    "global_capacity" -> R.string.mcp_alerts_kind_capacity
    else -> R.string.mcp_alerts_kind_warning
}

private fun limitLabel(l: String) = when (l) {
    "minute" -> R.string.mcp_limit_minute
    "writes_hour" -> R.string.mcp_limit_writesHour
    "capacity_day" -> R.string.mcp_limit_capacityDay
    else -> R.string.mcp_limit_day
}

@Composable
private fun McpAlertsPane(graph: AppGraph) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var unread by rememberSaveable { mutableStateOf(true) }
    var refresh by remember { mutableIntStateOf(0) }
    val live = rememberLiveRefresh(graph, "admin.*")
    val alerts = rememberLoaded(unread, refresh, refresh = live) { graph.adminApi.mcpAlerts(unread) }
    fun read(ids: List<String>?) = scope.launch { if (graph.adminApi.readAlerts(ids) is ApiResult.Ok) refresh++ }
    LoadedContent(alerts) { list ->
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            item(key = "head") {
                Column(ADMIN_COLUMN, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Segmented(listOf(true to stringResource(R.string.mcp_alerts_unreadOnly), false to stringResource(R.string.surveys_filter_all)), unread, { unread = it })
                    if (list.any { it.readAt == null }) SecondaryButton(stringResource(R.string.mcp_alerts_markAll), onClick = { read(null) })
                }
            }
            if (list.isEmpty()) item(key = "empty") { EmptyState(stringResource(if (unread) R.string.mcp_alerts_emptyUnread else R.string.mcp_alerts_empty), icon = R.drawable.ic_notifications) }
            items(list, key = { it.id }) { a ->
                KCard(ADMIN_COLUMN) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text(stringResource(alertKindLabel(a.kind)), Modifier.weight(1f), style = MaterialTheme.typography.titleSmall, color = c.fg)
                        if (a.readAt == null) StatusChip(stringResource(R.string.mcp_alerts_new), Tone.Warning)
                    }
                    Text(listOfNotNull(a.professor?.name ?: stringResource(R.string.mcp_alerts_global), tr(R.string.mcp_alerts_body, "limit" to stringResource(limitLabel(a.limit)), "value" to a.limitValue)).joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    Dates.parse(a.createdAt)?.let { Text(Dates.dateTime(it, "Africa/Casablanca"), style = MaterialTheme.typography.labelSmall, color = c.fgSubtle) }
                    if (a.readAt == null) GhostButton(stringResource(R.string.mcp_alerts_markRead), onClick = { read(listOf(a.id)) })
                }
            }
        }
    }
}

@Composable
private fun McpSettingsPane(graph: AppGraph) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var refresh by remember { mutableIntStateOf(0) }
    val loaded = rememberLoaded(Unit, refresh = refresh) { graph.adminApi.mcpSettings() }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var turningOff by remember { mutableStateOf<McpSettings?>(null) }
    val savedText = stringResource(R.string.mcp_settings_saved)
    fun save(s: McpSettings) = scope.launch {
        when (val r = graph.adminApi.saveMcpSettings(s)) { is ApiResult.Ok -> { failure = null; notice = savedText; refresh++ }; else -> failure = r }
    }
    LoadedContent(loaded) { s0 ->
        var s by remember(s0) { mutableStateOf(s0) }
        var perMinute by remember(s0) { mutableStateOf(s0.callsPerMinute.toString()) }
        var perDay by remember(s0) { mutableStateOf(s0.callsPerDay.toString()) }
        var writes by remember(s0) { mutableStateOf(s0.writesPerHour.toString()) }
        var warn by remember(s0) { mutableStateOf(s0.alertWarnPercent.toString()) }
        var capacity by remember(s0) { mutableStateOf(s0.globalCapacityPerDay?.toString().orEmpty()) }
        fun limit(v: String) = v.toIntOrNull()?.takeIf { it in 0..1_000_000 }
        val valid = limit(perMinute) != null && limit(perDay) != null && limit(writes) != null && (warn.toIntOrNull() ?: 0) in 1..100 && (capacity.isEmpty() || capacity.toLongOrNull() in 1L..100_000_000L)
        Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            Column(ADMIN_COLUMN, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                ErrorText.text(failure, mapOf("bad_settings" to R.string.mcp_settings_badSettings))?.let { Banner(it, Tone.Danger) }
                notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
                SwitchRow(stringResource(R.string.mcp_settings_enabled), s.enabled, true) { on -> if (on) s = s.copy(enabled = true) else turningOff = s.copy(enabled = false) }
                Text(stringResource(if (s.enabled) R.string.mcp_settings_enabledOn else R.string.mcp_settings_enabledOff), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                SectionTitle(stringResource(R.string.mcp_settings_limitsTitle))
                Text(stringResource(R.string.mcp_settings_limitsHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                val num = KeyboardOptions(keyboardType = KeyboardType.Number)
                KTextField(perMinute, { perMinute = it.filter(Char::isDigit).take(7) }, stringResource(R.string.mcp_limit_minute), keyboardOptions = num, error = if (limit(perMinute) == null) stringResource(R.string.mcp_settings_badLimit) else null)
                KTextField(perDay, { perDay = it.filter(Char::isDigit).take(7) }, stringResource(R.string.mcp_limit_day), keyboardOptions = num, error = if (limit(perDay) == null) stringResource(R.string.mcp_settings_badLimit) else null)
                KTextField(writes, { writes = it.filter(Char::isDigit).take(7) }, stringResource(R.string.mcp_limit_writesHour), keyboardOptions = num, error = if (limit(writes) == null) stringResource(R.string.mcp_settings_badLimit) else null)
                KTextField(capacity, { capacity = it.filter(Char::isDigit).take(9) }, stringResource(R.string.mcp_settings_capacity), hint = stringResource(R.string.mcp_settings_capacityHint), keyboardOptions = num)
                SwitchRow(stringResource(R.string.mcp_settings_alertsEnabled), s.alertsEnabled, true) { s = s.copy(alertsEnabled = it) }
                if (s.alertsEnabled) {
                    SwitchRow(stringResource(R.string.mcp_settings_alertWarning), s.alertWarning, true) { s = s.copy(alertWarning = it) }
                    KTextField(warn, { warn = it.filter(Char::isDigit).take(3) }, "%", keyboardOptions = num, error = if ((warn.toIntOrNull() ?: 0) !in 1..100) stringResource(R.string.mcp_settings_badPercent) else null)
                    SwitchRow(stringResource(R.string.mcp_settings_alertEmail), s.alertEmail, true) { s = s.copy(alertEmail = it) }
                    SwitchRow(stringResource(R.string.mcp_settings_alertRepeated), s.alertRepeatedEmail, true) { s = s.copy(alertRepeatedEmail = it) }
                    SwitchRow(stringResource(R.string.mcp_settings_alertCapacity), s.alertCapacityEmail, true) { s = s.copy(alertCapacityEmail = it) }
                }
                PrimaryButton(stringResource(R.string.common_save), enabled = valid, onClick = {
                    save(s.copy(callsPerMinute = perMinute.toInt(), callsPerDay = perDay.toInt(), writesPerHour = writes.toInt(), alertWarnPercent = warn.toInt(), globalCapacityPerDay = capacity.toLongOrNull()))
                })
            }
        }
    }
    turningOff?.let { next ->
        AdminConfirm(stringResource(R.string.mcp_settings_offTitle), stringResource(R.string.mcp_settings_offBody), stringResource(R.string.mcp_settings_offConfirm), { turningOff = null }) { save(next) }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun McpProvidersPane(graph: AppGraph) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var refresh by remember { mutableIntStateOf(0) }
    val list = rememberLoaded(Unit, refresh = refresh) { graph.adminApi.providers() }
    var editing by remember { mutableStateOf<Pair<McpProvider?, Boolean>?>(null) }
    var deleting by remember { mutableStateOf<McpProvider?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    fun run(call: suspend () -> ApiResult<*>) = scope.launch { when (val r = call()) { is ApiResult.Ok -> { failure = null; refresh++ }; else -> failure = r } }
    val errors = mapOf("bad_name" to R.string.mcp_providers_badName, "bad_logo_url" to R.string.mcp_providers_badLogo, "bad_matches" to R.string.mcp_providers_badMatches, "match_taken" to R.string.mcp_providers_matchTaken, "provider_has_grants" to R.string.mcp_providers_hasGrants)
    LoadedContent(list) { providers ->
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            failure?.let { f -> item(key = "err") { Banner(ErrorText.text(f, errors) ?: "", Tone.Danger, ADMIN_COLUMN) } }
            item(key = "add") { PrimaryButton(stringResource(R.string.mcp_providers_add), onClick = { editing = null to true }, modifier = ADMIN_COLUMN) }
            if (providers.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.mcp_providers_empty), icon = R.drawable.ic_link) }
            items(providers, key = { it.id }) { p ->
                KCard(ADMIN_COLUMN) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text(p.name, Modifier.weight(1f), style = MaterialTheme.typography.titleSmall, color = c.fg)
                        StatusChip(stringResource(if (p.enabled) R.string.mcp_providers_on else R.string.mcp_providers_off), if (p.enabled) Tone.Success else Tone.Neutral)
                    }
                    Text(p.matches.joinToString(", ") { it.value }, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    Text(tr(R.string.mcp_providers_professors, "count" to p.professors), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        GhostButton(stringResource(R.string.projects_edit), onClick = { editing = p to true })
                        GhostButton(stringResource(if (p.enabled) R.string.mcp_providers_offConfirm else R.string.mcp_providers_on), onClick = {
                            run { graph.adminApi.saveProvider(p.id, ProviderInput(p.name, p.logoUrl, !p.enabled, p.matches)) }
                        })
                        GhostButton(stringResource(R.string.common_delete), onClick = { deleting = p })
                    }
                }
            }
        }
    }
    editing?.let { (p, _) ->
        var name by remember { mutableStateOf(p?.name.orEmpty()) }
        var logo by remember { mutableStateOf(p?.logoUrl.orEmpty()) }
        var matches by remember { mutableStateOf(p?.matches ?: listOf(ProviderMatch())) }
        AlertDialog(
            onDismissRequest = { editing = null },
            title = { Text(stringResource(if (p == null) R.string.mcp_providers_add else R.string.mcp_providers_editTitle)) },
            text = {
                Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    KTextField(name, { name = it.take(80) }, stringResource(R.string.mcp_providers_name))
                    KTextField(logo, { logo = it.take(500) }, stringResource(R.string.mcp_providers_logo), hint = stringResource(R.string.mcp_providers_logoHint))
                    SectionTitle(stringResource(R.string.mcp_providers_matches))
                    Text(stringResource(R.string.mcp_providers_matchesHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    matches.forEachIndexed { i, m ->
                        Segmented(listOf("redirect_host" to stringResource(R.string.mcp_providers_kind_redirect), "cimd_host" to stringResource(R.string.mcp_providers_kind_cimd)), m.kind, { k -> matches = matches.toMutableList().apply { set(i, m.copy(kind = k)) } })
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            KTextField(m.value, { v -> matches = matches.toMutableList().apply { set(i, m.copy(value = v.trim().lowercase().take(253))) } }, stringResource(R.string.mcp_providers_host), Modifier.weight(1f))
                            IconButton(onClick = { matches = matches.filterIndexed { j, _ -> j != i } }, enabled = matches.size > 1) { Icon(painterResource(R.drawable.ic_close), stringResource(R.string.mcp_providers_removeHost)) }
                        }
                    }
                    if (matches.size < 20) GhostButton(stringResource(R.string.mcp_providers_addHost), onClick = { matches = matches + ProviderMatch() })
                }
            },
            confirmButton = {
                PrimaryButton(stringResource(R.string.common_save), enabled = name.isNotBlank() && matches.all { it.value.isNotBlank() }, onClick = {
                    editing = null
                    run { graph.adminApi.saveProvider(p?.id, ProviderInput(name.trim(), logo.trim().ifEmpty { null }, p?.enabled ?: true, matches)) }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { editing = null }) },
            containerColor = c.surface,
        )
    }
    deleting?.let { p ->
        AdminConfirm(tr(R.string.mcp_providers_deleteTitle, "name" to p.name), stringResource(R.string.mcp_providers_deleteBody), stringResource(R.string.common_delete), { deleting = null }) {
            run { graph.adminApi.deleteProvider(p.id) }
        }
    }
}

@Composable
private fun FeedbackInbox(graph: AppGraph) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val open = rememberFileOpener(graph)
    var all by rememberSaveable { mutableStateOf(false) }
    var refresh by remember { mutableIntStateOf(0) }
    val list = rememberLoaded(all, refresh) { graph.adminApi.feedback(all) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    LoadedContent(list) { page ->
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            item(key = "filter") {
                Row(ADMIN_COLUMN, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    online.kourassa.app.ui.kit.FilterPill(stringResource(R.string.feedback_status_open), !all, onClick = { all = false })
                    online.kourassa.app.ui.kit.FilterPill(stringResource(R.string.feedback_status_all), all, onClick = { all = true })
                }
            }
            failure?.let { f -> item(key = "err") { Banner(ErrorText.text(f) ?: "", Tone.Danger, ADMIN_COLUMN) } }
            if (page.items.isEmpty()) item(key = "empty") { EmptyState(stringResource(if (all) R.string.feedback_empty else R.string.feedback_emptyOpen), icon = R.drawable.ic_inbox) }
            items(page.items, key = { it.id }) { f: AdminFeedback ->
                // The redesign's feedback card: who and when, the message, the page, then the actions side by side.
                KCard(ADMIN_COLUMN, contentPadding = PaddingValues(14.dp)) {
                    val who = f.authorName.ifBlank { f.authorEmail }
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        online.kourassa.app.ui.kit.Avatar(who, size = 36.dp)
                        Column(Modifier.weight(1f)) {
                            Text(who, style = MaterialTheme.typography.titleSmall, color = c.fg)
                            Text(listOfNotNull(f.orgName, Dates.parse(f.createdAt)?.let { Dates.dateTime(it, f.orgTimezone) }).joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        }
                        if (f.handledAt != null) StatusChip(stringResource(R.string.feedback_handled), Tone.Success)
                    }
                    Text(f.body, Modifier.padding(vertical = 10.dp), style = MaterialTheme.typography.bodyMedium, color = c.fg)
                    Text("${stringResource(R.string.feedback_page)} ${f.page}", style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    Row(Modifier.padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        if (f.screenshotUrl.isNotEmpty()) SecondaryButton(stringResource(R.string.feedback_screenshotOpen), onClick = { open(f.screenshotUrl, "feedback-${f.id}.png", "image/*") }, modifier = Modifier.weight(1f))
                        val toggle = {
                            scope.launch { when (val r = graph.adminApi.setHandled(f.id, f.handledAt == null)) { is ApiResult.Ok -> { failure = null; refresh++ }; else -> failure = r } }
                            Unit
                        }
                        if (f.handledAt == null) PrimaryButton(stringResource(R.string.feedback_markHandled), onClick = toggle, modifier = Modifier.weight(1f))
                        else SecondaryButton(stringResource(R.string.feedback_reopen), onClick = toggle, modifier = Modifier.weight(1f))
                    }
                }
            }
        }
    }
}
