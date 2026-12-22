package online.kourassa.app.ui.student

import androidx.compose.ui.draw.clip
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.height
import online.kourassa.app.ui.kit.KRow
import online.kourassa.app.ui.kit.GroupCard
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.DatePicker
import androidx.compose.material3.DatePickerDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.RadioButtonDefaults
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TimePicker
import androidx.compose.material3.rememberDatePickerState
import androidx.compose.material3.rememberTimePickerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.Choice
import online.kourassa.app.api.FormOption
import online.kourassa.app.api.FormQuestion
import online.kourassa.app.api.StudentSurvey
import online.kourassa.app.api.SurveyResponse
import online.kourassa.app.i18n.Strings
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.survey.SurveyLogic
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.kit.autoMirror
import online.kourassa.app.ui.markdown.Markdown
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Radii
import online.kourassa.app.ui.theme.Tone

private val SURVEY_ERRORS = mapOf(
    "invalid_answers" to R.string.surveys_form_invalidAnswers,
    "drafts_off" to R.string.surveys_form_draftsOff,
    "already_answered" to R.string.surveys_form_alreadyAnswered,
    "survey_full" to R.string.surveys_form_full,
    "edit_off" to R.string.surveys_form_editOff,
    "not_found" to R.string.surveys_form_gone,
    "class_read_only" to R.string.surveys_form_readOnly,
)

private val ANSWER_ERRORS = mapOf(
    "unknown_question" to R.string.surveys_answer_unknown_question,
    "not_answerable" to R.string.surveys_answer_not_answerable,
    "required" to R.string.surveys_answer_required,
    "not_a_string" to R.string.surveys_answer_not_a_string,
    "not_a_number" to R.string.surveys_answer_not_a_number,
    "not_a_boolean" to R.string.surveys_answer_not_a_boolean,
    "too_short" to R.string.surveys_answer_too_short,
    "too_long" to R.string.surveys_answer_too_long,
    "not_single_line" to R.string.surveys_answer_not_single_line,
    "invalid_characters" to R.string.surveys_answer_invalid_characters,
    "pattern_mismatch" to R.string.surveys_answer_pattern_mismatch,
    "not_an_integer" to R.string.surveys_answer_not_an_integer,
    "too_many_decimals" to R.string.surveys_answer_too_many_decimals,
    "too_small" to R.string.surveys_answer_too_small,
    "too_large" to R.string.surveys_answer_too_large,
    "step_mismatch" to R.string.surveys_answer_step_mismatch,
    "out_of_range" to R.string.surveys_answer_out_of_range,
    "invalid_email" to R.string.surveys_answer_invalid_email,
    "invalid_url" to R.string.surveys_answer_invalid_url,
    "invalid_phone" to R.string.surveys_answer_invalid_phone,
    "invalid_date" to R.string.surveys_answer_invalid_date,
    "invalid_time" to R.string.surveys_answer_invalid_time,
    "invalid_datetime" to R.string.surveys_answer_invalid_datetime,
    "too_early" to R.string.surveys_answer_too_early,
    "too_late" to R.string.surveys_answer_too_late,
    "in_the_past" to R.string.surveys_answer_in_the_past,
    "in_the_future" to R.string.surveys_answer_in_the_future,
    "invalid_choice" to R.string.surveys_answer_invalid_choice,
    "other_required" to R.string.surveys_answer_other_required,
    "too_few_choices" to R.string.surveys_answer_too_few_choices,
    "too_many_choices" to R.string.surveys_answer_too_many_choices,
    "exclusive_conflict" to R.string.surveys_answer_exclusive_conflict,
    "incomplete" to R.string.surveys_answer_incomplete,
    "invalid_ranking" to R.string.surveys_answer_invalid_ranking,
)

private sealed interface Mode {
    data object Info : Mode
    data object New : Mode
    data class Edit(val response: SurveyResponse) : Mode
    data class Thanks(val message: String) : Mode
}

/** The class's polls (web StudentSurveys): the open ones, and one to answer, again or to edit. */
@Composable
fun SurveysTab(graph: AppGraph, classId: String, zone: String?, live: Int, readOnly: Boolean) {
    var open by rememberSaveable(classId) { mutableStateOf<String?>(null) }
    val list = rememberLoaded(classId, refresh = live) { graph.surveysApi.list(classId) }
    open?.let { id ->
        BackHandler { open = null; list.reload() }
        SurveyScreen(graph, classId, id, zone, readOnly, onBack = { open = null; list.reload() })
        return
    }
    val c = KTheme.colors
    LoadedContent(list) { surveys ->
        if (surveys.isEmpty()) {
            EmptyState(stringResource(R.string.surveys_form_empty), icon = R.drawable.ic_list)
            return@LoadedContent
        }
        LazyColumn(Modifier.widthIn(max = 720.dp).fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            item(key = "list") {
                GroupCard(surveys) { s ->
                    val anon = if (s.anonymous) " · " + stringResource(R.string.surveys_form_anonymousShort) else ""
                    KRow(s.title, subtitle = closing(s, zone) + anon, icon = R.drawable.ic_list, tone = Tone.Accent, onClick = { open = s.id }) {
                        when {
                            s.submitted > 0 -> StatusChip(stringResource(R.string.surveys_form_answered), Tone.Success)
                            s.hasDraft -> StatusChip(stringResource(R.string.surveys_form_draft), Tone.Warning)
                            else -> StatusChip(stringResource(R.string.surveys_form_toAnswer), Tone.Brand)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun closing(s: StudentSurvey, zone: String?): String =
    Dates.parse(s.closesAt)?.let { tr(R.string.surveys_closesAt, "date" to Dates.dateTime(it, s.timezone ?: zone)) } ?: stringResource(R.string.surveys_noClosing)

@Composable
private fun SurveyScreen(graph: AppGraph, classId: String, id: String, zone: String?, readOnly: Boolean, onBack: () -> Unit) {
    val c = KTheme.colors
    val loaded = rememberLoaded(classId, id) { graph.surveysApi.get(classId, id) }
    var mode by remember(id) { mutableStateOf<Mode?>(null) }
    var survey by remember(id) { mutableStateOf<StudentSurvey?>(null) }
    LaunchedEffect(loaded.value) { loaded.value?.let { fresh -> survey = fresh.copy(form = fresh.form ?: survey?.form) } }
    Column(Modifier.fillMaxSize()) {
        online.kourassa.app.ui.kit.ScreenHeader(survey?.title.orEmpty(), subtitle = survey?.let { closing(it, zone) }, onBack = onBack, backLabel = stringResource(R.string.surveys_form_back))
        val s = survey
        if (s == null || s.form == null) {
            if (loaded.failure != null) Banner(ErrorText.text(loaded.failure, SURVEY_ERRORS).orEmpty(), Tone.Danger, Modifier.padding(16.dp))
            else LoadedContent(loaded) { }
            return@Column
        }
        val active = mode ?: if (s.canSubmit && s.submitted == 0 && !readOnly) Mode.New else Mode.Info
        val onSaved: (StudentSurvey) -> Unit = { fresh -> survey = fresh.copy(form = fresh.form ?: s.form) }
        when (active) {
            is Mode.Thanks -> Column(Modifier.widthIn(max = 720.dp).padding(16.dp)) {
                KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 16.dp, vertical = 30.dp)) {
                    Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        online.kourassa.app.ui.kit.IconTile(R.drawable.ic_check, Tone.Success, size = 76)
                        Text(stringResource(R.string.surveys_form_thanks), style = MaterialTheme.typography.headlineSmall, color = c.fg, modifier = Modifier.semantics { heading() })
                        Text(active.message.ifBlank { s.thanksMessage.ifBlank { stringResource(R.string.surveys_form_thanksDefault) } }, style = MaterialTheme.typography.bodyMedium, color = c.fgMuted, textAlign = androidx.compose.ui.text.style.TextAlign.Center)
                    }
                }
            }
            Mode.New -> key("new") {
                SurveyRunner(
                    graph, classId, s,
                    initial = s.draft?.let { SurveyLogic.fromServer(s.form, it.answers) } ?: SurveyLogic.defaults(s.form),
                    readOnly = readOnly,
                    submitLabel = stringResource(R.string.surveys_form_submit),
                    canDraft = s.allowDraft,
                    send = { a -> graph.surveysApi.submit(classId, s.id, a) },
                    onSaved = onSaved,
                    onDone = { fresh -> mode = Mode.Thanks(fresh.thanksMessage) },
                    onCancel = if (s.submitted > 0) ({ mode = Mode.Info }) else null,
                )
            }
            is Mode.Edit -> key(active.response.id) {
                SurveyRunner(
                    graph, classId, s,
                    initial = SurveyLogic.fromServer(s.form, active.response.answers),
                    readOnly = readOnly,
                    submitLabel = stringResource(R.string.surveys_form_saveChanges),
                    canDraft = false,
                    send = { a -> graph.surveysApi.edit(classId, s.id, active.response.id, a) },
                    onSaved = onSaved,
                    onDone = { fresh -> mode = Mode.Thanks(fresh.thanksMessage) },
                    onCancel = { mode = Mode.Info },
                )
            }
            Mode.Info -> Column(
                Modifier.widthIn(max = 720.dp).fillMaxWidth().verticalScroll(rememberScrollState()).padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                if (s.description.isNotBlank()) Text(s.description, style = MaterialTheme.typography.bodyLarge, color = c.fgMuted)
                if (s.anonymous) Banner(stringResource(R.string.surveys_preview_anonymous), Tone.Brand)
                Text(if (s.submitted > 0) trp(R.plurals.surveys_form_youAnswered, s.submitted) else stringResource(R.string.surveys_form_toAnswer), color = c.fg)
                if (s.canSubmit && !readOnly) {
                    PrimaryButton(stringResource(if (s.hasDraft) R.string.surveys_form_continueDraft else R.string.surveys_form_answerAgain), onClick = { mode = Mode.New }, modifier = Modifier.fillMaxWidth())
                }
                for (r in s.responses) {
                    Row(
                        Modifier.fillMaxWidth().border(1.dp, c.border, Radii.Control).padding(horizontal = 12.dp, vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(Dates.parse(r.submittedAt)?.let { tr(R.string.surveys_form_sentOn, "date" to Dates.dateTime(it, s.timezone ?: zone)) }.orEmpty(), style = MaterialTheme.typography.bodyMedium, color = c.fg, modifier = Modifier.weight(1f))
                        if (r.editable && !readOnly) SecondaryButton(stringResource(R.string.surveys_form_edit), onClick = { mode = Mode.Edit(r) })
                    }
                }
            }
        }
    }
}

/** The form, page by page (web SurveyRunner): rules applied as the student answers; the server checks the answers. */
@Composable
private fun SurveyRunner(
    graph: AppGraph,
    classId: String,
    s: StudentSurvey,
    initial: Map<String, JsonElement>,
    readOnly: Boolean,
    submitLabel: String,
    canDraft: Boolean,
    send: suspend (JsonObject) -> ApiResult<StudentSurvey>,
    onSaved: (StudentSurvey) -> Unit,
    onDone: (StudentSurvey) -> Unit,
    onCancel: (() -> Unit)?,
) {
    val c = KTheme.colors
    val form = s.form ?: return
    val scope = rememberCoroutineScope()
    val answers = remember { mutableStateMapOf<String, JsonElement>().apply { putAll(initial) } }
    var at by rememberSaveable { mutableStateOf(0) }
    var issues by remember { mutableStateOf<Map<String, String>>(emptyMap()) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var busy by remember { mutableStateOf(false) }
    var draftSaved by remember { mutableStateOf(false) }
    val pages = SurveyLogic.visiblePages(form, answers)
    val scroll = rememberScrollState()
    LaunchedEffect(at) { scroll.scrollTo(0) }
    if (pages.isEmpty()) {
        EmptyState(stringResource(R.string.surveys_preview_empty), icon = R.drawable.ic_list)
        return
    }
    val idx = at.coerceIn(0, pages.size - 1)
    val (pageIndex, questions) = pages[idx]
    val page = form.pages[pageIndex]
    val last = idx == pages.size - 1
    val byKey = SurveyLogic.all(form).associateBy { it.key }
    val failureText = ErrorText.text(failure, SURVEY_ERRORS)

    fun checkPage(): Boolean {
        val miss = SurveyLogic.missing(questions, answers)
        issues = miss.associateWith { "required" }
        return miss.isEmpty()
    }

    fun takeRefusal(r: ApiResult<*>) {
        val fields = (r as? ApiResult.HttpError)?.fields.orEmpty()
        if (fields.isNotEmpty()) {
            issues = fields.associate { it.key to it.code }
            val first = pages.indexOfFirst { (_, qs) -> qs.any { q -> q.key in issues } }
            if (first >= 0) at = first
        }
        failure = r
    }

    Column(Modifier.widthIn(max = 720.dp).fillMaxWidth().verticalScroll(scroll).padding(16.dp), verticalArrangement = Arrangement.spacedBy(16.dp)) {
        if (idx == 0) {
            if (s.description.isNotBlank()) Text(s.description, style = MaterialTheme.typography.bodyLarge, color = c.fgMuted)
            if (s.anonymous) Banner(stringResource(R.string.surveys_preview_anonymous), Tone.Brand)
        }
        if (readOnly) Banner(stringResource(R.string.surveys_form_readOnly), Tone.Neutral)
        if (pages.size > 1) {
            Text(tr(R.string.surveys_preview_step, "page" to idx + 1, "total" to pages.size), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
            Box(Modifier.fillMaxWidth().height(8.dp).clip(androidx.compose.foundation.shape.RoundedCornerShape(4.dp)).background(c.surfaceHover)) {
                Box(Modifier.fillMaxWidth((idx + 1f) / pages.size).fillMaxHeight().clip(androidx.compose.foundation.shape.RoundedCornerShape(4.dp)).background(c.primary))
            }
        }
        if (page.title.isNotBlank()) Text(page.title, style = MaterialTheme.typography.titleMedium, color = c.fg, modifier = Modifier.semantics { heading() })
        if (page.description.isNotBlank()) Markdown(page.description)
        failureText?.let { Banner(it, Tone.Danger) }
        if (issues.isNotEmpty() && failure == null) Banner(trp(R.plurals.surveys_form_refused, issues.size), Tone.Danger)
        for (q in questions) {
            key(q.key) {
                val code = issues[q.key]
                val error = code?.let { cd ->
                    ANSWER_ERRORS[cd]?.let { Strings.fill(stringResource(it), *SurveyLogic.params(q, cd)) } ?: stringResource(R.string.surveys_answer_invalid)
                }
                SurveyQuestion(q, answers[q.key], error, enabled = !readOnly && !busy) { v ->
                    if (v == null) answers.remove(q.key) else answers[q.key] = v
                    if (q.key in issues) issues = issues - q.key
                    failure = null
                    draftSaved = false
                }
            }
        }
        if (draftSaved) Text(stringResource(R.string.surveys_form_draftSaved), style = MaterialTheme.typography.labelMedium, color = c.successFg)
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            if (idx > 0) SecondaryButton(stringResource(R.string.surveys_preview_prev), onClick = { at = idx - 1 }, modifier = Modifier.weight(1f))
            if (!last) {
                PrimaryButton(stringResource(R.string.surveys_preview_next), onClick = { if (checkPage()) at = idx + 1 }, modifier = Modifier.weight(1f))
            } else if (!readOnly) {
                PrimaryButton(submitLabel, loading = busy, enabled = !busy, modifier = Modifier.weight(1f), onClick = {
                    if (!checkPage()) return@PrimaryButton
                    val all = SurveyLogic.missing(SurveyLogic.visible(form, answers), answers)
                    if (all.isNotEmpty()) {
                        issues = all.associateWith { "required" }
                        at = pages.indexOfFirst { (_, qs) -> qs.any { it.key in all } }.coerceAtLeast(0)
                        return@PrimaryButton
                    }
                    busy = true
                    failure = null
                    scope.launch {
                        val r = send(SurveyLogic.payload(form, answers))
                        busy = false
                        if (r is ApiResult.Ok) { onSaved(r.value); onDone(r.value) } else takeRefusal(r)
                    }
                })
            }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (canDraft && !readOnly) {
                GhostButton(stringResource(R.string.surveys_form_saveDraft), enabled = !busy, onClick = {
                    busy = true
                    failure = null
                    scope.launch {
                        val r = graph.surveysApi.saveDraft(classId, s.id, SurveyLogic.payload(form, answers))
                        busy = false
                        if (r is ApiResult.Ok) { onSaved(r.value); draftSaved = true } else takeRefusal(r)
                    }
                })
            }
            onCancel?.let { GhostButton(stringResource(R.string.common_cancel), onClick = it) }
        }
    }
}

/** One question: its label (with * when required), help, control and refusal. */
@Composable
private fun SurveyQuestion(q: FormQuestion, value: JsonElement?, error: String?, enabled: Boolean, onChange: (JsonElement?) -> Unit) {
    val c = KTheme.colors
    if (q.type == "statement") {
        Markdown(q.label)
        return
    }
    KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(14.dp)) {
      Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Text(
            (q.label.ifBlank { q.key }) + if (q.required) " *" else "",
            style = MaterialTheme.typography.titleSmall,
            color = c.fg,
        )
        if (q.help.isNotBlank()) Text(q.help, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        SurveyControl(q, value, enabled, onChange)
        error?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = c.dangerFg) }
      }
    }
}

private fun JsonObject.str(name: String): String? = (this[name] as? JsonPrimitive)?.contentOrNull
private fun JsonObject.flag(name: String): Boolean = str(name) == "true"
private fun textOf(v: JsonElement?): String = (v as? JsonPrimitive)?.contentOrNull.orEmpty()

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SurveyControl(q: FormQuestion, value: JsonElement?, enabled: Boolean, onChange: (JsonElement?) -> Unit) {
    val c = KTheme.colors
    val st = q.settings
    val options = remember(q.key) { if (st.flag("shuffle")) q.options.shuffled() else q.options }
    when (q.type) {
        "short_text", "email", "url", "phone", "number", "long_text" -> {
            var text by remember { mutableStateOf(textOf(value)) }
            val kb = when (q.type) {
                "email" -> KeyboardType.Email
                "url" -> KeyboardType.Uri
                "phone" -> KeyboardType.Phone
                "number" -> KeyboardType.Decimal
                else -> KeyboardType.Text
            }
            KTextField(
                value = text,
                onValueChange = { if (it.length <= 10_000) { text = it; onChange(if (it.isEmpty()) null else JsonPrimitive(it)) } },
                label = q.placeholder.ifBlank { stringResource(R.string.take_yourAnswer) },
                modifier = Modifier.fillMaxWidth(),
                enabled = enabled,
                keyboardOptions = KeyboardOptions(keyboardType = kb),
                singleLine = q.type != "long_text",
                minLines = if (q.type == "long_text") 4 else 1,
            )
        }
        "date", "time", "datetime" -> DateTimeField(q.type, textOf(value), enabled) { onChange(if (it.isEmpty()) null else JsonPrimitive(it)) }
        "single_choice" -> {
            val other = (value as? JsonObject)?.get("other")?.let { textOf(it) }
            val picked = if (value is JsonPrimitive) textOf(value) else ""
            if (st.str("display") == "dropdown" && !st.flag("allow_other")) {
                Picker(q.label, options.map { Choice(it.value, it.label.ifBlank { it.value }) }, picked, stringResource(R.string.surveys_preview_choose), enabled) {
                    onChange(if (it.isEmpty()) null else JsonPrimitive(it))
                }
            } else {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    options.forEach { o -> Radio(o.label.ifBlank { o.value }, picked == o.value, enabled) { onChange(JsonPrimitive(o.value)) } }
                    if (st.flag("allow_other")) {
                        Radio(stringResource(R.string.surveys_preview_other), other != null, enabled) { onChange(JsonObject(mapOf("other" to JsonPrimitive(other.orEmpty())))) }
                        if (other != null) OtherField(other, enabled) { onChange(JsonObject(mapOf("other" to JsonPrimitive(it)))) }
                    }
                }
            }
        }
        "multiple_choice" -> {
            val obj = value as? JsonObject
            val picked = ((obj?.get("values") ?: value) as? JsonArray)?.map { textOf(it) }.orEmpty()
            val other = obj?.get("other")?.let { textOf(it) }
            fun put(vals: List<String>, oth: String?) {
                val ordered = options.map { it.value }.filter { it in vals }
                val arr = JsonArray(ordered.map { JsonPrimitive(it) })
                onChange(
                    when {
                        oth != null -> JsonObject(mapOf("values" to arr, "other" to JsonPrimitive(oth)))
                        ordered.isEmpty() -> null
                        else -> arr
                    },
                )
            }
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                options.forEach { o ->
                    val on = o.value in picked
                    ChoiceRow(o.label.ifBlank { o.value }, on, enabled, Modifier.toggleable(on, enabled = enabled, role = Role.Checkbox) { now ->
                        val next = when {
                            !now -> picked - o.value
                            o.exclusive -> listOf(o.value)
                            else -> picked.filter { p -> options.firstOrNull { it.value == p }?.exclusive != true } + o.value
                        }
                        put(next, if (now && o.exclusive) null else other)
                    }) { Checkbox(on, onCheckedChange = null, enabled = enabled, colors = CheckboxDefaults.colors(checkedColor = c.primary, uncheckedColor = c.borderStrong)) }
                }
                if (st.flag("allow_other")) {
                    val on = other != null
                    ChoiceRow(stringResource(R.string.surveys_preview_other), on, enabled, Modifier.toggleable(on, enabled = enabled, role = Role.Checkbox) { now ->
                        put(picked.filter { p -> options.firstOrNull { it.value == p }?.exclusive != true }, if (now) "" else null)
                    }) { Checkbox(on, onCheckedChange = null, enabled = enabled, colors = CheckboxDefaults.colors(checkedColor = c.primary, uncheckedColor = c.borderStrong)) }
                    if (other != null) OtherField(other, enabled) { put(picked, it) }
                }
            }
        }
        "yes_no" -> {
            val b = SurveyLogic.bool(value)
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Radio(stringResource(R.string.surveys_preview_yes), b == true, enabled) { onChange(JsonPrimitive(true)) }
                Radio(stringResource(R.string.surveys_preview_no), b == false, enabled) { onChange(JsonPrimitive(false)) }
            }
        }
        "rating" -> {
            val min = st.str("min")?.toDoubleOrNull()?.toInt() ?: 1
            val max = st.str("max")?.toDoubleOrNull()?.toInt() ?: 5
            val v = textOf(value).toDoubleOrNull()?.toInt()
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                for (n in min..max) {
                    val on = v == n
                    Box(
                        Modifier.size(48.dp).background(if (on) c.accentSubtle else c.surface, Radii.Control).border(1.dp, if (on) c.accent else c.border, Radii.Control)
                            .selectable(on, enabled = enabled, role = Role.RadioButton) { onChange(JsonPrimitive(n)) },
                        contentAlignment = Alignment.Center,
                    ) { Text("$n", style = MaterialTheme.typography.titleSmall, color = if (on) c.accentFg else c.fg) }
                }
            }
            Ends(st.str("min_label"), st.str("max_label"))
        }
        "slider" -> {
            val min = st.str("min")?.toFloatOrNull() ?: 0f
            val max = st.str("max")?.toFloatOrNull() ?: 100f
            val step = (st.str("step")?.toFloatOrNull() ?: 1f).coerceAtLeast(0.0001f)
            val given = textOf(value).toFloatOrNull()
            val steps = (((max - min) / step).toInt() - 1).coerceIn(0, 200)
            Text(given?.let { fmt(it) } ?: "—", style = MaterialTheme.typography.titleMedium, color = c.fg)
            Slider(
                value = given ?: min,
                onValueChange = { f ->
                    val snapped = min + Math.round((f - min) / step) * step
                    onChange(JsonPrimitive(java.math.BigDecimal(fmt(snapped.coerceIn(min, max)))))
                },
                valueRange = min..maxOf(max, min + step),
                steps = if (steps <= 200) steps else 0,
                enabled = enabled,
                colors = SliderDefaults.colors(thumbColor = c.primary, activeTrackColor = c.primary),
            )
            Ends(st.str("min_label") ?: fmt(min), st.str("max_label") ?: fmt(max))
        }
        "likert" -> {
            val m = (value as? JsonObject).orEmpty().mapValues { textOf(it.value) }
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                q.rows.forEach { r ->
                    Column(Modifier.fillMaxWidth().border(1.dp, c.border, Radii.Control).padding(10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(r.label.ifBlank { r.value }, style = MaterialTheme.typography.bodyMedium, color = c.fg)
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            q.options.forEach { o ->
                                val on = m[r.value] == o.value
                                Row(
                                    Modifier.heightIn(min = 44.dp).background(if (on) c.primarySubtle else c.surface, Radii.Pill).border(1.dp, if (on) c.primary else c.border, Radii.Pill)
                                        .selectable(on, enabled = enabled, role = Role.RadioButton) { onChange(JsonObject((m + (r.value to o.value)).mapValues { JsonPrimitive(it.value) })) }
                                        .padding(horizontal = 12.dp, vertical = 8.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) { Text(o.label.ifBlank { o.value }, style = MaterialTheme.typography.bodySmall, color = if (on) c.primaryFg else c.fg) }
                            }
                        }
                    }
                }
            }
        }
        "ranking" -> {
            val given = (value as? JsonArray)?.map { textOf(it) }
            val byValue = options.associateBy { it.value }
            val base = given?.takeIf { g -> g.size == options.size && g.all { it in byValue } } ?: options.map { it.value }
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                base.forEachIndexed { i, v ->
                    Row(Modifier.fillMaxWidth().background(c.surface, Radii.Control).border(1.dp, c.borderStrong, Radii.Control).padding(start = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                        Text("${i + 1}.", style = MaterialTheme.typography.labelLarge, color = c.fgMuted, modifier = Modifier.widthIn(min = 28.dp))
                        Text(byValue[v]?.label?.ifBlank { v } ?: v, style = MaterialTheme.typography.bodyLarge, color = c.fg, modifier = Modifier.weight(1f).padding(vertical = 10.dp))
                        fun move(d: Int) = onChange(JsonArray(base.toMutableList().apply { add(i + d, removeAt(i)) }.map { JsonPrimitive(it) }))
                        IconButton(onClick = { move(-1) }, enabled = enabled && i > 0) { Icon(painterResource(R.drawable.ic_arrow_up), stringResource(R.string.surveys_builder_moveUp), tint = c.fgMuted) }
                        IconButton(onClick = { move(1) }, enabled = enabled && i < base.size - 1) { Icon(painterResource(R.drawable.ic_arrow_down), stringResource(R.string.surveys_builder_moveDown), tint = c.fgMuted) }
                    }
                }
                if (given == null) GhostButton(stringResource(R.string.surveys_form_keepOrder), enabled = enabled, onClick = { onChange(JsonArray(base.map { JsonPrimitive(it) })) })
            }
        }
    }
}

private fun fmt(f: Float): String = if (f % 1f == 0f) f.toLong().toString() else java.math.BigDecimal(f.toDouble()).setScale(4, java.math.RoundingMode.HALF_UP).stripTrailingZeros().toPlainString()

@Composable
private fun Ends(min: String?, max: String?) {
    if (min.isNullOrBlank() && max.isNullOrBlank()) return
    val c = KTheme.colors
    Row(Modifier.fillMaxWidth()) {
        Text(min.orEmpty(), style = MaterialTheme.typography.labelSmall, color = c.fgMuted, modifier = Modifier.weight(1f))
        Text(max.orEmpty(), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
    }
}

@Composable
private fun Radio(text: String, on: Boolean, enabled: Boolean, onPick: () -> Unit) {
    val c = KTheme.colors
    ChoiceRow(text, on, enabled, Modifier.selectable(on, enabled = enabled, role = Role.RadioButton, onClick = onPick)) {
        RadioButton(on, onClick = null, enabled = enabled, colors = RadioButtonDefaults.colors(selectedColor = c.primary, unselectedColor = c.borderStrong))
    }
}

@Composable
private fun OtherField(value: String, enabled: Boolean, onChange: (String) -> Unit) {
    var text by remember { mutableStateOf(value) }
    KTextField(
        value = text,
        onValueChange = { if (it.length <= 500) { text = it; onChange(it) } },
        label = stringResource(R.string.surveys_preview_other),
        modifier = Modifier.fillMaxWidth(),
        enabled = enabled,
    )
}

/** Date (YYYY-MM-DD), time (HH:MM) or both (YYYY-MM-DDTHH:MM), picked with the system pickers. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun DateTimeField(type: String, value: String, enabled: Boolean, onChange: (String) -> Unit) {
    val c = KTheme.colors
    var pickDate by remember { mutableStateOf(false) }
    var pickTime by remember { mutableStateOf(false) }
    val datePart = if (type == "time") "" else value.take(10)
    val timePart = when (type) { "time" -> value.take(5); "datetime" -> value.drop(11).take(5); else -> "" }
    fun emit(d: String, t: String) {
        onChange(
            when (type) {
                "date" -> d
                "time" -> t
                else -> if (d.isEmpty() && t.isEmpty()) "" else "${d}T${t.ifEmpty { "00:00" }}"
            },
        )
    }
    val none = stringResource(R.string.surveys_preview_choose)
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        if (type != "time") {
            val shown = Dates.parse(if (datePart.isNotEmpty()) "${datePart}T12:00:00Z" else null)?.let { Dates.day(it, "UTC") } ?: none
            FieldButton(shown, enabled, Modifier.weight(1f)) { pickDate = true }
        }
        if (type != "date") FieldButton(timePart.ifEmpty { none }, enabled, Modifier.weight(1f)) { pickTime = true }
    }
    if (pickDate) {
        val state = rememberDatePickerState(initialSelectedDateMillis = datePart.takeIf { it.isNotEmpty() }?.let { runCatching { utc("yyyy-MM-dd").parse(it)?.time }.getOrNull() })
        DatePickerDialog(
            onDismissRequest = { pickDate = false },
            confirmButton = {
                GhostButton(stringResource(android.R.string.ok), onClick = {
                    pickDate = false
                    state.selectedDateMillis?.let { emit(utc("yyyy-MM-dd").format(Date(it)), timePart) }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { pickDate = false }) },
        ) { DatePicker(state) }
    }
    if (pickTime) {
        val h = timePart.take(2).toIntOrNull() ?: 9
        val m = timePart.drop(3).take(2).toIntOrNull() ?: 0
        val state = rememberTimePickerState(initialHour = h, initialMinute = m, is24Hour = true)
        AlertDialog(
            onDismissRequest = { pickTime = false },
            confirmButton = {
                GhostButton(stringResource(android.R.string.ok), onClick = {
                    pickTime = false
                    emit(datePart, "%02d:%02d".format(Locale.US, state.hour, state.minute))
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { pickTime = false }) },
            text = { TimePicker(state) },
            containerColor = c.surface,
        )
    }
}

private fun utc(pattern: String) = SimpleDateFormat(pattern, Locale.US).apply { timeZone = TimeZone.getTimeZone("UTC") }

@Composable
private fun FieldButton(text: String, enabled: Boolean, modifier: Modifier, onClick: () -> Unit) {
    val c = KTheme.colors
    Box(
        modifier.heightIn(min = 48.dp).background(c.surface, Radii.Control).border(1.dp, c.borderStrong, Radii.Control)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick).padding(horizontal = 12.dp, vertical = 12.dp)
            .semantics { contentDescription = text },
        contentAlignment = Alignment.CenterStart,
    ) { Text(text, style = MaterialTheme.typography.bodyLarge, color = c.fg) }
}
