package online.kourassa.app.ui.admin

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import java.text.NumberFormat
import java.text.SimpleDateFormat
import java.util.Currency
import java.util.Locale
import java.util.TimeZone
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.AdminApi
import online.kourassa.app.api.AdminExtrasApi
import online.kourassa.app.api.AdminMcpGrant
import online.kourassa.app.api.AiClass
import online.kourassa.app.api.AiClassCursor
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.FilesUsage
import online.kourassa.app.api.McpLimitsView
import online.kourassa.app.api.McpOverride
import online.kourassa.app.api.ProfessorMcpUsage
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
import online.kourassa.app.ui.kit.StatTile
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.prof.BackHeader
import online.kourassa.app.ui.prof.SwitchRow
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

// The console's extras (web admin/OrgAi.tsx, OrgAiUsage.tsx, api/files.ts
// usageQuery, pages/AdminMcpPage.tsx ProfessorMcpPage and McpProfessorCard).

private fun pct1(p: Double): String = String.format(Locale.getDefault(), "%.1f", p)

private fun num(n: Long): String = NumberFormat.getIntegerInstance(Locale.getDefault()).format(n)

/** USD with 2 to 4 decimals (small estimates stay visible), as the web's useUsd. */
private fun usd(n: Double): String = NumberFormat.getCurrencyInstance(Locale.getDefault()).apply {
    currency = Currency.getInstance("USD")
    minimumFractionDigits = 2
    maximumFractionDigits = 4
}.format(n)

/** "novembre 2026" from "2026-11". */
private fun monthLabel(m: String): String = runCatching {
    val d = SimpleDateFormat("yyyy-MM", Locale.ROOT).apply { timeZone = TimeZone.getTimeZone("UTC") }.parse(m)!!
    SimpleDateFormat("LLLL yyyy", Locale.getDefault()).apply { timeZone = TimeZone.getTimeZone("UTC") }.format(d).replaceFirstChar { it.titlecase(Locale.getDefault()) }
}.getOrDefault(m)

// ---- An institution's AI ----

/**
 * An institution's AI, full screen: its keys, the per-class switch that lets
 * the org key serve a class, and the org key's budget and usage by month.
 */
@Composable
fun AdminOrgAiScreen(graph: AppGraph, orgId: String, orgName: String, onBack: () -> Unit) {
    BackHandler(onBack = onBack)
    Column(Modifier.fillMaxSize().testTag("admin-org-ai")) {
        BackHeader(stringResource(R.string.ai_keys_orgTitle), orgName, onBack)
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.TopCenter) { AdminOrgAiPane(graph, orgId) }
    }
}

/**
 * The body of [AdminOrgAiScreen], for an org's AI tab (in place of
 * AdminOrgs.kt's OrgAiPane). AI off on the server: the keys' note, and no
 * class list or usage (the web's whenOff="note").
 */
@Composable
fun AdminOrgAiPane(graph: AppGraph, orgId: String) {
    val keys = rememberLoaded(orgId) { graph.accountApi.aiKeys(orgId) }
    LazyColumn(Modifier.fillMaxSize().testTag("admin-org-ai-pane"), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        item(key = "keys") { Box(ADMIN_COLUMN) { online.kourassa.app.ui.me.AiKeysCard(graph, org = orgId) } }
        if (keys.value != null) {
            item(key = "classes") { OrgAiClassesCard(graph, orgId) }
            item(key = "usage") { OrgAiUsageCard(graph, orgId) }
        }
    }
}

@Composable
private fun OrgAiClassesCard(graph: AppGraph, orgId: String) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val api = remember(graph) { AdminExtrasApi(graph.http) }
    var classes by remember(orgId) { mutableStateOf<List<AiClass>?>(null) }
    var next by remember(orgId) { mutableStateOf<AiClassCursor?>(null) }
    var loadFailure by remember(orgId) { mutableStateOf<ApiResult<*>?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var loadingMore by remember { mutableStateOf(false) }
    var pending by remember { mutableStateOf<String?>(null) }
    var tick by remember { mutableIntStateOf(0) }
    val ctx = androidx.compose.ui.platform.LocalResources.current
    fun load(after: AiClassCursor?) {
        loadingMore = true
        scope.launch {
            when (val r = api.aiClasses(orgId, after)) {
                is ApiResult.Ok -> {
                    classes = (if (after == null) emptyList() else classes.orEmpty()) + r.value.classes
                    next = r.value.next
                    loadFailure = null
                }
                else -> loadFailure = r
            }
            loadingMore = false
        }
    }
    androidx.compose.runtime.LaunchedEffect(orgId, tick) { load(null) }
    KCard(ADMIN_COLUMN.testTag("org-ai-classes")) {
        SectionTitle(stringResource(R.string.ai_classes_title))
        Text(stringResource(R.string.ai_classes_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(bottom = 8.dp))
        ErrorText.text(failure)?.let { Banner(it, Tone.Danger, onDismiss = { failure = null }) }
        notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
        val list = classes
        when {
            list == null && loadFailure != null -> {
                Banner(ErrorText.text(loadFailure) ?: "", Tone.Danger)
                GhostButton(stringResource(R.string.lpage_retry), onClick = { tick++ })
            }
            list == null -> online.kourassa.app.ui.kit.Skeleton(Modifier.fillMaxWidth(), height = 48.dp)
            list.isEmpty() -> Text(stringResource(R.string.ai_classes_empty), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            else -> list.forEachIndexed { i, k ->
                if (i > 0) online.kourassa.app.ui.kit.RowDivider(start = 0.dp)
                Column(Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text(k.title, Modifier.weight(1f, fill = false), style = MaterialTheme.typography.titleSmall, color = c.fg)
                        if (k.archived) StatusChip(stringResource(R.string.ai_classes_archived), Tone.Neutral)
                    }
                    if (k.ownerName.isNotBlank()) Text(k.ownerName, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    Box(Modifier.semantics { contentDescription = online.kourassa.app.i18n.Strings.fill(ctx.getString(R.string.ai_classes_toggleFor), "title" to k.title) }) {
                        SwitchRow(stringResource(R.string.ai_classes_toggle), k.orgKeyEnabled, pending != k.id) { on ->
                            pending = k.id
                            scope.launch {
                                when (val r = api.setAiClassOrgKey(orgId, k.id, on)) {
                                    is ApiResult.Ok -> {
                                        classes = classes?.map { x -> if (x.id == r.value.id) x.copy(orgKeyEnabled = r.value.orgKeyEnabled) else x }
                                        failure = null
                                        notice = online.kourassa.app.i18n.Strings.fill(ctx.getString(if (r.value.orgKeyEnabled) R.string.ai_classes_turnedOn else R.string.ai_classes_turnedOff), "title" to k.title)
                                    }
                                    else -> failure = r
                                }
                                pending = null
                            }
                        }
                    }
                }
            }
        }
        if (list != null && next != null) GhostButton(stringResource(R.string.ai_classes_more), onClick = { if (!loadingMore) load(next) }, enabled = !loadingMore)
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun OrgAiUsageCard(graph: AppGraph, orgId: String) {
    val c = KTheme.colors
    val api = remember(graph) { AdminExtrasApi(graph.http) }
    var month by remember(orgId) { mutableStateOf<String?>(null) }
    var refresh by remember { mutableIntStateOf(0) }
    val current = rememberLoaded(orgId, refresh = refresh) { api.orgAiUsage(orgId, null) }
    val usage = rememberLoaded(orgId, month, refresh = refresh) { api.orgAiUsage(orgId, month) }
    var picking by remember { mutableStateOf(false) }
    KCard(ADMIN_COLUMN.testTag("org-ai-usage")) {
        SectionTitle(stringResource(R.string.ai_usage_orgTitle))
        Text(stringResource(R.string.ai_usage_orgHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(bottom = 8.dp))
        val cur = current.value
        if (cur != null) {
            Box {
                SecondaryButton("${stringResource(R.string.ai_usage_month)} : ${monthLabel(month ?: cur.month)}", onClick = { picking = true })
                DropdownMenu(expanded = picking, onDismissRequest = { picking = false }) {
                    for (m in AdminExtrasApi.monthsUpTo(cur.month)) {
                        DropdownMenuItem(text = { Text(monthLabel(m)) }, onClick = { picking = false; month = if (m == cur.month) null else m })
                    }
                }
            }
            BudgetForm(graph, orgId, cur.monthlyTokens) { refresh++ }
        }
        val u = usage.value
        when {
            u == null && usage.failure != null -> Banner(ErrorText.text(usage.failure) ?: "", Tone.Danger)
            u == null -> online.kourassa.app.ui.kit.Skeleton(Modifier.fillMaxWidth(), height = 48.dp)
            else -> {
                val used = u.tokensIn + u.tokensOut
                val isCurrent = month == null || month == cur?.month
                val reached = isCurrent && used >= u.monthlyTokens
                FlowRow(Modifier.padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp), maxItemsInEachRow = 3) {
                    StatTile(
                        if (isCurrent) tr(R.string.ai_usage_ofLimit, "used" to num(used), "limit" to num(u.monthlyTokens)) else num(used),
                        stringResource(R.string.ai_usage_tokens), Modifier.weight(1f), tone = if (reached) Tone.Warning else null,
                    )
                    StatTile(num(u.requests), stringResource(R.string.ai_usage_requests), Modifier.weight(1f))
                    StatTile(num(u.rows.map { it.professorId }.distinct().size.toLong()), stringResource(R.string.ai_usage_professors), Modifier.weight(1f))
                }
                if (reached) Banner(stringResource(if (u.monthlyTokens == 0L) R.string.ai_usage_budgetZero else R.string.ai_usage_budgetReached), Tone.Warning, Modifier.padding(top = 8.dp))
                if (u.rows.isEmpty()) Text(stringResource(R.string.ai_usage_orgEmpty), Modifier.padding(top = 8.dp), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                u.rows.forEachIndexed { i, r ->
                    if (i > 0) online.kourassa.app.ui.kit.RowDivider(start = 0.dp)
                    Column(Modifier.fillMaxWidth().padding(vertical = 8.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(r.professorName, Modifier.weight(1f), style = MaterialTheme.typography.titleSmall, color = c.fg)
                            Text(stringResource(online.kourassa.app.ui.me.providerName(r.provider)), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                        }
                        Text(
                            listOf(
                                "${stringResource(R.string.ai_usage_requests)} ${num(r.requests)}",
                                "${stringResource(R.string.ai_usage_tokensIn)} ${num(r.tokensIn)}",
                                "${stringResource(R.string.ai_usage_tokensOut)} ${num(r.tokensOut)}",
                                "${stringResource(R.string.ai_usage_estimate)} ${r.estimateUsd?.let { usd(it) } ?: "—"}",
                            ).joinToString(" · "),
                            style = MaterialTheme.typography.bodySmall,
                            color = c.fgMuted,
                        )
                    }
                }
            }
        }
    }
}

/** The org key's monthly token budget (a whole number; 0: the org key serves nothing). */
@Composable
private fun BudgetForm(graph: AppGraph, orgId: String, budget: Long, onSaved: () -> Unit) {
    val scope = rememberCoroutineScope()
    var value by remember(budget) { mutableStateOf(budget.toString()) }
    var local by remember(budget) { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    val saved = stringResource(R.string.ai_usage_budgetSaved)
    val serverInvalid = (failure as? ApiResult.HttpError)?.code == "invalid_monthly_tokens"
    Column(Modifier.fillMaxWidth().padding(top = 10.dp).testTag("org-ai-budget"), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
        KTextField(
            value,
            { value = it.take(17); local = false; failure = null },
            stringResource(R.string.ai_usage_budget),
            hint = stringResource(R.string.ai_usage_budgetHint),
            error = if (local || serverInvalid) stringResource(R.string.ai_usage_budgetInvalid) else null,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
        )
        if (failure != null && !serverInvalid) ErrorText.text(failure)?.let { Banner(it, Tone.Danger) }
        SecondaryButton(stringResource(R.string.ai_usage_budgetSave), enabled = !busy, onClick = {
            val n = AdminExtrasApi.parseBudget(value)
            if (n == null) { local = true; return@SecondaryButton }
            busy = true
            scope.launch {
                when (val r = graph.adminApi.setAiBudget(orgId, n)) {
                    is ApiResult.Ok -> { failure = null; notice = saved; onSaved() }
                    else -> failure = r
                }
                busy = false
            }
        })
    }
}

// ---- Storage ----

/** Every page of a cursor list (at most 20), for names. */
private suspend fun <T> allPages(page: suspend (String) -> ApiResult<online.kourassa.app.api.Paged<T>>): List<T> {
    val out = mutableListOf<T>()
    var cursor = ""
    repeat(20) {
        val r = page(cursor)
        if (r !is ApiResult.Ok) return out
        out += r.value.items
        if (r.value.next.isEmpty()) return out
        cursor = r.value.next
    }
    return out
}

/**
 * Storage by institution (org files) and by professor (professor files),
 * largest first (GET /app/admin/files/usage), with names from the console's
 * lists.
 */
@Composable
fun AdminFilesUsageScreen(graph: AppGraph, onBack: () -> Unit) {
    val api = remember(graph) { AdminExtrasApi(graph.http) }
    val usage = rememberLoaded(Unit) { api.filesUsage() }
    val names = rememberLoaded(Unit) {
        val orgs = allPages { cur -> graph.adminApi.orgs("all", cur) }.associate { it.id to it.name }
        val profs = allPages { cur -> graph.adminApi.professors("", "all", cur) }.associate { it.id to it.displayName.ifBlank { it.email } }
        ApiResult.Ok(orgs to profs)
    }
    BackHandler(onBack = onBack)
    Column(Modifier.fillMaxSize().testTag("admin-files-usage")) {
        BackHeader(stringResource(R.string.admin_home_storage_title), null, onBack)
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
            LoadedContent(usage) { u ->
                val (orgNames, profNames) = names.value ?: Pair(emptyMap<String, String>(), emptyMap<String, String>())
                LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    if (u.orgs.isEmpty() && u.professors.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.admin_home_storage_empty), icon = R.drawable.ic_inbox) }
                    if (u.orgs.isNotEmpty()) item(key = "orgs") {
                        UsageCard(stringResource(R.string.admin_home_storage_orgs), u.orgs) { orgNames[it.orgId.orEmpty()] ?: it.orgId.orEmpty() }
                    }
                    if (u.professors.isNotEmpty()) item(key = "professors") {
                        UsageCard(stringResource(R.string.admin_home_storage_professors), u.professors) { profNames[it.accountId.orEmpty()] ?: it.accountId.orEmpty() }
                    }
                }
            }
        }
    }
}

@Composable
private fun UsageCard(title: String, rows: List<FilesUsage>, name: (FilesUsage) -> String) {
    val c = KTheme.colors
    val total = rows.sumOf { it.bytes }
    KCard(ADMIN_COLUMN, contentPadding = PaddingValues(vertical = 12.dp)) {
        SectionTitle(title, Modifier.padding(horizontal = 20.dp))
        Text(
            tr(R.string.admin_home_health_filesValue, "count" to num(rows.sumOf { it.files }), "size" to AdminApi.size(total)),
            Modifier.padding(horizontal = 20.dp, vertical = 2.dp),
            style = MaterialTheme.typography.bodySmall,
            color = c.fgMuted,
        )
        for (r in rows) {
            Column(Modifier.fillMaxWidth()) {
                ListRow(name(r), subtitle = tr(R.string.admin_home_health_filesValue, "count" to num(r.files), "size" to AdminApi.size(r.bytes)))
                val frac = if (total > 0) (r.bytes.toFloat() / total).coerceIn(0f, 1f) else 0f
                Box(Modifier.padding(horizontal = 14.dp).fillMaxWidth().height(4.dp).clip(RoundedCornerShape(50)).background(c.surfaceHover)) {
                    Box(Modifier.fillMaxWidth(frac).fillMaxHeight().background(c.primary))
                }
            }
        }
    }
}

// ---- A professor's MCP ----

private fun quotaTone(percent: Double?): Tone? = when {
    percent == null -> null
    percent >= 100 -> Tone.Danger
    percent >= 80 -> Tone.Warning
    else -> null
}

private fun reasonText(r: String?) = when (r) {
    "admin" -> R.string.mcp_reason_admin
    "professor_revoked" -> R.string.mcp_reason_professor
    "replaced" -> R.string.mcp_reason_replaced
    "provider_disabled" -> R.string.mcp_reason_provider
    else -> R.string.mcp_reason_other
}

/**
 * A summary for the professor's page (web McpProfessorCard): today's calls
 * against the quota, the active connections, custom limits or access off,
 * and a link to [AdminProfessorMcpLimits] through [onOpen].
 */
@Composable
fun AdminProfessorMcpCard(graph: AppGraph, professorId: String, onOpen: () -> Unit, modifier: Modifier = Modifier) {
    val c = KTheme.colors
    val api = remember(graph) { AdminExtrasApi(graph.http) }
    val usage = rememberLoaded(professorId) { api.professorMcpUsage(professorId) }
    KCard(modifier.fillMaxWidth().testTag("professor-mcp")) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            SectionTitle(stringResource(R.string.nav_mcp), Modifier.weight(1f))
            GhostButton(stringResource(R.string.mcp_professor_open), onClick = onOpen)
        }
        val u = usage.value
        when {
            u == null && usage.failure != null -> Text(ErrorText.text(usage.failure) ?: "", style = MaterialTheme.typography.bodySmall, color = c.dangerFg)
            u == null -> online.kourassa.app.ui.kit.Skeleton(Modifier.fillMaxWidth(), height = 32.dp)
            else -> {
                Text(
                    "${stringResource(R.string.mcp_usage_today)} ${num(u.callsToday)} / ${num(u.limits.effective.callsPerDay)}" +
                        (u.quotaPercent?.let { " · ${pct1(it)} %" } ?: ""),
                    style = MaterialTheme.typography.bodyMedium,
                    color = when (quotaTone(u.quotaPercent)) { Tone.Danger -> c.dangerFg; Tone.Warning -> c.warningFg; else -> c.fg },
                )
                Text(tr(R.string.mcp_professor_activeGrants, "count" to u.grants.count { it.revokedAt == null }), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                Row(Modifier.padding(top = 4.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    if (u.overridden) StatusChip(stringResource(R.string.mcp_limits_custom), Tone.Accent)
                    if (!u.limits.enabled) StatusChip(stringResource(R.string.mcp_limits_accessOff), Tone.Danger)
                }
            }
        }
    }
}

/**
 * A professor's AI connector (web /admin/professors/{id}/mcp): today's use
 * against the quota, the last 30 days by day and by tool, the connected
 * assistants (revoke) and the limits override (save, reset).
 */
@Composable
fun AdminProfessorMcpLimits(graph: AppGraph, professorId: String, onBack: () -> Unit) {
    val api = remember(graph) { AdminExtrasApi(graph.http) }
    var refresh by remember { mutableIntStateOf(0) }
    val usage = rememberLoaded(professorId, refresh = refresh) { api.professorMcpUsage(professorId) }
    BackHandler(onBack = onBack)
    val u = usage.value
    Column(Modifier.fillMaxSize().testTag("admin-professor-mcp")) {
        BackHeader(u?.professor?.name?.ifBlank { null } ?: stringResource(R.string.nav_mcp), u?.professor?.email, onBack) {
            if (u?.overridden == true) StatusChip(stringResource(R.string.mcp_limits_custom), Tone.Accent)
        }
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
            LoadedContent(usage) { x ->
                LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    item(key = "stats") { McpStats(x) }
                    item(key = "chart") { McpDaily(x) }
                    item(key = "tools") { McpTools(x) }
                    item(key = "grants") { McpGrants(graph, professorId, x.grants) { refresh++ } }
                    item(key = "limits-${x.limits.override.updatedAt ?: "none"}") { LimitsForm(api, professorId, x.limits) { refresh++ } }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun McpStats(u: ProfessorMcpUsage) {
    val c = KTheme.colors
    Column(ADMIN_COLUMN, verticalArrangement = Arrangement.spacedBy(8.dp)) {
        SectionTitle(stringResource(R.string.mcp_usage_totals))
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp), maxItemsInEachRow = 2) {
            StatTile("${num(u.callsToday)} / ${num(u.limits.effective.callsPerDay)}", stringResource(R.string.mcp_usage_today), Modifier.weight(1f), tone = quotaTone(u.quotaPercent))
            StatTile(num(u.refusedToday), stringResource(R.string.mcp_usage_refusedToday), Modifier.weight(1f), tone = if (u.refusedToday > 0) Tone.Danger else null)
            StatTile(num(u.writesHour), stringResource(R.string.mcp_usage_writesHour), Modifier.weight(1f))
            StatTile(num(u.totals.calls), tr(R.string.mcp_professor_total, "days" to u.days), Modifier.weight(1f))
        }
        u.quotaPercent?.let { p ->
            Text("${stringResource(R.string.mcp_usage_quota)} : ${pct1(p)} %", style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        }
        Text(tr(R.string.mcp_professor_totalNote, "errors" to num(u.totals.errors), "refused" to num(u.totals.refused)), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
    }
}

/** Calls per day as bars (refused calls in the danger colour on top). */
@Composable
private fun McpDaily(u: ProfessorMcpUsage) {
    val c = KTheme.colors
    val title = tr(R.string.mcp_professor_chart, "days" to u.days)
    val max = (u.daily.maxOfOrNull { it.calls } ?: 0L).coerceAtLeast(1L)
    KCard(ADMIN_COLUMN) {
        SectionTitle(title)
        if (u.daily.none { it.calls > 0 }) {
            Text(stringResource(R.string.mcp_usage_empty), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            return@KCard
        }
        Row(Modifier.fillMaxWidth().height(96.dp).padding(top = 8.dp).semantics { contentDescription = title }, horizontalArrangement = Arrangement.spacedBy(2.dp), verticalAlignment = Alignment.Bottom) {
            for (d in u.daily) {
                val h = d.calls.toFloat() / max
                Column(Modifier.weight(1f).fillMaxHeight(), verticalArrangement = Arrangement.Bottom) {
                    if (d.calls > 0) {
                        val refused = if (d.calls > 0) (d.refused.toFloat() / d.calls).coerceIn(0f, 1f) else 0f
                        Column(Modifier.fillMaxWidth().fillMaxHeight(h.coerceIn(0.02f, 1f)).clip(RoundedCornerShape(topStart = 3.dp, topEnd = 3.dp))) {
                            if (refused > 0f) Box(Modifier.fillMaxWidth().weight(refused).background(c.danger))
                            if (refused < 1f) Box(Modifier.fillMaxWidth().weight(1f - refused).background(c.primary))
                        }
                    }
                }
            }
        }
        Row(Modifier.fillMaxWidth().padding(top = 4.dp)) {
            Text(u.daily.firstOrNull()?.day.orEmpty(), Modifier.weight(1f), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
            Text(u.daily.lastOrNull()?.day.orEmpty(), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
        }
    }
}

@Composable
private fun McpTools(u: ProfessorMcpUsage) {
    val c = KTheme.colors
    KCard(ADMIN_COLUMN, contentPadding = PaddingValues(vertical = 12.dp)) {
        SectionTitle(stringResource(R.string.mcp_professor_tools), Modifier.padding(horizontal = 20.dp))
        if (u.tools.isEmpty()) Text(stringResource(R.string.mcp_usage_empty), Modifier.padding(horizontal = 20.dp), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        for (t in u.tools) ListRow(
            t.tool,
            subtitle = listOf(
                "${stringResource(R.string.mcp_usage_calls)} ${num(t.calls)}",
                "${stringResource(R.string.mcp_usage_errors)} ${num(t.errors)}",
                "${stringResource(R.string.mcp_usage_refused)} ${num(t.refused)}",
            ).joinToString(" · "),
        )
    }
}

@Composable
private fun McpGrants(graph: AppGraph, professorId: String, grants: List<AdminMcpGrant>, onChanged: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var confirm by remember { mutableStateOf<AdminMcpGrant?>(null) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    val revoked = stringResource(R.string.mcp_grants_revoked)
    val never = stringResource(R.string.mcp_grants_neverUsed)
    KCard(ADMIN_COLUMN.testTag("mcp-prof-grants"), contentPadding = PaddingValues(vertical = 12.dp)) {
        SectionTitle(stringResource(R.string.mcp_professor_grants), Modifier.padding(horizontal = 20.dp))
        ErrorText.text(failure)?.let { Banner(it, Tone.Danger, Modifier.padding(horizontal = 14.dp), onDismiss = { failure = null }) }
        notice?.let { Banner(it, Tone.Success, Modifier.padding(horizontal = 14.dp), onDismiss = { notice = null }) }
        if (grants.isEmpty()) Text(stringResource(R.string.mcp_professor_noGrants), Modifier.padding(horizontal = 20.dp), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        for (g in grants) {
            val write = AdminExtrasApi.SCOPE_WRITE in g.scopes
            val meta = tr(
                R.string.mcp_grants_meta,
                "org" to g.org.name,
                "since" to (Dates.parse(g.createdAt)?.let { Dates.day(it, null) } ?: ""),
                "used" to (Dates.parse(g.lastUsedAt)?.let { Dates.dateTime(it, null) } ?: never),
            )
            val revokedLine = g.revokedAt?.let { at ->
                tr(R.string.mcp_professor_revokedOn, "when" to (Dates.parse(at)?.let { Dates.dateTime(it, null) } ?: at), "reason" to stringResource(reasonText(g.revokedReason)))
            }
            ListRow(
                listOf(g.provider.name, g.client.name).filter { it.isNotBlank() }.distinct().joinToString(" · "),
                subtitle = listOfNotNull(meta, revokedLine).joinToString("\n"),
                trailing = {
                    Column(horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        StatusChip(stringResource(if (write) R.string.mcp_scope_write else R.string.mcp_scope_read), if (write) Tone.Warning else Tone.Neutral)
                        if (g.revokedAt == null) GhostButton(stringResource(R.string.mcp_professor_revoke), onClick = { confirm = g }, enabled = !busy)
                    }
                },
            )
        }
    }
    confirm?.let { g ->
        AlertDialog(
            onDismissRequest = { if (!busy) confirm = null },
            title = { Text(stringResource(R.string.mcp_professor_revokeTitle)) },
            text = { Text(tr(R.string.mcp_professor_revokeBody, "client" to g.client.name, "org" to g.org.name)) },
            confirmButton = {
                DangerButton(stringResource(R.string.mcp_professor_revoke), loading = busy, onClick = {
                    busy = true
                    scope.launch {
                        when (val r = graph.adminApi.revokeProfessorGrant(professorId, g.id)) {
                            is ApiResult.Ok -> { failure = null; notice = revoked }
                            else -> failure = r
                        }
                        busy = false
                        confirm = null
                        onChanged()
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { confirm = null }, enabled = !busy) },
            containerColor = c.surface,
        )
    }
}

private val LIMITS_ERRORS = mapOf(
    "bad_limits" to R.string.mcp_settings_badLimit,
    "bad_note" to R.string.mcp_limits_badNote,
)

/** The override: empty fields inherit the global value; Réinitialiser deletes it. */
@Composable
private fun LimitsForm(api: AdminExtrasApi, professorId: String, l: McpLimitsView, onSaved: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val o = l.override
    var enabled by remember { mutableStateOf(o.enabled != false) }
    var perMinute by remember { mutableStateOf(o.callsPerMinute?.toString().orEmpty()) }
    var perDay by remember { mutableStateOf(o.callsPerDay?.toString().orEmpty()) }
    var writesHour by remember { mutableStateOf(o.writesPerHour?.toString().orEmpty()) }
    var note by remember { mutableStateOf(o.note.orEmpty()) }
    var tried by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    val saved = stringResource(R.string.mcp_limits_saved)
    val badLimit = stringResource(R.string.mcp_settings_badLimit)
    val fields = listOf(
        Triple(R.string.mcp_limit_minute, o.callsPerMinute, l.effective.callsPerMinute),
        Triple(R.string.mcp_limit_day, o.callsPerDay, l.effective.callsPerDay),
        Triple(R.string.mcp_limit_writesHour, o.writesPerHour, l.effective.writesPerHour),
    )
    val pMinute = AdminExtrasApi.parseLimit(perMinute)
    val pDay = AdminExtrasApi.parseLimit(perDay)
    val pWrites = AdminExtrasApi.parseLimit(writesHour)
    val invalid = listOf(pMinute, pDay, pWrites).any { it == AdminExtrasApi.INVALID }
    val hasOverride = o.updatedAt != null
    fun submit(call: suspend () -> ApiResult<McpLimitsView>) {
        busy = true
        scope.launch {
            when (val r = call()) {
                is ApiResult.Ok -> { failure = null; notice = saved; onSaved() }
                else -> failure = r
            }
            busy = false
        }
    }
    KCard(ADMIN_COLUMN.testTag("mcp-limits")) {
        SectionTitle(stringResource(R.string.mcp_limits_title))
        Text(stringResource(R.string.mcp_limits_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(bottom = 8.dp))
        notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
        for ((label, own, effective) in fields) {
            Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(label), Modifier.weight(1f), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                Text(num(effective), style = MaterialTheme.typography.titleSmall, color = c.fg)
                StatusChip(stringResource(if (own != null) R.string.mcp_limits_custom else R.string.mcp_limits_default), if (own != null) Tone.Accent else Tone.Neutral)
            }
        }
        SwitchRow(stringResource(R.string.mcp_limits_access), enabled, !busy) { enabled = it }
        Text(stringResource(R.string.mcp_limits_accessHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        Column(Modifier.padding(top = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            val number = KeyboardOptions(keyboardType = KeyboardType.Number)
            KTextField(perMinute, { perMinute = it }, stringResource(R.string.mcp_limit_minute), hint = tr(R.string.mcp_limits_inherit, "value" to num(l.global.callsPerMinute)),
                error = if (tried && pMinute == AdminExtrasApi.INVALID) badLimit else null, keyboardOptions = number)
            KTextField(perDay, { perDay = it }, stringResource(R.string.mcp_limit_day), hint = tr(R.string.mcp_limits_inherit, "value" to num(l.global.callsPerDay)),
                error = if (tried && pDay == AdminExtrasApi.INVALID) badLimit else null, keyboardOptions = number)
            KTextField(writesHour, { writesHour = it }, stringResource(R.string.mcp_limit_writesHour), hint = tr(R.string.mcp_limits_inherit, "value" to num(l.global.writesPerHour)),
                error = if (tried && pWrites == AdminExtrasApi.INVALID) badLimit else null, keyboardOptions = number)
            KTextField(note, { note = it.take(500) }, stringResource(R.string.mcp_limits_note), hint = "${note.length} / 500", singleLine = false, minLines = 2)
        }
        ErrorText.text(failure, LIMITS_ERRORS)?.let { Banner(it, Tone.Danger, Modifier.padding(top = 8.dp)) }
        Row(Modifier.fillMaxWidth().padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End)) {
            GhostButton(stringResource(R.string.mcp_limits_reset), onClick = { submit { api.deleteProfessorLimits(professorId) } }, enabled = hasOverride && !busy)
            PrimaryButton(stringResource(R.string.common_save), loading = busy, enabled = !busy, onClick = {
                tried = true
                if (invalid) return@PrimaryButton
                submit {
                    api.putProfessorLimits(
                        professorId,
                        // On is the default: only "off" is stored.
                        McpOverride(
                            enabled = if (enabled) null else false,
                            callsPerMinute = pMinute,
                            callsPerDay = pDay,
                            writesPerHour = pWrites,
                            note = note.trim().ifEmpty { null },
                        ),
                    )
                }
            })
        }
    }
}
