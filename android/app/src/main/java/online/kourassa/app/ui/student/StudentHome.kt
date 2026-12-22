package online.kourassa.app.ui.student

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.CalendarItem
import online.kourassa.app.api.MyClass
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLiveRefresh
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.IconTile
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

/** The class-list events that change what the student sees (the web's invalidations). */
val CLASS_EVENTS = arrayOf("membership.changed", "quiz.*", "lab.*", "attendance.*", "content.*", "announcement.*", "grades.*", "assignment.*", "engagement.*", "justification.*", "survey.*", "presentation.*", "chat.settings", "chat.mute")

/**
 * Today (the web's /home on a phone): what is open now and the next 7 days,
 * then the classes. Tapping a class opens it.
 */
@Composable
fun StudentToday(graph: AppGraph, onClass: (MyClass) -> Unit) {
    val live = rememberLiveRefresh(graph, *CLASS_EVENTS)
    val classes = rememberLoaded(refresh = live) { graph.studentApi.classes() }
    val zone = classes.value?.firstOrNull()?.timezone
    val upcoming = rememberLoaded(zone, refresh = live) {
        val from = java.util.Date()
        graph.studentApi.calendar(from, Dates.plusDays(Dates.startOfToday(zone), 8))
    }
    LoadedContent(classes) { list ->
        LazyColumn(Modifier.fillMaxSize().testTag("student-today"), horizontalAlignment = Alignment.CenterHorizontally) {
            item { Column(Modifier.widthIn(max = 720.dp).fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)) { OpenNow(list, onClass) } }
            val next = upcoming.value.orEmpty()
            if (next.isNotEmpty()) {
                item { SectionTitle(stringResource(R.string.mobile_upcoming), Modifier.widthIn(max = 720.dp).fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)) }
                items(next.take(8), key = { "${it.kind}:${it.id}:${it.start}" }) { CalendarRow(it, Modifier.widthIn(max = 720.dp).padding(horizontal = 16.dp, vertical = 4.dp)) }
            }
            item { SectionTitle(stringResource(R.string.home_title), Modifier.widthIn(max = 720.dp).fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)) }
            if (list.isEmpty()) {
                item { EmptyState(stringResource(R.string.home_noClasses), body = stringResource(R.string.home_noClassesHint), icon = R.drawable.ic_school) }
            }
            items(list, key = { it.classId }) { c -> ClassCard(c, { onClass(c) }, Modifier.widthIn(max = 720.dp).padding(horizontal = 16.dp, vertical = 6.dp)) }
        }
    }
}

@Composable
private fun OpenNow(list: List<MyClass>, onClass: (MyClass) -> Unit) {
    val open = list.filter { it.openQuizzes.isNotEmpty() || it.openLabs.isNotEmpty() }
    if (open.isEmpty()) return
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        SectionTitle(stringResource(R.string.studentClass_openNow_title))
        for (c in open) {
            KCard(Modifier.fillMaxWidth(), onClick = { onClass(c) }) {
                Text(c.title, style = MaterialTheme.typography.titleMedium, color = KTheme.colors.fg)
                Badges(c)
            }
        }
    }
}

@Composable
fun Badges(c: MyClass) {
    val q = c.openQuizzes.firstOrNull()
    val l = c.openLabs.firstOrNull()
    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), modifier = Modifier.padding(top = 6.dp)) {
        if (q != null) {
            val until = Dates.parse(q.closesAt)?.let { Dates.time(it, c.timezone) }.orEmpty()
            StatusChip(tr(R.string.home_quizOpen, "until" to until), Tone.Brand)
        }
        if (l != null) {
            val until = Dates.parse(l.closesAt)?.let { Dates.time(it, c.timezone) }
            StatusChip(if (until != null) tr(R.string.home_labOpenUntil, "until" to until) else stringResource(R.string.home_labOpen), Tone.Accent)
        }
    }
}

@Composable
fun ClassCard(c: MyClass, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val col = KTheme.colors
    KCard(modifier.fillMaxWidth(), onClick = onClick, onClickLabel = c.title) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            IconTile(R.drawable.ic_school, Tone.Brand)
            Column(Modifier.weight(1f)) {
                Text(c.title, style = MaterialTheme.typography.titleMedium, color = col.fg)
                if (c.professorName.isNotEmpty()) Text(c.professorName, style = MaterialTheme.typography.bodySmall, color = col.fgMuted)
                if (c.groups.isNotEmpty()) {
                    Text(c.groups.joinToString(" · ") { it.name }, style = MaterialTheme.typography.labelSmall, color = col.fgSubtle)
                }
            }
            if (c.pending) StatusChip(stringResource(R.string.home_classPending), Tone.Warning)
        }
        Badges(c)
    }
}

@Composable
fun CalendarRow(item: CalendarItem, modifier: Modifier = Modifier) {
    val c = KTheme.colors
    val start = Dates.parse(item.start)
    val kind = when (item.kind) {
        "quiz" -> R.string.calendar_kind_quiz
        "assignment" -> R.string.calendar_kind_assignment
        "lab" -> R.string.calendar_kind_lab
        else -> R.string.calendar_kind_session
    }
    val icon = when (item.kind) {
        "session" -> R.drawable.ic_calendar
        "assignment" -> R.drawable.ic_list
        else -> R.drawable.ic_school
    }
    Row(modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        IconTile(icon, if (item.kind == "session") Tone.Accent else Tone.Brand, size = 36)
        Column(Modifier.weight(1f)) {
            val title = item.title.ifEmpty { item.group?.name ?: stringResource(R.string.attendance_wholeClass) }
            Text("${stringResource(kind)} · $title", style = MaterialTheme.typography.bodyLarge, color = c.fg)
            Text(
                listOfNotNull(start?.let { "${Dates.day(it, item.timezone)} ${Dates.time(it, item.timezone)}" }, item.classTitle.ifEmpty { null }).joinToString(" · "),
                style = MaterialTheme.typography.bodySmall,
                color = c.fgMuted,
            )
        }
        if (item.extended) StatusChip(stringResource(R.string.calendar_extended), Tone.Success)
    }
}
