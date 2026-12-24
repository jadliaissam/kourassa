package online.kourassa.app.ui.prof

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.unit.dp
import java.text.SimpleDateFormat
import java.util.Calendar
import java.util.Date
import java.util.Locale
import java.util.TimeZone
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.ChatApi
import online.kourassa.app.api.ChatDecisionInput
import online.kourassa.app.api.ChatMessage
import online.kourassa.app.api.ChatPlace
import online.kourassa.app.api.ChatRecentDecision
import online.kourassa.app.api.ChatReport
import online.kourassa.app.api.ChatReportDecision
import online.kourassa.app.api.ChatReportReview
import online.kourassa.app.api.ChatSettingsBody
import online.kourassa.app.api.ChatWarnText
import online.kourassa.app.api.Member
import online.kourassa.app.api.ModerationApi
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.chat.ChatConversation
import online.kourassa.app.ui.chat.ChatSearchPanel
import online.kourassa.app.ui.chat.ChatSheet
import online.kourassa.app.ui.chat.UnreadBadge
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLiveRefresh
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Avatar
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
import online.kourassa.app.ui.kit.StatTile
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.kit.TonalButton
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Radii
import online.kourassa.app.ui.theme.Tone

// The class discussion's moderation for its owner (web ClassChat.tsx,
// DiscussionDetails.tsx, DiscussionReports.tsx, chat-reports-api.ts):
// the two switches, the reports queue with each report's review and
// decision, the recent decisions and the members' mute.

private val MOD_COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

private val MOD_EVENTS = arrayOf("chat.*", "membership.changed")

/** The refusals of a decision (web DECISION_ERRORS). */
private val DECISION_ERRORS = mapOf(
    "already_handled" to R.string.chat_review_error_alreadyHandled,
    "chat_disabled" to R.string.chat_review_error_chatDisabled,
    "author_unavailable" to R.string.chat_review_error_authorUnavailable,
    "invalid_decision" to R.string.chat_review_error_invalidDecision,
    "invalid_until" to R.string.chat_review_error_invalidUntil,
    "invalid_body" to R.string.chat_error_body,
    "class_read_only" to R.string.chat_error_readOnly,
    "not_found" to R.string.chat_error_notFound,
)

/** The switches' and the mute's refusals. */
private val SETTINGS_ERRORS = mapOf(
    "class_read_only" to R.string.class_error_readOnly,
    "member_not_found" to R.string.chat_mute_unknown,
    "not_found" to R.string.chat_mute_unknown,
    "chat_disabled" to R.string.chat_error_disabled,
    "invalid_until" to R.string.chat_review_error_invalidUntil,
)

private fun reportKindLabel(kind: String) = when (kind) {
    "disrespectful" -> R.string.chat_report_kind_disrespectful
    "spam" -> R.string.chat_report_kind_spam
    "cheating" -> R.string.chat_report_kind_cheating
    "personal_data" -> R.string.chat_report_kind_personal_data
    else -> R.string.chat_report_kind_other
}

private fun decisionBadge(kind: String) = when (kind) {
    "delete" -> R.string.chat_review_badge_delete to Tone.Danger
    "mute" -> R.string.chat_review_badge_mute to Tone.Accent
    "warn" -> R.string.chat_review_badge_warn to Tone.Warning
    else -> R.string.chat_review_badge_dismiss to Tone.Neutral
}

/** "Salma Bennani" as "Salma B." (web shortName). */
private fun shortName(name: String): String {
    val parts = name.trim().split(Regex("\\s+")).filter { it.isNotEmpty() }
    if (parts.isEmpty()) return ""
    if (parts.size == 1) return parts[0]
    val last = parts.last()
    return parts[0] + " " + last.substring(0, last.offsetByCodePoints(0, 1)) + "."
}

private fun firstName(name: String) = name.trim().split(Regex("\\s+")).firstOrNull().orEmpty()

private fun iso(d: Date): String = SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss'Z'", Locale.ROOT).apply { timeZone = TimeZone.getTimeZone("UTC") }.format(d)

/** The end of a mute asked for (web muteUntil): 24 h or 7 days from now, or the start of the day after a chosen day in the org's zone. */
private fun muteUntil(choice: String, day: String, zone: String?): String? {
    val now = System.currentTimeMillis()
    return when (choice) {
        "h24" -> iso(Date(now + 24 * 3_600_000L))
        "d7" -> iso(Date(now + 7 * 24 * 3_600_000L))
        else -> {
            if (!Regex("""\d{4}-\d{2}-\d{2}""").matches(day.trim())) return null
            val tz = zone?.let { TimeZone.getTimeZone(it) } ?: TimeZone.getDefault()
            val d = runCatching { SimpleDateFormat("yyyy-MM-dd", Locale.ROOT).apply { timeZone = tz; isLenient = false }.parse(day.trim()) }.getOrNull() ?: return null
            iso(Calendar.getInstance(tz).apply { time = d; add(Calendar.DAY_OF_MONTH, 1) }.time)
        }
    }
}

/** A mute's end the server takes (web muteEndOk): in the future, at most 366 days away. */
private fun muteEndOk(end: String?): Boolean {
    val t = Dates.parse(end)?.time ?: return false
    val now = System.currentTimeMillis()
    return t > now && t <= now + 366 * 86_400_000L
}

private sealed interface ModScreen {
    data class Review(val reportId: String) : ModScreen
    data class Thread(val messageId: String) : ModScreen
}

/**
 * The class discussion's moderation (web: the Discussion screen's details
 * and "Signalements"): the switches, the open and handled reports with their
 * review and decision, the recent decisions and the members' mute.
 */
@Composable
fun ProfModerationTab(graph: AppGraph, klass: SchoolClass, readOnly: Boolean) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val api = remember(graph) { ModerationApi(graph.http) }
    val live = rememberLiveRefresh(graph, *MOD_EVENTS)
    val zone = graph.session.account?.activeOrgTimezone
    val chat = rememberLoaded(klass.id, refresh = live) { graph.chatApi.classChat(klass.id) }
    var status by rememberSaveable(klass.id) { mutableStateOf("open") }
    var tick by remember { mutableStateOf(0) }
    var screen by remember(klass.id) { mutableStateOf<ModScreen?>(null) }
    var done by remember { mutableStateOf<String?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    // The reports, page by page ("Plus"): the first page is read again on each event.
    var extra by remember(klass.id, status) { mutableStateOf<List<ChatReport>>(emptyList()) }
    var extraMore by remember(klass.id, status) { mutableStateOf<Boolean?>(null) }
    val reports = rememberLoaded(klass.id, status, tick, refresh = live) { api.reports(klass.id, status) }
    val rows = (reports.value?.reports.orEmpty() + extra).distinctBy { it.id }
    val more = extraMore ?: (reports.value?.more == true)
    val readOnlyNow = readOnly || chat.value?.readOnly?.isNotEmpty() == true

    when (val s = screen) {
        is ModScreen.Review -> {
            val r = rows.firstOrNull { it.id == s.reportId }
            BackHandler { screen = null }
            if (r == null) {
                LaunchedEffect(s) { screen = null }
            } else {
                val next = if (rows.size > 1) rows[(rows.indexOf(r) + 1) % rows.size] else null
                ReportReviewScreen(
                    graph, klass, r,
                    reporters = rows.filter { it.message.id == r.message.id }.map { it.reporter.name }.distinct(),
                    readOnly = readOnlyNow,
                    onBack = { screen = null },
                    onJump = { screen = ModScreen.Thread(it) },
                    onLater = next?.let { n -> { screen = ModScreen.Review(n.id) } },
                    onDecided = { text -> done = text; screen = null; extra = emptyList(); extraMore = null; tick++ },
                )
            }
            return
        }
        is ModScreen.Thread -> {
            BackHandler { screen = null }
            val ch = chat.value?.channels?.firstOrNull { it.kind == "class" }
            Column(Modifier.fillMaxSize()) {
                BackHeader(stringResource(R.string.discussion_allClass), klass.title, onBack = { screen = null })
                if (ch == null) EmptyState(stringResource(R.string.chat_disabled), icon = R.drawable.ic_chat)
                else ChatConversation(
                    graph, ChatPlace.Channel(ch.id), ch.canSend, true, false, chat.value?.reactionEmojis.orEmpty().ifEmpty { ChatApi.DEFAULT_EMOJIS },
                    classId = klass.id, moderator = !readOnlyNow, canPinNew = chat.value?.classEnabled == true, focus = s.messageId,
                )
            }
            return
        }
        null -> Unit
    }

    LoadedContent(chat) { ch ->
        val counts = reports.value?.counts
        LazyColumn(MOD_COLUMN.fillMaxSize().testTag("prof-moderation"), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            done?.let { msg -> item(key = "done") { Banner(msg, Tone.Success, onDismiss = { done = null }) } }
            failure?.let { f -> item(key = "failure") { ErrorText.text(f, SETTINGS_ERRORS)?.let { msg -> Banner(msg, Tone.Danger, onDismiss = { failure = null }) } } }
            item(key = "settings") {
                ChatSettingsCard(ch.classEnabled, ch.dmEnabled, readOnlyNow) { body, okText ->
                    scope.launch {
                        when (val r = api.setSettings(klass.id, body)) {
                            is ApiResult.Ok -> { done = okText(r.value.classEnabled, r.value.dmEnabled); chat.reload() }
                            else -> { failure = r; chat.reload() }
                        }
                    }
                }
            }
            item(key = "reports-title") { SectionTitle(stringResource(R.string.chat_reports_title), Modifier.padding(top = 4.dp)) }
            item(key = "reports-hint") { Text(stringResource(R.string.chat_reports_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
            item(key = "reports-filter") {
                val open = stringResource(R.string.chat_reports_open) + (counts?.let { " · ${it.open}" } ?: "")
                val handled = stringResource(R.string.chat_reports_handled) + (counts?.let { " · ${it.handled}" } ?: "")
                Segmented(listOf("open" to open, "handled" to handled), status, { status = it })
            }
            when {
                reports.value == null && reports.failure != null -> item(key = "reports-error") { Banner(ErrorText.text(reports.failure) ?: "", Tone.Danger) }
                reports.value == null -> item(key = "reports-loading") { Text("…", color = c.fgMuted) }
                rows.isEmpty() -> item(key = "reports-empty") {
                    EmptyState(stringResource(if (status == "open") R.string.chat_reports_emptyOpen else R.string.chat_reports_emptyHandled), icon = R.drawable.ic_alert)
                }
                else -> {
                    items(rows, key = { "r" + it.id }) { r -> ReportCard(r, rows.count { it.message.id == r.message.id }, zone) { screen = ModScreen.Review(r.id) } }
                    if (more) item(key = "reports-more") {
                        GhostButton(stringResource(R.string.chat_dm_more), onClick = {
                            scope.launch {
                                when (val p = api.reports(klass.id, status, rows.lastOrNull()?.id)) {
                                    is ApiResult.Ok -> { extra = extra + p.value.reports; extraMore = p.value.more }
                                    else -> failure = p
                                }
                            }
                        })
                    }
                }
            }
            item(key = "decisions") { RecentDecisionsCard(api, klass.id, live, tick) }
            item(key = "members") { MembersMuteCard(graph, api, klass.id, live, readOnlyNow || !ch.classEnabled, onDone = { done = it }, onError = { failure = it }) }
        }
    }
}

/** The two switches (web DiscussionDetails "Réglages de la discussion") with the status line. */
@Composable
private fun ChatSettingsCard(classOn: Boolean, dmOn: Boolean, readOnly: Boolean, onChange: (ChatSettingsBody, (Boolean, Boolean) -> String) -> Unit) {
    val c = KTheme.colors
    val enabled = stringResource(R.string.chat_enabled)
    val disabled = stringResource(R.string.chat_disabled)
    val dmEnabled = stringResource(R.string.chat_dm_enabled)
    val dmDisabled = stringResource(R.string.chat_dm_disabled)
    KCard(Modifier.fillMaxWidth()) {
        Text(stringResource(R.string.discussion_settings_title), style = MaterialTheme.typography.titleMedium, color = c.fg, modifier = Modifier.semantics { heading() })
        SwitchRow(stringResource(R.string.chat_switch), classOn, !readOnly) { on -> onChange(ChatSettingsBody(classEnabled = on)) { cl, _ -> if (cl) enabled else disabled } }
        Text(stringResource(if (readOnly) R.string.chat_switchReadOnly else R.string.chat_switchHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        SwitchRow(stringResource(R.string.chat_dm_switch), dmOn, !readOnly) { on -> onChange(ChatSettingsBody(dmEnabled = on)) { _, dm -> if (dm) dmEnabled else dmDisabled } }
        Text(stringResource(if (readOnly) R.string.chat_switchReadOnly else R.string.chat_dm_switchHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        val line = when {
            classOn && dmOn -> R.string.discussion_settings_on
            classOn -> R.string.discussion_settings_classOnly
            dmOn -> R.string.discussion_settings_dmOnly
            else -> R.string.discussion_settings_off
        }
        StatusChip(stringResource(line), if (classOn || dmOn) Tone.Success else Tone.Neutral, Modifier.padding(top = 8.dp))
    }
}

@Composable
private fun ReportCard(r: ChatReport, same: Int, zone: String?, onOpen: () -> Unit) {
    val c = KTheme.colors
    val m = r.message
    val name = m.sender?.name ?: stringResource(R.string.chat_accountDeleted)
    KCard(Modifier.fillMaxWidth(), onClick = onOpen, onClickLabel = stringResource(R.string.discussion_reports_examine)) {
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
            Avatar(name, size = 36.dp)
            Column(Modifier.weight(1f)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(name, style = MaterialTheme.typography.titleSmall, color = c.fg, maxLines = 1, modifier = Modifier.weight(1f))
                    Dates.parse(r.createdAt)?.let { Text(Dates.dateTime(it, zone), style = MaterialTheme.typography.labelSmall, color = c.fgMuted) }
                }
                if (m.deleted != null) {
                    Text(stringResource(R.string.chat_deletedUnknown), style = MaterialTheme.typography.bodySmall.copy(fontStyle = FontStyle.Italic), color = c.fgMuted, maxLines = 1)
                } else {
                    Text(tr(R.string.discussion_quote, "text" to m.body.ifEmpty { m.file?.name.orEmpty() }), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, maxLines = 2)
                }
            }
        }
        FlowRow2 {
            StatusChip(stringResource(reportKindLabel(r.kindOrOther)), Tone.Warning)
            Text(trp(R.plurals.chat_reports_cardMeta, same), style = MaterialTheme.typography.labelSmall, color = c.fgMuted, modifier = Modifier.padding(top = 4.dp))
            Dates.parse(r.handledAt)?.let { StatusChip(tr(R.string.chat_reports_handledAt, "date" to Dates.dateTime(it, zone)), Tone.Success) }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun FlowRow2(content: @Composable () -> Unit) {
    FlowRow(Modifier.fillMaxWidth().padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) { content() }
}

/** One report under review (web ReviewPane and ModerationAside): the facts, the message in context, the decision or what was decided, the author's semester. */
@Composable
private fun ReportReviewScreen(
    graph: AppGraph,
    klass: SchoolClass,
    r: ChatReport,
    reporters: List<String>,
    readOnly: Boolean,
    onBack: () -> Unit,
    onJump: (String) -> Unit,
    onLater: (() -> Unit)?,
    onDecided: (String) -> Unit,
) {
    val c = KTheme.colors
    val api = remember(graph) { ModerationApi(graph.http) }
    val zone = graph.session.account?.activeOrgTimezone
    val review = rememberLoaded(klass.id, r.id) { api.review(klass.id, r.id) }
    val m = r.message
    val sender = m.sender?.name ?: stringResource(R.string.chat_accountDeleted)
    val rv = review.value
    val history = rv?.history.orEmpty().filter { it.id != r.id }
    Column(Modifier.fillMaxSize().testTag("prof-report-review")) {
        BackHeader(tr(R.string.chat_review_messageOf, "name" to sender), Dates.parse(m.createdAt)?.let { tr(R.string.chat_review_sub, "when" to Dates.dateTime(it, zone)) }, onBack) {
            StatusChip(stringResource(if (r.handledAt != null) R.string.chat_reports_handled else R.string.chat_reports_open), if (r.handledAt != null) Tone.Success else Tone.Warning)
        }
        LazyColumn(MOD_COLUMN.weight(1f), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            item(key = "facts") {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    StatTile(stringResource(reportKindLabel(r.kindOrOther)), stringResource(R.string.chat_review_kind), Modifier.weight(1f))
                    StatTile(reporters.joinToString(", ") { shortName(it) }, stringResource(R.string.chat_review_reporters), Modifier.weight(1f))
                    StatTile(
                        when {
                            rv == null -> "…"
                            history.isEmpty() -> stringResource(R.string.chat_review_noHistory)
                            else -> trp(R.plurals.chat_review_historyCount, history.size)
                        },
                        stringResource(R.string.chat_review_history),
                        Modifier.weight(1f),
                    )
                }
            }
            item(key = "context") {
                KCard(Modifier.fillMaxWidth()) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(stringResource(R.string.chat_review_context), style = MaterialTheme.typography.labelMedium, color = c.fgMuted, modifier = Modifier.weight(1f))
                        GhostButton(stringResource(R.string.chat_reports_jumpInChat), onClick = { onJump(m.id) })
                    }
                    when {
                        rv == null && review.failure != null -> Banner(ErrorText.text(review.failure) ?: "", Tone.Danger)
                        rv == null -> Text("…", color = c.fgMuted)
                        else -> rv.context.messages.asReversed().forEach { x -> ContextRow(x, x.id == rv.context.target, zone) }
                    }
                    r.detailsText.takeIf { it.isNotEmpty() }?.let { d ->
                        Text(tr(R.string.chat_review_note, "name" to firstName(r.reporter.name), "text" to d), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 8.dp))
                    }
                }
            }
            item(key = "decision") {
                if (r.handledAt != null) DecisionSummary(r.decision, r.handledAt, zone)
                else DecisionForm(graph, klass, r, rv, readOnly, onLater, onDecided)
            }
            item(key = "aside") { AuthorAside(rv, review.loading && rv == null) }
        }
    }
}

@Composable
private fun ContextRow(x: ChatMessage, target: Boolean, zone: String?) {
    val c = KTheme.colors
    val name = x.sender?.name ?: stringResource(R.string.chat_accountDeleted)
    Row(
        Modifier.fillMaxWidth().padding(top = 8.dp)
            .background(if (target) c.warningSubtle else androidx.compose.ui.graphics.Color.Transparent, Radii.Small)
            .padding(if (target) 8.dp else 0.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Avatar(name, size = 28.dp)
        Column(Modifier.weight(1f)) {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(name, style = MaterialTheme.typography.labelLarge, color = if (target) c.fg else c.fgMuted)
                Dates.parse(x.createdAt)?.let { Text(Dates.time(it, zone), style = MaterialTheme.typography.labelSmall, color = c.fgMuted) }
            }
            if (x.deleted != null) Text(stringResource(R.string.chat_deletedUnknown), style = MaterialTheme.typography.bodySmall.copy(fontStyle = FontStyle.Italic), color = c.fgMuted)
            else Text(x.body.ifEmpty { x.file?.name.orEmpty() }, style = if (target) MaterialTheme.typography.bodyLarge else MaterialTheme.typography.bodySmall, color = if (target) c.fg else c.fgMuted)
        }
    }
}

/** A handled report: what was decided, with the end of a mute as applied. */
@Composable
private fun DecisionSummary(d: ChatReportDecision?, handledAt: String, zone: String?) {
    val c = KTheme.colors
    val kind = d?.kind ?: "dismiss"
    KCard(Modifier.fillMaxWidth()) {
        Text(stringResource(R.string.chat_review_decided), style = MaterialTheme.typography.titleSmall, color = c.fg)
        FlowRow2 {
            val (label, tone) = decisionBadge(kind)
            StatusChip(stringResource(label), tone)
            if (d?.warned == true) StatusChip(stringResource(R.string.chat_review_warnedToo), Tone.Warning)
            Dates.parse(d?.at ?: handledAt)?.let { Text(Dates.dateTime(it, zone), style = MaterialTheme.typography.labelSmall, color = c.fgMuted, modifier = Modifier.padding(top = 4.dp)) }
        }
        if (kind == "mute") {
            val until = Dates.parse(d?.muteUntil)
            Text(
                if (until != null) tr(R.string.chat_review_muteUntil, "date" to Dates.dateTime(until, zone)) else stringResource(R.string.chat_review_muteNoEnd),
                style = MaterialTheme.typography.bodyMedium, color = c.fg, modifier = Modifier.padding(top = 6.dp),
            )
        }
    }
}

/** The decision (web DecisionForm and useDecision): delete (confirmed), warn, mute (24 h, 7 days or a day) or dismiss, with an optional warning. */
@Composable
private fun DecisionForm(
    graph: AppGraph,
    klass: SchoolClass,
    r: ChatReport,
    review: ChatReportReview?,
    readOnly: Boolean,
    onLater: (() -> Unit)?,
    onDecided: (String) -> Unit,
) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val api = remember(graph) { ModerationApi(graph.http) }
    val zone = graph.session.account?.activeOrgTimezone
    val m = r.message
    // The owner's own message has no author to mute or warn; a gone author cannot be either.
    val authorOk = review != null && review.author != null && m.sender?.role != "professor"
    var decision by remember(r.id) { mutableStateOf("delete") }
    var choice by remember(r.id) { mutableStateOf("h24") }
    var day by remember(r.id) { mutableStateOf("") }
    var alsoWarn by remember(r.id) { mutableStateOf(false) }
    val authorName = review?.author?.name ?: m.sender?.name.orEmpty()
    val quote = if (m.deleted != null) "" else m.body.replace(Regex("""\s+"""), " ").trim().ifEmpty { m.file?.name.orEmpty() }.take(140)
    val defaultWarn = if (quote.isNotEmpty()) tr(R.string.chat_review_warnText, "name" to firstName(authorName), "quote" to quote)
    else tr(R.string.chat_review_warnTextNoQuote, "name" to firstName(authorName), "quote" to quote)
    var text by remember(r.id) { mutableStateOf<String?>(null) }
    val warnText = text ?: defaultWarn
    var busy by remember { mutableStateOf(false) }
    var confirming by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val untilOk = choice != "date" || muteEndOk(muteUntil("date", day, zone))
    val sendsWarning = decision == "warn" || (alsoWarn && authorOk)
    val needsAuthor = decision == "mute" || sendsWarning
    val invalid = (decision == "mute" && !untilOk) || (sendsWarning && (warnText.isBlank() || warnText.codePointCount(0, warnText.length) > ModerationApi.WARN_MAX)) || (needsAuthor && !authorOk)
    val disabled = readOnly || busy || invalid
    val doneDelete = stringResource(R.string.chat_review_done_delete)
    val doneWarn = stringResource(R.string.chat_review_done_warn)
    val doneDismiss = stringResource(R.string.chat_review_done_dismiss)
    val doneMuteNoEnd = stringResource(R.string.chat_review_done_muteNoEnd)
    val doneMuteUntil = stringResource(R.string.chat_review_done_muteUntil)
    val apply: () -> Unit = {
        val end = if (decision == "mute") muteUntil(choice, day, zone) else null
        if (decision == "mute" && !muteEndOk(end)) {
            failure = ApiResult.HttpError(400, "invalid_until", "invalid until")
        } else {
            val input = ChatDecisionInput(decision, end, if (sendsWarning) ChatWarnText(warnText.trim()) else null)
            busy = true
            scope.launch {
                val res = api.decide(klass.id, r.id, input)
                busy = false
                confirming = false
                when (res) {
                    is ApiResult.Ok -> {
                        val d = res.value.decision
                        onDecided(
                            when (d.kind) {
                                "delete" -> doneDelete
                                "warn" -> doneWarn
                                "mute" -> Dates.parse(d.muteUntil)?.let { online.kourassa.app.i18n.Strings.fill(doneMuteUntil, "date" to Dates.dateTime(it, zone)) } ?: doneMuteNoEnd
                                else -> doneDismiss
                            },
                        )
                    }
                    else -> failure = res
                }
            }
        }
    }
    KCard(Modifier.fillMaxWidth()) {
        Text(stringResource(R.string.chat_review_decision), style = MaterialTheme.typography.titleSmall, color = c.fg, modifier = Modifier.semantics { heading() })
        Column(Modifier.selectableGroup().padding(top = 6.dp)) {
            DecisionOption("delete", decision, stringResource(R.string.chat_review_delete), stringResource(R.string.chat_review_delete_desc), !readOnly) { decision = it }
            DecisionOption("warn", decision, stringResource(R.string.chat_review_warn), stringResource(R.string.chat_review_warn_desc), !readOnly && authorOk) { decision = it }
            val muteTitle = when (choice) {
                "d7" -> R.string.chat_review_mute_title_d7
                "date" -> R.string.chat_review_mute_title_date
                else -> R.string.chat_review_mute_title_h24
            }
            DecisionOption("mute", decision, stringResource(muteTitle), stringResource(R.string.chat_review_mute_desc), !readOnly && authorOk) { decision = it }
            DecisionOption("dismiss", decision, stringResource(R.string.chat_review_dismiss), stringResource(R.string.chat_review_dismiss_desc), !readOnly) { decision = it }
        }
        if (review != null && !authorOk) {
            Text(stringResource(if (m.sender?.role == "professor") R.string.chat_review_ownMessage else R.string.chat_review_error_authorUnavailable), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        }
        if (decision == "mute") {
            Column(Modifier.fillMaxWidth().padding(top = 8.dp).background(c.surfaceSunken, Radii.Control).padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(R.string.chat_review_muteDuration), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                Segmented(
                    listOf("h24" to stringResource(R.string.chat_review_mute_h24), "d7" to stringResource(R.string.chat_review_mute_d7), "date" to stringResource(R.string.chat_review_mute_date)),
                    choice, { choice = it },
                )
                if (choice == "date") {
                    KTextField(
                        day, { day = it.take(10) }, stringResource(R.string.chat_review_mute_until),
                        hint = "YYYY-MM-DD",
                        error = if (day.isNotEmpty() && !untilOk) stringResource(R.string.chat_review_error_invalidUntil) else null,
                    )
                }
                Text(stringResource(R.string.chat_review_mute_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
        }
        if (sendsWarning) {
            KTextField(
                warnText, { if (it.length <= ModerationApi.WARN_MAX) text = it }, stringResource(R.string.chat_review_warnLabel),
                Modifier.fillMaxWidth().padding(top = 8.dp), hint = stringResource(R.string.chat_review_warnHint), singleLine = false, minLines = 4,
            )
        }
        if (decision != "warn" && authorOk) {
            Row(
                Modifier.fillMaxWidth().heightIn(min = 48.dp).selectable(alsoWarn, enabled = !readOnly, role = Role.Checkbox) { alsoWarn = !alsoWarn },
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Checkbox(checked = alsoWarn, onCheckedChange = null, enabled = !readOnly)
                Text(stringResource(R.string.chat_review_alsoWarn), style = MaterialTheme.typography.bodyMedium, color = c.fg, modifier = Modifier.padding(start = 8.dp))
            }
        }
        if (readOnly) Banner(stringResource(R.string.chat_review_readOnly), Tone.Neutral, Modifier.padding(top = 8.dp))
        ErrorText.text(failure, DECISION_ERRORS)?.let { Banner(it, Tone.Danger, Modifier.padding(top = 8.dp), onDismiss = { failure = null }) }
        Row(Modifier.fillMaxWidth().padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End)) {
            SecondaryButton(stringResource(R.string.chat_review_later), onClick = { onLater?.invoke() }, enabled = onLater != null)
            PrimaryButton(stringResource(R.string.chat_review_apply), onClick = { if (decision == "delete") confirming = true else apply() }, enabled = !disabled, loading = busy && !confirming)
        }
    }
    if (confirming) {
        AlertDialog(
            onDismissRequest = { if (!busy) confirming = false },
            title = { Text(stringResource(R.string.chat_deleteOtherTitle)) },
            text = { Text(tr(R.string.chat_deleteOtherBody, "name" to authorName)) },
            confirmButton = { DangerButton(stringResource(R.string.chat_review_delete), onClick = { apply() }, loading = busy) },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { confirming = false }, enabled = !busy) },
            containerColor = c.surface,
        )
    }
}

@Composable
private fun DecisionOption(value: String, selected: String, title: String, desc: String, enabled: Boolean, onSelect: (String) -> Unit) {
    val c = KTheme.colors
    Row(
        Modifier.fillMaxWidth().heightIn(min = 56.dp).selectable(value == selected, enabled = enabled, role = Role.RadioButton) { onSelect(value) }.padding(vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        RadioButton(selected = value == selected, onClick = null, enabled = enabled)
        Column(Modifier.weight(1f).padding(start = 8.dp)) {
            Text(title, style = MaterialTheme.typography.bodyLarge, color = if (enabled) (if (value == "delete") c.dangerFg else c.fg) else c.fgSubtle)
            Text(desc, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        }
    }
}

/** The author's semester (web ModerationAside): the stats and her other reports. */
@Composable
private fun AuthorAside(review: ChatReportReview?, loading: Boolean) {
    val c = KTheme.colors
    KCard(Modifier.fillMaxWidth()) {
        Text(stringResource(R.string.chat_review_semester), style = MaterialTheme.typography.titleSmall, color = c.fg, modifier = Modifier.semantics { heading() })
        when {
            loading -> Text("…", color = c.fgMuted)
            review == null -> Unit
            review.author == null -> Text(stringResource(R.string.chat_review_authorGone), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            else -> {
                Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                    Avatar(review.author.name, size = 34.dp)
                    Column {
                        Text(review.author.name, style = MaterialTheme.typography.titleSmall, color = c.fg)
                        review.stats?.let { Text(it.semester, style = MaterialTheme.typography.labelSmall, color = c.fgMuted) }
                    }
                }
                review.stats?.let { s ->
                    Row(Modifier.fillMaxWidth().padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        StatTile(s.reports.toString(), stringResource(R.string.chat_review_stat_reports), Modifier.weight(1f))
                        StatTile((s.deleted + s.muted + s.warned + s.dismissed).toString(), stringResource(R.string.chat_review_stat_handled), Modifier.weight(1f))
                    }
                    listOf(
                        R.string.chat_review_stat_messages to s.messages,
                        R.string.chat_review_stat_deleted to s.deleted,
                        R.string.chat_review_stat_muted to s.muted,
                        R.string.chat_review_stat_warned to s.warned,
                        R.string.chat_review_stat_dismissed to s.dismissed,
                    ).forEach { (label, n) ->
                        Row(Modifier.fillMaxWidth().padding(top = 4.dp)) {
                            Text(stringResource(label), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.weight(1f))
                            Text(n.toString(), style = MaterialTheme.typography.bodySmall, color = c.fg)
                        }
                    }
                }
                val others = review.history.filter { it.id != review.report.id }
                if (others.isNotEmpty()) {
                    Text(stringResource(R.string.chat_review_history), style = MaterialTheme.typography.labelLarge, color = c.fg, modifier = Modifier.padding(top = 12.dp))
                    others.forEach { h ->
                        Row(Modifier.fillMaxWidth().padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                            val d = h.decision
                            if (d != null) decisionBadge(d.kind).let { (l, t) -> StatusChip(stringResource(l), t) }
                            else StatusChip(stringResource(R.string.chat_reports_open), Tone.Warning)
                            Column(Modifier.weight(1f)) {
                                Text(stringResource(reportKindLabel(h.kind)), style = MaterialTheme.typography.bodySmall, color = c.fg)
                                Dates.parse(h.createdAt)?.let { Text(Dates.shortDay(it, null), style = MaterialTheme.typography.labelSmall, color = c.fgMuted) }
                            }
                        }
                    }
                }
            }
        }
    }
}

/** The recent decisions (web "Décisions récentes"), "Voir plus" pages them. */
@Composable
private fun RecentDecisionsCard(api: ModerationApi, classId: String, live: Int, tick: Int) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val first = rememberLoaded(classId, tick, refresh = live) { api.decisions(classId) }
    var extra by remember(classId, tick, live) { mutableStateOf<List<ChatRecentDecision>>(emptyList()) }
    var extraMore by remember(classId, tick, live) { mutableStateOf<Boolean?>(null) }
    var busy by remember { mutableStateOf(false) }
    val rows = (first.value?.decisions.orEmpty() + extra).distinctBy { it.reportId }
    val more = extraMore ?: (first.value?.more == true)
    KCard(Modifier.fillMaxWidth()) {
        Text(stringResource(R.string.chat_review_recent), style = MaterialTheme.typography.titleMedium, color = c.fg, modifier = Modifier.semantics { heading() })
        when {
            first.value == null && first.failure != null -> Banner(ErrorText.text(first.failure) ?: "", Tone.Danger)
            first.value == null -> Text("…", color = c.fgMuted)
            rows.isEmpty() -> Text(stringResource(R.string.chat_review_recentEmpty), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 4.dp))
            else -> rows.forEach { d ->
                Row(Modifier.fillMaxWidth().padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    decisionBadge(d.decision.kind).let { (l, t) -> StatusChip(stringResource(l), t) }
                    Column(Modifier.weight(1f)) {
                        val who = d.author?.let { shortName(it.name) } ?: stringResource(R.string.chat_accountDeleted)
                        Text(tr(R.string.chat_review_recentLine, "name" to who, "kind" to stringResource(reportKindLabel(d.kind))), style = MaterialTheme.typography.bodySmall, color = c.fg)
                        Dates.parse(d.decision.at)?.let { Text(Dates.shortDay(it, null), style = MaterialTheme.typography.labelSmall, color = c.fgMuted) }
                    }
                }
            }
        }
        if (more && rows.isNotEmpty()) {
            GhostButton(stringResource(R.string.chat_review_recentMore), enabled = !busy, onClick = {
                val last = rows.last()
                busy = true
                scope.launch {
                    val r = api.decisions(classId, last.decision.at, last.reportId)
                    if (r is ApiResult.Ok) {
                        extra = extra + r.value.decisions
                        extraMore = r.value.more
                    }
                    busy = false
                }
            })
        }
    }
}

/** The members' mute (web Students "Rendre muet" / "Rétablir l'écriture"): a muted student reads the class channel without writing. */
@Composable
private fun MembersMuteCard(graph: AppGraph, api: ModerationApi, classId: String, live: Int, disabled: Boolean, onDone: (String) -> Unit, onError: (ApiResult<*>) -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var tick by remember { mutableStateOf(0) }
    val members = rememberLoaded(classId, tick, refresh = live) { graph.profApi.allMembers(classId) }
    var confirm by remember { mutableStateOf<Member?>(null) }
    var busy by remember { mutableStateOf<String?>(null) }
    val doneOn = stringResource(R.string.chat_mute_done)
    val doneOff = stringResource(R.string.chat_mute_undone)
    fun set(mb: Member, muted: Boolean) {
        busy = mb.id
        scope.launch {
            when (val r = api.setMute(classId, mb.id, muted)) {
                is ApiResult.Ok -> { onDone(online.kourassa.app.i18n.Strings.fill(if (muted) doneOn else doneOff, "name" to mb.displayName)); tick++ }
                else -> onError(r)
            }
            busy = null
        }
    }
    KCard(Modifier.fillMaxWidth().testTag("prof-moderation-members"), contentPadding = PaddingValues(vertical = 12.dp)) {
        Text(stringResource(R.string.mod_members_title), style = MaterialTheme.typography.titleMedium, color = c.fg, modifier = Modifier.padding(horizontal = 16.dp).semantics { heading() })
        Text(stringResource(if (disabled) R.string.profile_sensitive_muteOff else R.string.mod_members_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp))
        val list = members.value.orEmpty().filter { it.status == "active" }.sortedBy { it.displayName.lowercase() }
        when {
            members.value == null && members.failure != null -> Banner(ErrorText.text(members.failure) ?: "", Tone.Danger, Modifier.padding(horizontal = 16.dp))
            members.value == null -> Text("…", color = c.fgMuted, modifier = Modifier.padding(horizontal = 16.dp))
            list.isEmpty() -> Text(stringResource(R.string.mod_members_empty), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(horizontal = 16.dp))
            else -> list.forEach { mb ->
                val muted = mb.chatMutedAt != null
                ListRow(
                    mb.displayName,
                    subtitle = if (muted) stringResource(R.string.students_chatMuted) else null,
                    icon = R.drawable.ic_person,
                    trailing = {
                        if (muted) TonalButton(stringResource(R.string.students_menu_unmute), onClick = { set(mb, false) }, enabled = !disabled && busy == null)
                        else TonalButton(stringResource(R.string.students_mute), onClick = { confirm = mb }, enabled = !disabled && busy == null)
                    },
                )
            }
        }
    }
    confirm?.let { mb ->
        AlertDialog(
            onDismissRequest = { confirm = null },
            title = { Text(tr(R.string.chat_mute_on, "name" to mb.displayName)) },
            text = { Text(tr(R.string.mod_mute_body, "name" to mb.displayName)) },
            confirmButton = { DangerButton(stringResource(R.string.students_mute), onClick = { confirm = null; set(mb, true) }) },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { confirm = null }) },
            containerColor = c.surface,
        )
    }
}

private data class DiscussionOpenDm(val channelId: String, val name: String, val draft: String? = null, val focus: String? = null)

/**
 * The class discussion for its owner with everything the web's Discussion
 * screen offers (web ClassChat.tsx): the class channel (moderation, pins,
 * search, shared files, "Répondre en privé"), the private conversations with
 * a new one, and the class-wide search. A drop-in for ProfDiscussionTab.
 */
@Composable
fun ProfClassDiscussion(graph: AppGraph, klass: SchoolClass, live: Int, readOnly: Boolean) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val chat = rememberLoaded(klass.id, refresh = live) { graph.chatApi.classChat(klass.id) }
    val dms = rememberLoaded(klass.id, refresh = live) { graph.profApi.dms(klass.id) }
    val members = rememberLoaded(klass.id, refresh = live) { graph.profApi.allMembers(klass.id) }
    val byAccount = members.value.orEmpty().filter { it.status == "active" }.associateBy { it.accountId }
    var dmTab by rememberSaveable(klass.id) { mutableStateOf(false) }
    var open by remember(klass.id) { mutableStateOf<DiscussionOpenDm?>(null) }
    var focus by remember(klass.id) { mutableStateOf<String?>(null) }
    var searching by remember { mutableStateOf(false) }
    var newDm by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val quoteFmt = stringResource(R.string.discussion_quote)
    val ch = chat.value
    val readOnlyNow = readOnly || ch?.readOnly?.isNotEmpty() == true
    val dmsOn = ch?.dmEnabled == true && !readOnlyNow
    val emojis = ch?.reactionEmojis.orEmpty().ifEmpty { ChatApi.DEFAULT_EMOJIS }
    fun openWith(memberId: String, name: String, draft: String?) {
        scope.launch {
            when (val r = graph.chatApi.openDmWith(klass.id, memberId)) {
                is ApiResult.Ok -> { open = DiscussionOpenDm(r.value.id, name, draft); newDm = false }
                else -> failure = r
            }
        }
    }
    val search = @Composable {
        if (searching) {
            ChatSheet(onDismiss = { searching = false }) {
                ChatSearchPanel(
                    graph, klass.id,
                    onJump = { channelId, messageId ->
                        searching = false
                        val classCh = ch?.channels?.firstOrNull { it.kind == "class" }
                        if (channelId == classCh?.id) {
                            open = null; dmTab = false; focus = messageId
                        } else {
                            val name = dms.value?.dms?.firstOrNull { it.channelId == channelId }?.name.orEmpty()
                            open = DiscussionOpenDm(channelId, name, focus = messageId)
                        }
                    },
                    onOpenDm = { channelId, name -> searching = false; open = DiscussionOpenDm(channelId, name) },
                )
            }
        }
    }
    open?.let { o ->
        BackHandler { open = null; dms.reload() }
        Column(Modifier.fillMaxSize().testTag("prof-dm")) {
            BackHeader(tr(R.string.chat_dm_with, "name" to o.name), null, onBack = { open = null; dms.reload() }) {
                IconButton(onClick = { searching = true }) { Icon(painterResource(R.drawable.ic_search), stringResource(R.string.discussion_search_open), tint = c.fgMuted) }
            }
            ChatConversation(
                graph, ChatPlace.Channel(o.channelId), dmsOn, false, false, emojis,
                disabledNotice = when {
                    ch?.readOnly == "class_archived" -> stringResource(R.string.chat_readOnly_archived)
                    readOnlyNow -> stringResource(if (graph.session.account?.impersonating == true) R.string.chat_readOnly_impersonation else R.string.chat_readOnly_class)
                    ch?.dmEnabled != true -> stringResource(R.string.chat_dm_offNotice)
                    else -> null
                },
                classId = klass.id, moderator = !readOnlyNow, focus = o.focus, draft = o.draft,
                onFocusDone = { open = o.copy(focus = null) },
            )
        }
        search()
        return
    }
    LoadedContent(chat) { cc ->
        val classChannel = cc.channels.firstOrNull { it.kind == "class" }
        Column(Modifier.fillMaxSize().testTag("prof-discussion")) {
            Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                Segmented(
                    listOf(false to stringResource(R.string.discussion_allClass), true to stringResource(R.string.chat_dm_list)),
                    dmTab, { dmTab = it }, Modifier.weight(1f),
                )
                IconButton(onClick = { searching = true }) { Icon(painterResource(R.drawable.ic_search), stringResource(R.string.discussion_search_field), tint = c.fgMuted) }
                if (dmsOn) IconButton(onClick = { newDm = true }) { Icon(painterResource(R.drawable.ic_add), stringResource(R.string.discussion_newDm), tint = c.fgMuted) }
            }
            ErrorText.text(failure, online.kourassa.app.ui.chat.CHAT_ERRORS)?.let { Banner(it, Tone.Danger, Modifier.padding(horizontal = 12.dp), onDismiss = { failure = null }) }
            if (dmTab) {
                val list = dms.value?.dms.orEmpty()
                if (!cc.dmEnabled) Banner(stringResource(R.string.chat_dm_offList), Tone.Neutral, Modifier.padding(horizontal = 12.dp))
                if (list.isEmpty()) {
                    EmptyState(stringResource(R.string.chat_dm_empty), body = stringResource(R.string.chat_dm_hint), icon = R.drawable.ic_chat)
                } else {
                    LazyColumn(Modifier.fillMaxSize()) {
                        items(list, key = { it.channelId }) { d ->
                            ListRow(
                                d.name,
                                subtitle = Dates.parse(d.lastMessageAt)?.let { Dates.dateTime(it, null) },
                                icon = R.drawable.ic_person,
                                trailing = { if (d.unread > 0) UnreadBadge(d.unread) },
                                onClick = { open = DiscussionOpenDm(d.channelId, d.name) },
                            )
                        }
                    }
                }
            } else if (classChannel != null) {
                ChatConversation(
                    graph, ChatPlace.Channel(classChannel.id), classChannel.canSend, true, false, emojis,
                    disabledNotice = when {
                        cc.readOnly == "class_archived" -> stringResource(R.string.chat_readOnly_archived)
                        readOnlyNow -> stringResource(if (graph.session.account?.impersonating == true) R.string.chat_readOnly_impersonation else R.string.chat_readOnly_class)
                        !cc.classEnabled -> stringResource(R.string.chat_offNotice)
                        else -> null
                    },
                    classId = klass.id,
                    moderator = !readOnlyNow,
                    canPinNew = cc.classEnabled,
                    focus = focus,
                    onFocusDone = { focus = null },
                    onReplyPrivate = if (dmsOn) ({ m: ChatMessage ->
                        val mb = m.sender?.let { byAccount[it.id] }
                        if (mb != null) {
                            val t = m.body.replace(Regex("""\s+"""), " ").trim().ifEmpty { m.file?.name.orEmpty() }
                            val quote = online.kourassa.app.i18n.Strings.fill(quoteFmt, "text" to (if (t.length > 140) t.take(139) + "…" else t)) + "\n"
                            openWith(mb.id, m.sender?.name.orEmpty(), quote)
                        }
                    }) else null,
                )
            } else {
                EmptyState(stringResource(R.string.chat_disabled), icon = R.drawable.ic_chat)
            }
        }
    }
    search()
    if (newDm) NewDmDialog(members.value.orEmpty().filter { it.status == "active" }, onDismiss = { newDm = false }, onPick = { openWith(it.id, it.displayName, null) })
}

/** "Nouveau message privé": a student of the class, searched by name. */
@Composable
private fun NewDmDialog(members: List<Member>, onDismiss: () -> Unit, onPick: (Member) -> Unit) {
    val c = KTheme.colors
    var q by remember { mutableStateOf("") }
    val shown = members.filter { q.isBlank() || it.displayName.contains(q.trim(), ignoreCase = true) }.sortedBy { it.displayName.lowercase() }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.discussion_newDm_title)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                KTextField(q, { q = it.take(100) }, stringResource(R.string.discussion_newDm_search), Modifier.fillMaxWidth())
                if (shown.isEmpty()) Text(stringResource(R.string.discussion_newDm_empty), color = c.fgMuted)
                LazyColumn(Modifier.fillMaxWidth().heightIn(max = 360.dp)) {
                    items(shown, key = { it.id }) { mb ->
                        Row(
                            Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable { onPick(mb) }.padding(vertical = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Avatar(mb.displayName, size = 32.dp)
                            Text(mb.displayName, style = MaterialTheme.typography.bodyLarge, color = c.fg)
                        }
                    }
                }
            }
        },
        confirmButton = { GhostButton(stringResource(R.string.common_close), onClick = onDismiss) },
        containerColor = c.surface,
    )
}
