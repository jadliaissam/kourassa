package online.kourassa.app.ui.prof

import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.horizontalScroll
import androidx.activity.compose.BackHandler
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
import androidx.compose.foundation.layout.widthIn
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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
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
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.Meeting
import online.kourassa.app.api.MeetingInput
import online.kourassa.app.api.MeetingPatch
import online.kourassa.app.api.Milestone
import online.kourassa.app.api.MilestoneInput
import online.kourassa.app.api.MilestonePatch
import online.kourassa.app.api.PhdDeliverableBody
import online.kourassa.app.api.PhdInput
import online.kourassa.app.api.PhdPatch
import online.kourassa.app.api.PhdRecord
import online.kourassa.app.api.ProfMentorApi
import online.kourassa.app.api.Project
import online.kourassa.app.api.ProjectInput
import online.kourassa.app.api.ProjectPatch
import online.kourassa.app.api.StageInput
import online.kourassa.app.api.StagePatch
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberFileOpener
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
import online.kourassa.app.ui.kit.Segmented
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.markdown.Markdown
import online.kourassa.app.ui.student.DateTimeField
import online.kourassa.app.ui.student.Picker
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private val MENTOR_COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

internal fun projectKindLabel(k: String) = when (k) {
    "pfe" -> R.string.projects_kind_pfe
    "internship" -> R.string.projects_kind_internship
    else -> R.string.projects_kind_project
}

internal fun projectStateLabel(s: String) = when (s) {
    "completed" -> R.string.projects_state_completed
    "archived" -> R.string.projects_state_archived
    else -> R.string.projects_state_active
}

internal fun stepStatusLabel(s: String) = when (s) {
    "in_progress" -> R.string.projects_milestones_status_in_progress
    "done" -> R.string.projects_milestones_status_done
    else -> R.string.projects_milestones_status_todo
}

internal fun stepTone(s: String) = when (s) {
    "done" -> Tone.Success
    "in_progress" -> Tone.Brand
    else -> Tone.Neutral
}

internal fun phdStateLabel(s: String) = when (s) {
    "defended" -> R.string.phd_state_defended
    "suspended" -> R.string.phd_state_suspended
    "archived" -> R.string.phd_state_archived
    else -> R.string.phd_state_active
}

/** A search box over students or professors; a hit is picked with a tap. */
@Composable
private fun PersonSearch(label: String, empty: String, search: suspend (String) -> ApiResult<List<Pair<String, String>>>, onPick: (String, String) -> Unit) {
    var q by remember { mutableStateOf("") }
    var hits by remember { mutableStateOf<List<Pair<String, String>>>(emptyList()) }
    var searched by remember { mutableStateOf(false) }
    LaunchedEffect(q) {
        searched = false
        if (q.trim().length < 2) { hits = emptyList(); return@LaunchedEffect }
        delay(300)
        hits = (search(q.trim()) as? ApiResult.Ok)?.value.orEmpty()
        searched = true
    }
    KTextField(q, { q = it.take(100) }, label, hint = stringResource(R.string.projects_students_searchHint))
    for ((id, name) in hits.take(8)) ListRow(name, onClick = { onPick(id, name); q = "" })
    if (searched && hits.isEmpty()) Text(empty, style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fgMuted)
}

@Composable
private fun TabsRow(tabs: List<Pair<Int, String>>, tab: Int, onTab: (Int) -> Unit) {
    online.kourassa.app.ui.kit.UnderlineTabs(tabs, tab, onTab)
}

@Composable
private fun ConfirmDelete(title: String, body: String, onDismiss: () -> Unit, onConfirm: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = { Text(body) },
        confirmButton = { DangerButton(stringResource(R.string.common_delete), onClick = { onDismiss(); onConfirm() }) },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

// ---------------------------------------------------------------- Projects

/** The professor's supervised projects: list by state, search, new, and one project's screen. */
@Composable
fun ProfProjects(graph: AppGraph, onBack: () -> Unit) {
    val c = KTheme.colors
    var state by rememberSaveable { mutableStateOf("active") }
    var q by rememberSaveable { mutableStateOf("") }
    var open by rememberSaveable { mutableStateOf<String?>(null) }
    var creating by remember { mutableStateOf(false) }
    var query by remember { mutableStateOf("") }
    LaunchedEffect(q) { delay(300); query = q.trim().takeIf { it.length >= 2 }.orEmpty() }
    val list = rememberLoaded(state, query) { graph.profMentorApi.projects(state, "", query) }
    open?.let { id ->
        BackHandler { open = null; list.reload() }
        ProjectScreenProf(graph, id, onBack = { open = null; list.reload() })
        return
    }
    val readOnly = graph.session.account?.impersonating == true
    Column(Modifier.fillMaxSize().testTag("prof-projects"), horizontalAlignment = Alignment.CenterHorizontally) {
        BackHeader(stringResource(R.string.projects_title), null, onBack)
        Column(MENTOR_COLUMN.padding(horizontal = 16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                for ((v, label) in ProfMentorApi.STATES.map { it to stringResource(projectStateLabel(it)) } + ("" to stringResource(R.string.projects_filter_allStates))) {
                    online.kourassa.app.ui.kit.FilterPill(label, state == v, onClick = { state = v })
                }
            }
            KTextField(q, { q = it.take(100) }, stringResource(R.string.projects_list_search))
        }
        LoadedContent(list) { projects ->
          online.kourassa.app.ui.kit.FabBox(if (readOnly) null else stringResource(R.string.projects_new), onFab = { creating = true }) {
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 12.dp, bottom = 96.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                if (projects.isEmpty()) item(key = "empty") {
                    if (query.isNotEmpty()) EmptyState(stringResource(R.string.projects_list_noResult), body = stringResource(R.string.projects_list_noResultHint), icon = R.drawable.ic_groups)
                    else EmptyState(stringResource(R.string.projects_empty), body = stringResource(R.string.projects_emptyHint), icon = R.drawable.ic_groups)
                }
                if (projects.isNotEmpty()) item(key = "list") {
                    online.kourassa.app.ui.kit.GroupCard(projects, MENTOR_COLUMN) { p ->
                        online.kourassa.app.ui.kit.KRow(
                            p.title,
                            subtitle = listOf(stringResource(projectKindLabel(p.kind)), p.students.joinToString(", ") { it.displayName }).filter { it.isNotBlank() }.joinToString(" · "),
                            icon = R.drawable.ic_groups,
                            tone = when (p.kind) { "internship" -> Tone.Warning; "pfe" -> Tone.Brand; else -> Tone.Accent },
                            onClick = { open = p.id },
                        ) { StatusChip(stringResource(projectStateLabel(p.state)), if (p.state == "active") Tone.Success else Tone.Neutral) }
                    }
                }
            }
          }
        }
    }
    if (creating) ProjectDialog(graph, null, onDismiss = { creating = false }) { creating = false; open = it.id }
}

@Composable
private fun ProjectDialog(graph: AppGraph, p: Project?, onDismiss: () -> Unit, onSaved: (Project) -> Unit) {
    val scope = rememberCoroutineScope()
    var title by remember { mutableStateOf(p?.title.orEmpty()) }
    var kind by remember { mutableStateOf(p?.kind ?: "pfe") }
    var description by remember { mutableStateOf(p?.descriptionMd.orEmpty()) }
    var company by remember { mutableStateOf(p?.companyName.orEmpty()) }
    var external by remember { mutableStateOf(p?.externalSupervisor.orEmpty()) }
    var starts by remember { mutableStateOf(p?.startsOn.orEmpty()) }
    var ends by remember { mutableStateOf(p?.endsOn.orEmpty()) }
    var students by remember { mutableStateOf<List<Pair<String, String>>>(emptyList()) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(if (p == null) R.string.projects_createTitle else R.string.projects_edit)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                ErrorText.text(failure, ProfMentorApi.PROJECT_ERRORS)?.let { Banner(it, Tone.Danger) }
                KTextField(title, { title = it.take(200) }, stringResource(R.string.projects_field_title))
                Picker(stringResource(R.string.projects_field_kind), ProfMentorApi.KINDS.map { online.kourassa.app.api.Choice(it, stringResource(projectKindLabel(it))) }, kind, "", true) { kind = it }
                KTextField(description, { description = it.take(50_000) }, stringResource(R.string.projects_field_description), singleLine = false)
                KTextField(company, { company = it.take(200) }, stringResource(R.string.projects_field_company))
                KTextField(external, { external = it.take(200) }, stringResource(R.string.projects_field_externalSupervisor))
                Text(stringResource(R.string.projects_field_startsOn), style = MaterialTheme.typography.labelMedium, color = KTheme.colors.fgMuted)
                DateTimeField("date", starts, true) { starts = it }
                Text(stringResource(R.string.projects_field_endsOn), style = MaterialTheme.typography.labelMedium, color = KTheme.colors.fgMuted)
                DateTimeField("date", ends, true) { ends = it }
                if (p == null) {
                    SectionTitle(tr(R.string.projects_students_optional, "max" to 6))
                    for ((id, name) in students) ListRow(name, trailing = {
                        IconButton(onClick = { students = students.filterNot { it.first == id } }) { Icon(painterResource(R.drawable.ic_close), tr(R.string.projects_students_removeNamed, "name" to name)) }
                    })
                    if (students.size < 6) PersonSearch(stringResource(R.string.projects_students_search), stringResource(R.string.projects_students_searchEmpty), { s ->
                        when (val r = graph.profMentorApi.projectStudents(s)) { is ApiResult.Ok -> ApiResult.Ok(r.value.map { it.id to listOf(it.displayName, it.email).filter(String::isNotBlank).joinToString(" · ") }); else -> ApiResult.Ok(emptyList()) }
                    }) { id, name -> if (students.none { it.first == id }) students = students + (id to name) }
                }
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(if (p == null) R.string.projects_createSubmit else R.string.projects_save), loading = busy, enabled = title.isNotBlank() && !busy, onClick = {
                busy = true
                scope.launch {
                    val r = if (p == null) graph.profMentorApi.createProject(ProjectInput(title.trim(), kind, description, company.trim(), external.trim(), starts.ifEmpty { null }, ends.ifEmpty { null }, students.map { it.first }))
                    else graph.profMentorApi.patchProject(p.id, ProjectPatch(title = title.trim(), kind = kind, descriptionMd = description, companyName = company.trim(), externalSupervisor = external.trim(), startsOn = starts, endsOn = ends))
                    when (r) { is ApiResult.Ok -> onSaved(r.value); else -> failure = r }
                    busy = false
                }
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

@Composable
private fun ProjectScreenProf(graph: AppGraph, id: String, onBack: () -> Unit) {
    var refresh by remember { mutableIntStateOf(0) }
    val project = rememberLoaded(id, refresh = refresh) { graph.profMentorApi.project(id) }
    var tab by rememberSaveable(id) { mutableIntStateOf(0) }
    val p = project.value
    Column(Modifier.fillMaxSize()) {
        BackHeader(p?.title ?: stringResource(R.string.projects_title), p?.let { "${stringResource(projectKindLabel(it.kind))} · ${stringResource(projectStateLabel(it.state))}" }, onBack)
        TabsRow(
            listOf(
                0 to stringResource(R.string.projects_tab_details), 1 to stringResource(R.string.projects_tab_plan), 2 to stringResource(R.string.projects_tab_meetings),
                3 to stringResource(R.string.projects_tab_reports), 4 to stringResource(R.string.projects_tab_discussion),
            ),
            tab,
        ) { tab = it }
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
            LoadedContent(project) { x ->
                val ro = x.readOnly || graph.session.account?.impersonating == true
                when (tab) {
                    0 -> ProjectDetails(graph, x, ro, onChanged = { refresh++ }, onDeleted = onBack)
                    1 -> MilestonesPane(graph, x, ro)
                    2 -> MeetingsPane(graph, x, ro)
                    3 -> ReportsPane(graph, x, ro)
                    else -> online.kourassa.app.ui.chat.ProjectChatPanel(graph, x, professor = true)
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ProjectDetails(graph: AppGraph, p: Project, readOnly: Boolean, onChanged: () -> Unit, onDeleted: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var editing by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf(false) }
    var unlinking by remember { mutableStateOf<Pair<String, String>?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    fun run(call: suspend () -> ApiResult<*>, after: () -> Unit = onChanged) = scope.launch {
        when (val r = call()) { is ApiResult.Ok -> { failure = null; after() }; else -> failure = r }
    }
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Column(MENTOR_COLUMN, verticalArrangement = Arrangement.spacedBy(10.dp)) {
            ErrorText.text(failure, ProfMentorApi.PROJECT_ERRORS)?.let { Banner(it, Tone.Danger) }
            if (p.readOnly) Banner(stringResource(if (p.state == "archived") R.string.projects_readOnlyArchived else R.string.projects_readOnlyBanner), Tone.Neutral)
            KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
                if (p.descriptionMd.isBlank()) Text(stringResource(R.string.projects_noDescription), color = c.fgMuted) else Markdown(p.descriptionMd)
            }
            val facts = listOf(
                R.string.projects_field_company to p.companyName,
                R.string.projects_field_externalSupervisor to p.externalSupervisor,
                R.string.projects_field_startsOn to p.startsOn.orEmpty(),
                R.string.projects_field_endsOn to p.endsOn.orEmpty(),
                R.string.projects_field_semester to p.semesterLabel.orEmpty(),
            ).filter { it.second.isNotBlank() }
            if (facts.isNotEmpty()) online.kourassa.app.ui.kit.GroupCard(facts, dividerStart = 14.dp) { (label, v) -> online.kourassa.app.ui.kit.KeyValueRow(stringResource(label), v) }
            if (graph.session.account?.impersonating != true) FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (!p.readOnly) SecondaryButton(stringResource(R.string.projects_edit), onClick = { editing = true })
                when (p.state) {
                    "active" -> {
                        GhostButton(stringResource(R.string.projects_action_complete), onClick = { run({ graph.profMentorApi.patchProject(p.id, ProjectPatch(state = "completed")) }) })
                        GhostButton(stringResource(R.string.projects_action_archive), onClick = { run({ graph.profMentorApi.patchProject(p.id, ProjectPatch(state = "archived")) }) })
                    }
                    "completed" -> GhostButton(stringResource(R.string.projects_action_activate), onClick = { run({ graph.profMentorApi.patchProject(p.id, ProjectPatch(state = "active")) }) })
                    else -> GhostButton(stringResource(R.string.projects_action_unarchive), onClick = { run({ graph.profMentorApi.patchProject(p.id, ProjectPatch(state = "active")) }) })
                }
                GhostButton(stringResource(R.string.projects_action_delete), onClick = { deleting = true })
            }
            online.kourassa.app.ui.kit.SectionHeader("${stringResource(R.string.projects_students_title)} · ${p.students.size} / 6", Modifier.padding(top = 6.dp))
            KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(vertical = 2.dp)) {
                if (p.students.isEmpty()) Text(stringResource(R.string.projects_students_empty), Modifier.padding(14.dp), color = c.fgMuted)
                p.students.forEachIndexed { i, s ->
                    if (i > 0) online.kourassa.app.ui.kit.RowDivider(start = 62.dp)
                    Row(Modifier.fillMaxWidth().heightIn(min = 54.dp).padding(horizontal = 14.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        online.kourassa.app.ui.kit.Avatar(s.displayName, size = 36.dp)
                        Text(s.displayName, style = MaterialTheme.typography.titleSmall, color = c.fg, modifier = Modifier.weight(1f))
                        if (!readOnly) online.kourassa.app.ui.kit.CircleIconButton(R.drawable.ic_close, tr(R.string.projects_students_removeNamed, "name" to s.displayName), { unlinking = s.accountId to s.displayName })
                    }
                }
                if (!readOnly && p.students.size < 6) Column(Modifier.padding(horizontal = 14.dp, vertical = 10.dp)) {
                    PersonSearch(stringResource(R.string.projects_students_search), stringResource(R.string.projects_students_searchEmpty), { s ->
                        when (val r = graph.profMentorApi.projectStudents(s)) { is ApiResult.Ok -> ApiResult.Ok(r.value.map { it.id to listOf(it.displayName, it.email).filter(String::isNotBlank).joinToString(" · ") }); else -> ApiResult.Ok(emptyList()) }
                    }) { sid, _ -> run({ graph.profMentorApi.linkStudent(p.id, sid) }) }
                }
            }
        }
    }
    if (editing) ProjectDialog(graph, p, onDismiss = { editing = false }) { editing = false; onChanged() }
    if (deleting) ConfirmDelete(stringResource(R.string.projects_deleteConfirmTitle), stringResource(R.string.projects_deleteConfirmBody), { deleting = false }) {
        run({ graph.profMentorApi.deleteProject(p.id) }, onDeleted)
    }
    unlinking?.let { (sid, name) ->
        ConfirmDelete(stringResource(R.string.projects_students_unlinkConfirmTitle), tr(R.string.projects_students_unlinkConfirmBody, "name" to name), { unlinking = null }) {
            run({ graph.profMentorApi.unlinkStudent(p.id, sid) })
        }
    }
}

/** A title, a Markdown text and a wall-clock date or day, for a milestone, a meeting or a PhD stage. */
@Composable
private fun StepDialog(title: String, dateType: String, dateLabel: String, requireDate: Boolean, initial: Triple<String, String, String>, extraLabel: String? = null, onDismiss: () -> Unit, onSave: (String, String, String, String) -> Unit) {
    var name by remember { mutableStateOf(initial.first) }
    var text by remember { mutableStateOf(initial.second) }
    var date by remember { mutableStateOf(initial.third) }
    var extra by remember { mutableStateOf("") }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                KTextField(name, { name = it.take(200) }, stringResource(R.string.projects_field_title))
                if (extraLabel != null) KTextField(extra, { extra = it.take(200) }, extraLabel)
                KTextField(text, { text = it.take(10_000) }, stringResource(R.string.projects_milestones_field_description), singleLine = false)
                Text(dateLabel, style = MaterialTheme.typography.labelMedium, color = KTheme.colors.fgMuted)
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.weight(1f)) { DateTimeField(dateType, date, true) { date = it } }
                    if (date.isNotEmpty() && !requireDate) IconButton(onClick = { date = "" }) { Icon(painterResource(R.drawable.ic_close), stringResource(R.string.search_clear)) }
                }
            }
        },
        confirmButton = { PrimaryButton(stringResource(R.string.common_save), enabled = name.isNotBlank() && (!requireDate || date.length >= 16), onClick = { onSave(name.trim(), text, date, extra.trim()) }) },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

private fun zoneOf(graph: AppGraph) = graph.session.account?.activeOrgTimezone ?: java.util.TimeZone.getDefault().id

private fun wallOf(v: String?, zone: String) = Dates.parse(v)?.let { wallClock(it, zone) }?.let { "${it.first}T${it.second}" }.orEmpty()

@Composable
private fun MilestonesPane(graph: AppGraph, p: Project, readOnly: Boolean) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val zone = zoneOf(graph)
    var refresh by remember { mutableIntStateOf(0) }
    val list = rememberLoaded(p.id, refresh = refresh) { graph.profMentorApi.milestones(p.id) }
    var editing by remember { mutableStateOf<Milestone?>(null) }
    var adding by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf<Milestone?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    fun run(call: suspend () -> ApiResult<*>) = scope.launch { when (val r = call()) { is ApiResult.Ok -> { failure = null; refresh++ }; else -> failure = r } }
    LoadedContent(list) { ms ->
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            failure?.let { f -> item(key = "err") { Banner(ErrorText.text(f, ProfMentorApi.PROJECT_ERRORS) ?: "", Tone.Danger, MENTOR_COLUMN) } }
            item(key = "progress") {
                Text(tr(R.string.projects_overviewTab_progressValue, "done" to ms.count { it.status == "done" }, "total" to ms.size), MENTOR_COLUMN, style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
            }
            if (!readOnly) item(key = "add") { PrimaryButton(stringResource(R.string.projects_milestones_add), onClick = { adding = true }, modifier = MENTOR_COLUMN) }
            if (ms.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.projects_milestones_empty), body = stringResource(R.string.projects_milestones_emptyHint), icon = R.drawable.ic_list) }
            items(ms, key = { it.id }) { m ->
                StepCard(m.title, m.descriptionMd, m.status, m.dueAt?.let { Dates.parse(it) }?.let { tr(R.string.projects_milestones_dueAt, "date" to Dates.dateTime(it, zone)) }, readOnly,
                    onStatus = { s -> run { graph.profMentorApi.patchMilestone(p.id, m.id, MilestonePatch(status = s)) } },
                    onEdit = { editing = m }, onDelete = { deleting = m })
            }
        }
    }
    if (adding) StepDialog(stringResource(R.string.projects_milestones_add), "datetime", tr(R.string.projects_milestones_field_dueAt, "zone" to zone), false, Triple("", "", ""), onDismiss = { adding = false }) { t, d, at, _ ->
        adding = false; run { graph.profMentorApi.addMilestone(p.id, MilestoneInput(t, d, at.ifEmpty { null })) }
    }
    editing?.let { m ->
        StepDialog(stringResource(R.string.projects_milestones_edit), "datetime", tr(R.string.projects_milestones_field_dueAt, "zone" to zone), false, Triple(m.title, m.descriptionMd, wallOf(m.dueAt, zone)), onDismiss = { editing = null }) { t, d, at, _ ->
            editing = null; run { graph.profMentorApi.patchMilestone(p.id, m.id, MilestonePatch(title = t, descriptionMd = d, dueAt = at)) }
        }
    }
    deleting?.let { m -> ConfirmDelete(stringResource(R.string.projects_milestones_deleteConfirmTitle), stringResource(R.string.projects_milestones_deleteConfirmBody), { deleting = null }) { run { graph.profMentorApi.deleteMilestone(p.id, m.id) } } }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun StepCard(title: String, description: String, status: String, due: String?, readOnly: Boolean, onStatus: (String) -> Unit, onEdit: () -> Unit, onDelete: () -> Unit) {
    val c = KTheme.colors
    KCard(MENTOR_COLUMN, contentPadding = PaddingValues(14.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            online.kourassa.app.ui.kit.IconTile(R.drawable.ic_check, stepTone(status))
            Column(Modifier.weight(1f)) {
                Text(title, style = MaterialTheme.typography.titleSmall, color = c.fg)
                due?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
            }
            StatusChip(stringResource(stepStatusLabel(status)), stepTone(status))
        }
        if (description.isNotBlank()) Markdown(description)
        if (!readOnly) FlowRow(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            for (s in ProfMentorApi.STEP_STATUSES) if (s != status) GhostButton(stringResource(stepStatusLabel(s)), onClick = { onStatus(s) })
            GhostButton(stringResource(R.string.projects_milestones_edit), onClick = onEdit)
            GhostButton(stringResource(R.string.common_delete), onClick = onDelete)
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun MeetingsPane(graph: AppGraph, p: Project, readOnly: Boolean) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val zone = zoneOf(graph)
    var refresh by remember { mutableIntStateOf(0) }
    val list = rememberLoaded(p.id, refresh = refresh) { graph.profMentorApi.meetings(p.id) }
    var adding by remember { mutableStateOf(false) }
    var closing by remember { mutableStateOf<Meeting?>(null) }
    var deleting by remember { mutableStateOf<Meeting?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    fun run(call: suspend () -> ApiResult<*>) = scope.launch { when (val r = call()) { is ApiResult.Ok -> { failure = null; refresh++ }; else -> failure = r } }
    LoadedContent(list) { ms ->
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            failure?.let { f -> item(key = "err") { Banner(ErrorText.text(f, ProfMentorApi.PROJECT_ERRORS) ?: "", Tone.Danger, MENTOR_COLUMN) } }
            if (!readOnly) item(key = "add") { PrimaryButton(stringResource(R.string.projects_meetings_add), onClick = { adding = true }, modifier = MENTOR_COLUMN) }
            if (ms.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.projects_meetings_empty), body = stringResource(R.string.projects_meetings_emptyHint), icon = R.drawable.ic_calendar) }
            items(ms, key = { it.id }) { m ->
                KCard(MENTOR_COLUMN, contentPadding = PaddingValues(14.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        online.kourassa.app.ui.kit.IconTile(R.drawable.ic_calendar, if (m.state == "held") Tone.Success else if (m.state == "cancelled") Tone.Danger else Tone.Brand)
                        Column(Modifier.weight(1f)) {
                            Text(m.title, style = MaterialTheme.typography.titleSmall, color = c.fg)
                            val meta = listOfNotNull(Dates.parse(m.scheduledAt)?.let { Dates.dateTime(it, zone) }, m.location.ifBlank { null }).joinToString(" · ")
                            if (meta.isNotEmpty()) Text(meta, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        }
                        StatusChip(stringResource(when (m.state) { "held" -> R.string.projects_meetings_state_held; "cancelled" -> R.string.projects_meetings_state_cancelled; else -> R.string.projects_meetings_state_scheduled }), if (m.state == "held") Tone.Success else Tone.Neutral)
                    }
                    if (m.agendaMd.isNotBlank()) Markdown(m.agendaMd)
                    if (m.minutesMd.isNotBlank()) { SectionTitle(stringResource(R.string.projects_meetings_minutesLabel)); Markdown(m.minutesMd) }
                    if (!readOnly) FlowRow(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        if (m.state == "scheduled") GhostButton(stringResource(R.string.projects_meetings_close), onClick = { closing = m })
                        GhostButton(stringResource(R.string.projects_meetings_delete), onClick = { deleting = m })
                    }
                }
            }
        }
    }
    if (adding) StepDialog(stringResource(R.string.projects_meetings_add), "datetime", tr(R.string.projects_meetings_field_scheduledAt, "zone" to zone), true, Triple("", "", ""), extraLabel = stringResource(R.string.projects_meetings_field_location), onDismiss = { adding = false }) { t, d, at, loc ->
        adding = false; run { graph.profMentorApi.addMeeting(p.id, MeetingInput(t, at, loc, d)) }
    }
    closing?.let { m ->
        var minutes by remember(m.id) { mutableStateOf(m.minutesMd) }
        AlertDialog(
            onDismissRequest = { closing = null },
            title = { Text(stringResource(R.string.projects_meetings_close)) },
            text = { KTextField(minutes, { minutes = it.take(20_000) }, stringResource(R.string.projects_meetings_field_minutes), singleLine = false) },
            confirmButton = { PrimaryButton(stringResource(R.string.projects_meetings_closeSubmit), onClick = { closing = null; run { graph.profMentorApi.patchMeeting(p.id, m.id, MeetingPatch(state = "held", minutesMd = minutes)) } }) },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { closing = null }) },
            containerColor = c.surface,
        )
    }
    deleting?.let { m -> ConfirmDelete(stringResource(R.string.projects_meetings_deleteConfirmTitle), stringResource(R.string.projects_meetings_deleteConfirmBody), { deleting = null }) { run { graph.profMentorApi.deleteMeeting(p.id, m.id) } } }
}

@Composable
private fun ReportsPane(graph: AppGraph, p: Project, readOnly: Boolean) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val open = rememberFileOpener(graph)
    var refresh by remember { mutableIntStateOf(0) }
    val list = rememberLoaded(p.id, refresh = refresh) { graph.profMentorApi.projectReports(p.id) }
    var giving by remember { mutableStateOf<String?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    LoadedContent(list) { reports ->
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            failure?.let { f -> item(key = "err") { Banner(ErrorText.text(f, ProfMentorApi.PROJECT_ERRORS) ?: "", Tone.Danger, MENTOR_COLUMN) } }
            if (reports.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.projects_reports_empty), icon = R.drawable.ic_inbox) }
            items(reports, key = { it.id }) { r ->
                KCard(MENTOR_COLUMN, contentPadding = PaddingValues(vertical = 12.dp)) {
                    Column(Modifier.padding(horizontal = 20.dp)) {
                        Text(tr(R.string.projects_reports_rev, "rev" to r.rev), style = MaterialTheme.typography.titleSmall, color = c.fg)
                        Text(tr(R.string.projects_reports_submittedBy, "name" to r.submittedByName, "date" to (Dates.parse(r.createdAt)?.let { Dates.dateTime(it, null) } ?: "")), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        if (r.noteMd.isNotBlank()) Markdown(r.noteMd)
                    }
                    for (f in r.files) ListRow(f.name, icon = R.drawable.ic_download, onClick = { open(graph.profMentorApi.projectFileUrl(p.id, f.id), f.name, f.mime) })
                    Column(Modifier.padding(horizontal = 20.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        for (fb in r.feedback) {
                            StatusChip(stringResource(feedbackLabel(fb.status)), if (fb.status == "approved") Tone.Success else if (fb.status == "needs_revision") Tone.Warning else Tone.Neutral)
                            Text(tr(R.string.projects_reports_feedback_by, "name" to fb.authorName, "date" to (Dates.parse(fb.createdAt)?.let { Dates.dateTime(it, null) } ?: "")), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                            if (fb.commentMd.isNotBlank()) Markdown(fb.commentMd)
                        }
                        if (!readOnly) SecondaryButton(stringResource(R.string.projects_reports_feedback_open), onClick = { giving = r.id })
                    }
                }
            }
        }
    }
    giving?.let { rid ->
        var status by remember(rid) { mutableStateOf("approved") }
        var comment by remember(rid) { mutableStateOf("") }
        AlertDialog(
            onDismissRequest = { giving = null },
            title = { Text(stringResource(R.string.projects_reports_feedback_open)) },
            text = {
                Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Picker(stringResource(R.string.projects_reports_feedback_statusLabel), ProfMentorApi.FEEDBACK.map { online.kourassa.app.api.Choice(it, stringResource(feedbackLabel(it))) }, status, "", true) { status = it }
                    KTextField(comment, { comment = it.take(10_000) }, stringResource(if (status == "commented") R.string.projects_reports_feedback_commentRequiredLabel else R.string.projects_reports_feedback_commentLabel), singleLine = false)
                }
            },
            confirmButton = {
                PrimaryButton(stringResource(R.string.projects_reports_feedback_submit), enabled = status != "commented" || comment.isNotBlank(), onClick = {
                    giving = null
                    scope.launch { when (val x = graph.profMentorApi.reportFeedback(p.id, rid, status, comment)) { is ApiResult.Ok -> { failure = null; refresh++ }; else -> failure = x } }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { giving = null }) },
            containerColor = c.surface,
        )
    }
}

private fun feedbackLabel(s: String) = when (s) {
    "approved" -> R.string.projects_reports_feedback_status_approved
    "needs_revision" -> R.string.projects_reports_feedback_status_needs_revision
    else -> R.string.projects_reports_feedback_status_commented
}

// ---------------------------------------------------------------- PhD

/** The professor's PhD records (supervised and co-supervised). */
@Composable
fun ProfPhds(graph: AppGraph, onBack: () -> Unit) {
    val c = KTheme.colors
    var open by rememberSaveable { mutableStateOf<String?>(null) }
    var creating by remember { mutableStateOf(false) }
    val list = rememberLoaded(Unit) { graph.profMentorApi.phds() }
    open?.let { id ->
        BackHandler { open = null; list.reload() }
        PhdScreenProf(graph, id, onBack = { open = null; list.reload() })
        return
    }
    Column(Modifier.fillMaxSize().testTag("prof-phd"), horizontalAlignment = Alignment.CenterHorizontally) {
        BackHeader(stringResource(R.string.phd_title), null, onBack)
        LoadedContent(list) { phds ->
          online.kourassa.app.ui.kit.FabBox(if (graph.session.account?.impersonating == true) null else stringResource(R.string.phd_new), onFab = { creating = true }) {
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 12.dp, bottom = 96.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                if (phds.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.phd_empty), body = stringResource(R.string.phd_emptyHint), icon = R.drawable.ic_school) }
                if (phds.isNotEmpty()) item(key = "list") {
                    online.kourassa.app.ui.kit.GroupCard(phds, MENTOR_COLUMN) { p ->
                        online.kourassa.app.ui.kit.KRow(
                            p.title,
                            subtitle = listOf(p.student.displayName, p.laboratory).filter(String::isNotBlank).joinToString(" · "),
                            icon = R.drawable.ic_school,
                            onClick = { open = p.id },
                        ) { StatusChip(stringResource(phdStateLabel(p.state)), if (p.state == "active") Tone.Success else Tone.Neutral) }
                    }
                }
            }
          }
        }
    }
    if (creating) PhdDialog(graph, null, onDismiss = { creating = false }) { creating = false; open = it.id }
}

@Composable
private fun PhdDialog(graph: AppGraph, p: PhdRecord?, onDismiss: () -> Unit, onSaved: (PhdRecord) -> Unit) {
    val scope = rememberCoroutineScope()
    val year = java.util.Calendar.getInstance().get(java.util.Calendar.YEAR)
    var student by remember { mutableStateOf<Pair<String, String>?>(null) }
    var title by remember { mutableStateOf(p?.title.orEmpty()) }
    var abstract by remember { mutableStateOf(p?.abstractMd.orEmpty()) }
    var lab by remember { mutableStateOf(p?.laboratory.orEmpty()) }
    var specialty by remember { mutableStateOf(p?.specialty.orEmpty()) }
    var enrolled by remember { mutableStateOf((p?.enrollmentYear?.takeIf { it > 0 } ?: year).toString()) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val y = enrolled.toIntOrNull()
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(if (p == null) R.string.phd_createTitle else R.string.projects_edit)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                ErrorText.text(failure, ProfMentorApi.PHD_ERRORS)?.let { Banner(it, Tone.Danger) }
                if (p == null) {
                    SectionTitle(stringResource(R.string.phd_field_student))
                    val s = student
                    if (s != null) ListRow(s.second, trailing = { GhostButton(stringResource(R.string.phd_student_change), onClick = { student = null }) })
                    else PersonSearch(stringResource(R.string.phd_student_search), stringResource(R.string.phd_student_searchEmpty), { q ->
                        when (val r = graph.profMentorApi.phdStudents(q)) { is ApiResult.Ok -> ApiResult.Ok(r.value.map { it.id to listOf(it.displayName, it.email).filter(String::isNotBlank).joinToString(" · ") }); else -> ApiResult.Ok(emptyList()) }
                    }) { id, name -> student = id to name }
                }
                KTextField(title, { title = it.take(300) }, stringResource(R.string.phd_field_title))
                KTextField(abstract, { abstract = it.take(10_000) }, stringResource(R.string.phd_field_abstract), singleLine = false)
                KTextField(lab, { lab = it.take(200) }, stringResource(R.string.phd_field_laboratory))
                KTextField(specialty, { specialty = it.take(200) }, stringResource(R.string.phd_field_specialty))
                KTextField(enrolled, { enrolled = it.filter(Char::isDigit).take(4) }, stringResource(R.string.phd_field_enrollmentYear), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(if (p == null) R.string.phd_createSubmit else R.string.projects_save), loading = busy, enabled = title.isNotBlank() && y != null && (p != null || student != null) && !busy, onClick = {
                busy = true
                scope.launch {
                    val r = if (p == null) graph.profMentorApi.createPhd(PhdInput(student!!.first, title.trim(), abstract, lab.trim(), specialty.trim(), y!!))
                    else graph.profMentorApi.patchPhd(p.id, PhdPatch(title = title.trim(), abstractMd = abstract, laboratory = lab.trim(), specialty = specialty.trim(), enrollmentYear = y))
                    when (r) { is ApiResult.Ok -> onSaved(r.value); else -> failure = r }
                    busy = false
                }
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

@Composable
private fun PhdScreenProf(graph: AppGraph, id: String, onBack: () -> Unit) {
    var refresh by remember { mutableIntStateOf(0) }
    val phd = rememberLoaded(id, refresh = refresh) { graph.profMentorApi.phd(id) }
    var tab by rememberSaveable(id) { mutableIntStateOf(0) }
    val p = phd.value
    Column(Modifier.fillMaxSize()) {
        BackHeader(p?.title ?: stringResource(R.string.phd_title), p?.let { "${it.student.displayName} · ${stringResource(phdStateLabel(it.state))}" }, onBack)
        TabsRow(
            listOf(
                0 to stringResource(R.string.phd_overview), 1 to stringResource(R.string.phd_stages_title), 2 to stringResource(R.string.phd_reports_title),
                3 to stringResource(R.string.phd_deliverables_title), 4 to stringResource(R.string.phd_comments_title),
            ),
            tab,
        ) { tab = it }
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
            LoadedContent(phd) { x ->
                val ro = x.readOnly || graph.session.account?.impersonating == true
                when (tab) {
                    0 -> PhdDetails(graph, x, ro, onChanged = { refresh++ }, onDeleted = onBack)
                    1 -> StagesPane(graph, x, ro)
                    2 -> PhdReportsPane(graph, x, ro)
                    3 -> DeliverablesPane(graph, x, ro)
                    else -> PhdCommentsPane(graph, x, ro)
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PhdDetails(graph: AppGraph, p: PhdRecord, readOnly: Boolean, onChanged: () -> Unit, onDeleted: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var editing by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    fun run(call: suspend () -> ApiResult<*>, after: () -> Unit = onChanged) = scope.launch { when (val r = call()) { is ApiResult.Ok -> { failure = null; after() }; else -> failure = r } }
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Column(MENTOR_COLUMN, verticalArrangement = Arrangement.spacedBy(10.dp)) {
            ErrorText.text(failure, ProfMentorApi.PHD_ERRORS)?.let { Banner(it, Tone.Danger) }
            if (p.readOnly) Banner(stringResource(R.string.phd_readOnlyCosupervisor), Tone.Neutral)
            val facts = listOf(
                R.string.phd_field_student to p.student.displayName,
                R.string.phd_field_supervisor to p.supervisorName,
                R.string.phd_field_laboratory to p.laboratory,
                R.string.phd_field_specialty to p.specialty,
                R.string.phd_field_enrollmentYear to (p.enrollmentYear.takeIf { it > 0 }?.toString().orEmpty()),
                R.string.phd_field_startedOn to p.startedOn.orEmpty(),
                R.string.phd_field_defendedOn to p.defendedOn.orEmpty(),
            ).filter { it.second.isNotBlank() }
            if (facts.isNotEmpty()) online.kourassa.app.ui.kit.GroupCard(facts, dividerStart = 14.dp) { (label, v) -> online.kourassa.app.ui.kit.KeyValueRow(stringResource(label), v) }
            online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.phd_field_abstract), Modifier.padding(top = 6.dp))
            KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
                if (p.abstractMd.isBlank()) Text(stringResource(R.string.phd_noAbstract), color = c.fgMuted) else Markdown(p.abstractMd)
            }
            if (!readOnly) FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                SecondaryButton(stringResource(R.string.projects_edit), onClick = { editing = true })
                if (p.state == "active") {
                    GhostButton(stringResource(R.string.phd_action_defend), onClick = { run({ graph.profMentorApi.patchPhd(p.id, PhdPatch(state = "defended")) }) })
                    GhostButton(stringResource(R.string.phd_action_suspend), onClick = { run({ graph.profMentorApi.patchPhd(p.id, PhdPatch(state = "suspended")) }) })
                } else GhostButton(stringResource(R.string.projects_action_activate), onClick = { run({ graph.profMentorApi.patchPhd(p.id, PhdPatch(state = "active")) }) })
                GhostButton(stringResource(R.string.phd_action_delete), onClick = { deleting = true })
            }
            online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.phd_cosupervisors_title), Modifier.padding(top = 6.dp))
            KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(vertical = 2.dp)) {
                if (p.cosupervisors.isEmpty()) Text(stringResource(R.string.phd_cosupervisors_empty), Modifier.padding(14.dp), color = c.fgMuted)
                p.cosupervisors.forEachIndexed { i, s ->
                    if (i > 0) online.kourassa.app.ui.kit.RowDivider(start = 62.dp)
                    Row(Modifier.fillMaxWidth().heightIn(min = 54.dp).padding(horizontal = 14.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        online.kourassa.app.ui.kit.Avatar(s.displayName, size = 36.dp)
                        Text(s.displayName, style = MaterialTheme.typography.titleSmall, color = c.fg)
                    }
                }
                if (!readOnly) Column(Modifier.padding(horizontal = 14.dp, vertical = 10.dp)) {
                    PersonSearch(stringResource(R.string.phd_cosupervisors_search), stringResource(R.string.phd_cosupervisors_searchEmpty), { q ->
                        when (val r = graph.profMentorApi.phdProfessors(q)) { is ApiResult.Ok -> ApiResult.Ok(r.value.map { it.id to listOf(it.displayName, it.email).filter(String::isNotBlank).joinToString(" · ") }); else -> ApiResult.Ok(emptyList()) }
                    }) { pid, _ -> run({ graph.profMentorApi.addCosupervisor(p.id, pid) }) }
                }
            }
        }
    }
    if (editing) PhdDialog(graph, p, onDismiss = { editing = false }) { editing = false; onChanged() }
    if (deleting) ConfirmDelete(stringResource(R.string.phd_deleteConfirmTitle), stringResource(R.string.phd_deleteConfirmBody), { deleting = false }) { run({ graph.profMentorApi.deletePhd(p.id) }, onDeleted) }
}

@Composable
private fun StagesPane(graph: AppGraph, p: PhdRecord, readOnly: Boolean) {
    val scope = rememberCoroutineScope()
    val zone = zoneOf(graph)
    var refresh by remember { mutableIntStateOf(0) }
    val list = rememberLoaded(p.id, refresh = refresh) { graph.profMentorApi.stages(p.id) }
    var adding by remember { mutableStateOf(false) }
    var editing by remember { mutableStateOf<online.kourassa.app.api.PhdStage?>(null) }
    var deleting by remember { mutableStateOf<online.kourassa.app.api.PhdStage?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    fun run(call: suspend () -> ApiResult<*>) = scope.launch { when (val r = call()) { is ApiResult.Ok -> { failure = null; refresh++ }; else -> failure = r } }
    LoadedContent(list) { stages ->
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            failure?.let { f -> item(key = "err") { Banner(ErrorText.text(f, ProfMentorApi.PHD_ERRORS) ?: "", Tone.Danger, MENTOR_COLUMN) } }
            if (!readOnly) item(key = "add") { PrimaryButton(stringResource(R.string.phd_stages_add), onClick = { adding = true }, modifier = MENTOR_COLUMN) }
            if (stages.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.phd_stages_empty), body = stringResource(R.string.phd_stages_emptyHint), icon = R.drawable.ic_list) }
            items(stages, key = { it.id }) { s ->
                StepCard(s.title, s.descriptionMd, s.status, s.dueOn?.let { tr(R.string.phd_stages_dueOn, "date" to it) }, readOnly,
                    onStatus = { st -> run { graph.profMentorApi.patchStage(p.id, s.id, StagePatch(status = st)) } },
                    onEdit = { editing = s }, onDelete = { deleting = s })
            }
        }
    }
    if (adding) StepDialog(stringResource(R.string.phd_stages_add), "date", tr(R.string.phd_stages_field_dueOn, "zone" to zone), false, Triple("", "", ""), onDismiss = { adding = false }) { t, d, on, _ ->
        adding = false; run { graph.profMentorApi.addStage(p.id, StageInput(t, d, on.ifEmpty { null })) }
    }
    editing?.let { s ->
        StepDialog(stringResource(R.string.phd_stages_edit), "date", tr(R.string.phd_stages_field_dueOn, "zone" to zone), false, Triple(s.title, s.descriptionMd, s.dueOn.orEmpty()), onDismiss = { editing = null }) { t, d, on, _ ->
            editing = null; run { graph.profMentorApi.patchStage(p.id, s.id, StagePatch(title = t, descriptionMd = d, dueOn = on)) }
        }
    }
    deleting?.let { s -> ConfirmDelete(stringResource(R.string.phd_stages_deleteConfirmTitle), stringResource(R.string.phd_stages_deleteConfirmBody), { deleting = null }) { run { graph.profMentorApi.deleteStage(p.id, s.id) } } }
}

@Composable
private fun PhdReportsPane(graph: AppGraph, p: PhdRecord, readOnly: Boolean) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val open = rememberFileOpener(graph)
    var refresh by remember { mutableIntStateOf(0) }
    val list = rememberLoaded(p.id, refresh = refresh) { graph.profMentorApi.phdReports(p.id) }
    var reviewing by remember { mutableStateOf<online.kourassa.app.api.PhdReport?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    LoadedContent(list) { reports ->
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            failure?.let { f -> item(key = "err") { Banner(ErrorText.text(f, ProfMentorApi.PHD_ERRORS) ?: "", Tone.Danger, MENTOR_COLUMN) } }
            if (reports.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.phd_reports_empty), icon = R.drawable.ic_inbox) }
            items(reports, key = { it.id }) { r ->
                KCard(MENTOR_COLUMN, contentPadding = PaddingValues(vertical = 12.dp)) {
                    Column(Modifier.padding(horizontal = 20.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Text(r.yearLabel, Modifier.weight(1f), style = MaterialTheme.typography.titleSmall, color = c.fg)
                            StatusChip(stringResource(if (r.state == "reviewed") R.string.phd_reports_state_reviewed else R.string.phd_reports_state_submitted), if (r.state == "reviewed") Tone.Success else Tone.Warning)
                        }
                        if (r.summaryMd.isNotBlank()) Markdown(r.summaryMd)
                    }
                    for (f in r.files) ListRow(f.name, icon = R.drawable.ic_download, onClick = { open(graph.profMentorApi.phdFileUrl(p.id, f.id), f.name, f.mime) })
                    Column(Modifier.padding(horizontal = 20.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        if (r.reviewerNoteMd.isNotBlank()) { SectionTitle(stringResource(R.string.phd_reports_noteTitle)); Markdown(r.reviewerNoteMd) }
                        if (r.state == "reviewed") Text(tr(R.string.phd_reports_reviewedBy, "name" to r.reviewerName, "date" to (Dates.parse(r.reviewedAt)?.let { Dates.day(it, null) } ?: "")), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                        if (!readOnly) SecondaryButton(stringResource(if (r.state == "reviewed") R.string.phd_reports_editNote else R.string.phd_reports_review), onClick = { reviewing = r })
                    }
                }
            }
        }
    }
    reviewing?.let { r ->
        var note by remember(r.id) { mutableStateOf(r.reviewerNoteMd) }
        AlertDialog(
            onDismissRequest = { reviewing = null },
            title = { Text(stringResource(R.string.phd_reports_review)) },
            text = { KTextField(note, { note = it.take(10_000) }, stringResource(R.string.phd_reports_noteLabel), singleLine = false) },
            confirmButton = {
                PrimaryButton(stringResource(R.string.phd_reports_saveNote), onClick = {
                    reviewing = null
                    scope.launch { when (val x = graph.profMentorApi.reviewReport(p.id, r.id, note)) { is ApiResult.Ok -> { failure = null; refresh++ }; else -> failure = x } }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { reviewing = null }) },
            containerColor = c.surface,
        )
    }
}

private fun deliverableKindLabel(k: String) = when (k) {
    "conference" -> R.string.phd_deliverables_kind_conference
    "book_chapter" -> R.string.phd_deliverables_kind_book_chapter
    "patent" -> R.string.phd_deliverables_kind_patent
    else -> R.string.phd_deliverables_kind_journal
}

private fun deliverableStatusLabel(s: String) = when (s) {
    "submitted" -> R.string.phd_deliverables_status_submitted
    "accepted" -> R.string.phd_deliverables_status_accepted
    "published" -> R.string.phd_deliverables_status_published
    else -> R.string.phd_deliverables_status_draft
}

@Composable
private fun DeliverablesPane(graph: AppGraph, p: PhdRecord, readOnly: Boolean) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var refresh by remember { mutableIntStateOf(0) }
    val list = rememberLoaded(p.id, refresh = refresh) { graph.profMentorApi.deliverables(p.id) }
    var adding by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf<online.kourassa.app.api.PhdDeliverable?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    fun run(call: suspend () -> ApiResult<*>) = scope.launch { when (val r = call()) { is ApiResult.Ok -> { failure = null; refresh++ }; else -> failure = r } }
    LoadedContent(list) { ds ->
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            failure?.let { f -> item(key = "err") { Banner(ErrorText.text(f, ProfMentorApi.PHD_ERRORS) ?: "", Tone.Danger, MENTOR_COLUMN) } }
            if (!readOnly) item(key = "add") { PrimaryButton(stringResource(R.string.phd_deliverables_add), onClick = { adding = true }, modifier = MENTOR_COLUMN) }
            if (ds.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.phd_deliverables_empty), icon = R.drawable.ic_book) }
            items(ds, key = { it.id }) { d ->
                KCard(MENTOR_COLUMN) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text(d.title, Modifier.weight(1f), style = MaterialTheme.typography.titleSmall, color = c.fg)
                        StatusChip(stringResource(deliverableStatusLabel(d.status)), if (d.status == "published" || d.status == "accepted") Tone.Success else Tone.Neutral)
                    }
                    Text(listOfNotNull(stringResource(deliverableKindLabel(d.kind)), d.venue.ifBlank { null }, d.year?.toString(), d.authorsText.ifBlank { null }).joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    if (d.doiOrUrl.isNotBlank()) Text(d.doiOrUrl, style = MaterialTheme.typography.bodySmall, color = c.primaryFg)
                    if (!readOnly) GhostButton(stringResource(R.string.phd_deliverables_delete), onClick = { deleting = d })
                }
            }
        }
    }
    if (adding) {
        var kind by remember { mutableStateOf("journal") }
        var status by remember { mutableStateOf("draft") }
        var title by remember { mutableStateOf("") }
        var venue by remember { mutableStateOf("") }
        var year by remember { mutableStateOf("") }
        var link by remember { mutableStateOf("") }
        var authors by remember { mutableStateOf("") }
        AlertDialog(
            onDismissRequest = { adding = false },
            title = { Text(stringResource(R.string.phd_deliverables_add)) },
            text = {
                Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Picker(stringResource(R.string.phd_deliverables_field_kind), ProfMentorApi.DELIVERABLE_KINDS.map { online.kourassa.app.api.Choice(it, stringResource(deliverableKindLabel(it))) }, kind, "", true) { kind = it }
                    Picker(stringResource(R.string.phd_deliverables_field_status), ProfMentorApi.DELIVERABLE_STATUSES.map { online.kourassa.app.api.Choice(it, stringResource(deliverableStatusLabel(it))) }, status, "", true) { status = it }
                    KTextField(title, { title = it.take(300) }, stringResource(R.string.phd_deliverables_field_title))
                    KTextField(venue, { venue = it.take(300) }, stringResource(R.string.phd_deliverables_field_venue))
                    KTextField(year, { year = it.filter(Char::isDigit).take(4) }, stringResource(R.string.phd_deliverables_field_year), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
                    KTextField(link, { link = it.take(500) }, stringResource(R.string.phd_deliverables_field_link), hint = stringResource(R.string.phd_deliverables_field_linkHint))
                    KTextField(authors, { authors = it.take(1000) }, stringResource(R.string.phd_deliverables_field_authors))
                }
            },
            confirmButton = {
                PrimaryButton(stringResource(R.string.phd_deliverables_create), enabled = title.isNotBlank(), onClick = {
                    adding = false
                    run { graph.profMentorApi.addDeliverable(p.id, PhdDeliverableBody(kind, title.trim(), venue.trim(), year.toIntOrNull(), status, link.trim(), authors.trim(), "")) }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { adding = false }) },
            containerColor = c.surface,
        )
    }
    deleting?.let { d -> ConfirmDelete(stringResource(R.string.phd_deliverables_deleteTitle), tr(R.string.phd_deliverables_deleteBody, "title" to d.title), { deleting = null }) { run { graph.profMentorApi.deleteDeliverable(p.id, d.id) } } }
}

@Composable
private fun PhdCommentsPane(graph: AppGraph, p: PhdRecord, readOnly: Boolean) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var refresh by remember { mutableIntStateOf(0) }
    val list = rememberLoaded(p.id, refresh = refresh) { graph.profMentorApi.comments(p.id) }
    var text by remember { mutableStateOf("") }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    LoadedContent(list) { comments ->
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            failure?.let { f -> item(key = "err") { Banner(ErrorText.text(f, ProfMentorApi.PHD_ERRORS) ?: "", Tone.Danger, MENTOR_COLUMN) } }
            if (!readOnly) item(key = "new") {
                Column(MENTOR_COLUMN, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    KTextField(text, { text = it.take(10_000) }, stringResource(R.string.phd_comments_label), singleLine = false)
                    PrimaryButton(stringResource(R.string.common_save), enabled = text.isNotBlank(), onClick = {
                        val body = text
                        scope.launch { when (val r = graph.profMentorApi.comment(p.id, body)) { is ApiResult.Ok -> { failure = null; text = ""; refresh++ }; else -> failure = r } }
                    })
                }
            }
            if (comments.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.phd_comments_empty), icon = R.drawable.ic_chat) }
            items(comments, key = { it.id }) { cm ->
                KCard(MENTOR_COLUMN) {
                    Text(listOfNotNull(cm.authorName, Dates.parse(cm.createdAt)?.let { Dates.dateTime(it, null) }).joinToString(" · "), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                    Markdown(cm.bodyMd)
                }
            }
        }
    }
}
