package online.kourassa.app.ui.prof

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.sp
import online.kourassa.app.ui.kit.FilterPill
import online.kourassa.app.ui.kit.KFab
import online.kourassa.app.ui.kit.ListRow
import online.kourassa.app.ui.kit.RowDivider
import online.kourassa.app.ui.kit.SectionHeader
import online.kourassa.app.ui.kit.StatTile
import online.kourassa.app.ui.theme.Elevation
import online.kourassa.app.ui.theme.Radii
import online.kourassa.app.ui.theme.elevation
import online.kourassa.app.ui.theme.gradientStops
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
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
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.remember
import kotlinx.coroutines.launch
import online.kourassa.app.ui.kit.PrimaryButton
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ClassSummary
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.api.SummarySession
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLiveRefresh
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.Segmented
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

/** What changes a professor's class lists: joins, sessions, grading. */
val PROF_EVENTS = arrayOf("join.*", "attendance.*", "member.*", "class.*", "submission.*", "attempt.*", "announcement.*", "participation.*", "risk.*", "quiz.*", "presentation.*", "grades.*")

private val COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

/**
 * The workspace home (the redesign's Accueil): a greeting, the next or live
 * session as a hero card, the week's numbers, what waits (copies, requests),
 * then the active classes as tiles.
 */
@Composable
fun ProfHome(graph: AppGraph, onClass: (SchoolClass) -> Unit) {
    val live = rememberLiveRefresh(graph, *PROF_EVENTS)
    val summary = rememberLoaded(refresh = live) { graph.profApi.summary() }
    val classes = rememberLoaded(refresh = live) { graph.profApi.allClasses() }
    val account = graph.session.account
    LoadedContent(summary) { s ->
        val byId = classes.value.orEmpty().associateBy { it.id }
        val rows = s.classes.mapNotNull { sum -> byId[sum.id]?.let { it to sum } }
        val hero = nextSession(rows)
        val pending = rows.filter { it.second.pendingRequests > 0 }
        val grading = rows.filter { it.second.toGrade > 0 }
        LazyColumn(
            Modifier.fillMaxSize().testTag("prof-home"),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 6.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            item(key = "hello") { Greeting(account) }
            if (hero != null) item(key = "hero") { NextSessionHero(hero.first, hero.second, hero.third) { onClass(hero.first) } }
            item(key = "kpis") { Kpis(s.kpis) }
            if (s.truncated) item(key = "trunc") { Banner(stringResource(R.string.classesList_truncated), Tone.Neutral, COLUMN) }
            if (grading.isNotEmpty() || pending.isNotEmpty()) {
                item(key = "todo") {
                    Column(COLUMN, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        SectionHeader(stringResource(R.string.mobile_home_todo))
                        KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(vertical = 4.dp)) {
                            if (grading.isNotEmpty()) {
                                val n = grading.sumOf { it.second.toGrade }
                                ListRow(
                                    trp(R.plurals.classesList_card_toGrade, n),
                                    subtitle = grading.joinToString(" · ") { it.first.title },
                                    icon = R.drawable.ic_grades,
                                    onClick = { onClass(grading.first().first) },
                                )
                            }
                            if (grading.isNotEmpty() && pending.isNotEmpty()) RowDivider(start = 62.dp)
                            if (pending.isNotEmpty()) {
                                val n = pending.sumOf { it.second.pendingRequests }
                                ListRow(
                                    "${stringResource(R.string.mobile_home_pending)} · $n",
                                    subtitle = pending.joinToString(" · ") { it.first.title },
                                    icon = R.drawable.ic_groups,
                                    onClick = { onClass(pending.first().first) },
                                )
                            }
                        }
                    }
                }
            }
            item(key = "classes-title") { SectionHeader(stringResource(R.string.checkIn_myClasses), COLUMN) }
            if (rows.isEmpty() && classes.value != null) {
                item(key = "empty") { EmptyState(stringResource(R.string.workspace_classes_empty), body = stringResource(R.string.workspace_classes_emptyHint), icon = R.drawable.ic_school) }
            }
            items(rows.withIndex().chunked(2), key = { it.first().value.first.id }) { pair ->
                Row(COLUMN, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    for ((i, row) in pair) ClassTile(row.first, row.second, i, Modifier.weight(1f)) { onClass(row.first) }
                    if (pair.size == 1) Spacer(Modifier.weight(1f))
                }
            }
        }
    }
}

/** The live session today, else today's next, else the earliest next one: class, summary, session. */
private fun nextSession(rows: List<Pair<SchoolClass, ClassSummary>>): Triple<SchoolClass, ClassSummary, SummarySession>? {
    val today = rows.mapNotNull { (c, s) -> s.todaySession?.takeIf { it.status != "closed" && it.status != "cancelled" }?.let { Triple(c, s, it) } }
    today.firstOrNull { it.third.status == "open" }?.let { return it }
    today.minByOrNull { it.third.startsAt }?.let { return it }
    return rows.mapNotNull { (c, s) -> s.nextSession?.let { Triple(c, s, it) } }.minByOrNull { it.third.startsAt }
}

@Composable
private fun Greeting(account: online.kourassa.app.api.Account?) {
    val c = KTheme.colors
    val arabic = account?.locale == "ar"
    val first = (if (arabic) account?.firstNameAr else account?.firstName)?.takeIf { it.isNotBlank() }
        ?: account?.name(arabic)?.trim()?.substringBefore(' ').orEmpty()
    Row(COLUMN, verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(
            if (first.isEmpty()) stringResource(R.string.nav_home) else stringResource(R.string.mobile_home_hello, first),
            style = MaterialTheme.typography.headlineMedium,
            color = c.fg,
            modifier = Modifier.weight(1f).semantics { heading() },
        )
        Text(Dates.shortDay(java.util.Date(), null), style = MaterialTheme.typography.labelMedium, color = c.fgMuted, modifier = Modifier.padding(bottom = 4.dp))
    }
}

/** The hero card: the live or next session on the brand gradient, with a white button to the class. */
@Composable
private fun NextSessionHero(klass: SchoolClass, sum: ClassSummary, session: SummarySession, onOpen: () -> Unit) {
    val c = KTheme.colors
    val brand = KTheme.brand
    val on = c.fgOnBrand
    val start = Dates.parse(session.startsAt)
    val end = Dates.parse(session.endsAt)
    val isToday = sum.todaySession?.id == session.id
    val pill = when {
        session.status == "open" -> stringResource(R.string.mobile_home_live)
        start == null -> stringResource(R.string.mobile_home_next)
        isToday -> "${stringResource(R.string.mobile_home_next)} · ${tr(R.string.classesList_session_today, "time" to Dates.time(start, null))}"
        else -> "${stringResource(R.string.mobile_home_next)} · ${Dates.shortDay(start, null)}"
    }
    val times = listOfNotNull(start?.let { Dates.time(it, null) }, end?.let { Dates.time(it, null) }).joinToString(" – ")
    val line = listOf(times, trp(R.plurals.classesList_card_students, sum.students)).filter { it.isNotEmpty() }.joinToString(" · ")
    Column(
        COLUMN.elevation(Elevation.Raised, Radii.Hero).clip(Radii.Hero)
            .background(Brush.linearGradient(gradientStops(listOf(brand.s700, brand.s600, brand.s500))))
            .padding(16.dp)
            .testTag("prof-home-hero"),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                pill,
                style = MaterialTheme.typography.labelMedium,
                color = on,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false).clip(Radii.Pill).background(on.copy(alpha = 0.2f)).padding(horizontal = 10.dp, vertical = 4.dp),
            )
            Spacer(Modifier.weight(1f))
            session.room?.takeIf { it.isNotBlank() }?.let { Text(it, style = MaterialTheme.typography.labelMedium, color = on, maxLines = 1) }
        }
        Text(klass.title, style = MaterialTheme.typography.headlineSmall.copy(fontSize = 21.sp), color = on, modifier = Modifier.padding(top = 12.dp).semantics { heading() })
        if (line.isNotEmpty()) Text(line, style = MaterialTheme.typography.bodyMedium.copy(fontSize = 13.sp), color = on.copy(alpha = 0.92f), modifier = Modifier.padding(top = 2.dp))
        Row(
            Modifier.padding(top = 14.dp).fillMaxWidth().heightIn(min = 48.dp).clip(Radii.Control).background(c.surface)
                .clickable(role = androidx.compose.ui.semantics.Role.Button, onClick = onOpen),
            horizontalArrangement = Arrangement.Center,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                stringResource(if (session.status == "open") R.string.attendance_live_openCall else R.string.mobile_open_class),
                style = MaterialTheme.typography.labelLarge.copy(fontSize = 15.sp),
                color = brand.s800,
            )
        }
    }
}

@Composable
private fun Kpis(k: online.kourassa.app.api.SummaryKpis) {
    Row(COLUMN, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        StatTile(k.activeClasses.toString(), stringResource(R.string.nav_classes), Modifier.weight(1f), Tone.Brand)
        StatTile(k.students.toString(), stringResource(R.string.classesList_kpi_students), Modifier.weight(1f))
        StatTile(k.toGrade.toString(), stringResource(R.string.classesList_kpi_toGrade), Modifier.weight(1f), if (k.toGrade > 0) Tone.Warning else null)
        StatTile(k.sessionsWeek.toString(), stringResource(R.string.mobile_kpi_sessions), Modifier.weight(1f), Tone.Accent)
    }
}

/** The class tones of the redesign (initials tiles): indigo, teal, orange, pink, sky, in turn. */
internal val CLASS_TONES = listOf(Tone.Brand, Tone.Accent, Tone.Warning, Tone.Danger, Tone.Success)

/** The class's initials (two letters of its course, else its title). */
internal fun classInitials(c: SchoolClass): String {
    val src = c.courseTitle.ifBlank { c.title }
    val words = src.split(Regex("[^\\p{L}\\p{N}]+")).filter { it.isNotEmpty() }
    val s = if (words.size >= 2) "${words[0].first()}${words[1].first()}" else src.filter { it.isLetterOrDigit() }.take(2)
    return s.uppercase()
}

/** The initials tile of a class, tinted by its place in the list. */
@Composable
internal fun ClassBadge(c: SchoolClass, index: Int, size: Int = 44) {
    val t = online.kourassa.app.ui.theme.toneColors(CLASS_TONES[index % CLASS_TONES.size], KTheme.colors, KTheme.brand, KTheme.accent, KTheme.isDark)
    androidx.compose.foundation.layout.Box(
        Modifier.size(size.dp).clip(Radii.Control).background(t.container).clearAndSetSemantics { },
        contentAlignment = Alignment.Center,
    ) {
        Text(classInitials(c), style = MaterialTheme.typography.labelLarge.copy(fontWeight = FontWeight.ExtraBold), color = t.content)
    }
}

/** A class on the home: its badge, title and students. */
@Composable
private fun ClassTile(c: SchoolClass, sum: ClassSummary, index: Int, modifier: Modifier, onClick: () -> Unit) {
    val colors = KTheme.colors
    KCard(modifier, onClick = onClick, onClickLabel = c.title, contentPadding = PaddingValues(10.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            ClassBadge(c, index, size = 40)
            Column(Modifier.weight(1f)) {
                Text(c.title, style = MaterialTheme.typography.titleSmall, color = colors.fg, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text(trp(R.plurals.classesList_card_students, sum.students), style = MaterialTheme.typography.bodySmall, color = colors.fgMuted, maxLines = 1)
            }
        }
    }
}

/** A figure with its label above and an optional note under it (results, usage, projector). */
@Composable
internal fun KpiTile(label: String, value: String, note: String?, modifier: Modifier = Modifier) {
    val c = KTheme.colors
    KCard(modifier, contentPadding = PaddingValues(14.dp)) {
        Text(label, style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
        Text(value, style = MaterialTheme.typography.headlineMedium, color = c.fg, modifier = Modifier.padding(top = 2.dp))
        if (!note.isNullOrEmpty()) Text(note, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
    }
}

/** One class (Classes): its badge, title, course and semester, then its counts and today's or next session. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ProfClassCard(c: SchoolClass, sum: ClassSummary?, modifier: Modifier = Modifier, index: Int = 0, onClick: () -> Unit) {
    val colors = KTheme.colors
    KCard(modifier, onClick = onClick, onClickLabel = c.title, contentPadding = PaddingValues(12.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            ClassBadge(c, index)
            Column(Modifier.weight(1f)) {
                Text(c.title, style = MaterialTheme.typography.titleMedium, color = colors.fg, modifier = Modifier.semantics { heading() })
                val meta = listOf(c.courseTitle, c.semesterLabel).filter { it.isNotEmpty() }.joinToString(" · ")
                if (meta.isNotEmpty()) Text(meta, style = MaterialTheme.typography.bodySmall, color = colors.fgMuted, modifier = Modifier.padding(top = 1.dp))
            }
            if (c.archived) StatusChip(stringResource(R.string.class_archived), Tone.Neutral)
        }
        if (sum != null) {
            FlowRow(Modifier.padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                StatusChip(trp(R.plurals.classesList_card_students, sum.students), Tone.Neutral)
                if (sum.pendingRequests > 0) StatusChip(trp(R.plurals.classesList_card_pending, sum.pendingRequests), Tone.Warning)
                if (sum.toGrade > 0) StatusChip(trp(R.plurals.classesList_card_toGrade, sum.toGrade), Tone.Brand)
            }
            SessionLine(sum.todaySession, sum.nextSession)
        }
    }
}

@Composable
private fun SessionLine(today: SummarySession?, next: SummarySession?) {
    val c = KTheme.colors
    val text = when {
        today != null -> {
            val at = Dates.parse(today.startsAt)?.let { Dates.time(it, null) }.orEmpty()
            val base = tr(R.string.classesList_session_today, "time" to at)
            when (today.status) {
                "open" -> "$base · ${stringResource(R.string.classesList_session_open)}"
                "closed" -> "$base · ${stringResource(R.string.classesList_session_closed)}"
                else -> base
            }
        }
        next != null -> tr(R.string.classesList_session_next, "when" to (Dates.parse(next.startsAt)?.let { Dates.dateTime(it, null) }.orEmpty()))
        else -> null
    } ?: return
    Text(text, style = MaterialTheme.typography.bodySmall, color = if (today?.status == "open") c.successFg else c.fgMuted, modifier = Modifier.padding(top = 6.dp))
}

private enum class Filter { Active, Archived, All }

/** Every class (web /workspace/classes), active by default. */
@Composable
fun ProfClasses(graph: AppGraph, onClass: (SchoolClass) -> Unit) {
    val live = rememberLiveRefresh(graph, *PROF_EVENTS)
    val classes = rememberLoaded(refresh = live) { graph.profApi.allClasses() }
    val summary = rememberLoaded(refresh = live) { graph.profApi.summary() }
    var filter by rememberSaveable { mutableStateOf(Filter.Active) }
    var creating by remember { mutableStateOf(false) }
    if (creating) NewClassDialog(graph, onDismiss = { creating = false }) { creating = false; classes.reload(); onClass(it) }
    LoadedContent(classes) { list ->
        val sums = summary.value?.classes.orEmpty().associateBy { it.id }
        val shown = list.filter {
            when (filter) {
                Filter.Active -> !it.archived
                Filter.Archived -> it.archived
                Filter.All -> true
            }
        }
        androidx.compose.foundation.layout.Box(Modifier.fillMaxSize().testTag("prof-classes")) {
            Column(Modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally) {
                Row(COLUMN.padding(horizontal = 16.dp, vertical = 2.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    val counts = mapOf(Filter.Active to list.count { !it.archived }, Filter.Archived to list.count { it.archived }, Filter.All to list.size)
                    for ((f, label) in listOf(
                        Filter.Active to stringResource(R.string.classesList_filter_active),
                        Filter.Archived to stringResource(R.string.classesList_filter_archived),
                        Filter.All to stringResource(R.string.classesList_filter_all),
                    )) FilterPill("$label · ${counts[f]}", filter == f, { filter = f })
                }
                if (shown.isEmpty()) {
                    EmptyState(stringResource(if (list.isEmpty()) R.string.workspace_classes_empty else R.string.classesList_emptyFilter), icon = R.drawable.ic_school)
                } else {
                    LazyColumn(
                        Modifier.fillMaxSize(),
                        contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 8.dp, bottom = 96.dp),
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        itemsIndexed(shown, key = { _, it -> it.id }) { i, c -> ProfClassCard(c, sums[c.id], COLUMN, index = i) { onClass(c) } }
                    }
                }
            }
            if (graph.session.account?.impersonating != true) {
                KFab(stringResource(R.string.class_new), R.drawable.ic_add, onClick = { creating = true }, modifier = Modifier.align(Alignment.BottomEnd).padding(16.dp).testTag("class-new"))
            }
        }
    }
}

/** A new class: its name, a course of the professor's and a semester of the institution; the rest starts as the server's defaults. */
@Composable
private fun NewClassDialog(graph: AppGraph, onDismiss: () -> Unit, onCreated: (SchoolClass) -> Unit) {
    val scope = androidx.compose.runtime.rememberCoroutineScope()
    val courses = rememberLoaded(Unit) { graph.contentApi.courses() }
    val years = rememberLoaded(Unit) { graph.profApi.years() }
    var title by remember { mutableStateOf("") }
    var course by remember { mutableStateOf("") }
    var semester by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<online.kourassa.app.api.ApiResult<*>?>(null) }
    val courseChoices = courses.value?.courses.orEmpty().filter { it.access == "owner" }.map { online.kourassa.app.api.Choice(it.id, it.title) }
    val semesterChoices = years.value.orEmpty().flatMap { y -> y.semesters.map { online.kourassa.app.api.Choice(it.id, "${y.label} · ${it.label}") } }
    androidx.compose.material3.AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.class_new)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                online.kourassa.app.ui.common.ErrorText.text(failure, online.kourassa.app.api.ProfApi.CLASS_ERRORS)?.let { online.kourassa.app.ui.kit.Banner(it, online.kourassa.app.ui.theme.Tone.Danger) }
                online.kourassa.app.ui.kit.KTextField(title, { title = it.take(200) }, stringResource(R.string.class_field_title), hint = stringResource(R.string.class_field_titleHint))
                online.kourassa.app.ui.student.Picker(stringResource(R.string.class_field_course), courseChoices, course, stringResource(R.string.class_field_coursePick), true) { course = it }
                if (years.value != null && semesterChoices.isEmpty()) Text(stringResource(R.string.class_field_noSemester), style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fgMuted)
                else online.kourassa.app.ui.student.Picker(stringResource(R.string.class_field_semester), semesterChoices, semester, stringResource(R.string.class_field_semesterPick), true) { semester = it }
                Text(stringResource(R.string.class_createHint), style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fgMuted)
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(R.string.class_new), loading = busy, enabled = title.isNotBlank() && course.isNotEmpty() && semester.isNotEmpty() && !busy, onClick = {
                busy = true
                scope.launch {
                    when (val r = graph.profApi.createClass(online.kourassa.app.api.ClassSettingsBody.new(title.trim(), course, semester))) {
                        is online.kourassa.app.api.ApiResult.Ok -> onCreated(r.value)
                        else -> failure = r
                    }
                    busy = false
                }
            })
        },
        dismissButton = { online.kourassa.app.ui.kit.GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}
