package online.kourassa.app.ui.prof

import androidx.activity.compose.BackHandler
import androidx.annotation.DrawableRes
import androidx.annotation.StringRes
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.ListRow
import online.kourassa.app.ui.kit.SectionTitle

/** The professor's tools reached from the More tab, each a full screen. */
enum class ProfTool(@StringRes val label: Int, @DrawableRes val icon: Int, val webPath: String) {
    Search(R.string.search_label, R.drawable.ic_search, "/workspace"),
    Surveys(R.string.nav_surveys, R.drawable.ic_list, "/workspace/surveys"),
    Projects(R.string.nav_projects, R.drawable.ic_groups, "/workspace/projects"),
    Phd(R.string.nav_phd, R.drawable.ic_school, "/workspace/phd"),
    Rubrics(R.string.nav_rubrics, R.drawable.ic_grades, "/workspace/rubrics"),
    OfficeHours(R.string.tools_officeHours_title, R.drawable.ic_calendar, "/workspace"),
    Feedback(R.string.nav_feedback, R.drawable.ic_chat, "/workspace/feedback"),
    Mcp(R.string.nav_mcp, R.drawable.ic_link, "/workspace/mcp"),
}

/** The tools on the More tab, as the redesign's tiles (four a row). */
@Composable
fun ProfToolLinks(onOpen: (ProfTool) -> Unit) {
    online.kourassa.app.ui.kit.ToolGrid(
        stringResource(R.string.mobile_tools),
        ProfTool.entries.map { t ->
            val tone = when (t) {
                ProfTool.Search, ProfTool.Mcp -> online.kourassa.app.ui.theme.Tone.Neutral
                ProfTool.Surveys, ProfTool.Rubrics, ProfTool.Feedback -> online.kourassa.app.ui.theme.Tone.Accent
                ProfTool.Projects, ProfTool.Phd -> online.kourassa.app.ui.theme.Tone.Warning
                ProfTool.OfficeHours -> online.kourassa.app.ui.theme.Tone.Brand
            }
            online.kourassa.app.ui.kit.ToolItem(stringResource(t.label), t.icon, tone) { onOpen(t) }
        },
    )
}

/** One open tool, full screen, with back to the More tab. */
@Composable
fun ProfToolScreen(graph: AppGraph, tool: ProfTool, onBack: () -> Unit, onClass: (String, String) -> Unit) {
    var course by rememberSaveable { mutableStateOf<String?>(null) }
    course?.let { id ->
        BackHandler { course = null }
        CourseScreen(graph, id, onBack = { course = null })
        return
    }
    BackHandler(onBack = onBack)
    when (tool) {
        ProfTool.Search -> ProfSearch(graph, onBack, onClass, onCourse = { course = it })
        ProfTool.Projects -> ProfProjects(graph, onBack)
        ProfTool.Feedback -> ProfFeedback(graph, onBack)
        ProfTool.Mcp -> ProfMcp(graph, onBack)
        ProfTool.Phd -> ProfPhds(graph, onBack)
        ProfTool.Rubrics -> ProfRubricsScreen(graph, onBack)
        ProfTool.OfficeHours -> ProfOfficeHoursScreen(graph, onBack)
        ProfTool.Surveys -> Column(Modifier.fillMaxSize()) {
            BackHeader(stringResource(R.string.gsurveys_title), null, onBack)
            ProfSurveysTab(graph, null, graph.session.account?.impersonating == true)
        }
    }
}

/** Feedback to the Kourassa team: a message, sent with the app's version. */
@Composable
internal fun ProfFeedback(graph: AppGraph, onBack: () -> Unit) {
    val c = online.kourassa.app.ui.theme.KTheme.colors
    val scope = androidx.compose.runtime.rememberCoroutineScope()
    var body by androidx.compose.runtime.remember { mutableStateOf("") }
    var busy by androidx.compose.runtime.remember { mutableStateOf(false) }
    var sent by androidx.compose.runtime.remember { mutableStateOf(false) }
    var failure by androidx.compose.runtime.remember { mutableStateOf<online.kourassa.app.api.ApiResult<*>?>(null) }
    Column(Modifier.fillMaxSize()) {
        BackHeader(stringResource(R.string.feedback_title), null, onBack)
        Column(
            Modifier.fillMaxSize().verticalScroll(androidx.compose.foundation.rememberScrollState()).padding(16.dp),
            horizontalAlignment = androidx.compose.ui.Alignment.CenterHorizontally,
        ) {
            Column(TOOL_COLUMN, verticalArrangement = androidx.compose.foundation.layout.Arrangement.spacedBy(10.dp)) {
                androidx.compose.material3.Text(stringResource(R.string.feedback_intro), color = c.fgMuted)
                online.kourassa.app.ui.common.ErrorText.text(failure, online.kourassa.app.api.ProfMiscApi.FEEDBACK_ERRORS)?.let { online.kourassa.app.ui.kit.Banner(it, online.kourassa.app.ui.theme.Tone.Danger) }
                if (sent) online.kourassa.app.ui.kit.Banner(stringResource(R.string.feedback_sent), online.kourassa.app.ui.theme.Tone.Success)
                online.kourassa.app.ui.kit.KTextField(body, { body = it.take(4000); sent = false }, stringResource(R.string.feedback_body), singleLine = false, minLines = 6)
                online.kourassa.app.ui.kit.PrimaryButton(stringResource(R.string.feedback_send), loading = busy, enabled = body.isNotBlank() && !busy, onClick = {
                    busy = true
                    scope.launch {
                        val r = graph.profMiscApi.sendFeedback(online.kourassa.app.api.AppFeedbackInput(online.kourassa.app.api.ProfMiscApi.feedbackPage(graph.version), graph.version, body.trim()))
                        if (r is online.kourassa.app.api.ApiResult.Ok) { sent = true; failure = null; body = "" } else failure = r
                        busy = false
                    }
                })
            }
        }
    }
}

/** The AI assistants connected to the professor's account, the connector address, and disconnect. */
@Composable
internal fun ProfMcp(graph: AppGraph, onBack: () -> Unit) {
    val c = online.kourassa.app.ui.theme.KTheme.colors
    val scope = androidx.compose.runtime.rememberCoroutineScope()
    val context = androidx.compose.ui.platform.LocalContext.current
    val grants = online.kourassa.app.ui.common.rememberLoaded(Unit) { graph.profMiscApi.grants() }
    var revoking by androidx.compose.runtime.remember { mutableStateOf<online.kourassa.app.api.McpGrant?>(null) }
    var failure by androidx.compose.runtime.remember { mutableStateOf<online.kourassa.app.api.ApiResult<*>?>(null) }
    val url = online.kourassa.app.api.ProfMiscApi.mcpUrl(graph.serverUrl)
    Column(Modifier.fillMaxSize()) {
        BackHeader(stringResource(R.string.nav_mcp), null, onBack)
        online.kourassa.app.ui.common.LoadedContent(grants) { list ->
            androidx.compose.foundation.lazy.LazyColumn(
                Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp),
                verticalArrangement = androidx.compose.foundation.layout.Arrangement.spacedBy(10.dp),
                horizontalAlignment = androidx.compose.ui.Alignment.CenterHorizontally,
            ) {
                item(key = "url") {
                    KCard(TOOL_COLUMN) {
                        SectionTitle(stringResource(R.string.mcp_grants_urlLabel))
                        androidx.compose.material3.Text(url, style = androidx.compose.material3.MaterialTheme.typography.bodyMedium, color = c.fg)
                        androidx.compose.material3.Text(stringResource(R.string.mcp_grants_howTo), style = androidx.compose.material3.MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        online.kourassa.app.ui.kit.SecondaryButton(stringResource(R.string.mcp_grants_copy), icon = R.drawable.ic_link, modifier = Modifier.padding(top = 8.dp), onClick = {
                            runCatching {
                                val cm = context.getSystemService(android.content.ClipboardManager::class.java)
                                cm?.setPrimaryClip(android.content.ClipData.newPlainText("MCP", url))
                            }
                        })
                    }
                }
                failure?.let { f -> item(key = "err") { online.kourassa.app.ui.kit.Banner(online.kourassa.app.ui.common.ErrorText.text(f) ?: "", online.kourassa.app.ui.theme.Tone.Danger, TOOL_COLUMN) } }
                item(key = "title") {
                    Column(TOOL_COLUMN) {
                        SectionTitle(stringResource(R.string.mcp_grants_title))
                        androidx.compose.material3.Text(stringResource(R.string.mcp_grants_hint), style = androidx.compose.material3.MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    }
                }
                if (list.isEmpty()) item(key = "empty") { online.kourassa.app.ui.kit.EmptyState(stringResource(R.string.mcp_grants_empty), icon = R.drawable.ic_link) }
                for (g in list) item(key = g.id) {
                    val never = stringResource(R.string.mcp_grants_neverUsed)
                    KCard(TOOL_COLUMN) {
                        androidx.compose.material3.Text(listOf(g.client.name, g.provider.name).filter { it.isNotBlank() }.distinct().joinToString(" · "), style = androidx.compose.material3.MaterialTheme.typography.titleSmall, color = c.fg)
                        androidx.compose.material3.Text(
                            online.kourassa.app.i18n.tr(
                                R.string.mcp_grants_meta, "org" to g.org.name,
                                "since" to (online.kourassa.app.ui.common.Dates.parse(g.createdAt)?.let { online.kourassa.app.ui.common.Dates.day(it, null) } ?: ""),
                                "used" to (online.kourassa.app.ui.common.Dates.parse(g.lastUsedAt)?.let { online.kourassa.app.ui.common.Dates.dateTime(it, null) } ?: never),
                            ),
                            style = androidx.compose.material3.MaterialTheme.typography.bodySmall, color = c.fgMuted,
                        )
                        androidx.compose.material3.Text(
                            stringResource(if ("kourassa.write" in g.scopes) R.string.mcp_scope_write else R.string.mcp_scope_read),
                            style = androidx.compose.material3.MaterialTheme.typography.labelMedium, color = c.fgMuted,
                        )
                        if (graph.session.account?.impersonating != true) online.kourassa.app.ui.kit.GhostButton(stringResource(R.string.mcp_grants_revoke), onClick = { revoking = g })
                    }
                }
            }
        }
    }
    revoking?.let { g ->
        androidx.compose.material3.AlertDialog(
            onDismissRequest = { revoking = null },
            title = { androidx.compose.material3.Text(stringResource(R.string.mcp_grants_confirmTitle)) },
            text = { androidx.compose.material3.Text(online.kourassa.app.i18n.tr(R.string.mcp_grants_confirmBody, "client" to g.client.name.ifBlank { g.provider.name }, "org" to g.org.name)) },
            confirmButton = {
                online.kourassa.app.ui.kit.DangerButton(stringResource(R.string.mcp_grants_revoke), onClick = {
                    revoking = null
                    scope.launch {
                        val r = graph.profMiscApi.revokeGrant(g.id)
                        if (r is online.kourassa.app.api.ApiResult.Ok) { failure = null; grants.reload() } else failure = r
                    }
                })
            },
            dismissButton = { online.kourassa.app.ui.kit.GhostButton(stringResource(R.string.common_cancel), onClick = { revoking = null }) },
            containerColor = c.surface,
        )
    }
}

private val TOOL_COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()
