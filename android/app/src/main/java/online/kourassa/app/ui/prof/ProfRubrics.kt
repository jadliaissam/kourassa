package online.kourassa.app.ui.prof

import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.AuthoringApi
import online.kourassa.app.api.Choice
import online.kourassa.app.api.CriterionIn
import online.kourassa.app.api.CsvRowError
import online.kourassa.app.api.LevelIn
import online.kourassa.app.api.LibraryRubric
import online.kourassa.app.api.RubricAttachment
import online.kourassa.app.api.RubricIn
import online.kourassa.app.api.RubricSnapshot
import online.kourassa.app.api.RubricSummary
import online.kourassa.app.grade.Grader
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.DangerButton
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.FabBox
import online.kourassa.app.ui.kit.FilterPill
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.GroupCard
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KRow
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.ListRow
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.Segmented
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Radii
import online.kourassa.app.ui.theme.Tone

// The professor's rubric library (web pages/RubricsPages.tsx, RubricsParts.tsx):
// the list, the "Nouvelle grille" choices (blank, a template, a course's
// rubric, a CSV file), one editor for a new rubric and a saved one (criteria
// and levels saved whole with the revision), its uses. And a rubric attached
// to an assignment or an essay/code question (RubricAttach.tsx).

private val RUBRIC_COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

private const val RUBRIC_TITLE_MAX = 200
private const val RUBRIC_DESCRIPTION_MAX = 2000
private const val CRITERIA_MAX = 20
private const val CRITERION_TITLE_MAX = 200
private const val CRITERION_DESCRIPTION_MAX = 1000
private const val LEVELS_MAX = 10
private const val LEVEL_TITLE_MAX = 100
private const val LEVEL_DESCRIPTION_MAX = 1000
private const val LEVEL_POINTS_MAX = 1000.0

/** The rubric library (the More tool): the list, a new rubric, one rubric's editor. */
@Composable
fun ProfRubricsScreen(graph: AppGraph, onBack: () -> Unit) {
    val api = remember(graph) { AuthoringApi(graph.http) }
    // null: the list; "": a new blank rubric; else a rubric's id.
    var open by rememberSaveable { mutableStateOf<String?>(null) }
    var tick by remember { mutableIntStateOf(0) }
    open?.let { id ->
        BackHandler { open = null; tick++ }
        key(id) {
            RubricEditorScreen(graph, api, id.ifEmpty { null }, onBack = { open = null; tick++ })
        }
        return
    }
    RubricList(graph, api, tick, onBack, onOpen = { open = it })
}

@Composable
private fun RubricList(graph: AppGraph, api: AuthoringApi, tick: Int, onBack: () -> Unit, onOpen: (String) -> Unit) {
    val zone = graph.session.account?.activeOrgTimezone
    val list = rememberLoaded(Unit, refresh = tick) { api.rubrics() }
    var filter by rememberSaveable { mutableStateOf("all") }
    var creating by remember { mutableStateOf(false) }
    val readOnly = graph.session.account?.impersonating == true
    Column(Modifier.fillMaxSize().testTag("prof-rubrics")) {
        BackHeader(stringResource(R.string.workspace_rubrics_title), stringResource(R.string.workspace_rubrics_description), onBack)
        LoadedContent(list) { all ->
            val titles = all.groupingBy { it.title.trim().lowercase() }.eachCount()
            val shown = all.filter { filter == "all" || (filter == "used") == it.used }
            FabBox(if (!readOnly) stringResource(R.string.rubric_new) else null, { creating = true }) {
                LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 8.dp, bottom = 96.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    if (all.isNotEmpty()) item(key = "filters") {
                        Row(RUBRIC_COLUMN, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            FilterPill("${stringResource(R.string.rubric_filter_all)} ${all.size}", filter == "all", { filter = "all" })
                            FilterPill("${stringResource(R.string.rubric_filter_used)} ${all.count { it.used }}", filter == "used", { filter = "used" })
                            FilterPill("${stringResource(R.string.rubric_filter_unused)} ${all.count { !it.used }}", filter == "unused", { filter = "unused" })
                        }
                    }
                    if (shown.isEmpty()) item(key = "empty") {
                        EmptyState(stringResource(R.string.workspace_rubrics_empty), body = stringResource(R.string.workspace_rubrics_emptyHint), icon = R.drawable.ic_grades)
                    } else item(key = "list") {
                        GroupCard(shown, RUBRIC_COLUMN) { r -> RubricRow(r, (titles[r.title.trim().lowercase()] ?: 0) > 1, zone) { onOpen(r.id) } }
                    }
                }
            }
        }
    }
    if (creating) NewRubricDialog(graph, api, onDismiss = { creating = false }, onBlank = { creating = false; onOpen("") }, onCreated = { r -> creating = false; onOpen(r.id) })
}

@Composable
private fun RubricRow(r: RubricSummary, sameTitle: Boolean, zone: String?, onClick: () -> Unit) {
    val parts = listOfNotNull(
        "${stringResource(R.string.rubric_col_criteria)} ${r.criteriaCount}",
        "${stringResource(R.string.rubric_col_levels)} ${r.levelCount}",
        tr(R.string.rubric_points, "points" to Grader.num(r.totalPoints)),
        if (r.used) tr(R.string.rubric_uses_assignments, "n" to r.uses.assignments) + " · " + tr(R.string.rubric_uses_questions, "n" to r.uses.questions) else null,
        Dates.parse(r.updatedAt)?.let { Dates.dateTime(it, zone) },
        if (sameTitle) stringResource(R.string.rubric_duplicateTitle) else null,
    )
    KRow(r.title, subtitle = parts.joinToString(" · "), icon = R.drawable.ic_grades, tone = if (r.used) Tone.Brand else Tone.Neutral, onClick = onClick) {
        if (!r.used) StatusChip(stringResource(R.string.rubric_uses_none), Tone.Neutral)
    }
}

// ---- The "Nouvelle grille" choices --------------------------------------

@Composable
private fun NewRubricDialog(graph: AppGraph, api: AuthoringApi, onDismiss: () -> Unit, onBlank: () -> Unit, onCreated: (LibraryRubric) -> Unit) {
    val c = KTheme.colors
    var step by remember { mutableStateOf("choose") }
    var busy by remember { mutableStateOf(false) }
    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        title = { Text(stringResource(R.string.rubric_new)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()).testTag("rubrics-new-dialog"), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                when (step) {
                    "template" -> TemplateStep(api, { busy = it }, onCreated)
                    "course" -> CourseStep(graph, api, { busy = it }, onCreated)
                    "csv" -> CsvStep(graph, api, { busy = it }, onCreated)
                    else -> {
                        HintText(stringResource(R.string.rubric_newDialog_description))
                        for ((key, title, hint) in listOf(
                            Triple("blank", R.string.rubric_choice_blank, R.string.rubric_choice_blank_hint),
                            Triple("template", R.string.rubric_choice_template, R.string.rubric_choice_template_hint),
                            Triple("course", R.string.rubric_choice_course, R.string.rubric_choice_course_hint),
                            Triple("csv", R.string.rubric_choice_csv, R.string.rubric_choice_csv_hint),
                        )) {
                            KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp), onClick = { if (key == "blank") onBlank() else step = key }) {
                                Text(stringResource(title), style = MaterialTheme.typography.titleSmall, color = c.fg)
                                HintText(stringResource(hint))
                            }
                        }
                    }
                }
            }
        },
        confirmButton = { if (step != "choose") GhostButton(stringResource(R.string.rubric_newDialog_back), enabled = !busy, onClick = { step = "choose" }) },
        dismissButton = { GhostButton(stringResource(R.string.common_close), enabled = !busy, onClick = onDismiss) },
        containerColor = c.surface,
    )
}

@Composable
private fun TemplateStep(api: AuthoringApi, onBusy: (Boolean) -> Unit, onDone: (LibraryRubric) -> Unit) {
    val scope = rememberCoroutineScope()
    val locale = LocalContext.current.resources.configuration.locales[0].language
    var language by remember { mutableStateOf(if (locale == "ar") "ar" else "fr") }
    val templates = rememberLoaded(language) { api.templates(language) }
    var running by remember { mutableStateOf<String?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    Text(stringResource(R.string.rubric_template_language), style = MaterialTheme.typography.labelMedium, color = KTheme.colors.fgMuted)
    Segmented(listOf("fr" to "Français", "ar" to "العربية"), language, { language = it })
    LoadedContent(templates) { list ->
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            for (t in list) {
                KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(12.dp)) {
                    Text(t.title, style = MaterialTheme.typography.titleSmall, color = KTheme.colors.fg)
                    HintText("${t.description} · ${t.criteria.size} ${stringResource(R.string.rubric_col_criteria).lowercase()} · ${tr(R.string.rubric_points, "points" to Grader.num(t.totalPoints))}")
                    PrimaryButton(stringResource(R.string.rubric_template_use), loading = running == t.key, enabled = running == null, modifier = Modifier.padding(top = 6.dp), onClick = {
                        running = t.key
                        onBusy(true)
                        scope.launch {
                            val r = api.fromTemplate(t.key, language)
                            running = null
                            onBusy(false)
                            if (r is ApiResult.Ok) onDone(r.value) else failure = r
                        }
                    })
                }
            }
        }
    }
    ErrorText.text(failure, AuthoringApi.RUBRIC_ERRORS)?.let { Banner(it, Tone.Danger) }
}

@Composable
private fun CourseStep(graph: AppGraph, api: AuthoringApi, onBusy: (Boolean) -> Unit, onDone: (LibraryRubric) -> Unit) {
    val scope = rememberCoroutineScope()
    val courses = rememberLoaded(Unit) { courseList(graph) }
    var courseId by remember { mutableStateOf("") }
    val offers = rememberLoaded(courseId) { if (courseId.isEmpty()) ApiResult.Ok(emptyList<online.kourassa.app.api.CourseRubric>()) else api.courseRubrics(courseId) }
    var running by remember { mutableStateOf<String?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    LoadedContent(courses) { list ->
        if (list.isEmpty()) HintText(stringResource(R.string.rubric_course_none))
        else {
            val shared = list.map { co ->
                Choice(co.id, co.owner?.displayName?.takeIf { co.access != "owner" && it.isNotEmpty() }?.let { o -> tr(R.string.rubric_course_sharedBy, "title" to co.title, "owner" to o) } ?: co.title)
            }
            AuthorSelect(stringResource(R.string.rubric_course_pick), shared, courseId, running == null, placeholder = stringResource(R.string.rubric_course_placeholder)) { courseId = it; failure = null }
        }
    }
    if (courseId.isNotEmpty()) LoadedContent(offers) { list ->
        if (list.isEmpty()) HintText(stringResource(R.string.rubric_course_empty))
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            for (o in list) {
                KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(12.dp)) {
                    Text(o.title, style = MaterialTheme.typography.titleSmall, color = KTheme.colors.fg)
                    HintText(tr(R.string.rubric_points, "points" to Grader.num(o.totalPoints)))
                    PrimaryButton(stringResource(R.string.rubric_import), loading = running == o.questionId, enabled = running == null, modifier = Modifier.padding(top = 6.dp), onClick = {
                        running = o.questionId
                        onBusy(true)
                        scope.launch {
                            val r = api.importFromCourse(courseId, o.questionId)
                            running = null
                            onBusy(false)
                            if (r is ApiResult.Ok) onDone(r.value) else failure = r
                        }
                    })
                }
            }
        }
    }
    ErrorText.text(failure, AuthoringApi.RUBRIC_ERRORS)?.let { Banner(it, Tone.Danger) }
}

/** The professor's courses and those shared with them (own first). */
private suspend fun courseList(graph: AppGraph): ApiResult<List<online.kourassa.app.api.Course>> {
    val out = mutableListOf<online.kourassa.app.api.Course>()
    for (shared in listOf(false, true)) {
        var cursor = ""
        do {
            val r = graph.contentApi.courses(shared, cursor)
            if (r !is ApiResult.Ok) return when (r) {
                is ApiResult.HttpError -> r
                is ApiResult.NetworkError -> r
                else -> ApiResult.Ok(out)
            }
            out += r.value.courses
            cursor = r.value.next
        } while (cursor.isNotEmpty())
    }
    return ApiResult.Ok(out)
}

@Composable
private fun CsvStep(graph: AppGraph, api: AuthoringApi, onBusy: (Boolean) -> Unit, onDone: (LibraryRubric) -> Unit) {
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    var title by remember { mutableStateOf("") }
    var csv by remember { mutableStateOf<String?>(null) }
    var fileName by remember { mutableStateOf("") }
    var fileError by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var rows by remember { mutableStateOf<List<CsvRowError>?>(null) }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        failure = null
        rows = null
        fileError = false
        csv = null
        val p = graph.filesApi.describe(uri) ?: return@rememberLauncherForActivityResult
        if (p.size > AuthoringApi.RUBRIC_CSV_MAX_BYTES) {
            fileError = true
            return@rememberLauncherForActivityResult
        }
        scope.launch {
            val text = withContext(Dispatchers.IO) {
                runCatching { context.contentResolver.openInputStream(uri)?.use { s -> s.readBytes().takeIf { it.size <= AuthoringApi.RUBRIC_CSV_MAX_BYTES }?.toString(Charsets.UTF_8) } }.getOrNull()
            }
            if (text == null) {
                fileError = true
            } else {
                csv = text
                fileName = p.name
                // The file's name (without its extension) proposes the title.
                if (title.isEmpty()) title = p.name.substringBeforeLast('.').take(RUBRIC_TITLE_MAX)
            }
        }
    }
    SecondaryButton(stringResource(R.string.rubric_csv_file), icon = R.drawable.ic_download, enabled = !busy, onClick = {
        picker.launch(arrayOf("text/csv", "text/comma-separated-values", "text/plain", "text/tab-separated-values", "application/csv", "application/vnd.ms-excel"))
    })
    if (fileName.isNotEmpty()) Text(fileName, style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fg)
    HintText(stringResource(R.string.rubric_csv_hint))
    if (fileError) Banner(stringResource(R.string.rubric_csv_tooLarge), Tone.Danger)
    KTextField(title, { title = it.take(RUBRIC_TITLE_MAX) }, stringResource(R.string.rubric_field_title), enabled = !busy)
    rows?.let { list ->
        Column(Modifier.fillMaxWidth().background(KTheme.colors.dangerSubtle, Radii.Control).padding(10.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(stringResource(R.string.rubric_csv_errors), style = MaterialTheme.typography.labelLarge, color = KTheme.colors.dangerFg)
            for (r in list) Text("${tr(R.string.rubric_csv_line, "line" to r.line)} : ${r.message}", style = MaterialTheme.typography.bodySmall, color = KTheme.colors.dangerFg)
        }
    }
    if (rows == null) ErrorText.text(failure, AuthoringApi.RUBRIC_ERRORS)?.let { Banner(it, Tone.Danger) }
    PrimaryButton(stringResource(R.string.rubric_import), loading = busy, enabled = csv != null && title.isNotBlank(), onClick = {
        busy = true
        onBusy(true)
        scope.launch {
            val d = api.importCsv(title.trim(), csv.orEmpty())
            busy = false
            onBusy(false)
            when (val r = d.result) {
                is ApiResult.Ok -> onDone(r.value)
                else -> { failure = r; rows = AuthoringApi.csvErrors(d) }
            }
        }
    })
}

// ---- One rubric's editor -------------------------------------------------

private data class DraftLevel(val key: String, val id: String?, val title: String, val description: String, val points: String)
private data class DraftCriterion(val key: String, val id: String?, val title: String, val description: String, val levels: List<DraftLevel>)
private data class RubricDraft(val title: String, val description: String, val criteria: List<DraftCriterion>)

private fun pointsOf(s: String): Double? = s.trim().replace(',', '.').toDoubleOrNull()?.takeIf { it.isFinite() }

private fun criterionMax(c: DraftCriterion) = c.levels.maxOfOrNull { pointsOf(it.points) ?: 0.0 }?.coerceAtLeast(0.0) ?: 0.0

/** A rubric's most points: the sum of its criteria's, to the hundredth (the server's rule). */
private fun rubricTotal(cs: List<DraftCriterion>) = Math.round(cs.sumOf(::criterionMax) * 100) / 100.0

/** The body the server takes; null when a level's points are not a number. */
private fun inputOf(d: RubricDraft): RubricIn? {
    val criteria = d.criteria.map { c ->
        CriterionIn(c.id, c.title, c.description, c.levels.map { l -> LevelIn(l.id, l.title, l.description, pointsOf(l.points) ?: return null) })
    }
    return RubricIn(d.title, d.description, criteria)
}

/** A draft's content without its client keys, to compare with the saved one. */
private fun contentOf(d: RubricDraft) = d.copy(criteria = d.criteria.map { c -> c.copy(key = "", levels = c.levels.map { it.copy(key = "") }) })

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun RubricEditorScreen(graph: AppGraph, api: AuthoringApi, rubricId: String?, onBack: () -> Unit) {
    if (rubricId == null) {
        RubricEditor(graph, api, null, emptyList(), onBack)
        return
    }
    val loaded = rememberLoaded(rubricId) { api.rubric(rubricId) }
    val r = loaded.value
    if (r == null) {
        Column(Modifier.fillMaxSize().testTag("rubric-editor")) {
            BackHeader(stringResource(R.string.workspace_rubrics_title), null, onBack)
            if ((loaded.failure as? ApiResult.HttpError)?.status == 404) EmptyState(stringResource(R.string.rubric_missing), icon = R.drawable.ic_grades)
            else LoadedContent(loaded) { }
        }
        return
    }
    RubricEditor(graph, api, r.rubric, r.uses, onBack)
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun RubricEditor(graph: AppGraph, api: AuthoringApi, rubric: LibraryRubric?, uses: List<online.kourassa.app.api.RubricUse>, onBack: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val zone = graph.session.account?.activeOrgTimezone
    val readOnly = graph.session.account?.impersonating == true
    val keys = remember { intArrayOf(0) }
    fun nextKey(): String { keys[0]++; return "k${keys[0]}" }
    val tplCriterion = stringResource(R.string.rubric_template_criterion)
    val tplLevels = listOf(stringResource(R.string.rubric_template_level0), stringResource(R.string.rubric_template_level1), stringResource(R.string.rubric_template_level2), stringResource(R.string.rubric_template_level3))
    fun templateLevels() = tplLevels.mapIndexed { i, t -> DraftLevel(nextKey(), null, t, "", i.toString()) }
    fun draftOf(r: LibraryRubric) = RubricDraft(r.title, r.description, r.criteria.map { cr ->
        DraftCriterion(nextKey(), cr.id.ifEmpty { null }, cr.title, cr.description, cr.levels.map { l -> DraftLevel(nextKey(), l.id.ifEmpty { null }, l.title, l.description, QuestionRules.numText(l.points)) })
    })
    var saved by remember { mutableStateOf(rubric?.let(::draftOf) ?: RubricDraft("", "", listOf(DraftCriterion(nextKey(), null, tplCriterion, "", templateLevels())))) }
    var draft by remember { mutableStateOf(saved) }
    var current by remember { mutableStateOf(rubric) }
    // The revision the draft was edited from: after a conflict, the stored one (the next save replaces it).
    var base by remember { mutableIntStateOf(rubric?.rev ?: 0) }
    var stored by remember { mutableStateOf<LibraryRubric?>(null) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var confirming by remember { mutableStateOf(false) }
    var badPoints by remember { mutableStateOf(false) }
    val savedText = stringResource(R.string.rubric_saved)
    val dirty = current == null || contentOf(draft) != contentOf(saved)
    val total = rubricTotal(draft.criteria)
    fun setCriterion(i: Int, f: (DraftCriterion) -> DraftCriterion) { draft = draft.copy(criteria = draft.criteria.mapIndexed { k, x -> if (k == i) f(x) else x }) }
    fun setLevel(i: Int, j: Int, f: (DraftLevel) -> DraftLevel) = setCriterion(i) { cr -> cr.copy(levels = cr.levels.mapIndexed { m, l -> if (m == j) f(l) else l }) }
    fun loadStored(r: LibraryRubric) { saved = draftOf(r); draft = saved; stored = null; failure = null; current = r }

    fun save() {
        val input = inputOf(draft)
        if (input == null) { badPoints = true; return }
        badPoints = false
        busy = true
        scope.launch {
            val cur = current
            val r = if (cur == null) api.createRubric(input) else api.updateRubric(cur.id, base, input)
            when (r) {
                is ApiResult.Ok -> {
                    stored = null
                    failure = null
                    if (cur == null) {
                        // Owner rule: after a create, the list.
                        busy = false
                        onBack()
                        return@launch
                    }
                    base = r.value.rev
                    current = r.value
                    saved = draftOf(r.value)
                    draft = saved
                    notice = savedText
                }
                is ApiResult.HttpError -> {
                    failure = r
                    // The edits stay; the next save replaces the stored rubric.
                    if (r.code == "rubric_changed" && cur != null) (api.rubric(cur.id) as? ApiResult.Ok)?.value?.rubric?.let { s -> base = s.rev; stored = s }
                }
                else -> failure = r
            }
            busy = false
        }
    }

    Column(Modifier.fillMaxSize().testTag("rubric-editor")) {
        BackHeader(current?.title?.ifEmpty { null } ?: stringResource(R.string.rubric_new), stringResource(R.string.workspace_rubrics_title), onBack)
        Column(RUBRIC_COLUMN.verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
            val cur = current
            if (cur != null && !readOnly) {
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    // A copy is of the saved rubric: not while the form holds unsaved edits.
                    SecondaryButton(stringResource(R.string.rubric_duplicate), enabled = !dirty && !busy, onClick = {
                        busy = true
                        scope.launch {
                            when (val r = api.duplicateRubric(cur.id)) {
                                is ApiResult.Ok -> { busy = false; onBack(); return@launch }
                                else -> failure = r
                            }
                            busy = false
                        }
                    })
                    GhostButton(stringResource(R.string.common_delete), enabled = !busy, onClick = { confirming = true })
                }
                if (dirty) HintText(stringResource(R.string.rubric_duplicateDirty))
            }
            KCard(Modifier.fillMaxWidth()) {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    KTextField(draft.title, { draft = draft.copy(title = it.take(RUBRIC_TITLE_MAX)) }, stringResource(R.string.rubric_field_title), enabled = !readOnly && !busy)
                    KTextField(draft.description, { draft = draft.copy(description = it.take(RUBRIC_DESCRIPTION_MAX)) }, stringResource(R.string.rubric_field_description), enabled = !readOnly && !busy, singleLine = false, minLines = 3)
                }
            }
            draft.criteria.forEachIndexed { i, cr ->
                val n = i + 1
                key(cr.key) {
                    KCard(Modifier.fillMaxWidth()) {
                        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                SectionTitle(tr(R.string.rubric_criterion_label, "n" to n), Modifier.weight(1f))
                                Text(tr(R.string.rubric_criterion_max, "points" to Grader.num(criterionMax(cr))), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                            }
                            RowMoves(
                                i, draft.criteria.size, 1, !readOnly && !busy,
                                tr(R.string.rubric_criterion_up, "n" to n), tr(R.string.rubric_criterion_down, "n" to n), tr(R.string.rubric_criterion_remove, "n" to n),
                                onMove = { by -> draft = draft.copy(criteria = QuestionRules.move(draft.criteria, i, by)) },
                                onRemove = { draft = draft.copy(criteria = draft.criteria.filterIndexed { k, _ -> k != i }) },
                            )
                            KTextField(cr.title, { v -> setCriterion(i) { it.copy(title = v.take(CRITERION_TITLE_MAX)) } }, stringResource(R.string.rubric_criterion_title), enabled = !readOnly && !busy)
                            KTextField(cr.description, { v -> setCriterion(i) { it.copy(description = v.take(CRITERION_DESCRIPTION_MAX)) } }, stringResource(R.string.rubric_criterion_description), enabled = !readOnly && !busy, singleLine = false, minLines = 2)
                            Text(stringResource(R.string.rubric_levels), style = MaterialTheme.typography.labelLarge, color = c.fg)
                            cr.levels.forEachIndexed { j, l ->
                                val m = j + 1
                                Column(Modifier.fillMaxWidth().background(c.surfaceSunken, Radii.Control).padding(8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                        KTextField(l.title, { v -> setLevel(i, j) { it.copy(title = v.take(LEVEL_TITLE_MAX)) } }, tr(R.string.rubric_level_title, "n" to m), Modifier.weight(1f), enabled = !readOnly && !busy)
                                        KTextField(
                                            l.points, { v -> setLevel(i, j) { it.copy(points = v.take(8)) } }, stringResource(R.string.rubric_level_points), Modifier.width(96.dp),
                                            enabled = !readOnly && !busy, error = if (pointsOf(l.points) == null) "" else null,
                                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                                        )
                                    }
                                    KTextField(l.description, { v -> setLevel(i, j) { it.copy(description = v.take(LEVEL_DESCRIPTION_MAX)) } }, stringResource(R.string.rubric_level_description), enabled = !readOnly && !busy, singleLine = false)
                                    RowMoves(
                                        j, cr.levels.size, 1, !readOnly && !busy,
                                        tr(R.string.rubric_level_up, "n" to m, "criterion" to n), tr(R.string.rubric_level_down, "n" to m, "criterion" to n), tr(R.string.rubric_level_remove, "n" to m, "criterion" to n),
                                        onMove = { by -> setCriterion(i) { it.copy(levels = QuestionRules.move(it.levels, j, by)) } },
                                        onRemove = { setCriterion(i) { it.copy(levels = it.levels.filterIndexed { k, _ -> k != j }) } },
                                    )
                                }
                            }
                            if (cr.levels.size < LEVELS_MAX && !readOnly) GhostButton(stringResource(R.string.rubric_addLevel), enabled = !busy, onClick = {
                                setCriterion(i) { x ->
                                    val next = if (x.levels.isEmpty()) 0.0 else minOf(LEVEL_POINTS_MAX, (x.levels.maxOfOrNull { pointsOf(it.points) ?: 0.0 } ?: 0.0) + 1)
                                    x.copy(levels = x.levels + DraftLevel(nextKey(), null, "", "", QuestionRules.numText(next)))
                                }
                            })
                        }
                    }
                }
            }
            if (draft.criteria.size < CRITERIA_MAX && !readOnly) SecondaryButton(stringResource(R.string.rubric_addCriterion), icon = R.drawable.ic_add, enabled = !busy, onClick = {
                draft = draft.copy(criteria = draft.criteria + DraftCriterion(nextKey(), null, "", "", templateLevels()))
            })
            if (current != null) RubricUsesPanel(uses, zone)
            stored?.let { s ->
                Column(Modifier.fillMaxWidth().background(c.warningSubtle, Radii.Control).padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(stringResource(R.string.rubric_changedNote), style = MaterialTheme.typography.bodySmall, color = c.warningFg)
                    SecondaryButton(stringResource(R.string.rubric_reload), onClick = { loadStored(s) })
                }
            }
            if (badPoints) Banner(stringResource(R.string.rubric_error_points), Tone.Danger)
            if (stored == null) ErrorText.text(failure, AuthoringApi.RUBRIC_ERRORS)?.let { Banner(it, Tone.Danger) }
            Text(tr(R.string.rubric_total, "points" to Grader.num(total)), style = MaterialTheme.typography.titleSmall, color = c.fg)
            if (!readOnly) Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (current != null) GhostButton(stringResource(R.string.common_cancel), enabled = (dirty || stored != null) && !busy, onClick = {
                    // After a conflict the base is the stored revision: cancelling takes the stored rubric, never the older one.
                    val s = stored
                    if (s != null) loadStored(s) else { draft = saved; failure = null }
                })
                PrimaryButton(stringResource(if (current != null) R.string.common_save else R.string.common_create), enabled = dirty, loading = busy, onClick = { save() })
            }
        }
    }
    val cur = current
    if (confirming && cur != null) {
        var removeFailure by remember { mutableStateOf<ApiResult<*>?>(null) }
        AlertDialog(
            onDismissRequest = { confirming = false },
            title = { Text(stringResource(R.string.rubric_deleteTitle)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(tr(R.string.rubric_deleteBody, "title" to cur.title))
                    ErrorText.text(removeFailure, AuthoringApi.RUBRIC_ERRORS)?.let { Banner(it, Tone.Danger) }
                }
            },
            confirmButton = {
                DangerButton(stringResource(R.string.common_delete), loading = busy, onClick = {
                    busy = true
                    scope.launch {
                        val r = api.deleteRubric(cur.id)
                        busy = false
                        if (r is ApiResult.Ok) { confirming = false; onBack() } else removeFailure = r
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { confirming = false }) },
            containerColor = c.surface,
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun RubricUsesPanel(uses: List<online.kourassa.app.api.RubricUse>, zone: String?) {
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.rubric_uses_title))
        if (uses.isEmpty()) HintText(stringResource(R.string.rubric_uses_empty))
        for (u in uses) {
            ListRow(
                u.title,
                subtitle = listOfNotNull(
                    stringResource(if (u.kind == "question") R.string.rubric_uses_kind_question else R.string.rubric_uses_kind_assignment),
                    u.contextTitle,
                    Dates.parse(u.attachedAt)?.let { tr(R.string.rubric_uses_attached, "date" to Dates.dateTime(it, zone)) },
                ).joinToString(" · "),
            )
            FlowRow(Modifier.padding(bottom = 6.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                StatusChip(stringResource(if (u.source == "same") R.string.rubric_uses_source_same else R.string.rubric_uses_source_changed), if (u.source == "same") Tone.Success else Tone.Warning)
                if (u.graded) StatusChip(stringResource(R.string.rubric_uses_graded), Tone.Accent)
                if (u.archived) StatusChip(stringResource(R.string.rubric_uses_archived), Tone.Neutral)
                if (u.retired) StatusChip(stringResource(R.string.rubric_uses_retired), Tone.Neutral)
            }
        }
        if (uses.isNotEmpty()) HintText(stringResource(R.string.rubric_uses_note))
    }
}

// ---- A rubric attached to an item (web RubricAttach.tsx) -----------------

/**
 * The rubric of an assignment ([item] "assignment") or an essay/code question ("question"):
 * none (a picker of the professor's rubrics) or the attached copy read only, with
 * Replace and Remove until the item is graded. [onSet] attaches (an id) or detaches (null).
 */
@Composable
internal fun RubricAttachSection(
    graph: AppGraph,
    item: String,
    rubric: RubricSnapshot?,
    graded: Boolean,
    itemPoints: Double,
    readOnly: Boolean,
    onSet: suspend (String?) -> ApiResult<RubricAttachment>,
    onStale: () -> Unit,
) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val zone = graph.session.account?.activeOrgTimezone
    var picking by remember { mutableStateOf(false) }
    var confirming by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    val attachedText = stringResource(R.string.rubricAttach_attached)
    val detachedText = stringResource(R.string.rubricAttach_detached)
    val locked = graded && rubric != null
    fun set(id: String?) {
        busy = true
        scope.launch {
            val r = onSet(id)
            busy = false
            confirming = false
            if (r is ApiResult.Ok) {
                picking = false
                failure = null
                notice = if (id == null) detachedText else attachedText
            } else {
                failure = r
                if ((r as? ApiResult.HttpError)?.code == "rubric_in_use") onStale()
            }
        }
    }
    KCard(Modifier.fillMaxWidth().testTag("$item-rubric")) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            SectionTitle(stringResource(R.string.rubricAttach_title))
            notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
            if (rubric == null) {
                if (readOnly) HintText(stringResource(R.string.rubricAttach_none))
                else {
                    HintText(stringResource(if (item == "assignment") R.string.rubricAttach_hint_assignment else R.string.rubricAttach_hint_question))
                    RubricPicker(graph, busy, stringResource(R.string.rubricAttach_attach), null, null, ::set, null)
                }
            } else {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(rubric.title, Modifier.weight(1f), style = MaterialTheme.typography.titleSmall, color = c.fg)
                    Text(tr(R.string.rubric_total, "points" to Grader.num(rubric.totalPoints)), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                }
                Dates.parse(rubric.attachedAt)?.let { HintText(tr(R.string.rubricAttach_attachedOn, "date" to Dates.dateTime(it, zone))) }
                if (rubric.description.isNotEmpty()) Text(rubric.description, style = MaterialTheme.typography.bodySmall, color = c.fg)
                if (Math.abs(rubric.totalPoints - itemPoints) >= 0.005) {
                    val args = arrayOf("total" to Grader.num(rubric.totalPoints), "points" to Grader.num(itemPoints))
                    val over = rubric.totalPoints > itemPoints
                    val res = when {
                        over && item == "assignment" -> R.string.rubricAttach_over_assignment
                        over -> R.string.rubricAttach_over_question
                        item == "assignment" -> R.string.rubricAttach_under_assignment
                        else -> R.string.rubricAttach_under_question
                    }
                    Column(Modifier.fillMaxWidth().background(c.warningSubtle, Radii.Control).padding(10.dp)) {
                        Text(tr(res, *args), style = MaterialTheme.typography.bodySmall, color = c.warningFg)
                        if (item == "question") Text(stringResource(R.string.rubricAttach_quizPoints), style = MaterialTheme.typography.labelSmall, color = c.warningFg)
                    }
                }
                for (cr in rubric.criteria) {
                    Column(Modifier.fillMaxWidth().background(c.surfaceSunken, Radii.Control).padding(10.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(cr.title, Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium, color = c.fg)
                            Text(tr(R.string.rubric_criterion_max, "points" to Grader.num(cr.max)), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                        }
                        if (cr.description.isNotEmpty()) HintText(cr.description)
                        for (l in cr.levels) {
                            Text("• ${l.title} — ${tr(R.string.rubric_points, "points" to Grader.num(l.points))}" + if (l.description.isNotEmpty()) "\n  ${l.description}" else "", style = MaterialTheme.typography.bodySmall, color = c.fg)
                        }
                    }
                }
                if (rubric.source != "same") {
                    HintText(if (rubric.source == "changed") tr(R.string.rubricAttach_source_changed, "date" to (Dates.parse(rubric.attachedAt)?.let { Dates.dateTime(it, zone) } ?: "")) else stringResource(R.string.rubricAttach_source_deleted))
                    if (rubric.source == "changed" && !readOnly && !locked) GhostButton(stringResource(R.string.rubricAttach_refresh), enabled = !busy, onClick = { set(rubric.sourceId) })
                }
                if (!readOnly) {
                    if (locked) HintText(stringResource(if (item == "assignment") R.string.rubricAttach_locked_assignment else R.string.rubricAttach_locked_question))
                    if (picking) {
                        RubricPicker(graph, busy, stringResource(R.string.rubricAttach_replaceSubmit), rubric.sourceId, rubric.source, ::set) { picking = false; failure = null }
                    } else {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            SecondaryButton(stringResource(R.string.rubricAttach_replace), enabled = !locked && !busy, onClick = { picking = true })
                            GhostButton(stringResource(R.string.rubricAttach_detach), enabled = !locked && !busy, onClick = { confirming = true })
                        }
                    }
                }
            }
            ErrorText.text(failure, AuthoringApi.RUBRIC_ATTACH_ERRORS)?.let { Banner(it, Tone.Danger) }
        }
    }
    if (confirming && rubric != null) {
        AlertDialog(
            onDismissRequest = { if (!busy) confirming = false },
            title = { Text(stringResource(R.string.rubricAttach_detachTitle)) },
            text = { Text(stringResource(if (rubric.source == "deleted") R.string.rubricAttach_detachDeleted else R.string.rubricAttach_detachBody)) },
            confirmButton = { DangerButton(stringResource(R.string.rubricAttach_detach), loading = busy, onClick = { set(null) }) },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), enabled = !busy, onClick = { confirming = false }) },
            containerColor = c.surface,
        )
    }
}

/** The professor's rubrics to pick from; a replace leaves out the attached rubric while its library version is the same. */
@Composable
private fun RubricPicker(graph: AppGraph, busy: Boolean, submitLabel: String, current: String?, source: String?, onPick: (String) -> Unit, onCancel: (() -> Unit)?) {
    val api = remember(graph) { AuthoringApi(graph.http) }
    val list = rememberLoaded(Unit) { api.rubrics() }
    var choice by remember { mutableStateOf("") }
    LoadedContent(list) { all ->
        val options = all.filter { !(it.id == current && source == "same") }
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (options.isEmpty()) HintText(stringResource(R.string.rubricAttach_empty))
            else {
                AuthorSelect(
                    stringResource(R.string.rubricAttach_pick),
                    options.map { Choice(it.id, tr(R.string.rubricAttach_option, "title" to it.title, "points" to Grader.num(it.totalPoints))) },
                    choice, !busy, placeholder = stringResource(R.string.rubricAttach_pickPlaceholder),
                ) { choice = it }
                PrimaryButton(submitLabel, enabled = choice.isNotEmpty() && !busy, loading = busy, onClick = { onPick(choice) })
            }
            if (onCancel != null) GhostButton(stringResource(R.string.common_cancel), enabled = !busy, onClick = onCancel)
        }
    }
}

/** The rubric of an assignment, in a dialog (PUT/DELETE …/assignments/{id}/rubric); [readOnly] for an archived class. */
@Composable
fun RubricAttachDialog(graph: AppGraph, classId: String, assignmentId: String, onDone: () -> Unit, readOnly: Boolean = false) {
    val api = remember(graph) { AuthoringApi(graph.http) }
    val state = rememberLoaded(classId, assignmentId) { api.assignmentRubric(classId, assignmentId) }
    var current by remember { mutableStateOf<online.kourassa.app.api.AssignmentRubricState?>(null) }
    val locked = readOnly || graph.session.account?.impersonating == true
    AlertDialog(
        onDismissRequest = onDone,
        title = { Text(stringResource(R.string.rubricAttach_title)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()).testTag("assignment-rubric-dialog")) {
                LoadedContent(state) { loaded ->
                    val a = current ?: loaded
                    RubricAttachSection(
                        graph, item = "assignment", rubric = a.rubric, graded = a.graded, itemPoints = a.maxPoints, readOnly = locked,
                        onSet = { id ->
                            val r = api.setAssignmentRubric(classId, assignmentId, id)
                            if (r is ApiResult.Ok) current = a.copy(rubric = r.value.rubric, graded = r.value.graded)
                            r
                        },
                        onStale = { current = null; state.reload() },
                    )
                }
            }
        },
        confirmButton = { PrimaryButton(stringResource(R.string.common_close), onClick = onDone) },
        containerColor = KTheme.colors.surface,
    )
}
