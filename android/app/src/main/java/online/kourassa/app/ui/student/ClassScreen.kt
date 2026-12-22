package online.kourassa.app.ui.student

import online.kourassa.app.ui.kit.SectionTab
import online.kourassa.app.ui.kit.SectionTabs

import android.content.Intent
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ScrollableTabRow
import androidx.compose.material3.Tab
import androidx.compose.material3.TabRowDefaults
import androidx.compose.material3.TabRowDefaults.tabIndicatorOffset
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.MyClass
import online.kourassa.app.api.MyGrades
import online.kourassa.app.api.StudentItem
import online.kourassa.app.api.StudentSection
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLiveRefresh
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.kit.autoMirror
import online.kourassa.app.ui.markdown.Markdown
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

/** The class page's tabs on the phone (the rest open on the site until their milestone). */
enum class ClassTab { Announcements, Discussion, Attendance, Materials, Assignments, Labs, Quizzes, Presentations, Surveys, Points, Grades, Syllabus, More }

/**
 * A student's class (web /home/classes/{id}): announcements, materials (with
 * the reader), grades and the course syllabus; the other tabs open on the
 * site for now.
 */
@Composable
fun ClassScreen(graph: AppGraph, classId: String, title: String, onBack: () -> Unit) {
    val c = KTheme.colors
    var tab by rememberSaveable(classId) { mutableStateOf(ClassTab.Announcements) }
    var item by rememberSaveable(classId) { mutableStateOf<String?>(null) }
    val live = rememberLiveRefresh(graph, *CLASS_EVENTS)
    val klass = rememberLoaded(classId, refresh = live) { graph.studentApi.klass(classId) }
    val points = rememberLoaded(classId) { graph.engagementApi.mine(classId) }
    val open = item
    if (open != null) {
        BackHandler { item = null }
        ItemScreen(graph, classId, open, onBack = { item = null })
        return
    }
    BackHandler(onBack = onBack)
    Column(Modifier.fillMaxSize().testTag("student-class")) {
        Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 10.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = androidx.compose.foundation.layout.Arrangement.spacedBy(10.dp)) {
            online.kourassa.app.ui.kit.BackButton(onBack, stringResource(R.string.account_phone_back))
            Column(Modifier.weight(1f)) {
                Text(klass.value?.title ?: title, style = MaterialTheme.typography.titleLarge, color = c.fg, modifier = Modifier.semantics { heading() })
                klass.value?.professorName?.takeIf { it.isNotEmpty() }?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
            }
        }
        klass.value?.let { k ->
            if (k.pending) Banner(stringResource(R.string.studentClass_pending), Tone.Warning, Modifier.padding(horizontal = 12.dp))
            if (k.readOnly) Banner(stringResource(R.string.studentClass_readOnly), Tone.Neutral, Modifier.padding(horizontal = 12.dp))
        }
        // The redesign's order: Annonces, Supports, Devoirs, Présence, then the rest under "Plus".
        val tabs = listOf(
            SectionTab(ClassTab.Announcements, stringResource(R.string.announcements_title), R.drawable.ic_notifications),
            SectionTab(ClassTab.Materials, stringResource(R.string.studentClass_section_materials), R.drawable.ic_book),
            SectionTab(ClassTab.Assignments, stringResource(R.string.assignments_studentTitle), R.drawable.ic_list),
            SectionTab(ClassTab.Attendance, stringResource(R.string.studentClass_section_attendance), R.drawable.ic_check),
            SectionTab(ClassTab.Discussion, stringResource(R.string.chat_title), R.drawable.ic_chat),
            SectionTab(ClassTab.Labs, stringResource(R.string.class_tab_labs), R.drawable.ic_school),
            SectionTab(ClassTab.Quizzes, stringResource(R.string.take_title), R.drawable.ic_timer),
            SectionTab(ClassTab.Presentations, stringResource(R.string.class_tab_presentations), R.drawable.ic_person),
            SectionTab(ClassTab.Surveys, stringResource(R.string.class_tab_surveys), R.drawable.ic_list),
            SectionTab(ClassTab.Points, stringResource(R.string.engagement_column), R.drawable.ic_grades),
            SectionTab(ClassTab.Grades, stringResource(R.string.studentClass_section_grades), R.drawable.ic_grades),
            SectionTab(ClassTab.Syllabus, stringResource(R.string.syllabus_label), R.drawable.ic_book),
            SectionTab(ClassTab.More, stringResource(R.string.mobile_more), R.drawable.ic_menu),
        ).filter { it.value != ClassTab.Points || points.value?.enabled == true }
        SectionTabs(tabs, tab, { tab = it }, sheetTitle = klass.value?.title ?: title, moreLabel = stringResource(R.string.mobile_more))
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
            val k = klass.value
            when (tab) {
                ClassTab.Announcements -> AnnouncementsTab(graph, classId, k?.timezone, live)
                ClassTab.Discussion -> online.kourassa.app.ui.chat.ClassChatPanel(graph, classId, live)
                ClassTab.Attendance -> AttendanceTab(graph, classId, k?.timezone, live, readOnly = k?.readOnly == true || graph.session.account?.impersonating == true)
                ClassTab.Materials -> MaterialsTab(graph, classId, live, onItem = { item = it.id })
                ClassTab.Assignments -> AssignmentsTab(graph, classId, k?.timezone, live, readOnly = k?.readOnly == true || graph.session.account?.impersonating == true)
                ClassTab.Labs -> LabsTab(graph, classId, k?.timezone, live, readOnly = k?.readOnly == true || graph.session.account?.impersonating == true)
                ClassTab.Quizzes -> QuizzesTab(graph, classId, k?.timezone, live, readOnly = k?.readOnly == true || graph.session.account?.impersonating == true)
                ClassTab.Presentations -> PresentationsTab(graph, classId, k?.timezone, live, readOnly = k?.readOnly == true || graph.session.account?.impersonating == true)
                ClassTab.Surveys -> SurveysTab(graph, classId, k?.timezone, live, readOnly = k?.readOnly == true || graph.session.account?.impersonating == true)
                ClassTab.Points -> PointsTab(graph, classId, k?.timezone, live, readOnly = k?.readOnly == true || graph.session.account?.impersonating == true)
                ClassTab.Grades -> GradesTab(graph, classId, live)
                ClassTab.Syllabus -> SyllabusTab(graph, classId)
                ClassTab.More -> MoreTab(graph, classId)
            }
        }
    }
}

private val COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

@Composable
private fun AnnouncementsTab(graph: AppGraph, classId: String, zone: String?, live: Int) {
    val page = rememberLoaded(classId, refresh = live) { graph.studentApi.announcements(classId) }
    LoadedContent(page) { p ->
        if (p.announcements.isEmpty()) {
            EmptyState(stringResource(R.string.announcements_empty), icon = R.drawable.ic_chat)
        } else {
            LazyColumn(COLUMN.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                items(p.announcements, key = { it.id }) { a ->
                    KCard(Modifier.fillMaxWidth()) {
                        Text(a.title, style = MaterialTheme.typography.titleMedium, color = KTheme.colors.fg)
                        val at = Dates.parse(a.publishedAt)?.let { Dates.dateTime(it, zone) }.orEmpty()
                        val meta = listOfNotNull(at, a.group?.name, if (a.editedAt != null) stringResource(R.string.announcements_edited) else null).joinToString(" · ")
                        Text(meta, style = MaterialTheme.typography.labelSmall, color = KTheme.colors.fgMuted, modifier = Modifier.padding(bottom = 8.dp))
                        Markdown(a.bodyMd)
                    }
                }
            }
        }
    }
}

@Composable
private fun AttendanceTab(graph: AppGraph, classId: String, zone: String?, live: Int, readOnly: Boolean) {
    val att = rememberLoaded(classId, refresh = live) { graph.studentApi.attendance(classId) }
    LoadedContent(att) { a ->
        Column(COLUMN.verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            a.absence?.let { abs ->
                KCard(Modifier.fillMaxWidth()) {
                    SectionTitle(stringResource(R.string.studentClass_section_attendance))
                    Text("${abs.count} / ${abs.limit}", style = MaterialTheme.typography.headlineSmall, color = if (abs.count >= abs.limit) KTheme.colors.dangerFg else KTheme.colors.fg)
                }
            }
            if (a.sessions.isEmpty()) {
                EmptyState(stringResource(R.string.checkIn_noSession), icon = R.drawable.ic_calendar)
            }
            for (s in a.sessions) {
                KCard(Modifier.fillMaxWidth()) {
                    Text(s.groupName.ifEmpty { stringResource(R.string.attendance_wholeClass) }, style = MaterialTheme.typography.titleMedium, color = KTheme.colors.fg)
                    Dates.parse(s.endsAt)?.let { Text(tr(R.string.checkIn_openUntil, "time" to Dates.time(it, zone)), style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fgMuted) }
                    val rec = s.checkIn
                    if (rec != null) {
                        val at = Dates.parse(rec.checkedInAt)?.let { Dates.time(it, zone) }
                        val label = stringResource(statusLabel(rec.status))
                        StatusChip(if (at != null) tr(R.string.checkIn_recordAt, "status" to label, "time" to at) else label, if (rec.status == "present") Tone.Success else Tone.Warning)
                    } else {
                        CheckInPanel(graph, s.id, onDone = { att.reload() })
                    }
                }
            }
            JustificationsSection(graph, classId, zone, live, readOnly)
        }
    }
}

@Composable
private fun MaterialsTab(graph: AppGraph, classId: String, live: Int, onItem: (StudentItem) -> Unit) {
    val sections = rememberLoaded(classId, refresh = live) { graph.studentApi.materials(classId) }
    LoadedContent(sections) { list ->
        if (list.isEmpty()) {
            EmptyState(stringResource(R.string.reader_empty), icon = R.drawable.ic_book)
        } else {
            val all = list.flatMap { flatten(it) }
            LazyColumn(COLUMN.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                item {
                    Text(tr(R.string.reader_progress, "done" to all.count { it.done }, "total" to all.size), style = MaterialTheme.typography.labelMedium, color = KTheme.colors.fgMuted)
                }
                items(list, key = { it.id }) { s -> SectionCard(s, onItem) }
            }
        }
    }
}

private fun flatten(s: StudentSection): List<StudentItem> = s.items + s.chapters.flatMap { flatten(it) }

@Composable
private fun SectionCard(s: StudentSection, onItem: (StudentItem) -> Unit, depth: Int = 0) {
    val c = KTheme.colors
    KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(vertical = 12.dp)) {
        Text(s.title, style = if (depth == 0) MaterialTheme.typography.titleMedium else MaterialTheme.typography.titleSmall, color = c.fg, modifier = Modifier.padding(horizontal = 16.dp))
        for (i in s.items) ItemRow(i, onItem)
        for (ch in s.chapters) {
            Column(Modifier.padding(start = 12.dp, end = 12.dp, top = 8.dp)) { SectionCard(ch, onItem, depth + 1) }
        }
    }
}

@Composable
private fun ItemRow(i: StudentItem, onItem: (StudentItem) -> Unit) {
    val c = KTheme.colors
    val icon = when (i.kind) {
        "link" -> R.drawable.ic_link
        "file" -> R.drawable.ic_download
        "video" -> R.drawable.ic_school
        else -> R.drawable.ic_book
    }
    Row(
        Modifier.fillMaxWidth().heightIn(min = 52.dp).clickable(role = Role.Button) { onItem(i) }.padding(horizontal = 16.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Icon(painterResource(icon), contentDescription = null, tint = c.fgMuted)
        Text(i.title, style = MaterialTheme.typography.bodyLarge, color = c.fg, modifier = Modifier.weight(1f))
        if (i.done) StatusChip(stringResource(R.string.reader_done), Tone.Success)
    }
}

/** One item: a page in Markdown, or a link, file or video opened outside; "done" on all. */
@Composable
private fun ItemScreen(graph: AppGraph, classId: String, itemId: String, onBack: () -> Unit) {
    val c = KTheme.colors
    val context = LocalContext.current
    val openFile = online.kourassa.app.ui.common.rememberFileOpener(graph)
    val scope = rememberCoroutineScope()
    val loaded = rememberLoaded(classId, itemId) { graph.studentApi.item(classId, itemId) }
    var done by rememberSaveable(itemId) { mutableStateOf<Boolean?>(null) }
    Column(Modifier.fillMaxSize()) {
        Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 10.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = androidx.compose.foundation.layout.Arrangement.spacedBy(10.dp)) {
            online.kourassa.app.ui.kit.BackButton(onBack, stringResource(R.string.account_phone_back))
            Text(loaded.value?.title.orEmpty(), style = MaterialTheme.typography.titleLarge, color = c.fg, modifier = Modifier.weight(1f).semantics { heading() })
        }
        LoadedContent(loaded) { item ->
            val isDone = done ?: item.done
            Column(COLUMN.verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                if (!item.bodyMd.isNullOrBlank()) Markdown(item.bodyMd)
                val target = item.file?.url?.takeIf { it.isNotEmpty() }?.let { if (it.startsWith("/")) graph.serverUrl + it else it } ?: item.url
                if (target != null && (target.startsWith("https://") || target.startsWith("http://"))) {
                    SecondaryButton(
                        item.file?.name?.ifEmpty { null } ?: item.title,
                        onClick = {
                            val f = item.file
                            if (f != null && f.url.isNotEmpty()) openFile(f.url, f.name.ifEmpty { item.title }, f.mime)
                            else runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, target.toUri())) }
                        },
                        icon = if (item.file != null) R.drawable.ic_download else R.drawable.ic_link,
                    )
                }
                if (item.unlocks && !isDone) Text(stringResource(R.string.reader_unlocks), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                SecondaryButton(
                    stringResource(if (isDone) R.string.reader_undo else R.string.reader_markDone),
                    onClick = {
                        val next = !isDone
                        done = next
                        scope.launch { if (graph.studentApi.setDone(classId, itemId, next) !is ApiResult.Ok) done = !next }
                    },
                )
            }
        }
    }
}

@Composable
private fun GradesTab(graph: AppGraph, classId: String, live: Int) {
    val grades = rememberLoaded(classId, refresh = live) { graph.studentApi.grades(classId) }
    LoadedContent(grades) { g -> GradesView(g) }
}

@Composable
fun GradesView(g: MyGrades) {
    val c = KTheme.colors
    val scale = g.rules.scale
    fun fmt(v: Double) = if (v % 1.0 == 0.0) v.toInt().toString() else String.format(java.util.Locale.getDefault(), "%.2f", v)
    Column(COLUMN.verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        if (g.columns.isEmpty()) {
            EmptyState(stringResource(R.string.grades_emptyTitle), body = stringResource(R.string.grades_emptyDescription), icon = R.drawable.ic_grades)
            return@Column
        }
        KCard(Modifier.fillMaxWidth()) {
            SectionTitle(stringResource(R.string.myGrades_final))
            val f = g.final
            when {
                f != null -> {
                    Text(tr(R.string.myGrades_grade, "grade" to fmt(f), "max" to fmt(scale)), style = MaterialTheme.typography.headlineMedium, color = c.fg)
                    g.passed?.let { StatusChip(stringResource(if (it) R.string.myGrades_passed else R.string.myGrades_failed), if (it) Tone.Success else Tone.Danger) }
                }
                !g.finalReady -> Text(stringResource(R.string.myGrades_finalPending), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
                else -> Text(stringResource(R.string.myGrades_finalNone), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
            }
        }
        val byCategory = g.columns.groupBy { it.categoryId }
        for (cat in g.categories) {
            val cols = byCategory[cat.id].orEmpty()
            if (cols.isEmpty()) continue
            KCard(Modifier.fillMaxWidth()) {
                Text(cat.name, style = MaterialTheme.typography.titleMedium, color = c.fg)
                cat.average?.let { Text(tr(R.string.myGrades_average, "grade" to fmt(it), "max" to fmt(scale)), style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
                for (col in cols) GradeRow(col.title, col.cell.status, col.cell.value, scale, col.cell.dropped, ::fmt)
            }
        }
        val loose = byCategory[null].orEmpty()
        if (loose.isNotEmpty()) {
            KCard(Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.myGrades_uncategorized), style = MaterialTheme.typography.titleMedium, color = c.fg)
                for (col in loose) GradeRow(col.title, col.cell.status, col.cell.value, scale, col.cell.dropped, ::fmt)
            }
        }
    }
}

@Composable
private fun GradeRow(title: String, status: String, value: Double?, scale: Double, dropped: Boolean, fmt: (Double) -> String) {
    val c = KTheme.colors
    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
        Text(title, style = MaterialTheme.typography.bodyLarge, color = c.fg, modifier = Modifier.weight(1f))
        when (status) {
            "graded" -> Text(
                tr(R.string.myGrades_grade, "grade" to fmt(value ?: 0.0), "max" to fmt(scale)) + if (dropped) " · " + stringResource(R.string.myGrades_dropped) else "",
                style = MaterialTheme.typography.titleSmall,
                color = c.fg,
            )
            "missing" -> StatusChip(stringResource(R.string.myGrades_status_missing), Tone.Danger)
            "excused" -> StatusChip(stringResource(R.string.myGrades_status_excused), Tone.Neutral)
            else -> StatusChip(stringResource(R.string.myGrades_status_pending), Tone.Warning)
        }
    }
}

@Composable
private fun SyllabusTab(graph: AppGraph, classId: String) {
    val s = rememberLoaded(classId) { graph.studentApi.syllabus(classId) }
    LoadedContent(s) { syl ->
        Column(COLUMN.verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (syl.courseTitle.isNotEmpty()) Text(syl.courseTitle, style = MaterialTheme.typography.titleLarge, color = KTheme.colors.fg)
            if (syl.syllabusMd.isBlank()) {
                EmptyState(stringResource(R.string.syllabus_emptyTip), icon = R.drawable.ic_book)
            } else {
                Markdown(syl.syllabusMd)
            }
        }
    }
}

@Composable
private fun MoreTab(graph: AppGraph, classId: String) {
    val context = LocalContext.current
    Box(Modifier.fillMaxSize().padding(24.dp), contentAlignment = Alignment.Center) {
        EmptyState(
            stringResource(R.string.mobile_soon_title),
            body = stringResource(R.string.mobile_soon_body),
            icon = R.drawable.ic_school,
            modifier = Modifier.widthIn(max = 420.dp),
            action = {
                SecondaryButton(
                    stringResource(R.string.mobile_open_web),
                    onClick = { runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, "${graph.serverUrl}/home/classes/$classId".toUri())) } },
                    icon = R.drawable.ic_link,
                )
            },
        )
    }
}
