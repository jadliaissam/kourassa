package online.kourassa.app.ui.prof

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.AuthoringApi
import online.kourassa.app.api.BankQuestion
import online.kourassa.app.api.Choice
import online.kourassa.app.api.Course
import online.kourassa.app.api.QuestionRow
import online.kourassa.app.api.map
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.FilterPill
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.markdown.Markdown
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Radii
import online.kourassa.app.ui.theme.Tone

// A question of a course's bank (web pages/QuestionPage.tsx, QuestionKindPicker,
// ClozeFields, MatchingOrderingFields): a new question of any kind, or one of
// the bank's. The kind is chosen on a new question only; an essay or a code
// question takes a rubric once saved (RubricAttach).

private val EDITOR_COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

/**
 * The question form. [questionId] null: a new question ([onSaved] after the create,
 * as the web goes back to the bank). An edit stays on the form, as the web.
 */
@Composable
fun QuestionEditorScreen(graph: AppGraph, courseId: String, questionId: String?, onBack: () -> Unit, onSaved: () -> Unit) {
    val api = remember(graph) { AuthoringApi(graph.http) }
    val course = rememberLoaded(courseId) { graph.contentApi.course(courseId) }
    if (questionId == null) {
        QuestionForm(graph, api, courseId, null, course.value, onBack, onSaved)
        return
    }
    val q = rememberLoaded(courseId, questionId) { api.question(courseId, questionId) }
    val loaded = q.value
    if (loaded == null) {
        Column(Modifier.fillMaxSize().testTag("question-editor")) {
            BackHeader(stringResource(R.string.questions_edit), null, onBack)
            val gone = (q.failure as? ApiResult.HttpError)?.status == 404
            if (gone) EmptyState(stringResource(R.string.questions_missing), icon = R.drawable.ic_inbox)
            else LoadedContent(q) { }
        }
        return
    }
    key(loaded.id) { QuestionForm(graph, api, courseId, loaded, course.value, onBack, onSaved) }
}

@Composable
private fun questionErrorText(problem: String, d: QDraft): String {
    if (problem == "cloze") return clozeProblemText(QuestionRules.parseCloze(d.prompt).problem).orEmpty()
    return stringResource(
        when (problem) {
            "prompt" -> R.string.questions_error_prompt
            "choices" -> R.string.questions_error_choices
            "duplicate" -> R.string.questions_error_duplicate
            "answer" -> R.string.questions_error_answer
            "number" -> R.string.questions_error_number
            "tolerance" -> R.string.questions_error_tolerance
            "accepted" -> R.string.questions_error_accepted
            "blanks" -> R.string.questions_error_blanks
            "distractors" -> R.string.questions_error_distractors
            "pairs" -> R.string.questions_error_pairs
            "duplicatePairs" -> R.string.questions_error_duplicatePairs
            "matchExtras" -> R.string.questions_error_matchExtras
            "items" -> R.string.questions_error_items
            "duplicateItems" -> R.string.questions_error_duplicateItems
            "hiddenChars" -> R.string.questions_error_hiddenChars
            "maxWords" -> R.string.questions_error_maxWords
            "guidance" -> R.string.questions_error_guidance
            "points" -> R.string.questions_error_points
            else -> R.string.questions_error_tags
        },
    )
}

private fun clozeReason(code: String) = when (code) {
    "empty" -> R.string.questions_cloze_problem_empty
    "braces" -> R.string.questions_cloze_problem_braces
    "hidden" -> R.string.questions_cloze_problem_hidden
    "noRight" -> R.string.questions_cloze_problem_noRight
    "twoRight" -> R.string.questions_cloze_problem_twoRight
    "noWrong" -> R.string.questions_cloze_problem_noWrong
    "manyWrong" -> R.string.questions_cloze_problem_manyWrong
    "option" -> R.string.questions_cloze_problem_option
    "optionTwice" -> R.string.questions_cloze_problem_optionTwice
    "answerLength" -> R.string.questions_cloze_problem_answerLength
    else -> R.string.questions_cloze_problem_manyAnswers
}

/** What the server would refuse in a cloze prompt, said for the professor (web cloze-problem.ts). */
@Composable
internal fun clozeProblemText(p: ClozeProblem?): String? = if (p == null) null else when (p.code) {
    "none" -> tr(R.string.questions_cloze_none, "example" to "{{Rabat}}")
    "unclosed" -> tr(R.string.questions_cloze_unclosed, "open" to "{{", "close" to "}}", "near" to p.near)
    "tooMany" -> stringResource(R.string.questions_cloze_problem_tooMany)
    else -> tr(R.string.questions_cloze_badBlank, "n" to p.n, "reason" to stringResource(clozeReason(p.code)))
}

private fun kindHint(kind: String) = when (kind) {
    "multiple" -> R.string.qeditor_kindHint_multiple
    "true_false" -> R.string.qeditor_kindHint_true_false
    "numeric" -> R.string.qeditor_kindHint_numeric
    "short_text" -> R.string.qeditor_kindHint_short_text
    "word_bag" -> R.string.qeditor_kindHint_word_bag
    "matching" -> R.string.qeditor_kindHint_matching
    "ordering" -> R.string.qeditor_kindHint_ordering
    "cloze" -> R.string.qeditor_kindHint_cloze
    "essay" -> R.string.qeditor_kindHint_essay
    "code" -> R.string.qeditor_kindHint_code
    else -> R.string.qeditor_kindHint_single
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun QuestionForm(graph: AppGraph, api: AuthoringApi, courseId: String, question: BankQuestion?, course: Course?, onBack: () -> Unit, onSaved: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val creating = question == null
    val impersonating = graph.session.account?.impersonating == true
    // A read or copy collaborator sees the question and cannot change it; the rubric is the owner's.
    val readOnly = course?.canEdit != true || impersonating
    val owner = course?.access == "owner" && !impersonating
    var current by remember { mutableStateOf(question) }
    var saved by remember { mutableStateOf(question?.let(QuestionRules::draftOf) ?: QDraft()) }
    var draft by remember { mutableStateOf(saved) }
    var tried by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var preview by remember { mutableStateOf(false) }
    var counter by remember { mutableIntStateOf(10) }
    fun newKey(prefix: String): String { counter++; return "$prefix$counter" }
    val createdText = stringResource(R.string.questions_created)
    val savedText = stringResource(R.string.questions_saved)
    val d = draft
    val dirty = creating || QuestionRules.inputOf(d, false) != QuestionRules.inputOf(saved, false)
    val problem = QuestionRules.problemOf(d)
    val enabled = !readOnly && !busy
    fun set(next: QDraft) { draft = next }

    fun save(another: Boolean) {
        tried = true
        if (problem != null || busy || (!dirty && !another)) return
        busy = true
        scope.launch {
            val q = current
            val r = if (q == null) api.createQuestion(courseId, QuestionRules.inputOf(draft, true)) else api.updateQuestion(courseId, q.id, QuestionRules.inputOf(draft, false))
            busy = false
            when (r) {
                is ApiResult.Ok -> {
                    failure = null
                    tried = false
                    when {
                        q == null && another -> {
                            // A new question of the same kind, keeping the points, the tags and the switches.
                            val fresh = QDraft()
                            draft = fresh.copy(kind = draft.kind, partial = draft.partial, language = draft.language, points = draft.points, tags = draft.tags)
                            notice = createdText
                        }
                        q == null -> onSaved()
                        else -> {
                            current = r.value
                            saved = QuestionRules.draftOf(r.value)
                            draft = saved
                            notice = savedText
                        }
                    }
                }
                else -> failure = r
            }
        }
    }

    val errorMap = when (d.kind) {
        "matching" -> AuthoringApi.MATCHING_ERRORS
        "cloze" -> AuthoringApi.CLOZE_ERRORS
        else -> AuthoringApi.QUESTION_ERRORS
    }
    val error = if (tried && problem != null) questionErrorText(problem, d) else ErrorText.text(failure, errorMap)

    Column(Modifier.fillMaxSize().testTag("question-editor")) {
        BackHeader(stringResource(if (creating) R.string.questions_new else R.string.questions_edit), if (creating) null else stringResource(kindName(d.kind)), onBack)
        Column(EDITOR_COLUMN.verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
            current?.retiredAt?.let { StatusChip(stringResource(R.string.questions_filter_retired), Tone.Warning) }
            if (creating) {
                KCard(Modifier.fillMaxWidth()) {
                    SectionTitle(stringResource(R.string.qeditor_kindTitle))
                    HintText(stringResource(R.string.questions_field_kindHint))
                    FlowRow(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        for (k in QuestionRules.KINDS) FilterPill(stringResource(kindName(k)), d.kind == k, onClick = { if (enabled) set(QuestionRules.withKind(d, k)) })
                    }
                    HintText(stringResource(kindHint(d.kind)), Modifier.padding(top = 4.dp))
                }
            }
            KCard(Modifier.fillMaxWidth()) {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    SectionTitle(stringResource(if (creating) R.string.qeditor_contentTitleNumbered else R.string.qeditor_contentTitle))
                    KTextField(
                        d.prompt, { set(d.copy(prompt = it.take(QuestionRules.PROMPT_MAX))) }, stringResource(R.string.questions_field_prompt),
                        hint = when (d.kind) {
                            "word_bag" -> stringResource(R.string.questions_field_wordBagHint)
                            "cloze" -> stringResource(R.string.questions_cloze_promptHint)
                            else -> null
                        },
                        enabled = enabled, singleLine = false, minLines = 5,
                    )
                    when (d.kind) {
                        "true_false" -> TrueFalsePart(d, enabled, ::set)
                        "numeric" -> NumericPart(d, enabled, ::set)
                        "essay", "code" -> ManualPart(d, enabled, ::set)
                        "matching" -> MatchingPart(d, enabled, ::set) { newKey("p") }
                        "ordering" -> OrderingPart(d, enabled, ::set) { newKey("i") }
                        "cloze" -> ClozePart(d, enabled, ::set)
                        "word_bag" -> KTextField(d.distractors, { set(d.copy(distractors = it.take(1500))) }, stringResource(R.string.questions_field_distractors), hint = stringResource(R.string.questions_field_distractorsHint), enabled = enabled)
                        "short_text" -> AcceptedPart(d, enabled, ::set) { newKey("a") }
                        else -> ChoicesPart(d, enabled, ::set) { newKey("n") }
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        KTextField(d.points, { set(d.copy(points = it.take(6))) }, stringResource(R.string.questions_field_points), Modifier.weight(1f), enabled = enabled, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal))
                        KTextField(d.tags, { set(d.copy(tags = it.take(500))) }, stringResource(R.string.questions_field_tags), Modifier.weight(2f), hint = stringResource(R.string.questions_field_tagsHint), enabled = enabled)
                    }
                    val tags = QuestionRules.parseTags(d.tags)
                    if (tags.isNotEmpty()) FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        for (t in tags) StatusChip(t, Tone.Neutral)
                    }
                }
            }
            KCard(Modifier.fillMaxWidth(), onClick = { preview = !preview }, onClickLabel = stringResource(R.string.qeditor_preview_title)) {
                Text(stringResource(R.string.qeditor_preview_title), style = MaterialTheme.typography.titleSmall, color = c.fg)
                if (preview) QuestionPreviewPart(d)
            }
            error?.let { Banner(it, Tone.Danger) }
            if (!readOnly) {
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (creating) {
                        SecondaryButton(stringResource(R.string.common_cancel), onClick = onBack)
                        SecondaryButton(stringResource(R.string.qeditor_createAnother), onClick = { save(true) }, enabled = !busy)
                    } else {
                        SecondaryButton(stringResource(R.string.common_cancel), onClick = { draft = saved; tried = false; failure = null }, enabled = dirty && !busy)
                    }
                    PrimaryButton(stringResource(if (creating) R.string.common_create else R.string.common_save), onClick = { save(false) }, enabled = dirty, loading = busy)
                }
            }
            val q = current
            if (q != null && !readOnly) {
                GhostButton(stringResource(if (q.retiredAt == null) R.string.questions_retire else R.string.questions_restore), enabled = !busy, onClick = {
                    busy = true
                    scope.launch {
                        when (val r = api.setRetired(courseId, q.id, q.retiredAt == null)) {
                            is ApiResult.Ok -> { current = r.value; failure = null }
                            else -> failure = r
                        }
                        busy = false
                    }
                })
            }
            if (q != null && owner && QuestionRules.isManual(q.kind)) {
                RubricAttachSection(
                    graph, item = "question", rubric = q.rubric, graded = q.graded, itemPoints = q.points, readOnly = false,
                    onSet = { id ->
                        val r = api.setQuestionRubric(courseId, q.id, id)
                        if (r is ApiResult.Ok) current = q.copy(rubric = r.value.rubric, graded = r.value.graded)
                        r
                    },
                    onStale = {
                        scope.launch { (api.question(courseId, q.id) as? ApiResult.Ok)?.let { current = it.value } }
                    },
                )
            }
        }
    }
}

@Composable
private fun TrueFalsePart(d: QDraft, enabled: Boolean, set: (QDraft) -> Unit) {
    Column {
        Text(stringResource(R.string.questions_field_value), style = MaterialTheme.typography.labelLarge, color = KTheme.colors.fg)
        RadioLine(stringResource(R.string.questions_true), d.value == true, enabled) { set(d.copy(value = true)) }
        RadioLine(stringResource(R.string.questions_false), d.value == false, enabled) { set(d.copy(value = false)) }
    }
}

@Composable
private fun NumericPart(d: QDraft, enabled: Boolean, set: (QDraft) -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(stringResource(R.string.questions_field_value), style = MaterialTheme.typography.labelLarge, color = KTheme.colors.fg)
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            KTextField(d.number, { set(d.copy(number = it.take(24))) }, stringResource(R.string.questions_field_number), Modifier.weight(1f), enabled = enabled, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal))
            KTextField(d.tolerance, { set(d.copy(tolerance = it.take(24))) }, stringResource(R.string.questions_field_tolerance), Modifier.weight(1f), enabled = enabled, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal))
        }
        HintText(stringResource(R.string.questions_field_numericHint))
    }
}

@Composable
private fun ManualPart(d: QDraft, enabled: Boolean, set: (QDraft) -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Text(stringResource(R.string.questions_field_manual), style = MaterialTheme.typography.labelLarge, color = KTheme.colors.fg)
        HintText(stringResource(if (d.kind == "essay") R.string.questions_field_essayHint else R.string.questions_field_codeHint))
        if (d.kind == "essay") {
            KTextField(d.maxWords, { set(d.copy(maxWords = it.take(5))) }, stringResource(R.string.questions_field_maxWords), hint = stringResource(R.string.questions_field_maxWordsHint), enabled = enabled, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
        } else {
            val plain = stringResource(R.string.questions_language_plaintext)
            AuthorSelect(stringResource(R.string.questions_field_language), QuestionRules.CODE_LANGUAGES.map { (v, name) -> Choice(v, name.ifEmpty { plain }) }, d.language, enabled) { set(d.copy(language = it)) }
        }
        KTextField(d.guidance, { set(d.copy(guidance = it.take(QuestionRules.GUIDANCE_MAX))) }, stringResource(R.string.questions_field_guidance), hint = stringResource(R.string.questions_field_guidanceHint), enabled = enabled, singleLine = false, minLines = 4)
    }
}

@Composable
private fun ChoicesPart(d: QDraft, enabled: Boolean, set: (QDraft) -> Unit, newKey: () -> String) {
    val single = d.kind == "single"
    fun markRight(key: String, on: Boolean) = set(d.copy(choices = d.choices.map { if (single) it.copy(correct = it.key == key) else if (it.key == key) it.copy(correct = on) else it }))
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(stringResource(R.string.questions_field_choices), style = MaterialTheme.typography.labelLarge, color = KTheme.colors.fg)
        HintText(stringResource(if (single) R.string.questions_field_choicesHintSingle else R.string.questions_field_choicesHintMultiple))
        d.choices.forEachIndexed { i, ch ->
            val n = i + 1
            val rightLabel = tr(R.string.questions_choice_correct, "n" to n)
            Column(
                Modifier.fillMaxWidth().background(if (ch.correct) KTheme.colors.successSubtle else KTheme.colors.surface, Radii.Control).padding(6.dp),
            ) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    if (single) RadioButton(selected = ch.correct, onClick = { markRight(ch.key, true) }, enabled = enabled, modifier = Modifier.semantics { contentDescription = rightLabel })
                    else Checkbox(checked = ch.correct, onCheckedChange = { markRight(ch.key, it) }, enabled = enabled, modifier = Modifier.semantics { contentDescription = rightLabel })
                    KTextField(ch.text, { v -> set(d.copy(choices = d.choices.map { if (it.key == ch.key) it.copy(text = v.take(QuestionRules.CHOICE_TEXT_MAX)) else it })) }, tr(R.string.questions_choice_text, "n" to n), Modifier.weight(1f), enabled = enabled)
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    if (ch.correct) StatusChip(stringResource(R.string.qeditor_rightAnswer), Tone.Success)
                    Spacer(Modifier.weight(1f))
                    RowMoves(
                        i, d.choices.size, QuestionRules.CHOICES_MIN, enabled,
                        tr(R.string.questions_choice_up, "n" to n), tr(R.string.questions_choice_down, "n" to n), tr(R.string.questions_choice_remove, "n" to n),
                        onMove = { by -> set(d.copy(choices = QuestionRules.move(d.choices, i, by))) },
                        onRemove = { set(d.copy(choices = d.choices.filter { it.key != ch.key })) },
                    )
                }
            }
        }
        SecondaryButton(stringResource(R.string.questions_choice_add), onClick = { set(d.copy(choices = d.choices + ChoiceDraft(newKey()))) }, enabled = enabled && d.choices.size < QuestionRules.CHOICES_MAX, icon = R.drawable.ic_add)
        if (d.kind == "multiple") CheckLine(stringResource(R.string.questions_field_partial), d.partial, enabled, hint = stringResource(R.string.questions_field_partialHint)) { set(d.copy(partial = it)) }
    }
}

@Composable
private fun AcceptedPart(d: QDraft, enabled: Boolean, set: (QDraft) -> Unit, newKey: () -> String) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(stringResource(R.string.questions_field_accepted), style = MaterialTheme.typography.labelLarge, color = KTheme.colors.fg)
        HintText(stringResource(R.string.questions_field_acceptedHint))
        d.accepted.forEachIndexed { i, a ->
            val n = i + 1
            Row(verticalAlignment = Alignment.CenterVertically) {
                KTextField(a.text, { v -> set(d.copy(accepted = d.accepted.map { if (it.key == a.key) it.copy(text = v.take(QuestionRules.ANSWER_TEXT_MAX)) else it })) }, tr(R.string.questions_accepted_text, "n" to n), Modifier.weight(1f), enabled = enabled)
                IconAct(R.drawable.ic_close, tr(R.string.questions_accepted_remove, "n" to n), enabled && d.accepted.size > 1) { set(d.copy(accepted = d.accepted.filter { it.key != a.key })) }
            }
        }
        SecondaryButton(stringResource(R.string.questions_accepted_add), onClick = { set(d.copy(accepted = d.accepted + TextRow(newKey()))) }, enabled = enabled && d.accepted.size < QuestionRules.ACCEPTED_MAX, icon = R.drawable.ic_add)
    }
}

@Composable
private fun MatchingPart(d: QDraft, enabled: Boolean, set: (QDraft) -> Unit, newKey: () -> String) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(stringResource(R.string.questions_field_pairs), style = MaterialTheme.typography.labelLarge, color = KTheme.colors.fg)
        HintText(stringResource(R.string.questions_field_pairsHint))
        d.pairs.forEachIndexed { i, p ->
            val n = i + 1
            fun patch(f: (PairRow) -> PairRow) = set(d.copy(pairs = d.pairs.map { if (it.key == p.key) f(it) else it }))
            Column(Modifier.fillMaxWidth().background(KTheme.colors.surfaceSunken, Radii.Control).padding(8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                KTextField(p.premise, { v -> patch { it.copy(premise = v.take(QuestionRules.PART_MAX)) } }, tr(R.string.questions_pair_premise, "n" to n), enabled = enabled)
                KTextField(p.response, { v -> patch { it.copy(response = v.take(QuestionRules.PART_MAX)) } }, tr(R.string.questions_pair_response, "n" to n), enabled = enabled)
                RowMoves(
                    i, d.pairs.size, QuestionRules.PAIRS_MIN, enabled,
                    tr(R.string.questions_pair_up, "n" to n), tr(R.string.questions_pair_down, "n" to n), tr(R.string.questions_pair_remove, "n" to n),
                    onMove = { by -> set(d.copy(pairs = QuestionRules.move(d.pairs, i, by))) },
                    onRemove = { set(d.copy(pairs = d.pairs.filter { it.key != p.key })) },
                )
            }
        }
        SecondaryButton(stringResource(R.string.questions_pair_add), onClick = { set(d.copy(pairs = d.pairs + PairRow(newKey()))) }, enabled = enabled && d.pairs.size < QuestionRules.PAIRS_MAX, icon = R.drawable.ic_add)
        KTextField(d.extras, { set(d.copy(extras = it)) }, stringResource(R.string.questions_field_matchExtra), hint = stringResource(R.string.questions_field_matchExtraHint), enabled = enabled, singleLine = false, minLines = 3)
        CheckLine(stringResource(R.string.questions_field_partial), d.partial, enabled, hint = stringResource(R.string.questions_field_partialMatchHint)) { set(d.copy(partial = it)) }
    }
}

@Composable
private fun OrderingPart(d: QDraft, enabled: Boolean, set: (QDraft) -> Unit, newKey: () -> String) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(stringResource(R.string.questions_field_items), style = MaterialTheme.typography.labelLarge, color = KTheme.colors.fg)
        HintText(stringResource(R.string.questions_field_itemsHint))
        d.items.forEachIndexed { i, it0 ->
            val n = i + 1
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("$n.", style = MaterialTheme.typography.labelLarge, color = KTheme.colors.fgMuted, modifier = Modifier.padding(end = 6.dp))
                KTextField(it0.text, { v -> set(d.copy(items = d.items.map { if (it.key == it0.key) it.copy(text = v.take(QuestionRules.PART_MAX)) else it })) }, tr(R.string.questions_item_text, "n" to n), Modifier.weight(1f), enabled = enabled)
            }
            RowMoves(
                i, d.items.size, QuestionRules.ITEMS_MIN, enabled,
                tr(R.string.questions_item_up, "n" to n), tr(R.string.questions_item_down, "n" to n), tr(R.string.questions_item_remove, "n" to n),
                onMove = { by -> set(d.copy(items = QuestionRules.move(d.items, i, by))) },
                onRemove = { set(d.copy(items = d.items.filter { it.key != it0.key })) },
            )
        }
        SecondaryButton(stringResource(R.string.questions_item_add), onClick = { set(d.copy(items = d.items + TextRow(newKey()))) }, enabled = enabled && d.items.size < QuestionRules.ITEMS_MAX, icon = R.drawable.ic_add)
        CheckLine(stringResource(R.string.questions_field_partial), d.partial, enabled, hint = stringResource(R.string.questions_field_partialOrderHint)) { set(d.copy(partial = it)) }
    }
}

@Composable
private fun ClozePart(d: QDraft, enabled: Boolean, set: (QDraft) -> Unit) {
    val c = KTheme.colors
    val cz = remember(d.prompt) { QuestionRules.parseCloze(d.prompt) }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(stringResource(R.string.questions_cloze_legend), style = MaterialTheme.typography.labelLarge, color = c.fg)
        Column(Modifier.fillMaxWidth().background(c.surfaceSunken, Radii.Control).padding(10.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            HintText(stringResource(R.string.questions_cloze_intro))
            for (line in listOf(
                tr(R.string.questions_cloze_syntaxTyped, "example" to "{{Rabat|الرباط}}"),
                tr(R.string.questions_cloze_syntaxList, "example" to "{{Rabat|~Fès|~Tanger}}"),
                stringResource(R.string.questions_cloze_syntaxLimits),
                tr(R.string.questions_cloze_syntaxEscape, "open" to "{{", "escaped" to "\\{\\{"),
                stringResource(R.string.questions_cloze_syntaxCompare),
            )) Text("• $line", style = MaterialTheme.typography.bodySmall, color = c.fg)
        }
        Text(stringResource(R.string.questions_cloze_summaryTitle), style = MaterialTheme.typography.labelLarge, color = c.fg)
        if (cz.blanks.isEmpty()) HintText(tr(R.string.questions_cloze_none, "example" to "{{Rabat}}"))
        for (b in cz.blanks) {
            if (b.error != null) {
                Text(tr(R.string.questions_cloze_badBlank, "n" to b.n, "reason" to stringResource(clozeReason(b.error))) + "  {{" + b.raw + "}}", style = MaterialTheme.typography.bodySmall, color = c.warningFg)
            } else {
                val label = tr(if (b.kind == "text") R.string.questions_cloze_typed else R.string.questions_cloze_list, "n" to b.n)
                val answers = if (b.kind == "text") b.accepted.joinToString(", ") else (listOf(b.right + " ✓") + b.wrong).joinToString(", ")
                Text("$label $answers", style = MaterialTheme.typography.bodySmall, color = c.fg)
            }
        }
        val code = cz.problem?.code
        if (code == "unclosed" || code == "tooMany") clozeProblemText(cz.problem)?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = c.warningFg) }
        CheckLine(stringResource(R.string.questions_field_partial), d.partial, enabled, hint = stringResource(R.string.questions_field_partialClozeHint)) { set(d.copy(partial = it)) }
    }
}

/** A light student preview: the prompt and, for a choice question, its choices. */
@Composable
private fun QuestionPreviewPart(d: QDraft) {
    val c = KTheme.colors
    Column(Modifier.padding(top = 8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        if (d.prompt.isBlank()) HintText(stringResource(R.string.qeditor_preview_noPrompt)) else Markdown(d.prompt)
        when (d.kind) {
            "single", "multiple" -> d.choices.filter { it.text.isNotBlank() }.forEach { Text("○ ${it.text}", style = MaterialTheme.typography.bodyMedium, color = c.fg) }
            "true_false" -> { Text("○ ${stringResource(R.string.questions_true)}", color = c.fg); Text("○ ${stringResource(R.string.questions_false)}", color = c.fg) }
            "numeric" -> HintText(stringResource(R.string.qeditor_preview_number))
            "short_text" -> HintText(stringResource(R.string.qeditor_preview_text))
            "essay", "code" -> HintText(stringResource(R.string.qeditor_preview_essay))
            else -> HintText(stringResource(R.string.qeditor_preview_interactive))
        }
    }
}

// ---- Copy questions from another course (web CopyQuestionsDialog) --------

/** Copies questions of another course (own, or shared at copy or edit) into this bank. */
@Composable
fun CopyQuestionsDialog(graph: AppGraph, courseId: String, onDone: () -> Unit) {
    val api = remember(graph) { AuthoringApi(graph.http) }
    val scope = rememberCoroutineScope()
    val sources = rememberLoaded(courseId) { copySources(graph, courseId) }
    var source by remember { mutableStateOf("") }
    var picked by remember { mutableStateOf(setOf<String>()) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var outcome by remember { mutableStateOf<String?>(null) }
    val bank = rememberLoaded(source) { if (source.isEmpty()) ApiResult.Ok(emptyList<QuestionRow>()) else api.wholeBank(source, "") }
    val doneText = trpLater()
    AlertDialog(
        onDismissRequest = { if (!busy) onDone() },
        title = { Text(stringResource(R.string.qcopy_title)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()).testTag("copy-questions"), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                HintText(stringResource(R.string.qcopy_hint))
                outcome?.let { Banner(it, Tone.Success) }
                LoadedContent(sources) { list ->
                    if (list.isEmpty()) HintText(stringResource(R.string.copy_noCourses))
                    else AuthorSelect(stringResource(R.string.copy_source), list.map { Choice(it.id, sourceLabel(it)) }, source, !busy, placeholder = stringResource(R.string.copy_sourcePlaceholder)) {
                        source = it; picked = emptySet(); failure = null
                    }
                }
                if (source.isNotEmpty()) LoadedContent(bank) { rows ->
                    if (rows.isEmpty()) HintText(stringResource(R.string.qcopy_empty))
                    else {
                        Text(stringResource(R.string.qcopy_pick), style = MaterialTheme.typography.labelLarge, color = KTheme.colors.fg)
                        for (q in rows) {
                            CheckLine(QuestionRules.excerptText(q.excerpt).ifEmpty { stringResource(R.string.questions_untitled) }, q.id in picked, !busy, hint = stringResource(kindName(q.kind))) { on ->
                                picked = if (on) picked + q.id else picked - q.id
                            }
                        }
                    }
                }
                if (picked.size > COPY_QUESTIONS_MAX) Text(online.kourassa.app.i18n.trp(R.plurals.qcopy_error_pickedTooMany, picked.size), color = KTheme.colors.dangerFg)
                ErrorText.text(failure, AuthoringApi.QCOPY_ERRORS)?.let { Banner(it, Tone.Danger) }
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(R.string.copy_submit), loading = busy, enabled = picked.isNotEmpty() && picked.size <= COPY_QUESTIONS_MAX && outcome == null, onClick = {
                busy = true
                scope.launch {
                    when (val r = api.copyQuestions(courseId, source, picked.toList())) {
                        is ApiResult.Ok -> { failure = null; outcome = doneText(r.value.copied.questions, r.value.skipped.existing, r.value.skipped.retired) }
                        else -> failure = r
                    }
                    busy = false
                }
            })
        },
        dismissButton = { GhostButton(stringResource(if (outcome != null) R.string.common_close else R.string.common_cancel), onClick = onDone, enabled = !busy) },
        containerColor = KTheme.colors.surface,
    )
}

private const val COPY_QUESTIONS_MAX = 200

/** The copy's outcome line, resolved while composing (the copy answers in a coroutine). */
@Composable
private fun trpLater(): (Int, Int, Int) -> String {
    val res = androidx.compose.ui.platform.LocalContext.current.resources
    val nothing = stringResource(R.string.qcopy_nothing)
    val skipped = stringResource(R.string.qcopy_skipped)
    return { n, existing, retired ->
        val first = if (n > 0) online.kourassa.app.i18n.Strings.fill(res.getQuantityString(R.plurals.qcopy_done, n), "count" to n) else nothing
        if (existing + retired > 0) first + " " + online.kourassa.app.i18n.Strings.fill(skipped, "existing" to existing, "retired" to retired) else first
    }
}

/** The courses a professor can copy from: their other courses and those shared at copy or edit (web copy-sources.ts). */
internal suspend fun copySources(graph: AppGraph, targetId: String): ApiResult<List<Course>> {
    val out = mutableListOf<Course>()
    for (shared in listOf(false, true)) {
        var cursor = ""
        do {
            when (val r = graph.contentApi.courses(shared, cursor)) {
                is ApiResult.Ok -> { out += r.value.courses.filter { !shared || it.access == "copy" || it.access == "edit" }; cursor = r.value.next }
                // The shared list is not fatal: the professor's own courses stay offered.
                else -> {
                    if (!shared) return r.map { emptyList<Course>() }
                    cursor = ""
                }
            }
        } while (cursor.isNotEmpty())
    }
    return ApiResult.Ok(out.filter { it.id != targetId })
}

internal fun sourceLabel(c: Course): String = c.owner?.displayName?.takeIf { it.isNotEmpty() }?.let { "${c.title} — $it" } ?: c.title
