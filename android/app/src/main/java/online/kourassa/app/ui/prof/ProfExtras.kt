package online.kourassa.app.ui.prof

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.AnnouncementInput
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.ChatApi
import online.kourassa.app.api.ChatPlace
import online.kourassa.app.api.Choice
import online.kourassa.app.api.GroupInfo
import online.kourassa.app.api.ProfAnnouncement
import online.kourassa.app.api.ProfApi
import online.kourassa.app.api.RiskFlag
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.chat.ChatConversation
import online.kourassa.app.ui.chat.UnreadBadge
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
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.Segmented
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.markdown.Markdown
import online.kourassa.app.ui.student.Picker
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone

private val COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

/** The class's announcements (web: the Announcements tab): published and scheduled, new, edit and delete. */
@Composable
fun ProfAnnouncementsTab(graph: AppGraph, klass: SchoolClass, groups: List<GroupInfo>, live: Int, readOnly: Boolean) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val zone = graph.session.account?.activeOrgTimezone
    val page = rememberLoaded(klass.id, refresh = live) { graph.profApi.announcements(klass.id) }
    var editing by remember { mutableStateOf<ProfAnnouncement?>(null) }
    var creating by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf<ProfAnnouncement?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    LoadedContent(page) { p ->
      online.kourassa.app.ui.kit.FabBox(if (readOnly) null else stringResource(R.string.announcements_new), onFab = { creating = true }) {
        LazyColumn(Modifier.fillMaxSize().testTag("prof-announcements"), contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 96.dp), verticalArrangement = Arrangement.spacedBy(12.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            item(key = "err") { ErrorText.text(failure, ProfApi.ANNOUNCEMENT_ERRORS)?.let { Banner(it, Tone.Danger, COLUMN) } }
            if (p.announcements.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.announcements_empty), body = stringResource(R.string.announcements_emptyHint), icon = R.drawable.ic_chat) }
            items(p.announcements, key = { it.id }) { a ->
                KCard(COLUMN) {
                    val at = Dates.parse(a.publishedAt ?: a.publishAt)?.let { Dates.dateTime(it, zone) }.orEmpty()
                    val whenText = if (a.state == "scheduled") tr(R.string.announcements_scheduledFor, "date" to at) else at
                    val meta = listOfNotNull(whenText, a.group?.name ?: stringResource(R.string.attendance_wholeClass), if (a.editedAt != null) stringResource(R.string.announcements_edited) else null).joinToString(" · ")
                    Row(Modifier.padding(bottom = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        online.kourassa.app.ui.kit.IconTile(R.drawable.ic_chat, if (a.state == "scheduled") Tone.Neutral else Tone.Brand)
                        Column(Modifier.weight(1f)) {
                            Text(a.title, style = MaterialTheme.typography.titleMedium, color = c.fg)
                            Text(meta, style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                        }
                        if (a.state == "scheduled") StatusChip(stringResource(R.string.announcements_state_scheduled), Tone.Brand)
                    }
                    Markdown(a.bodyMd)
                    if (!readOnly) {
                        Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            GhostButton(stringResource(R.string.common_edit), onClick = { editing = a })
                            GhostButton(stringResource(R.string.common_delete), onClick = { deleting = a })
                        }
                    }
                }
            }
        }
      }
    }
    if (creating || editing != null) {
        val current = editing
        AnnouncementEditor(current, groups, zone, onDismiss = { creating = false; editing = null }) { input ->
            scope.launch {
                when (val r = graph.profApi.saveAnnouncement(klass.id, current?.id, input)) {
                    is ApiResult.Ok -> { creating = false; editing = null; failure = null; page.reload() }
                    else -> failure = r
                }
            }
        }
    }
    deleting?.let { a ->
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text(stringResource(R.string.announcements_deleteTitle)) },
            text = { Text(stringResource(if (a.state == "scheduled") R.string.announcements_deleteBodyScheduled else R.string.announcements_deleteBodyPublished)) },
            confirmButton = {
                PrimaryButton(stringResource(R.string.common_delete), onClick = {
                    deleting = null
                    scope.launch {
                        val r = graph.profApi.deleteAnnouncement(klass.id, a.id)
                        failure = if (r is ApiResult.Ok) null else r
                        page.reload()
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { deleting = null }) },
            containerColor = c.surface,
        )
    }
}

/** The org's wall clock as the API reads it (YYYY-MM-DDTHH:MM). */
internal fun wallClock(d: Date, zone: String?): Pair<String, String> {
    val tz = zone?.let { TimeZone.getTimeZone(it) } ?: TimeZone.getDefault()
    val day = SimpleDateFormat("yyyy-MM-dd", Locale.ROOT).apply { timeZone = tz }.format(d)
    val time = SimpleDateFormat("HH:mm", Locale.ROOT).apply { timeZone = tz }.format(d)
    return day to time
}

@Composable
private fun AnnouncementEditor(a: ProfAnnouncement?, groups: List<GroupInfo>, zone: String?, onDismiss: () -> Unit, onSave: (AnnouncementInput) -> Unit) {
    val published = a != null && a.state != "scheduled"
    var title by remember { mutableStateOf(a?.title.orEmpty()) }
    var body by remember { mutableStateOf(a?.bodyMd.orEmpty()) }
    var group by remember { mutableStateOf(a?.group?.id.orEmpty()) }
    var later by remember { mutableStateOf(a?.state == "scheduled") }
    val start = Dates.parse(a?.publishAt)?.takeIf { a?.state == "scheduled" } ?: Date(System.currentTimeMillis() + 86_400_000L)
    val (d0, t0) = wallClock(start, zone)
    var day by remember { mutableStateOf(d0) }
    var time by remember { mutableStateOf(if (a?.state == "scheduled") t0 else "08:00") }
    val options = groups.map { Choice(it.id, "${stringResource(kindLabel(it.kind))} · ${it.name}") }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(if (a == null) R.string.announcements_new else R.string.announcements_editTitle)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                KTextField(title, { title = it.take(200) }, stringResource(R.string.announcements_field_title))
                KTextField(body, { body = it.take(20_000) }, stringResource(R.string.announcements_field_body), singleLine = false, minLines = 5)
                if (options.isNotEmpty()) Picker(stringResource(R.string.announcements_field_group), options, group, stringResource(R.string.attendance_wholeClass), true) { group = it }
                if (!published) {
                    Segmented(listOf(false to stringResource(R.string.announcements_when_now), true to stringResource(R.string.announcements_schedule)), later, { later = it })
                    if (later) {
                        Text(tr(R.string.announcements_field_date, "zone" to (zone ?: TimeZone.getDefault().id)), style = MaterialTheme.typography.labelMedium, color = KTheme.colors.fgMuted)
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            KTextField(day, { day = it.take(10) }, "YYYY-MM-DD", Modifier.weight(1f))
                            KTextField(time, { time = it.take(5) }, "HH:MM", Modifier.weight(1f))
                        }
                    }
                }
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(if (later && !published) R.string.announcements_schedule else if (a == null) R.string.announcements_publish else R.string.common_save), onClick = {
                val at = if (later && !published) "${day.trim()}T${time.trim()}" else ""
                onSave(AnnouncementInput(title.trim(), body, group.ifEmpty { null }, at))
            }, enabled = title.isNotBlank() && body.isNotBlank())
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

/** The class discussion for its owner: the class channel and the private conversations with students. */
@Composable
fun ProfDiscussionTab(graph: AppGraph, klass: SchoolClass, live: Int) {
    val chat = rememberLoaded(klass.id, refresh = live) { graph.chatApi.classChat(klass.id) }
    val dms = rememberLoaded(klass.id, refresh = live) { graph.profApi.dms(klass.id) }
    var dm by rememberSaveable(klass.id) { mutableStateOf(false) }
    var open by rememberSaveable(klass.id) { mutableStateOf<Pair<String, String>?>(null) }
    open?.let { (channel, name) ->
        BackHandler { open = null; dms.reload() }
        DmScreen(graph, channel, name, onBack = { open = null; dms.reload() })
        return
    }
    LoadedContent(chat) { ch ->
        val emojis = ch.reactionEmojis.ifEmpty { ChatApi.DEFAULT_EMOJIS }
        val classChannel = ch.channels.firstOrNull { it.kind == "class" }
        Column(Modifier.fillMaxSize()) {
            Segmented(
                listOf(false to stringResource(R.string.discussion_allClass), true to stringResource(R.string.chat_dm_list)),
                dm, { dm = it }, Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
            )
            if (dm) {
                val list = dms.value?.dms.orEmpty()
                if (!ch.dmEnabled) Banner(stringResource(R.string.chat_dm_offList), Tone.Neutral, Modifier.padding(horizontal = 12.dp))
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
                                onClick = { open = d.channelId to d.name },
                            )
                        }
                    }
                }
            } else if (classChannel != null && ch.classEnabled) {
                ChatConversation(graph, ChatPlace.Channel(classChannel.id), classChannel.canSend, true, false, emojis,
                    disabledNotice = if (ch.readOnly.isNotEmpty()) stringResource(R.string.chat_readOnly_class) else null)
            } else {
                EmptyState(stringResource(R.string.chat_disabled), icon = R.drawable.ic_chat)
            }
        }
    }
}

/** One private conversation with a student. */
@Composable
internal fun DmScreen(graph: AppGraph, channelId: String, name: String, onBack: () -> Unit) {
    Column(Modifier.fillMaxSize()) {
        BackHeader(tr(R.string.chat_dm_with, "name" to name), null, onBack)
        ChatConversation(graph, ChatPlace.Channel(channelId), graph.session.account?.impersonating != true, false, false, ChatApi.DEFAULT_EMOJIS)
    }
}

/** Students to follow (web: the risk list): each flagged student with the rule and its numbers. */
@Composable
fun ProfRiskTab(graph: AppGraph, klass: SchoolClass, live: Int) {
    val c = KTheme.colors
    val risk = rememberLoaded(klass.id, refresh = live) { graph.profApi.risk(klass.id) }
    val members = rememberLoaded(klass.id, refresh = live) { graph.profApi.allMembers(klass.id) }
    LoadedContent(risk) { r ->
        val names = members.value.orEmpty().associate { it.id to it.displayName }
        val flagged = r.members.filter { it.flags.isNotEmpty() }
        LazyColumn(Modifier.fillMaxSize().testTag("prof-risk"), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            item(key = "intro") { Text(stringResource(R.string.risk_intro), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = COLUMN) }
            if (!r.enabled) item(key = "off") { Banner(stringResource(R.string.risk_savedOff), Tone.Neutral, COLUMN) }
            else if (flagged.isEmpty()) item(key = "none") { EmptyState(stringResource(R.string.risk_details_empty), icon = R.drawable.ic_check) }
            items(flagged, key = { it.memberId }) { m ->
                KCard(COLUMN) {
                    Text(names[m.memberId] ?: "…", style = MaterialTheme.typography.titleMedium, color = c.fg)
                    for (f in m.flags) {
                        Column(Modifier.padding(top = 6.dp)) {
                            StatusChip(stringResource(ruleLabel(f.rule)), Tone.Warning)
                            for (reason in f.reasons) RiskReason(reason, f)
                        }
                    }
                    for (s in m.snoozed) {
                        Text(tr(R.string.risk_snoozed_badge, "rule" to stringResource(ruleLabel(s.rule))), style = MaterialTheme.typography.labelSmall, color = c.fgMuted, modifier = Modifier.padding(top = 4.dp))
                    }
                }
            }
        }
    }
}

private fun ruleLabel(rule: String) = when (rule) {
    "deadlines" -> R.string.risk_rule_deadlines
    "grades" -> R.string.risk_rule_grades
    "silence" -> R.string.risk_rule_silence
    else -> R.string.risk_rule_absences
}

@Composable
private fun RiskReason(reason: String, f: RiskFlag) {
    val id = when (reason) {
        "absences_count" -> R.string.risk_reason_absences_count
        "absences_rate" -> R.string.risk_reason_absences_rate
        "deadlines_count" -> R.string.risk_reason_deadlines_count
        "grades_drop" -> R.string.risk_reason_grades_drop
        "grades_under_pass" -> R.string.risk_reason_grades_under_pass
        "silence_days" -> R.string.risk_reason_silence_days
        else -> null
    } ?: return
    val locale = androidx.compose.ui.platform.LocalConfiguration.current.locales[0]
    val args = f.numbers.map { (k, v) -> k to (if (v % 1.0 == 0.0) v.toLong().toString() else String.format(locale, "%.1f", v)) }.toTypedArray()
    Text(tr(id, *args), style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fg)
}
