package online.kourassa.app.ui.student

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.heightIn
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.sp
import online.kourassa.app.ui.kit.RowDivider
import online.kourassa.app.ui.kit.SectionHeader
import online.kourassa.app.ui.theme.Radii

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
 * Today (the redesign's Aujourd'hui): what is open now as hero cards, the next
 * 7 days in one card, then the classes in one card. Tapping a class opens it.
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
    val col = Modifier.widthIn(max = 720.dp).fillMaxWidth()
    LoadedContent(classes) { list ->
        LazyColumn(
            Modifier.fillMaxSize().testTag("student-today"),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 4.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            val open = list.filter { it.openQuizzes.isNotEmpty() || it.openLabs.isNotEmpty() }
            if (open.isNotEmpty()) {
                item(key = "open-title") { SectionHeader(stringResource(R.string.studentClass_openNow_title), col) }
                items(open, key = { "open:" + it.classId }) { c -> OpenHero(c, col) { onClass(c) } }
            }
            val next = upcoming.value.orEmpty()
            if (next.isNotEmpty()) {
                item(key = "next-title") { SectionHeader(stringResource(R.string.mobile_upcoming), col) }
                item(key = "next") {
                    KCard(col, contentPadding = PaddingValues(vertical = 2.dp)) {
                        next.take(8).forEachIndexed { i, it ->
                            if (i > 0) RowDivider(start = 62.dp)
                            CalendarRow(it, Modifier.padding(horizontal = 14.dp, vertical = 10.dp))
                        }
                    }
                }
            }
            item(key = "classes-title") { SectionHeader(stringResource(R.string.home_title), col) }
            if (list.isEmpty()) {
                item(key = "empty") { EmptyState(stringResource(R.string.home_noClasses), body = stringResource(R.string.home_noClassesHint), icon = R.drawable.ic_school) }
            } else {
                item(key = "classes") { ClassList(list, onClass, col) }
            }
        }
    }
}

/** An open quiz or lab of a class, on the solid primary card of the redesign. */
@Composable
private fun OpenHero(c: MyClass, modifier: Modifier, onOpen: () -> Unit) {
    val col = KTheme.colors
    val on = col.fgOnBrand
    val q = c.openQuizzes.firstOrNull()
    val l = c.openLabs.firstOrNull()
    val line = when {
        q != null -> tr(R.string.home_quizOpen, "until" to (Dates.parse(q.closesAt)?.let { Dates.time(it, c.timezone) }.orEmpty()))
        l != null -> Dates.parse(l.closesAt)?.let { tr(R.string.home_labOpenUntil, "until" to Dates.time(it, c.timezone)) } ?: stringResource(R.string.home_labOpen)
        else -> ""
    }
    Column(
        modifier.clip(Radii.Hero).background(col.primary).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        if (c.professorName.isNotEmpty()) Text(c.professorName, style = MaterialTheme.typography.labelMedium, color = on)
        Text(c.title, style = MaterialTheme.typography.headlineSmall, color = on, modifier = Modifier.semantics { heading() })
        Text(line, style = MaterialTheme.typography.bodyMedium.copy(fontSize = 13.sp), color = on)
        Box(
            Modifier.fillMaxWidth().heightIn(min = 48.dp).clip(Radii.Control).background(col.surface)
                .clickable(role = androidx.compose.ui.semantics.Role.Button, onClick = onOpen),
            contentAlignment = Alignment.Center,
        ) {
            Text(stringResource(R.string.mobile_open_class), style = MaterialTheme.typography.labelLarge, color = KTheme.brand.s800)
        }
    }
}

/** The classes in one card: a tinted bubble, the title, the professor, a status pill. */
@Composable
fun ClassList(list: List<MyClass>, onClass: (MyClass) -> Unit, modifier: Modifier = Modifier) {
    KCard(modifier, contentPadding = PaddingValues(vertical = 2.dp)) {
        list.forEachIndexed { i, c ->
            if (i > 0) RowDivider(start = 62.dp)
            ClassRow(c, i) { onClass(c) }
        }
    }
}

@Composable
private fun ClassRow(c: MyClass, index: Int, onClick: () -> Unit) {
    val col = KTheme.colors
    val tones = listOf(Tone.Brand, Tone.Accent, Tone.Warning, Tone.Danger, Tone.Success)
    Row(
        Modifier.fillMaxWidth().heightIn(min = 54.dp).clickable(role = androidx.compose.ui.semantics.Role.Button, onClickLabel = c.title, onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        IconTile(R.drawable.ic_school, if (c.pending || c.readOnly) Tone.Neutral else tones[index % tones.size])
        Column(Modifier.weight(1f)) {
            Text(c.title, style = MaterialTheme.typography.titleSmall, color = col.fg)
            val sub = listOfNotNull(c.professorName.ifEmpty { null }, c.groups.takeIf { it.isNotEmpty() }?.joinToString(" · ") { it.name }).joinToString(" · ")
            if (sub.isNotEmpty()) Text(sub, style = MaterialTheme.typography.bodySmall, color = col.fgMuted, modifier = Modifier.padding(top = 1.dp))
        }
        when {
            c.pending -> StatusChip(stringResource(R.string.home_classPending), Tone.Warning)
            c.openQuizzes.isNotEmpty() -> StatusChip(tr(R.string.home_quizOpen, "until" to (Dates.parse(c.openQuizzes.first().closesAt)?.let { Dates.time(it, c.timezone) }.orEmpty())), Tone.Brand)
            c.openLabs.isNotEmpty() -> StatusChip(stringResource(R.string.home_labOpen), Tone.Accent)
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
    if (item.kind == "office_hour") {
        online.kourassa.app.ui.prof.OfficeHourCalendarRow(item.start, item.end, item.timezone, item.officeHour?.room.orEmpty(), item.officeHour?.classes.orEmpty().map { it.title }, modifier)
        return
    }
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
    val tone = when (item.kind) {
        "session" -> Tone.Brand
        "assignment" -> Tone.Warning
        "lab" -> Tone.Success
        else -> Tone.Accent
    }
    Row(modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        IconTile(icon, tone)
        Column(Modifier.weight(1f)) {
            val title = item.title.ifEmpty { item.group?.name ?: stringResource(R.string.attendance_wholeClass) }
            Text("${stringResource(kind)} · $title", style = MaterialTheme.typography.titleSmall, color = c.fg)
            Text(
                listOfNotNull(start?.let { "${Dates.shortDay(it, item.timezone)} ${Dates.time(it, item.timezone)}" }, item.classTitle.ifEmpty { null }).joinToString(" · "),
                style = MaterialTheme.typography.bodySmall,
                color = c.fgMuted,
                modifier = Modifier.padding(top = 1.dp),
            )
        }
        if (item.extended) StatusChip(stringResource(R.string.calendar_extended), Tone.Success)
    }
}
