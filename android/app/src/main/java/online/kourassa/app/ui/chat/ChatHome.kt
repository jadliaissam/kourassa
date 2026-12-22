package online.kourassa.app.ui.chat

import androidx.compose.foundation.layout.heightIn
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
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
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.ChatApi
import online.kourassa.app.api.ChatPlace
import online.kourassa.app.api.ClassChat
import online.kourassa.app.api.MyClass
import online.kourassa.app.api.Project
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLiveRefresh
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.Segmented
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.autoMirror
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Radii
import online.kourassa.app.ui.theme.Tone

val CHAT_EVENTS = arrayOf("chat.*", "membership.changed")

private data class Open(val place: ChatPlace, val title: String, val canSend: Boolean, val classChannel: Boolean, val emojis: List<String>, val classId: String? = null)

private data class ClassRow(val klass: MyClass, val chat: ClassChat?)

/** The student's Chat tab: each class's discussion and private message, then the projects' discussions. */
@Composable
fun ChatHome(graph: AppGraph) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val live = rememberLiveRefresh(graph, *CHAT_EVENTS)
    var open by remember { mutableStateOf<Open?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val rows = rememberLoaded(refresh = live) {
        when (val r = graph.studentApi.classes()) {
            is ApiResult.Ok -> coroutineScope {
                ApiResult.Ok(r.value.filter { it.status == "active" }.map { k -> async { ClassRow(k, (graph.chatApi.classChat(k.classId) as? ApiResult.Ok)?.value) } }.awaitAll())
            }
            is ApiResult.HttpError -> r
            is ApiResult.NetworkError -> r
        }
    }
    val projects = rememberLoaded(refresh = live) { graph.projectsApi.list() }
    open?.let { o ->
        BackHandler { open = null; rows.reload() }
        ChatScreen(graph, o, onBack = { open = null; rows.reload() })
        return
    }
    LoadedContent(rows) { list ->
        val withChat = list.filter { it.chat != null && (it.chat.classEnabled || it.chat.dmEnabled || it.chat.channels.isNotEmpty()) }
        val myProjects = projects.value.orEmpty().filter { it.state != "archived" }
        if (withChat.isEmpty() && myProjects.isEmpty()) {
            EmptyState(stringResource(R.string.chat_empty), icon = R.drawable.ic_chat)
            return@LoadedContent
        }
        val failureText = ErrorText.text(failure, CHAT_ERRORS)
        LazyColumn(Modifier.widthIn(max = 720.dp).fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            failureText?.let { msg -> item { Banner(msg, Tone.Danger, onDismiss = { failure = null }) } }
            items(withChat, key = { it.klass.classId }) { row ->
                val chat = row.chat!!
                val emojis = chat.reactionEmojis.ifEmpty { ChatApi.DEFAULT_EMOJIS }
                Column {
                online.kourassa.app.ui.kit.SectionHeader(row.klass.title, Modifier.padding(top = 4.dp, bottom = 8.dp))
                KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(vertical = 2.dp)) {
                    val classCh = chat.channels.firstOrNull { it.kind == "class" }
                    classCh?.let { ch ->
                        ConversationRow(stringResource(R.string.discussion_allClass), ch.unread, first = true) {
                            open = Open(ChatPlace.Channel(ch.id), row.klass.title, ch.canSend, true, emojis, row.klass.classId)
                        }
                    }
                    if (chat.dmEnabled) {
                        val dm = chat.channels.firstOrNull { it.kind == "dm" }
                        val canOpen = dm != null || (chat.readOnly.isEmpty() && graph.session.account?.impersonating != true)
                        if (canOpen) {
                            ConversationRow(stringResource(R.string.chat_dm_studentTitle), dm?.unread ?: 0, first = classCh == null, icon = R.drawable.ic_person) {
                                if (dm != null) open = Open(ChatPlace.Channel(dm.id), row.klass.title, dm.canSend, false, emojis, row.klass.classId)
                                else scope.launch {
                                    when (val r = graph.chatApi.openDm(row.klass.classId)) {
                                        is ApiResult.Ok -> open = Open(ChatPlace.Channel(r.value.id), row.klass.title, r.value.canSend || chat.readOnly.isEmpty(), false, emojis, row.klass.classId)
                                        else -> failure = r
                                    }
                                }
                            }
                        }
                    }
                }
                }
            }
            if (myProjects.isNotEmpty()) {
                item(key = "projects") { online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.projects_studentTitle), Modifier.padding(top = 8.dp)) }
                items(myProjects, key = { "p" + it.id }) { p ->
                    KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(vertical = 2.dp)) {
                        ConversationRow(p.title, p.attention?.unread ?: 0, first = true, icon = R.drawable.ic_groups, tone = Tone.Warning, sub = stringResource(R.string.projects_tab_discussion)) {
                            scope.launch {
                                when (val r = graph.chatApi.projectChat(p.id)) {
                                    is ApiResult.Ok -> r.value.channel?.let { ch -> open = Open(ChatPlace.Project(p.id, ch.id), p.title, ch.canSend, false, ChatApi.DEFAULT_EMOJIS) }
                                    else -> failure = r
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ConversationRow(
    label: String,
    unread: Int,
    first: Boolean = false,
    @androidx.annotation.DrawableRes icon: Int = R.drawable.ic_chat,
    tone: Tone = Tone.Brand,
    sub: String? = null,
    onOpen: () -> Unit,
) {
    val c = KTheme.colors
    val words = if (unread > 0) ", " + trp(R.plurals.chat_unread, unread) else ""
    if (!first) online.kourassa.app.ui.kit.RowDivider(start = 62.dp)
    Row(
        Modifier.fillMaxWidth().heightIn(min = 54.dp)
            .clickable(onClickLabel = label + words, onClick = onOpen).padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = androidx.compose.foundation.layout.Arrangement.spacedBy(12.dp),
    ) {
        online.kourassa.app.ui.kit.IconTile(icon, tone)
        Column(Modifier.weight(1f)) {
            Text(label, style = MaterialTheme.typography.titleSmall, color = c.fg)
            if (sub != null) Text(sub, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        }
        if (unread > 0) UnreadBadge(unread)
    }
}

@Composable
fun UnreadBadge(n: Int) {
    val c = KTheme.colors
    Box(Modifier.background(c.danger, Radii.Pill).padding(horizontal = 8.dp, vertical = 2.dp)) {
        Text(if (n > 99) "99+" else n.toString(), style = MaterialTheme.typography.labelSmall, color = c.fgOnDanger)
    }
}

/** A full-screen conversation with its header. */
@Composable
private fun ChatScreen(graph: AppGraph, o: Open, onBack: () -> Unit) {
    val c = KTheme.colors
    Column(Modifier.fillMaxSize()) {
        online.kourassa.app.ui.kit.ScreenHeader(o.title, onBack = onBack, backLabel = stringResource(R.string.chat_reports_back))
        ChatConversation(graph, o.place, canSend = o.canSend, classChannel = o.classChannel, canReport = o.classChannel, emojis = o.emojis, classId = o.classId)
    }
}

/** A class's "Discussion" tab: the class channel and the private message to the professor. */
@Composable
fun ClassChatPanel(graph: AppGraph, classId: String, live: Int) {
    val scope = rememberCoroutineScope()
    val chat = rememberLoaded(classId, refresh = live) { graph.chatApi.classChat(classId) }
    var dm by rememberSaveable(classId) { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    LoadedContent(chat) { ch ->
        val emojis = ch.reactionEmojis.ifEmpty { ChatApi.DEFAULT_EMOJIS }
        val classChannel = ch.channels.firstOrNull { it.kind == "class" }
        val dmChannel = ch.channels.firstOrNull { it.kind == "dm" }
        Column(Modifier.fillMaxSize()) {
            if (ch.dmEnabled && classChannel != null) {
                Segmented(
                    listOf(false to stringResource(R.string.discussion_allClass), true to stringResource(R.string.chat_dm_studentTitle)),
                    dm,
                    { dm = it },
                    Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                )
            }
            ErrorText.text(failure, CHAT_ERRORS)?.let { Banner(it, Tone.Danger, Modifier.padding(12.dp)) }
            val showDm = dm || classChannel == null
            when {
                showDm && ch.dmEnabled && dmChannel != null -> ChatConversation(graph, ChatPlace.Channel(dmChannel.id), dmChannel.canSend, false, false, emojis, classId = classId)
                showDm && ch.dmEnabled -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    if (ch.readOnly.isEmpty() && graph.session.account?.impersonating != true) {
                        online.kourassa.app.ui.kit.PrimaryButton(stringResource(R.string.chat_dm_writeTeacher), onClick = {
                            scope.launch {
                                val r = graph.chatApi.openDm(classId)
                                if (r is ApiResult.Ok) chat.reload() else failure = r
                            }
                        })
                    } else Text(stringResource(R.string.chat_dm_empty), color = KTheme.colors.fgMuted)
                }
                classChannel != null -> ChatConversation(
                    graph, ChatPlace.Channel(classChannel.id), classChannel.canSend, true, true, emojis,
                    disabledNotice = when {
                        ch.muted -> stringResource(if (ch.dmEnabled) R.string.chat_muted else R.string.chat_mutedNoDm)
                        ch.readOnly.isNotEmpty() -> stringResource(R.string.chat_readOnly_class)
                        else -> null
                    },
                    classId = classId,
                )
                else -> EmptyState(stringResource(R.string.chat_disabled), icon = R.drawable.ic_chat)
            }
        }
    }
}

/** A project's discussion (web: the project's "Discussion" tab). */
@Composable
fun ProjectChatPanel(graph: AppGraph, project: Project, professor: Boolean = false) {
    val first = rememberLoaded(project.id) { graph.chatApi.projectChat(project.id, professor) }
    LoadedContent(first) { page ->
        val ch = page.channel
        if (ch == null) EmptyState(stringResource(R.string.chat_disabled), icon = R.drawable.ic_chat)
        else ChatConversation(graph, ChatPlace.Project(project.id, ch.id, professor), ch.canSend, false, false, ChatApi.DEFAULT_EMOJIS)
    }
}
