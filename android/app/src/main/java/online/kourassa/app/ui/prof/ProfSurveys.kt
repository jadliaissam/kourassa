package online.kourassa.app.ui.prof

import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.sp
import android.content.Intent
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.Image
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
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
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
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonPrimitive
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.FormOption
import online.kourassa.app.api.FormPage
import online.kourassa.app.api.FormQuestion
import online.kourassa.app.api.GroupInfo
import online.kourassa.app.api.ProfSurvey
import online.kourassa.app.api.ProfSurveyApi
import online.kourassa.app.api.QuestionResult
import online.kourassa.app.api.SurveyForm
import online.kourassa.app.api.SurveyInput
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.common.rememberPostFileOpener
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
import online.kourassa.app.ui.student.DateTimeField
import online.kourassa.app.ui.student.Picker
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private val SURVEY_COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

internal fun surveyStateTone(state: String) = when (state) {
    "open" -> Tone.Success
    "scheduled" -> Tone.Brand
    "ended", "closed" -> Tone.Neutral
    else -> Tone.Warning
}

internal fun surveyStateLabel(state: String) = when (state) {
    "open" -> R.string.surveys_state_open
    "scheduled" -> R.string.surveys_state_scheduled
    "ended" -> R.string.surveys_state_ended
    "closed" -> R.string.surveys_state_closed
    else -> R.string.surveys_state_draft
}

internal fun surveyTypeLabel(type: String) = when (type) {
    "long_text" -> R.string.surveys_type_long_text
    "number" -> R.string.surveys_type_number
    "email" -> R.string.surveys_type_email
    "url" -> R.string.surveys_type_url
    "phone" -> R.string.surveys_type_phone
    "date" -> R.string.surveys_type_date
    "time" -> R.string.surveys_type_time
    "datetime" -> R.string.surveys_type_datetime
    "single_choice" -> R.string.surveys_type_single_choice
    "multiple_choice" -> R.string.surveys_type_multiple_choice
    "yes_no" -> R.string.surveys_type_yes_no
    "rating" -> R.string.surveys_type_rating
    "likert" -> R.string.surveys_type_likert
    "ranking" -> R.string.surveys_type_ranking
    "slider" -> R.string.surveys_type_slider
    "statement" -> R.string.surveys_type_statement
    else -> R.string.surveys_type_short_text
}

/** A class's polls (classId set) or the professor's public surveys (classId null). */
@Composable
fun ProfSurveysTab(graph: AppGraph, classId: String?, readOnly: Boolean) {
    val c = KTheme.colors
    val global = classId == null
    var open by rememberSaveable(classId) { mutableStateOf<String?>(null) }
    var creating by remember { mutableStateOf(false) }
    val list = rememberLoaded(classId) { graph.profSurveyApi.list(classId) }
    open?.let { id ->
        BackHandler { open = null; list.reload() }
        SurveyScreen(graph, classId, id, readOnly, onBack = { open = null; list.reload() })
        return
    }
    LoadedContent(list) { page ->
        online.kourassa.app.ui.kit.FabBox(if (!readOnly && (!global || page.publicAllowed)) stringResource(if (global) R.string.gsurveys_new else R.string.surveys_new) else null, { creating = true }) {
        LazyColumn(Modifier.fillMaxSize().testTag("prof-surveys"), contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 96.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            if (global && !page.publicAllowed) item(key = "off") { Banner(stringResource(R.string.gsurveys_list_off), Tone.Warning, SURVEY_COLUMN) }
            if (page.surveys.isEmpty()) item(key = "empty") {
                EmptyState(
                    stringResource(if (global) R.string.gsurveys_empty else R.string.surveys_empty),
                    body = stringResource(if (global) R.string.gsurveys_emptyHint else R.string.surveys_emptyHint),
                    icon = R.drawable.ic_list,
                )
            }
            if (page.surveys.isNotEmpty()) item(key = "list") {
                online.kourassa.app.ui.kit.GroupCard(page.surveys, SURVEY_COLUMN) { s ->
                    val meta = listOfNotNull(
                        tr(R.string.surveys_questionsCount, "count" to s.counts.questions),
                        tr(R.string.surveys_responsesCount, "count" to s.responses),
                        if (s.anonymous && !global) stringResource(R.string.surveys_anonymousBadge) else null,
                        s.closesAt?.let { Dates.parse(it) }?.let { tr(if (global) R.string.gsurveys_closesAt else R.string.surveys_closesAt, "date" to Dates.dateTime(it, s.timezone)) },
                    ).joinToString(" · ")
                    online.kourassa.app.ui.kit.KRow(s.title, subtitle = meta, icon = R.drawable.ic_list, tone = surveyStateTone(s.state), onClick = { open = s.id }) {
                        StatusChip(stringResource(surveyStateLabel(s.state)), surveyStateTone(s.state))
                    }
                }
            }
        }
        }
    }
    if (creating) NewSurveyDialog(graph, classId, onDismiss = { creating = false }) { creating = false; open = it.id; list.reload() }
}

@Composable
private fun NewSurveyDialog(graph: AppGraph, classId: String?, onDismiss: () -> Unit, onCreated: (ProfSurvey) -> Unit) {
    val scope = rememberCoroutineScope()
    val global = classId == null
    val locale = LocalConfiguration.current.locales[0].language.let { if (it == "ar") "ar" else "fr" }
    val templates = rememberLoaded(locale) { graph.profSurveyApi.templates(locale) }
    var title by remember { mutableStateOf("") }
    var template by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(if (global) R.string.gsurveys_form_createTitle else R.string.surveys_form_createTitle)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                ErrorText.text(failure, ProfSurveyApi.ERRORS)?.let { Banner(it, Tone.Danger) }
                KTextField(title, { title = it.take(200) }, stringResource(R.string.surveys_form_title))
                SectionTitle(stringResource(R.string.surveys_form_startFrom))
                val choices = listOf("" to stringResource(if (global) R.string.gsurveys_form_blank else R.string.surveys_form_blank)) +
                    templates.value.orEmpty().map { it.key to it.title }
                for ((k, label) in choices) {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        androidx.compose.material3.RadioButton(selected = template == k, onClick = { template = k })
                        Text(label, style = MaterialTheme.typography.bodyMedium, color = KTheme.colors.fg)
                    }
                }
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(R.string.surveys_form_create), loading = busy, enabled = title.isNotBlank() && !busy, onClick = {
                busy = true
                scope.launch {
                    val input = SurveyInput(
                        title = title.trim(), anonymous = global, allowDraft = !global,
                        template = template.ifEmpty { null }, locale = if (template.isEmpty()) null else locale,
                    )
                    when (val r = graph.profSurveyApi.create(classId, input)) {
                        is ApiResult.Ok -> onCreated(r.value)
                        else -> failure = r
                    }
                    busy = false
                }
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

private enum class SurveyTab { Form, Settings, Access, Results }

/** One survey: its form, settings, public link and results, with open, close, duplicate and delete. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SurveyScreen(graph: AppGraph, classId: String?, id: String, readOnly: Boolean, onBack: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val global = classId == null
    var refresh by remember { mutableStateOf(0) }
    val loaded = rememberLoaded(id, refresh = refresh) { graph.profSurveyApi.get(classId, id) }
    var tab by rememberSaveable(id) { mutableStateOf(SurveyTab.Form) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var deleting by remember { mutableStateOf(false) }
    var dirty by remember { mutableStateOf(false) }
    val s = loaded.value
    Column(Modifier.fillMaxSize()) {
        BackHeader(s?.title ?: stringResource(if (global) R.string.gsurveys_title else R.string.surveys_title), s?.let { stringResource(surveyStateLabel(it.state)) }, onBack)
        if (s != null) {
            Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                ErrorText.text(failure, ProfSurveyApi.ERRORS)?.let { Banner(it, Tone.Danger, SURVEY_COLUMN) }
                notice?.let { Banner(it, Tone.Success, SURVEY_COLUMN, onDismiss = { notice = null }) }
                if (!readOnly) {
                    val doneOpen = stringResource(if (global) R.string.gsurveys_opened else R.string.surveys_opened)
                    val doneClose = stringResource(if (global) R.string.gsurveys_closed else R.string.surveys_closed)
                    val doneDup = stringResource(R.string.surveys_duplicated)
                    fun act(action: String, done: String) = scope.launch {
                        when (val r = graph.profSurveyApi.act(classId, id, action)) {
                            is ApiResult.Ok -> { failure = null; notice = done; if (action != "duplicate") refresh++ }
                            else -> failure = r
                        }
                    }
                    FlowRow(SURVEY_COLUMN.padding(vertical = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        when (s.status) {
                            "open" -> SecondaryButton(stringResource(if (global) R.string.gsurveys_close else R.string.surveys_close), onClick = { act("close", doneClose) })
                            "closed" -> SecondaryButton(stringResource(R.string.surveys_reopen), onClick = { act("open", doneOpen) })
                            else -> PrimaryButton(stringResource(if (global) R.string.gsurveys_open else R.string.surveys_open), enabled = !dirty, onClick = { act("open", doneOpen) })
                        }
                        GhostButton(stringResource(R.string.surveys_duplicate), onClick = { act("duplicate", doneDup) })
                        GhostButton(stringResource(R.string.common_delete), onClick = { deleting = true })
                    }
                    if (dirty && s.status == "draft") Text(stringResource(if (global) R.string.gsurveys_openNeedsSave else R.string.surveys_openNeedsSave), SURVEY_COLUMN, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                }
            }
            val tabs = buildList {
                add(SurveyTab.Form to stringResource(R.string.surveys_tabs_form))
                add(SurveyTab.Settings to stringResource(R.string.surveys_settingsButton))
                if (global || s.publicAllowed || s.access != "signin") add(SurveyTab.Access to stringResource(if (global) R.string.gsurveys_tabs_access else R.string.surveys_tabs_access))
                add(SurveyTab.Results to stringResource(R.string.surveys_tabs_results))
            }
            online.kourassa.app.ui.kit.UnderlineTabs(tabs, tab, { tab = it })
        }
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
            LoadedContent(loaded) { x ->
                when (tab) {
                    SurveyTab.Form -> FormBuilder(graph, classId, x, readOnly, onDirty = { dirty = it }) { refresh++ }
                    SurveyTab.Settings -> SurveySettings(graph, classId, x, readOnly) { refresh++ }
                    SurveyTab.Access -> SurveyAccess(graph, classId, x, readOnly) { refresh++ }
                    SurveyTab.Results -> SurveyResultsPane(graph, classId, x)
                }
            }
        }
    }
    if (deleting && s != null) {
        AlertDialog(
            onDismissRequest = { deleting = false },
            title = { Text(stringResource(if (global) R.string.gsurveys_deleteTitle else R.string.surveys_deleteTitle)) },
            text = { Text(tr(if (global) R.string.gsurveys_deleteBody else R.string.surveys_deleteBody, "title" to s.title)) },
            confirmButton = {
                DangerButton(stringResource(R.string.common_delete), onClick = {
                    deleting = false
                    scope.launch { when (val r = graph.profSurveyApi.delete(classId, id)) { is ApiResult.Ok -> onBack(); else -> failure = r } }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { deleting = false }) },
            containerColor = c.surface,
        )
    }
}

/** Survey form rules kept on the phone (the server checks them all again). */
object SurveyFormRules {
    /** A value for a new option not used by [options]. */
    fun nextValue(options: List<FormOption>): String {
        val used = options.map { it.value }.toSet()
        var n = options.size + 1
        while (n.toString() in used) n++
        return n.toString()
    }

    fun newQuestion(type: String): FormQuestion = ProfSurveyApi.retype(FormQuestion(type = "short_text"), type).let { q ->
        q.copy(options = q.options.mapIndexed { i, o -> o.copy(value = (i + 1).toString()) }, rows = q.rows.mapIndexed { i, o -> o.copy(value = (i + 1).toString()) })
    }

    fun <T> move(list: List<T>, from: Int, by: Int): List<T> {
        val to = from + by
        if (from !in list.indices || to !in list.indices) return list
        return list.toMutableList().apply { add(to, removeAt(from)) }
    }

    fun questions(form: SurveyForm) = form.pages.sumOf { p -> p.questions.size }

    /** Labels still empty, as (page, question) positions from 1. */
    fun untitled(form: SurveyForm): List<Pair<Int, Int>> = form.pages.flatMapIndexed { pi, p ->
        p.questions.mapIndexedNotNull { qi, q -> if (q.label.isBlank()) (pi + 1) to (qi + 1) else null }
    }
}

@Composable
private fun FormBuilder(graph: AppGraph, classId: String?, s: ProfSurvey, readOnly: Boolean, onDirty: (Boolean) -> Unit, onSaved: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val stored = s.form ?: SurveyForm(listOf(FormPage()))
    var form by remember(s.id, s.form) { mutableStateOf(stored.copy(pages = stored.pages.ifEmpty { listOf(FormPage()) })) }
    var editing by remember { mutableStateOf<Pair<Int, Int>?>(null) }
    var adding by remember { mutableStateOf<Int?>(null) }
    var saving by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var saved by remember { mutableStateOf(false) }
    val dirty = form != stored
    LaunchedEffect(dirty) { onDirty(dirty) }
    val canEdit = !readOnly
    // A survey with responses keeps its structure: texts only.
    val structure = canEdit && !s.locked
    fun setPage(i: Int, p: FormPage) { form = form.copy(pages = form.pages.toMutableList().apply { set(i, p) }); saved = false }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        item(key = "head") {
            Column(SURVEY_COLUMN, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (s.locked) Banner(stringResource(if (s.global) R.string.gsurveys_locked else R.string.surveys_builder_locked), Tone.Warning)
                ErrorText.text(failure, ProfSurveyApi.ERRORS)?.let { msg ->
                    val path = (failure as? ApiResult.HttpError)?.message?.takeIf { (failure as ApiResult.HttpError).code == "invalid_form" }
                    Banner(listOfNotNull(msg, path).joinToString(" "), Tone.Danger)
                }
                if (saved) Banner(stringResource(R.string.surveys_builder_saved), Tone.Success, onDismiss = { saved = false })
                Text(tr(R.string.surveys_builder_summary, "pages" to form.pages.size, "questions" to SurveyFormRules.questions(form)), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                if (canEdit) Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    PrimaryButton(stringResource(R.string.surveys_builder_save), loading = saving, enabled = dirty && !saving, onClick = {
                        saving = true
                        scope.launch {
                            when (val r = graph.profSurveyApi.saveForm(classId, s.id, form)) {
                                is ApiResult.Ok -> { failure = null; saved = true; onSaved() }
                                else -> failure = r
                            }
                            saving = false
                        }
                    })
                    if (dirty) StatusChip(stringResource(R.string.surveys_builder_unsaved), Tone.Warning)
                }
            }
        }
        form.pages.forEachIndexed { pi, page ->
            item(key = "p$pi") {
                // The redesign: the page's own card, then its questions as one grouped card of rows.
                Column(SURVEY_COLUMN, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
                        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                Text(tr(R.string.surveys_builder_pageN, "n" to pi + 1), style = MaterialTheme.typography.titleLarge.copy(fontSize = 15.sp), color = c.fg, modifier = Modifier.weight(1f).semantics { heading() })
                                if (structure) {
                                    if (pi > 0) online.kourassa.app.ui.kit.CircleIconButton(R.drawable.ic_arrow_up, stringResource(R.string.surveys_builder_pageEarlier), { form = form.copy(pages = SurveyFormRules.move(form.pages, pi, -1)) })
                                    if (pi < form.pages.lastIndex) online.kourassa.app.ui.kit.CircleIconButton(R.drawable.ic_arrow_down, stringResource(R.string.surveys_builder_pageLater), { form = form.copy(pages = SurveyFormRules.move(form.pages, pi, 1)) })
                                    if (form.pages.size > 1) online.kourassa.app.ui.kit.CircleIconButton(R.drawable.ic_close, stringResource(R.string.surveys_builder_removePage), { form = form.copy(pages = form.pages.filterIndexed { i, _ -> i != pi }) })
                                }
                            }
                            KTextField(page.title, { setPage(pi, page.copy(title = it.take(200))) }, stringResource(R.string.surveys_builder_pageTitle), enabled = canEdit)
                            KTextField(page.description, { setPage(pi, page.copy(description = it.take(5000))) }, stringResource(R.string.surveys_builder_pageDescription), enabled = canEdit, singleLine = false)
                            if (structure) {
                                Text(stringResource(R.string.surveys_builder_pageLogic), style = MaterialTheme.typography.labelLarge)
                                SurveyLogicEditor(page.logic, SurveyRuleModel.candidatesForPage(form, pi), canEdit, onChange = { setPage(pi, page.copy(logic = it)) })
                            } else if (page.logic != null) StatusChip(stringResource(R.string.surveys_builder_pageLogic), Tone.Brand)
                            if (page.questions.isEmpty()) Text(stringResource(R.string.surveys_builder_pageEmpty), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        }
                    }
                    if (page.questions.isNotEmpty()) online.kourassa.app.ui.kit.GroupCard(page.questions.withIndex().toList()) { (qi, q) ->
                        online.kourassa.app.ui.kit.KRow(
                            q.label.ifBlank { stringResource(R.string.surveys_builder_untitled) },
                            subtitle = listOfNotNull(
                                stringResource(surveyTypeLabel(q.type)),
                                if (q.required) stringResource(R.string.surveys_q_requiredShort) else null,
                                if (q.logic != null) stringResource(R.string.surveys_builder_hasLogic) else null,
                            ).joinToString(" · "),
                            icon = R.drawable.ic_list,
                            tone = listOf(Tone.Brand, Tone.Accent, Tone.Warning, Tone.Success)[qi % 4],
                            onClick = { editing = pi to qi },
                        )
                    }
                    if (structure) SecondaryButton(stringResource(R.string.surveys_builder_addQuestion), onClick = { adding = pi }, modifier = Modifier.fillMaxWidth(), icon = R.drawable.ic_add)
                }
            }
        }
        if (structure) item(key = "addPage") {
            SecondaryButton(stringResource(R.string.surveys_builder_addPage), onClick = { form = form.copy(pages = form.pages + FormPage()) }, modifier = SURVEY_COLUMN)
        }
    }
    adding?.let { pi ->
        TypePicker(onDismiss = { adding = null }) { type ->
            val p = form.pages[pi]
            setPage(pi, p.copy(questions = p.questions + SurveyFormRules.newQuestion(type)))
            adding = null
            editing = pi to p.questions.size
        }
    }
    editing?.let { (pi, qi) ->
        val page = form.pages.getOrNull(pi)
        val q = page?.questions?.getOrNull(qi)
        if (page == null || q == null) { editing = null; return@let }
        QuestionDialog(
            q, qi, page.questions.size, canEdit, structure, s.global || s.anonymous, SurveyRuleModel.candidatesForQuestion(form, pi, qi),
            onDismiss = { editing = null },
            onMove = { by -> setPage(pi, page.copy(questions = SurveyFormRules.move(page.questions, qi, by))); editing = pi to (qi + by) },
            onDuplicate = { setPage(pi, page.copy(questions = page.questions.toMutableList().apply { add(qi + 1, q.copy(id = null, key = "")) })); editing = pi to qi + 1 },
            onRemove = { setPage(pi, page.copy(questions = page.questions.filterIndexed { i, _ -> i != qi })); editing = null },
        ) { next -> setPage(pi, page.copy(questions = page.questions.toMutableList().apply { set(qi, next) })) }
    }
}

@Composable
private fun TypePicker(onDismiss: () -> Unit, onPick: (String) -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.surveys_builder_palette)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                for (t in ProfSurveyApi.TYPES) ListRow(stringResource(surveyTypeLabel(t)), onClick = { onPick(t) })
            }
        },
        confirmButton = {},
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

/** One question's editor; every change applies to the form at once (saved with the form). */
@Composable
private fun QuestionDialog(
    q: FormQuestion,
    index: Int,
    count: Int,
    canEdit: Boolean,
    structure: Boolean,
    noIdentity: Boolean,
    candidates: List<FormQuestion>,
    onDismiss: () -> Unit,
    onMove: (Int) -> Unit,
    onDuplicate: () -> Unit,
    onRemove: () -> Unit,
    onChange: (FormQuestion) -> Unit,
) {
    val c = KTheme.colors
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(surveyTypeLabel(q.type))) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (structure) {
                    Picker(stringResource(R.string.surveys_builder_palette), ProfSurveyApi.TYPES.map { online.kourassa.app.api.Choice(it, stringResource(surveyTypeLabel(it))) }, q.type, "", true) {
                        onChange(ProfSurveyApi.retype(q, it))
                    }
                }
                KTextField(q.label, { onChange(q.copy(label = it.take(10_000))) }, stringResource(if (q.type == "statement") R.string.surveys_q_statement else R.string.surveys_q_label), enabled = canEdit, singleLine = false)
                if (q.type != "statement") {
                    KTextField(q.help, { onChange(q.copy(help = it.take(2000))) }, stringResource(R.string.surveys_q_help), enabled = canEdit, singleLine = false)
                    SwitchRow(stringResource(R.string.surveys_q_required), q.required, structure) { onChange(q.copy(required = it)) }
                }
                if (q.type in setOf("short_text", "long_text", "number", "email", "url", "phone")) {
                    KTextField(q.placeholder, { onChange(q.copy(placeholder = it.take(200))) }, stringResource(R.string.surveys_q_placeholder), enabled = canEdit)
                }
                if (q.type == "short_text" || q.type == "number") {
                    SwitchRow(
                        stringResource(R.string.surveys_q_institutionalId), q.institutionalId, structure && !noIdentity,
                    ) { onChange(q.copy(institutionalId = it)) }
                    Text(stringResource(R.string.surveys_q_institutionalIdHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                }
                when (q.type) {
                    "rating" -> {
                        val max = q.settings["max"]?.jsonPrimitive?.intOrNull ?: 5
                        NumberSetting(stringResource(R.string.surveys_setting_ratingMax), max.toString(), structure) { v ->
                            onChange(ProfSurveyApi.setting(q, "max", v.toIntOrNull()?.coerceIn(2, 10)?.let { JsonPrimitive(it) }))
                        }
                    }
                    "number", "slider" -> {
                        for ((name, label) in listOf("min" to R.string.surveys_setting_min, "max" to R.string.surveys_setting_max, "step" to R.string.surveys_setting_step)) {
                            val cur = (q.settings[name] as? JsonPrimitive)?.content.orEmpty()
                            NumberSetting(stringResource(label), cur, structure) { v ->
                                onChange(ProfSurveyApi.setting(q, name, v.replace(',', '.').toDoubleOrNull()?.let { d -> if (d % 1.0 == 0.0) JsonPrimitive(d.toLong()) else JsonPrimitive(d) }))
                            }
                        }
                    }
                }
                if (ProfSurveyApi.leastOptions(q.type) > 0) {
                    OptionsEditor(stringResource(if (q.type == "ranking") R.string.surveys_q_items else if (q.type == "likert") R.string.surveys_q_columns else R.string.surveys_q_options), q.options, canEdit, structure, ProfSurveyApi.leastOptions(q.type)) {
                        onChange(q.copy(options = it))
                    }
                }
                if (q.type == "likert") OptionsEditor(stringResource(R.string.surveys_q_rows), q.rows, canEdit, structure, 1) { onChange(q.copy(rows = it)) }
                if (structure) {
                    Text(stringResource(R.string.surveys_logic_title), style = MaterialTheme.typography.labelLarge)
                    SurveyLogicEditor(q.logic, candidates, canEdit, onChange = { onChange(q.copy(logic = it)) })
                } else if (q.logic != null) StatusChip(stringResource(R.string.surveys_builder_hasLogic), Tone.Brand)
                if (structure) {
                    Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                        IconButton(onClick = { onMove(-1) }, enabled = index > 0) { Icon(painterResource(R.drawable.ic_arrow_up), stringResource(R.string.surveys_builder_moveUp)) }
                        IconButton(onClick = { onMove(1) }, enabled = index < count - 1) { Icon(painterResource(R.drawable.ic_arrow_down), stringResource(R.string.surveys_builder_moveDown)) }
                        GhostButton(stringResource(R.string.surveys_builder_duplicateQuestion), onClick = onDuplicate)
                    }
                    GhostButton(stringResource(R.string.surveys_builder_removeQuestion), onClick = onRemove)
                }
            }
        },
        confirmButton = { PrimaryButton(stringResource(R.string.mobile_app_dismiss), onClick = onDismiss) },
        containerColor = c.surface,
    )
}

@Composable
private fun NumberSetting(label: String, value: String, enabled: Boolean, onChange: (String) -> Unit) {
    var text by remember(value) { mutableStateOf(value) }
    KTextField(text, { text = it.take(20); onChange(text) }, label, enabled = enabled, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal))
}

@Composable
private fun OptionsEditor(title: String, options: List<FormOption>, canEdit: Boolean, structure: Boolean, least: Int, onChange: (List<FormOption>) -> Unit) {
    SectionTitle(title)
    options.forEachIndexed { i, o ->
        Row(verticalAlignment = Alignment.CenterVertically) {
            KTextField(o.label, { v -> onChange(options.toMutableList().apply { set(i, o.copy(label = v.take(500))) }) }, tr(R.string.surveys_q_optionLabel, "n" to i + 1), Modifier.weight(1f), enabled = canEdit)
            if (structure) IconButton(onClick = { onChange(options.filterIndexed { j, _ -> j != i }) }, enabled = options.size > least) {
                Icon(painterResource(R.drawable.ic_close), stringResource(R.string.surveys_q_removeOption))
            }
        }
    }
    if (structure && options.size < 100) GhostButton(stringResource(R.string.surveys_q_addOption), onClick = {
        onChange(options + FormOption(value = SurveyFormRules.nextValue(options), label = ""))
    })
}

@Composable
private fun SurveySettings(graph: AppGraph, classId: String?, s: ProfSurvey, readOnly: Boolean, onSaved: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val global = s.global
    val zone = s.timezone.ifEmpty { graph.session.account?.activeOrgTimezone ?: java.util.TimeZone.getDefault().id }
    fun wall(v: String?) = Dates.parse(v)?.let { wallClock(it, zone) }?.let { "${it.first}T${it.second}" }.orEmpty()
    var title by remember(s) { mutableStateOf(s.title) }
    var description by remember(s) { mutableStateOf(s.description) }
    var thanks by remember(s) { mutableStateOf(s.thanksMessage) }
    var opens by remember(s) { mutableStateOf(wall(s.opensAt)) }
    var closes by remember(s) { mutableStateOf(wall(s.closesAt)) }
    var anonymous by remember(s) { mutableStateOf(s.anonymous) }
    var allowEdit by remember(s) { mutableStateOf(s.allowEdit) }
    var allowDraft by remember(s) { mutableStateOf(s.allowDraft) }
    var max by remember(s) { mutableStateOf(s.maxResponses.toString()) }
    var reminder by remember(s) { mutableStateOf(s.reminderHours?.toString().orEmpty()) }
    var groups by remember(s) { mutableStateOf(s.groupIds.toSet()) }
    var saving by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var saved by remember { mutableStateOf(false) }
    val classGroups = if (classId != null) rememberLoaded(classId) { graph.profApi.groups(classId) }.value.orEmpty() else emptyList<GroupInfo>()
    val maxN = max.toIntOrNull()
    val reminderN = reminder.toIntOrNull()
    val valid = title.isNotBlank() && (global || maxN in 1..20) && (reminder.isEmpty() || reminderN in 1..168) && (opens.isEmpty() || closes.isEmpty() || closes > opens)
    val canEdit = !readOnly
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Column(SURVEY_COLUMN, verticalArrangement = Arrangement.spacedBy(10.dp)) {
            ErrorText.text(failure, ProfSurveyApi.ERRORS)?.let { Banner(it, Tone.Danger) }
            if (saved) Banner(stringResource(R.string.common_save), Tone.Success, onDismiss = { saved = false })
            KTextField(title, { title = it.take(200) }, stringResource(R.string.surveys_form_title), enabled = canEdit)
            KTextField(description, { description = it.take(10_000) }, stringResource(R.string.surveys_settings_description), enabled = canEdit, singleLine = false)
            KTextField(thanks, { thanks = it.take(2000) }, stringResource(R.string.surveys_settings_thanks), enabled = canEdit, singleLine = false)
            if (!global) {
                Text(tr(R.string.surveys_settings_opens, "zone" to zone), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.weight(1f)) { DateTimeField("datetime", opens, canEdit) { opens = it } }
                    if (opens.isNotEmpty() && canEdit) IconButton(onClick = { opens = "" }) { Icon(painterResource(R.drawable.ic_close), stringResource(R.string.search_clear)) }
                }
                Text(stringResource(R.string.surveys_settings_opensHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
            Text(tr(if (global) R.string.gsurveys_validity_label else R.string.surveys_settings_closes, "zone" to zone), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.weight(1f)) { DateTimeField("datetime", closes, canEdit) { closes = it } }
                if (closes.isNotEmpty() && canEdit) IconButton(onClick = { closes = "" }) { Icon(painterResource(R.drawable.ic_close), stringResource(R.string.search_clear)) }
            }
            if (global) Text(stringResource(R.string.gsurveys_validity_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            if (opens.isNotEmpty() && closes.isNotEmpty() && closes <= opens) Text(stringResource(R.string.surveys_settings_datesError), style = MaterialTheme.typography.bodySmall, color = c.danger)
            if (!global) {
                SwitchRow(stringResource(R.string.surveys_settings_anonymous), anonymous, canEdit && s.responses == 0L) { anonymous = it; if (it) allowEdit = false }
                Text(stringResource(if (s.responses > 0) R.string.surveys_settings_anonymousLocked else R.string.surveys_settings_anonymousHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                SwitchRow(stringResource(R.string.surveys_settings_allowEdit), allowEdit, canEdit && !anonymous) { allowEdit = it }
                SwitchRow(stringResource(R.string.surveys_settings_allowDraft), allowDraft, canEdit) { allowDraft = it }
                KTextField(max, { max = it.filter(Char::isDigit).take(2) }, stringResource(R.string.surveys_settings_max), enabled = canEdit, hint = stringResource(R.string.surveys_settings_maxHint),
                    error = if (maxN !in 1..20) stringResource(R.string.surveys_settings_maxError) else null, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
                KTextField(reminder, { reminder = it.filter(Char::isDigit).take(3) }, stringResource(R.string.surveys_settings_reminder), enabled = canEdit, hint = stringResource(R.string.surveys_settings_reminderHint),
                    error = if (reminder.isNotEmpty() && reminderN !in 1..168) stringResource(R.string.surveys_settings_reminderError) else null, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
                if (classGroups.isNotEmpty()) {
                    SectionTitle(stringResource(R.string.surveys_settings_groups))
                    Text(stringResource(R.string.surveys_settings_groupsHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    for (g in classGroups) Row(verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(checked = g.id in groups, onCheckedChange = { on -> groups = if (on) groups + g.id else groups - g.id }, enabled = canEdit)
                        Text("${stringResource(kindLabel(g.kind))} · ${g.name}", style = MaterialTheme.typography.bodyMedium, color = c.fg)
                    }
                }
            }
            if (canEdit) PrimaryButton(stringResource(R.string.common_save), loading = saving, enabled = valid && !saving, onClick = {
                saving = true
                scope.launch {
                    val input = SurveyInput.of(s, opens.ifEmpty { null }, closes.ifEmpty { null }).copy(
                        title = title.trim(), description = description, thanksMessage = thanks, anonymous = if (global) true else anonymous,
                        allowEdit = !global && allowEdit && !anonymous, allowDraft = if (global) s.allowDraft else allowDraft,
                        maxResponses = if (global) s.maxResponses else maxN ?: 1, reminderHours = if (global) s.reminderHours else reminderN, groupIds = groups.toList(),
                    )
                    when (val r = graph.profSurveyApi.update(classId, s.id, input)) {
                        is ApiResult.Ok -> { failure = null; saved = true; onSaved() }
                        else -> failure = r
                    }
                    saving = false
                }
            })
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SurveyAccess(graph: AppGraph, classId: String?, s: ProfSurvey, readOnly: Boolean, onSaved: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val context = androidx.compose.ui.platform.LocalContext.current
    val global = s.global
    var access by remember(s) { mutableStateOf(if (global) "public" else s.access) }
    var cap by remember(s) { mutableStateOf((s.publicLink?.cap?.takeIf { it > 0 } ?: 500).toString()) }
    var pow by remember(s) { mutableStateOf(s.publicLink?.proofOfWork ?: true) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var regenerating by remember { mutableStateOf(false) }
    val capN = cap.toIntOrNull()
    val canEdit = !readOnly && s.publicAllowed
    val savedText = stringResource(R.string.surveys_access_saved)
    fun run(done: String?, call: suspend () -> ApiResult<ProfSurvey>) = scope.launch {
        when (val r = call()) {
            is ApiResult.Ok -> { failure = null; notice = done; onSaved() }
            else -> failure = r
        }
    }
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Column(SURVEY_COLUMN, verticalArrangement = Arrangement.spacedBy(10.dp)) {
            ErrorText.text(failure, ProfSurveyApi.ERRORS)?.let { Banner(it, Tone.Danger) }
            notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
            if (!s.publicAllowed) Banner(stringResource(if (global) R.string.gsurveys_access_orgOff else R.string.surveys_access_orgOff), Tone.Warning)
            if (!global) {
                SectionTitle(stringResource(R.string.surveys_access_mode))
                Segmented(
                    listOf("signin" to stringResource(R.string.surveys_access_signin), "public" to stringResource(R.string.surveys_access_public), "both" to stringResource(R.string.surveys_access_both)),
                    access, { if (canEdit && s.responses == 0L) access = it },
                )
                if (s.responses > 0) Text(stringResource(R.string.surveys_access_fixed), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
            if (access != "signin") {
                KTextField(cap, { cap = it.filter(Char::isDigit).take(4) }, stringResource(R.string.surveys_access_cap), enabled = canEdit,
                    hint = tr(R.string.surveys_access_capHint, "max" to 5000), error = if (capN !in 1..5000) tr(R.string.surveys_access_capError, "max" to 5000) else null,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
                SwitchRow(stringResource(R.string.surveys_access_pow), pow, canEdit) { pow = it }
                Text(stringResource(R.string.surveys_access_powHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
            if (canEdit) PrimaryButton(stringResource(R.string.surveys_access_save), enabled = access == "signin" || capN in 1..5000, onClick = {
                run(savedText) { graph.profSurveyApi.setAccess(classId, s.id, access, if (access == "signin") null else capN, pow) }
            })
            s.publicLink?.let { link ->
                val url = graph.serverUrl.trimEnd('/') + link.path
                KCard(Modifier.fillMaxWidth()) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        SectionTitle(stringResource(R.string.surveys_link_title), Modifier.weight(1f))
                        StatusChip(stringResource(if (link.paused) R.string.surveys_link_paused else if (link.answering) R.string.surveys_link_answering else R.string.surveys_link_idle), if (link.paused) Tone.Warning else if (link.answering) Tone.Success else Tone.Neutral)
                    }
                    Text(url, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    Text(tr(R.string.surveys_link_counts, "count" to s.counts.public, "cap" to link.cap), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    remember(url) { qrBitmap(url, 480) }?.let { bmp ->
                        Image(bmp.asImageBitmap(), stringResource(if (global) R.string.gsurveys_link_qrLabel else R.string.surveys_link_qrLabel), Modifier.size(200.dp).align(Alignment.CenterHorizontally).padding(top = 8.dp))
                    }
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        SecondaryButton(stringResource(R.string.surveys_link_copy), icon = R.drawable.ic_link, onClick = {
                            runCatching { context.startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, url), s.title)) }
                        })
                        if (canEdit) {
                            GhostButton(stringResource(if (link.paused) R.string.surveys_open else R.string.surveys_link_pause), onClick = { run(null) { graph.profSurveyApi.setPaused(classId, s.id, !link.paused) } })
                            GhostButton(stringResource(R.string.surveys_link_regenerate), onClick = { regenerating = true })
                        }
                    }
                    Text(stringResource(if (global) R.string.gsurveys_link_pauseHint else R.string.surveys_link_pauseHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                }
            }
        }
    }
    if (regenerating) {
        val done = stringResource(R.string.surveys_link_regenerated)
        AlertDialog(
            onDismissRequest = { regenerating = false },
            title = { Text(stringResource(R.string.surveys_link_regenerateTitle)) },
            text = { Text(stringResource(R.string.surveys_link_regenerateBody)) },
            confirmButton = { DangerButton(stringResource(R.string.surveys_link_regenerate), onClick = { regenerating = false; run(done) { graph.profSurveyApi.regenerateLink(classId, s.id) } }) },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { regenerating = false }) },
            containerColor = c.surface,
        )
    }
}

@Composable
private fun SurveyResultsPane(graph: AppGraph, classId: String?, s: ProfSurvey) {
    val c = KTheme.colors
    var source by rememberSaveable(s.id) { mutableStateOf("") }
    var respondents by rememberSaveable(s.id) { mutableStateOf(false) }
    val results = rememberLoaded(s.id, source) { graph.profSurveyApi.results(classId, s.id, source) }
    val who = if (classId != null && respondents) rememberLoaded(s.id) { graph.profSurveyApi.respondents(classId, s.id) } else null
    val opener = rememberPostFileOpener(graph)
    val scope = rememberCoroutineScope()
    var format by rememberSaveable { mutableStateOf("xlsx") }
    var exporting by remember { mutableStateOf(false) }
    var exportFailure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var exportFailed by remember { mutableStateOf(false) }
    LoadedContent(results) { r ->
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            item(key = "counts") {
                KCard(SURVEY_COLUMN) {
                    if (s.publicLink != null && !s.global) Segmented(
                        listOf("" to stringResource(R.string.surveys_filter_all), "class" to stringResource(R.string.surveys_access_signin), "public" to stringResource(R.string.surveys_access_public)),
                        source, { source = it },
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(16.dp), modifier = Modifier.padding(top = 8.dp)) {
                        KpiTile(stringResource(R.string.surveys_results_countResponses), r.counts.responses.toString(), null, Modifier.weight(1f))
                        r.counts.rate?.let { KpiTile(stringResource(R.string.surveys_results_rate), "${(it * 100).toInt()} %", null, Modifier.weight(1f)) }
                    }
                    if (r.counts.targeted > 0) Text(tr(R.string.surveys_results_rateNote, "answered" to r.counts.respondents, "targeted" to r.counts.targeted), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    if (r.counts.withheld > 0) Banner(tr(R.string.surveys_results_withheld, "count" to r.counts.withheld, "min" to r.minAnonymous), Tone.Neutral, Modifier.padding(top = 6.dp))
                }
            }
            item(key = "export") {
                KCard(SURVEY_COLUMN) {
                    SectionTitle(stringResource(R.string.surveys_tabs_export))
                    Segmented(listOf("xlsx" to "Excel", "csv" to "CSV", "json" to "JSON"), format, { format = it })
                    ErrorText.text(exportFailure, ProfSurveyApi.ERRORS)?.let { Banner(it, Tone.Danger, Modifier.padding(top = 6.dp)) }
                    if (exportFailed) Banner(stringResource(R.string.surveys_export_error_badRequest), Tone.Danger, Modifier.padding(top = 6.dp))
                    PrimaryButton(stringResource(R.string.surveys_export_download), loading = exporting, icon = R.drawable.ic_download, modifier = Modifier.padding(top = 8.dp), onClick = {
                        exporting = true
                        exportFailed = false
                        scope.launch {
                            when (val cfg = graph.profSurveyApi.defaultConfig(classId, s.id)) {
                                is ApiResult.Ok -> {
                                    exportFailure = null
                                    val url = graph.profSurveyApi.exportUrl(classId, s.id).toString() + if (source.isEmpty()) "" else "?source=$source"
                                    val ext = format
                                    opener(url, ProfSurveyApi.exportBody(cfg.value, format), "${s.title.take(60)}.$ext") { ok -> exportFailed = !ok; exporting = false }
                                }
                                else -> { exportFailure = cfg; exporting = false }
                            }
                        }
                    })
                }
            }
            if (classId != null) item(key = "who") {
                KCard(SURVEY_COLUMN, contentPadding = PaddingValues(vertical = 8.dp)) {
                    ListRow(stringResource(R.string.surveys_results_respondents), onClick = { respondents = !respondents })
                    if (respondents) {
                        if (s.anonymous) Text(stringResource(R.string.surveys_results_respondentsAnonymous), Modifier.padding(horizontal = 16.dp), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        val list = who?.value?.respondents.orEmpty()
                        if (who?.loading == true) LinearProgressIndicator(Modifier.fillMaxWidth().padding(16.dp))
                        if (list.isEmpty() && who?.loading != true) Text(stringResource(R.string.surveys_results_noRespondents), Modifier.padding(16.dp), color = c.fgMuted)
                        for (p in list) ListRow(p.name, subtitle = if (p.submittedCount > 0) stringResource(R.string.surveys_results_answeredYes) else stringResource(R.string.surveys_results_answeredNo))
                    }
                }
            }
            if (r.questions.isEmpty() || r.counts.responses == 0) item(key = "empty") {
                EmptyState(stringResource(R.string.surveys_results_empty), body = stringResource(if (r.counts.withheld > 0) R.string.surveys_results_emptyWithheld else R.string.surveys_results_emptyHint), icon = R.drawable.ic_list)
            } else items(r.questions, key = { it.key }) { q -> QuestionResultCard(q) }
        }
    }
}

@Composable
private fun QuestionResultCard(q: QuestionResult) {
    val c = KTheme.colors
    KCard(SURVEY_COLUMN) {
        Text(q.label, style = MaterialTheme.typography.titleSmall, color = c.fg)
        Text("${stringResource(surveyTypeLabel(q.type))} · ${trp(R.plurals.surveys_results_answered, q.answered)}", style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
        q.options?.let { opts -> for (o in opts) ShareBar(o.label, o.count, o.percent) }
        q.other?.takeIf { it > 0 }?.let { Text(tr(R.string.surveys_results_other, "count" to it), style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
        q.rows?.let { rows ->
            for (row in rows) {
                Text(row.label, Modifier.padding(top = 8.dp), style = MaterialTheme.typography.labelLarge, color = c.fg)
                for (o in row.options) ShareBar(o.label, o.count, o.percent)
            }
        }
        q.numbers?.let { n ->
            Text(
                listOf(
                    "${stringResource(R.string.surveys_results_mean)} ${"%.2f".format(LocalConfiguration.current.locales[0], n.mean)}",
                    "${stringResource(R.string.surveys_results_median)} ${n.median}",
                    "${stringResource(R.string.surveys_results_min)} ${n.min}",
                    "${stringResource(R.string.surveys_results_max)} ${n.max}",
                ).joinToString(" · "),
                Modifier.padding(top = 6.dp), style = MaterialTheme.typography.bodyMedium, color = c.fg,
            )
        }
        q.range?.let { Text("${stringResource(R.string.surveys_results_earliest)} ${it.min} · ${stringResource(R.string.surveys_results_latest)} ${it.max}", Modifier.padding(top = 6.dp), style = MaterialTheme.typography.bodyMedium, color = c.fg) }
        q.ranking?.let { items ->
            items.forEachIndexed { i, it ->
                Text("${i + 1}. ${it.label} · ${tr(R.string.surveys_results_meanPosition, "n" to "%.1f".format(LocalConfiguration.current.locales[0], it.meanPosition))}", Modifier.padding(top = 4.dp), style = MaterialTheme.typography.bodyMedium, color = c.fg)
            }
        }
        q.texts?.takeIf { it.isNotEmpty() }?.let { texts ->
            Text(stringResource(R.string.surveys_results_latestTexts), Modifier.padding(top = 8.dp), style = MaterialTheme.typography.labelLarge, color = c.fgMuted)
            for (t in texts.take(20)) Text("“$t”", Modifier.padding(top = 4.dp), style = MaterialTheme.typography.bodyMedium, color = c.fg)
        }
    }
}

@Composable
private fun ShareBar(label: String, count: Int, percent: Double) {
    val c = KTheme.colors
    Column(Modifier.fillMaxWidth().padding(top = 6.dp)) {
        Row {
            Text(label, Modifier.weight(1f), style = MaterialTheme.typography.bodySmall, color = c.fg)
            Text("$count · ${percent.toInt()} %", style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        }
        LinearProgressIndicator(progress = { (percent / 100.0).toFloat().coerceIn(0f, 1f) }, modifier = Modifier.fillMaxWidth().padding(top = 2.dp), color = c.primary, trackColor = c.surfaceSunken)
    }
}
