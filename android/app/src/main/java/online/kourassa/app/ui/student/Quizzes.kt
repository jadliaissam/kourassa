package online.kourassa.app.ui.student

import online.kourassa.app.ui.theme.elevation
import androidx.compose.ui.unit.sp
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
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.RadioButtonDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonElement
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.Attempt
import online.kourassa.app.api.AttemptQuestion
import online.kourassa.app.api.Choice
import online.kourassa.app.api.MyQuiz
import online.kourassa.app.api.QuizResult
import online.kourassa.app.api.ReviewItem
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.quiz.Answers
import online.kourassa.app.quiz.Autosave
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
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.kit.autoMirror
import online.kourassa.app.ui.markdown.Markdown
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Radii
import online.kourassa.app.ui.theme.Tone

private val START_ERRORS = mapOf(
    "quiz_closed" to R.string.take_error_closed,
    "quiz_not_open" to R.string.take_error_notOpen,
    "no_attempts_left" to R.string.take_error_noAttemptsLeft,
    "no_questions" to R.string.take_error_noQuestions,
    "pool_too_small" to R.string.take_error_noQuestions,
    "not_found" to R.string.take_error_notFound,
    "read_only" to R.string.take_error_readOnly,
)

private val SUBMIT_ERRORS = mapOf("unsaved_answers" to R.string.take_error_unsaved, "not_found" to R.string.take_error_notFound)

/** The class's quizzes (web StudentQuizzes): to take or resume, then the results and their reviews. */
@Composable
fun QuizzesTab(graph: AppGraph, classId: String, zone: String?, live: Int, readOnly: Boolean) {
    var attemptId by rememberSaveable(classId) { mutableStateOf<String?>(null) }
    var reviewOf by rememberSaveable(classId) { mutableStateOf<String?>(null) }
    val quizzes = rememberLoaded(classId, refresh = live) { graph.quizApi.quizzes(classId) }
    val results = rememberLoaded(classId, refresh = live) { graph.quizApi.results(classId) }
    attemptId?.let { id ->
        BackHandler { attemptId = null; quizzes.reload() }
        AttemptScreen(graph, id, zone, onClose = { attemptId = null; quizzes.reload(); results.reload() })
        return
    }
    reviewOf?.let { qid ->
        BackHandler { reviewOf = null }
        ReviewScreen(graph, classId, qid, zone, onBack = { reviewOf = null })
        return
    }
    val scope = rememberCoroutineScope()
    var starting by remember { mutableStateOf<String?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val failureText = ErrorText.text(failure, START_ERRORS)
    LoadedContent(quizzes) { list ->
        val done = results.value.orEmpty().filter { it.attempts > 0 || it.override != null || it.excused }
        if (list.isEmpty() && done.isEmpty()) {
            EmptyState(stringResource(R.string.take_title), icon = R.drawable.ic_list)
            return@LoadedContent
        }
        LazyColumn(Modifier.widthIn(max = 720.dp).fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            failureText?.let { msg -> item { Banner(msg, Tone.Danger, onDismiss = { failure = null }) } }
            items(list, key = { it.id }) { q ->
                QuizCard(q, zone, enabled = !readOnly && starting == null, loading = starting == q.id) {
                    starting = q.id
                    failure = null
                    scope.launch {
                        val r = graph.quizApi.start(classId, q.id)
                        starting = null
                        if (r is ApiResult.Ok) attemptId = r.value.id else failure = r
                    }
                }
            }
            if (done.isNotEmpty()) {
                item { online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.take_results), Modifier.padding(top = 4.dp)) }
                items(done, key = { "r" + it.quizId }) { r -> ResultCard(r, onReview = { reviewOf = r.quizId }) }
            }
        }
    }
}

@Composable
private fun QuizCard(q: MyQuiz, zone: String?, enabled: Boolean, loading: Boolean, onStart: () -> Unit) {
    val c = KTheme.colors
    val resume = q.attemptId != null
    val left = (q.maxAttempts - q.attemptsUsed).coerceAtLeast(0)
    KCard(Modifier.fillMaxWidth()) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(q.title, style = MaterialTheme.typography.titleMedium, color = c.fg, modifier = Modifier.weight(1f))
            when {
                resume -> StatusChip(stringResource(R.string.take_state_inProgress), Tone.Warning)
                q.state == "scheduled" -> StatusChip(stringResource(R.string.take_state_scheduled), Tone.Neutral)
                else -> StatusChip(stringResource(R.string.take_state_open), Tone.Success)
            }
        }
        val date = if (q.state == "scheduled") Dates.parse(q.opensAt)?.let { tr(R.string.take_opensAt, "date" to Dates.dateTime(it, zone)) }
        else Dates.parse(q.closesAt)?.let { tr(R.string.take_closesAt, "date" to Dates.dateTime(it, zone)) }
        val ext = if (q.extensionMinutes > 0) " · " + tr(R.string.take_extension, "minutes" to q.extensionMinutes) else ""
        date?.let { Text(it + ext, style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
        val limit = q.timeLimitMinutes?.let { tr(R.string.take_limit, "minutes" to it) } ?: stringResource(R.string.take_noLimit)
        Text(
            listOf(trp(R.plurals.take_questions, q.questions), limit, tr(R.string.take_attemptsLeft, "left" to left, "max" to q.maxAttempts)).joinToString(" · "),
            style = MaterialTheme.typography.bodySmall,
            color = c.fgMuted,
        )
        if (q.state != "scheduled" && (resume || left > 0)) {
            PrimaryButton(
                stringResource(if (resume) R.string.take_resume else R.string.take_start),
                onClick = onStart,
                modifier = Modifier.padding(top = 10.dp).fillMaxWidth(),
                enabled = enabled,
                loading = loading,
            )
        }
    }
}

@Composable
private fun ResultCard(r: QuizResult, onReview: () -> Unit) {
    val c = KTheme.colors
    fun n(x: Double) = if (x % 1.0 == 0.0) x.toLong().toString() else "%.2f".format(x).trimEnd('0').trimEnd('.', ',')
    KCard(Modifier.fillMaxWidth()) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(r.title, style = MaterialTheme.typography.titleMedium, color = c.fg, modifier = Modifier.weight(1f))
            when {
                r.excused -> StatusChip(stringResource(R.string.take_excused), Tone.Neutral)
                r.override != null -> StatusChip(tr(R.string.take_score, "score" to n(r.override), "scale" to n(r.scale)), Tone.Brand)
                r.grading > 0 -> StatusChip(stringResource(R.string.take_grading), Tone.Warning)
                r.released && r.score != null -> StatusChip(tr(R.string.take_score, "score" to n(r.score), "scale" to n(r.scale)), Tone.Success)
                else -> StatusChip(stringResource(R.string.take_notReleased), Tone.Neutral)
            }
        }
        if (r.attempts > 0) Text(trp(R.plurals.take_resultAttempts, r.attempts), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 4.dp))
        if (r.override != null && r.score != null) {
            Text(tr(R.string.take_ownResult, "score" to n(r.score), "scale" to n(r.scale)), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        }
        if (r.review) online.kourassa.app.ui.kit.TonalButton(stringResource(R.string.myReview_open), onClick = onReview, modifier = Modifier.padding(top = 10.dp).fillMaxWidth())
    }
}

// ---- Taking an attempt ----

@Composable
private fun AttemptScreen(graph: AppGraph, attemptId: String, zone: String?, onClose: () -> Unit) {
    val loaded = rememberLoaded(attemptId) { graph.quizApi.attempt(attemptId) }
    val c = KTheme.colors
    Column(Modifier.fillMaxSize()) {
        Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 10.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = androidx.compose.foundation.layout.Arrangement.spacedBy(10.dp)) {
            online.kourassa.app.ui.kit.BackButton(onClose, stringResource(R.string.take_back))
            Text(loaded.value?.title ?: stringResource(R.string.take_title), style = MaterialTheme.typography.titleLarge, color = c.fg, modifier = Modifier.weight(1f).semantics { heading() })
        }
        LoadedContent(loaded) { attempt ->
            if (attempt.questions.isEmpty()) EmptyState(stringResource(R.string.take_missing), icon = R.drawable.ic_list)
            else AttemptBody(graph, attempt, zone, onClose)
        }
    }
}

@Composable
private fun AttemptBody(graph: AppGraph, attempt: Attempt, zone: String?, onClose: () -> Unit) {
    val c = KTheme.colors
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val save = remember(attempt.id) { Autosave(context.applicationContext, graph.quizApi, scope, attempt) }
    val connected by graph.realtime.connected.collectAsStateWithLifecycle()
    LaunchedEffect(connected) { if (connected) save.pumpAll() }
    val questions = attempt.questions
    val count = questions.size
    val free = attempt.navigation != "sequential"
    var at by rememberSaveable(attempt.id) {
        mutableStateOf(if (free) 0 else questions.indexOfLast { save.entries[it.questionId] != null }.coerceAtLeast(0))
    }
    // The server's clock: its time when it answered plus the time passed here.
    val offset = remember(attempt.id) { (Dates.parse(attempt.serverTime)?.time ?: System.currentTimeMillis()) - System.currentTimeMillis() }
    var now by remember { mutableLongStateOf(System.currentTimeMillis() + offset) }
    LaunchedEffect(offset) { while (true) { now = System.currentTimeMillis() + offset; delay(1000) } }
    val deadline = Dates.parse(attempt.deadlineAt)?.time ?: Long.MAX_VALUE
    val left = deadline - now
    val over = attempt.state != "in_progress" || left <= 0 || save.closed
    var confirm by remember { mutableStateOf(false) }
    var submitting by remember { mutableStateOf(false) }
    var submitError by remember { mutableStateOf<ApiResult<*>?>(null) }
    val submitErrorText = ErrorText.text(submitError, SUBMIT_ERRORS)
    val scroll = rememberScrollState()
    LaunchedEffect(at) { scroll.scrollTo(0) }
    val doneCount = questions.count { Answers.answered(it.kind, save.answer(it.questionId)) }
    val question = questions[at.coerceIn(0, count - 1)]
    val last = at >= count - 1
    val saveState = when {
        save.unsaved == 0 -> R.string.take_save_saved
        !connected -> R.string.take_save_offline
        else -> R.string.take_save_saving
    }

    Column(Modifier.fillMaxSize()) {
        // The bar: progress, save state and the timer.
        Row(
            Modifier.fillMaxWidth().background(c.surface).border(1.dp, c.border).padding(horizontal = 16.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f)) {
                Text(tr(R.string.take_progress, "n" to at + 1, "count" to count, "done" to doneCount), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                Text(
                    stringResource(saveState),
                    style = MaterialTheme.typography.labelSmall,
                    color = if (save.unsaved == 0) c.successFg else c.warningFg,
                    modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                )
            }
            if (deadline != Long.MAX_VALUE) {
                val tone = when { over -> c.dangerSubtle; left <= 5 * 60_000 -> c.warningSubtle; else -> c.surfaceSunken }
                val fg = when { over -> c.dangerFg; left <= 5 * 60_000 -> c.warningFg; else -> c.fg }
                val label = stringResource(R.string.take_timeLeft)
                Row(
                    Modifier.heightIn(min = 36.dp).background(tone, Radii.Pill).padding(horizontal = 12.dp, vertical = 6.dp).semantics { contentDescription = label + " " + Answers.clock(left) },
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Icon(painterResource(R.drawable.ic_timer), contentDescription = null, tint = fg, modifier = Modifier.size(16.dp))
                    Text(Answers.clock(left), style = MaterialTheme.typography.titleSmall.copy(fontFamily = FontFamily.Monospace, fontWeight = FontWeight.SemiBold), color = fg)
                }
            }
        }
        Column(
            Modifier.widthIn(max = 720.dp).fillMaxWidth().weight(1f).verticalScroll(scroll).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            save.refused?.takeIf { !over }?.let {
                Banner(stringResource(if (it == "sequential_locked") R.string.take_error_sequentialLocked else R.string.take_error_invalidAnswer), Tone.Danger)
            }
            if (over) Banner(stringResource(R.string.take_timeUp), Tone.Danger)
            if (free) QuestionMap(questions, at, { save.answer(it.questionId) }) { at = it }
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    tr(R.string.take_question, "n" to at + 1, "count" to count),
                    style = MaterialTheme.typography.titleMedium,
                    color = c.fg,
                    modifier = Modifier.weight(1f).semantics { heading() },
                )
                Text(tr(R.string.take_points, "points" to points(question.points)), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
            }
            key(question.questionId) {
                QuestionAnswer(question, save.answer(question.questionId), enabled = !over) { save.set(question.questionId, it) }
            }
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.fillMaxWidth().padding(top = 8.dp)) {
                if (free) SecondaryButton(stringResource(R.string.take_previous), onClick = { at-- }, enabled = at > 0, modifier = Modifier.weight(1f))
                if (last) PrimaryButton(stringResource(R.string.take_finish), onClick = { submitError = null; confirm = true }, modifier = Modifier.weight(1f))
                else PrimaryButton(stringResource(R.string.take_next), onClick = { at++ }, modifier = Modifier.weight(1f))
            }
            if (free && !last && !over) GhostButton(stringResource(R.string.take_finish), onClick = { submitError = null; confirm = true }, modifier = Modifier.align(Alignment.CenterHorizontally))
        }
    }

    if (confirm) {
        AlertDialog(
            onDismissRequest = { if (!submitting) confirm = false },
            title = { Text(stringResource(R.string.take_confirmTitle)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(if (doneCount == count) trp(R.plurals.take_confirmAll, count) else tr(R.string.take_confirmMissing, "missing" to count - doneCount, "count" to count))
                    Text(stringResource(R.string.take_confirmFinal), color = c.fgMuted)
                    if (save.unsaved > 0) Text(stringResource(R.string.take_confirmUnsaved), color = c.warningFg)
                    submitErrorText?.let { Text(it, color = c.dangerFg) }
                }
            },
            confirmButton = {
                PrimaryButton(stringResource(R.string.take_submit), loading = submitting, enabled = !submitting, onClick = {
                    submitting = true
                    submitError = null
                    scope.launch {
                        var result: ApiResult<Attempt>? = null
                        if (over) {
                            result = graph.quizApi.submit(attempt.id, emptyMap())
                        } else {
                            for (tries in 0..2) {
                                if (!save.flush(15_000)) break
                                val r = graph.quizApi.submit(attempt.id, save.revs())
                                result = r
                                if (r !is ApiResult.HttpError || r.code != "unsaved_answers") break
                            }
                        }
                        submitting = false
                        when (val r = result) {
                            is ApiResult.Ok -> {
                                save.forget()
                                confirm = false
                                onClose()
                            }
                            null -> submitError = ApiResult.HttpError(409, "unsaved_answers", "")
                            else -> submitError = r
                        }
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.take_keepGoing), onClick = { confirm = false }, enabled = !submitting) },
            containerColor = c.surface,
        )
    }
}

private fun points(p: Double): String = if (p % 1.0 == 0.0) p.toLong().toString() else p.toString()

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun QuestionMap(questions: List<AttemptQuestion>, at: Int, answerOf: (AttemptQuestion) -> JsonElement?, onPick: (Int) -> Unit) {
    val c = KTheme.colors
    FlowRow(horizontalArrangement = Arrangement.spacedBy(5.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
        questions.forEachIndexed { i, q ->
            val done = Answers.answered(q.kind, answerOf(q))
            val label = tr(if (done) R.string.take_mapDone else R.string.take_mapTodo, "n" to i + 1)
            // The redesign: the open question in ink, answered ones tinted, the rest white.
            val bg = when { i == at -> c.fg; done -> KTheme.brand.s200; else -> c.surface }
            val fg = when { i == at -> c.canvas; done -> c.primaryFg; else -> c.fgMuted }
            val shape = androidx.compose.foundation.shape.RoundedCornerShape(10.dp)
            Box(
                Modifier.size(width = 30.dp, height = 44.dp).background(bg, shape)
                    .then(if (KTheme.isDark && i != at) Modifier.border(1.dp, c.border, shape) else Modifier)
                    .clickable(onClickLabel = label, role = Role.Button) { onPick(i) }.semantics { contentDescription = label },
                contentAlignment = Alignment.Center,
            ) { Text("${i + 1}", color = fg, style = MaterialTheme.typography.labelLarge.copy(fontSize = 13.sp)) }
        }
    }
}

/** The prompt and the answer input of one question, by kind. */
@Composable
private fun QuestionAnswer(q: AttemptQuestion, value: JsonElement?, enabled: Boolean, onChange: (JsonElement?) -> Unit) {
    val c = KTheme.colors
    Markdown(Answers.labelBlanks(q.promptMd, q.kind))
    when (q.kind) {
        "single" -> SingleChoice(q.choices, Answers.text(value), enabled) { onChange(Answers.ofText(it)) }
        "true_false" -> SingleChoice(
            listOf(Choice("true", stringResource(R.string.take_true)), Choice("false", stringResource(R.string.take_false))),
            Answers.text(value),
            enabled,
        ) { onChange(Answers.ofText(it)) }
        "multiple" -> {
            Text(stringResource(R.string.take_multipleHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            val picked = Answers.list(value)
            q.choices.forEach { ch ->
                val on = ch.id in picked
                ChoiceRow(ch.text, on, enabled, Modifier.toggleable(on, enabled = enabled, role = Role.Checkbox) { now ->
                    val next = if (now) picked + ch.id else picked - ch.id
                    onChange(if (next.isEmpty()) null else Answers.ofList(q.choices.map { it.id }.filter { it in next }))
                }) {
                    Checkbox(on, onCheckedChange = null, enabled = enabled, colors = CheckboxDefaults.colors(checkedColor = c.primary, uncheckedColor = c.borderStrong))
                }
            }
        }
        "numeric" -> TypedAnswer(value, enabled, Answers.TEXT_MAX, hint = stringResource(R.string.take_numericHint), keyboard = KeyboardType.Decimal, onChange = onChange)
        "short_text" -> TypedAnswer(value, enabled, Answers.TEXT_MAX, onChange = onChange)
        "essay" -> EssayAnswer(value, enabled, if (q.maxWords > 0) q.maxWords else Answers.ESSAY_WORDS, onChange)
        "code" -> {
            TypedAnswer(value, enabled, Answers.LONG_MAX, label = stringResource(R.string.take_yourCode), multiline = true, onChange = onChange)
            Text(stringResource(R.string.take_codeHint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        }
        "word_bag" -> WordBag(q, Answers.list(value), enabled) { onChange(Answers.ofBlanks(it)) }
        "cloze" -> Cloze(q, Answers.list(value), enabled) { onChange(Answers.ofBlanks(it)) }
        "matching" -> Matching(q, Answers.map(value), enabled) { onChange(Answers.ofMap(it)) }
        "ordering" -> Ordering(q, Answers.list(value).takeIf { value is kotlinx.serialization.json.JsonArray }, enabled) { onChange(Answers.ofList(it)) }
    }
}

@Composable
internal fun ChoiceRow(text: String, on: Boolean, enabled: Boolean, toggle: Modifier, control: @Composable () -> Unit) {
    val c = KTheme.colors
    // The redesign's answer card: white, raised, a 2 dp primary ring when picked.
    Row(
        Modifier.fillMaxWidth().heightIn(min = 54.dp)
            .elevation(online.kourassa.app.ui.theme.Elevation.Card, Radii.Card)
            .background(if (on) c.primarySubtle else c.surface, Radii.Card)
            .border(2.dp, if (on) c.primary else if (KTheme.isDark) c.border else c.surface, Radii.Card)
            .then(toggle).padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        control()
        Text(text, style = MaterialTheme.typography.titleSmall.copy(fontSize = 15.sp), color = if (enabled) c.fg else c.fgMuted, modifier = Modifier.weight(1f))
    }
}

@Composable
private fun SingleChoice(choices: List<Choice>, value: String, enabled: Boolean, onPick: (String) -> Unit) {
    val c = KTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        choices.forEach { ch ->
            val on = value == ch.id
            ChoiceRow(ch.text, on, enabled, Modifier.selectable(on, enabled = enabled, role = Role.RadioButton) { onPick(ch.id) }) {
                RadioButton(on, onClick = null, enabled = enabled, colors = RadioButtonDefaults.colors(selectedColor = c.primary, unselectedColor = c.borderStrong))
            }
        }
    }
}

@Composable
private fun TypedAnswer(
    value: JsonElement?,
    enabled: Boolean,
    max: Int,
    label: String = stringResource(R.string.take_yourAnswer),
    hint: String? = null,
    keyboard: KeyboardType = KeyboardType.Text,
    multiline: Boolean = false,
    onChange: (JsonElement?) -> Unit,
) {
    // The field keeps its own text (a save round-trip must not move the caret).
    var text by remember { mutableStateOf(Answers.text(value)) }
    KTextField(
        value = text,
        onValueChange = { if (it.length <= max) { text = it; onChange(Answers.ofText(it)) } },
        label = label,
        hint = hint,
        modifier = Modifier.fillMaxWidth(),
        enabled = enabled,
        keyboardOptions = KeyboardOptions(keyboardType = keyboard),
        singleLine = !multiline,
        minLines = if (multiline) 8 else 1,
    )
}

@Composable
private fun EssayAnswer(value: JsonElement?, enabled: Boolean, maxWords: Int, onChange: (JsonElement?) -> Unit) {
    var text by remember { mutableStateOf(Answers.text(value)) }
    val words = Answers.words(text)
    val over = words > maxWords
    KTextField(
        value = text,
        onValueChange = {
            if (it.length <= Answers.LONG_MAX) {
                text = it
                if (Answers.words(it) <= maxWords) onChange(Answers.ofText(it))
            }
        },
        label = stringResource(R.string.take_yourAnswer),
        hint = trp(R.plurals.take_wordsOf, words, "max" to maxWords),
        error = if (over) stringResource(R.string.take_overWords) else null,
        modifier = Modifier.fillMaxWidth(),
        enabled = enabled,
        singleLine = false,
        minLines = 8,
    )
}

/** Word bag: tap a blank to choose it (a filled one gives its word back), then a word to put in it. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun WordBag(q: AttemptQuestion, value: List<String>, enabled: Boolean, onChange: (List<String>) -> Unit) {
    val c = KTheme.colors
    val n = Answers.blankCount(q.promptMd, q.blanks)
    val text = q.words.associate { it.id to it.text }
    val cur = List(n) { i -> value.getOrNull(i)?.takeIf { it in text }.orEmpty() }
    var active by remember { mutableStateOf<Int?>(null) }
    val target = active?.takeIf { it < n && cur[it].isEmpty() } ?: cur.indexOfFirst { it.isEmpty() }.takeIf { it >= 0 }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        for (i in 0 until n) {
            val word = text[cur[i]]
            val selected = target == i
            Row(
                Modifier.fillMaxWidth().heightIn(min = 48.dp)
                    .background(if (selected) c.primarySubtle else c.surface, Radii.Control)
                    .border(if (selected) 2.dp else 1.dp, if (selected) c.primary else c.borderStrong, Radii.Control)
                    .clickable(enabled = enabled, role = Role.Button) {
                        if (cur[i].isNotEmpty()) onChange(cur.toMutableList().also { it[i] = "" }) else active = i
                    }
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(tr(R.string.take_cloze_blank, "n" to i + 1), style = MaterialTheme.typography.labelLarge, color = c.fgMuted, modifier = Modifier.widthIn(min = 72.dp))
                Text(word ?: stringResource(R.string.take_cloze_none), style = MaterialTheme.typography.bodyLarge, color = if (word != null) c.fg else c.fgSubtle)
            }
        }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(top = 4.dp)) {
            q.words.filter { it.id !in cur }.forEach { w ->
                Box(
                    Modifier.heightIn(min = 44.dp).background(c.surfaceSunken, Radii.Pill).border(1.dp, c.border, Radii.Pill)
                        .clickable(enabled = enabled && target != null, role = Role.Button) {
                            val t = target ?: return@clickable
                            onChange(cur.toMutableList().also { it[t] = w.id })
                            active = null
                        }
                        .padding(horizontal = 14.dp, vertical = 10.dp),
                    contentAlignment = Alignment.Center,
                ) { Text(w.text, style = MaterialTheme.typography.bodyMedium, color = c.fg) }
            }
        }
    }
}

@Composable
private fun Cloze(q: AttemptQuestion, value: List<String>, enabled: Boolean, onChange: (List<String>) -> Unit) {
    val c = KTheme.colors
    val n = q.cloze.size
    var cur by remember { mutableStateOf(List(n) { value.getOrNull(it).orEmpty() }) }
    Text(stringResource(R.string.take_cloze_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        q.cloze.forEachIndexed { i, b ->
            val label = tr(R.string.take_cloze_blank, "n" to i + 1)
            if (b.kind == "list") {
                Picker(label, b.options, cur[i], stringResource(R.string.take_cloze_none), enabled) { id ->
                    cur = cur.toMutableList().also { it[i] = id }
                    onChange(cur)
                }
            } else {
                KTextField(
                    value = cur[i],
                    onValueChange = { s -> if (s.length <= Answers.TEXT_MAX) { cur = cur.toMutableList().also { it[i] = s }; onChange(cur) } },
                    label = label,
                    modifier = Modifier.fillMaxWidth(),
                    enabled = enabled,
                )
            }
        }
    }
}

@Composable
private fun Matching(q: AttemptQuestion, value: Map<String, String>, enabled: Boolean, onChange: (Map<String, String>) -> Unit) {
    val c = KTheme.colors
    Text(stringResource(R.string.take_matching_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        q.premises.forEach { p ->
            val used = value.filterKeys { it != p.id }.values.toSet()
            val options = q.responses.map { r -> if (r.id in used) r.copy(text = tr(R.string.take_matching_used, "text" to r.text)) else r }
            Picker(p.text, options, value[p.id].orEmpty(), stringResource(R.string.take_matching_none), enabled) { id ->
                onChange(if (id.isEmpty()) value - p.id else value + (p.id to id))
            }
        }
    }
}

/** A labelled choice from a list, with an empty choice first. */
@Composable
internal fun Picker(label: String, options: List<Choice>, value: String, none: String, enabled: Boolean, onPick: (String) -> Unit) {
    val c = KTheme.colors
    var open by remember { mutableStateOf(false) }
    val current = options.firstOrNull { it.id == value }?.text
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(label, style = MaterialTheme.typography.bodyMedium, color = c.fg)
        Box {
            Row(
                Modifier.fillMaxWidth().heightIn(min = 48.dp).background(c.surface, Radii.Control).border(1.dp, c.borderStrong, Radii.Control)
                    .clickable(enabled = enabled, onClickLabel = label, role = Role.DropdownList) { open = true }
                    .padding(horizontal = 12.dp, vertical = 10.dp)
                    .semantics { contentDescription = label + ": " + (current ?: none) },
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(current ?: none, style = MaterialTheme.typography.bodyLarge, color = if (current != null) c.fg else c.fgSubtle, modifier = Modifier.weight(1f))
                Icon(painterResource(R.drawable.ic_arrow_down), contentDescription = null, tint = c.fgMuted, modifier = Modifier.size(18.dp))
            }
            DropdownMenu(open, onDismissRequest = { open = false }, containerColor = c.surface) {
                DropdownMenuItem(text = { Text(none, color = c.fgMuted) }, onClick = { open = false; onPick("") })
                options.forEach { o -> DropdownMenuItem(text = { Text(o.text, color = c.fg) }, onClick = { open = false; onPick(o.id) }) }
            }
        }
    }
}

/** Ordering: up and down buttons; nothing is saved until an item moves (as the web). */
@Composable
private fun Ordering(q: AttemptQuestion, value: List<String>?, enabled: Boolean, onChange: (List<String>) -> Unit) {
    val c = KTheme.colors
    val byId = q.items.associateBy { it.id }
    val order = value?.takeIf { v -> v.size == q.items.size && v.all { it in byId } } ?: q.items.map { it.id }
    var announce by remember { mutableStateOf("") }
    Text(stringResource(R.string.take_ordering_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
    if (value == null) Text(stringResource(R.string.take_ordering_untouched), style = MaterialTheme.typography.bodySmall, color = c.warningFg)
    val moved = stringResource(R.string.take_ordering_moved)
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        order.forEachIndexed { i, id ->
            val item = byId[id]?.text.orEmpty()
            Row(
                Modifier.fillMaxWidth().background(c.surface, Radii.Control).border(1.dp, c.borderStrong, Radii.Control).padding(start = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("${i + 1}.", style = MaterialTheme.typography.labelLarge, color = c.fgMuted, modifier = Modifier.widthIn(min = 28.dp))
                Text(item, style = MaterialTheme.typography.bodyLarge, color = c.fg, modifier = Modifier.weight(1f).padding(vertical = 10.dp))
                fun move(to: Int) {
                    val next = order.toMutableList().apply { add(to, removeAt(i)) }
                    onChange(next)
                    announce = online.kourassa.app.i18n.Strings.fill(moved, "item" to item, "n" to to + 1, "count" to order.size)
                }
                IconButton(onClick = { move(i - 1) }, enabled = enabled && i > 0) {
                    Icon(painterResource(R.drawable.ic_arrow_up), tr(R.string.take_ordering_up, "item" to item, "n" to i + 1, "count" to order.size), tint = c.fgMuted)
                }
                IconButton(onClick = { move(i + 1) }, enabled = enabled && i < order.size - 1) {
                    Icon(painterResource(R.drawable.ic_arrow_down), tr(R.string.take_ordering_down, "item" to item, "n" to i + 1, "count" to order.size), tint = c.fgMuted)
                }
            }
        }
    }
    if (announce.isNotEmpty()) Text(announce, style = MaterialTheme.typography.labelSmall, color = c.fgMuted, modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite })
}

// ---- Review ----

@Composable
private fun ReviewScreen(graph: AppGraph, classId: String, quizId: String, zone: String?, onBack: () -> Unit) {
    val c = KTheme.colors
    val loaded = rememberLoaded(classId, quizId) { graph.quizApi.review(classId, quizId) }
    Column(Modifier.fillMaxSize()) {
        Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 10.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = androidx.compose.foundation.layout.Arrangement.spacedBy(10.dp)) {
            online.kourassa.app.ui.kit.BackButton(onBack, stringResource(R.string.take_back))
            Text(loaded.value?.title ?: stringResource(R.string.myReview_open), style = MaterialTheme.typography.titleLarge, color = c.fg, modifier = Modifier.weight(1f).semantics { heading() })
        }
        if (loaded.value == null && loaded.failure is ApiResult.HttpError) {
            EmptyState(stringResource(R.string.myReview_missing), icon = R.drawable.ic_list)
        } else LoadedContent(loaded) { review ->
            var pick by rememberSaveable(quizId) { mutableStateOf(review.attempts.size - 1) }
            val attempt = review.attempts.getOrNull(pick.coerceIn(0, (review.attempts.size - 1).coerceAtLeast(0)))
            LazyColumn(Modifier.widthIn(max = 720.dp).fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                item {
                    Text(
                        stringResource(if (review.mode == "key") R.string.myReview_mode_key else R.string.myReview_mode_answers),
                        style = MaterialTheme.typography.bodySmall,
                        color = c.fgMuted,
                    )
                }
                if (review.attempts.size > 1) {
                    item {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            review.attempts.forEachIndexed { i, a ->
                                if (i == pick) PrimaryButton(tr(R.string.myReview_attemptN, "n" to a.attemptNo), onClick = {})
                                else SecondaryButton(tr(R.string.myReview_attemptN, "n" to a.attemptNo), onClick = { pick = i })
                            }
                        }
                    }
                }
                if (attempt != null) {
                    Dates.parse(attempt.submittedAt)?.let { d ->
                        item { Text(tr(R.string.myReview_submitted, "date" to Dates.dateTime(d, zone)), style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
                    }
                    items(attempt.questions, key = { it.questionId }) { q -> ReviewCard(q, attempt.questions.size) }
                }
            }
        }
    }
}

@Composable
private fun ReviewCard(q: ReviewItem, count: Int) {
    val c = KTheme.colors
    val key = q.key
    KCard(Modifier.fillMaxWidth()) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(tr(R.string.take_question, "n" to q.position, "count" to count), style = MaterialTheme.typography.titleSmall, color = c.fg, modifier = Modifier.weight(1f))
            q.earned?.let { StatusChip(tr(R.string.review_earned, "earned" to points(it), "max" to points(q.points)), if (it >= q.points) Tone.Success else if (it > 0) Tone.Warning else Tone.Danger) }
        }
        Markdown(Answers.labelBlanks(q.promptMd, q.kind), Modifier.padding(vertical = 8.dp))
        val label = MaterialTheme.typography.labelMedium
        val body = MaterialTheme.typography.bodyMedium
        val chosen = stringResource(R.string.myReview_chosen)
        val right = stringResource(R.string.myReview_right)
        when (q.kind) {
            "single", "multiple" -> {
                val picked = if (q.kind == "single") listOf(Answers.text(q.answer)) else Answers.list(q.answer)
                q.choices.forEach { ch ->
                    val mine = ch.id in picked
                    val good = key != null && ch.id in key.correct
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(vertical = 2.dp)) {
                        Text(if (mine) "●" else "○", color = if (mine) c.primaryFg else c.fgSubtle)
                        Text(ch.text, style = body, color = c.fg, modifier = Modifier.weight(1f))
                        if (good) Icon(painterResource(R.drawable.ic_check), right, tint = c.successFg, modifier = Modifier.size(18.dp))
                    }
                }
            }
            "true_false" -> {
                val t = stringResource(R.string.take_true)
                val f = stringResource(R.string.take_false)
                ReviewLine(chosen, when (Answers.text(q.answer)) { "true" -> t; "false" -> f; else -> "" })
                key?.value?.let { ReviewLine(right, if (it) t else f, c.successFg) }
            }
            "numeric" -> {
                ReviewLine(chosen, Answers.text(q.answer))
                key?.number?.let { ReviewLine(right, if ((key.tolerance ?: 0.0) > 0) tr(R.string.myReview_tolerance, "number" to points(it), "tolerance" to points(key.tolerance ?: 0.0)) else points(it), c.successFg) }
            }
            "short_text", "essay", "code" -> {
                Text(chosen, style = label, color = c.fgMuted)
                Text(Answers.text(q.answer).ifEmpty { "—" }, style = if (q.kind == "code") body.copy(fontFamily = FontFamily.Monospace) else body, color = c.fg)
                if (key != null && key.accepted.isNotEmpty()) ReviewLine(right, key.accepted.joinToString(" · "), c.successFg)
            }
            "word_bag" -> {
                val words = q.words.associate { it.id to it.text }
                Answers.list(q.answer).forEachIndexed { i, w -> Text(tr(R.string.myReview_blank, "n" to i + 1, "word" to (words[w] ?: "—")), style = body, color = c.fg) }
                key?.blanks?.takeIf { it.isNotEmpty() }?.let { k ->
                    Text(right, style = label, color = c.fgMuted, modifier = Modifier.padding(top = 4.dp))
                    k.forEachIndexed { i, w -> Text(tr(R.string.myReview_blank, "n" to i + 1, "word" to (words[w] ?: "—")), style = body, color = c.successFg) }
                }
            }
            "cloze" -> {
                val given = Answers.list(q.answer)
                q.cloze.forEachIndexed { i, b ->
                    val g = given.getOrNull(i).orEmpty()
                    val shown = if (b.kind == "list") b.options.firstOrNull { it.id == g }?.text.orEmpty() else g
                    Text(tr(R.string.myReview_blank, "n" to i + 1, "word" to shown.ifEmpty { "—" }), style = body, color = c.fg)
                    key?.cloze?.getOrNull(i)?.let { k ->
                        val want = if (b.kind == "list") b.options.firstOrNull { it.id == k.correct }?.text.orEmpty() else k.accepted.joinToString(" · ")
                        if (want.isNotEmpty()) Text(tr(R.string.review_expected, "answer" to want), style = MaterialTheme.typography.bodySmall, color = c.successFg)
                    }
                }
            }
            "matching" -> {
                val resp = q.responses.associate { it.id to it.text }
                val mine = Answers.map(q.answer)
                q.premises.forEach { p ->
                    Text(tr(R.string.myReview_match, "premise" to p.text, "response" to (resp[mine[p.id]] ?: "—")), style = body, color = c.fg)
                    key?.pairs?.get(p.id)?.let { Text(tr(R.string.review_expected, "answer" to (resp[it] ?: "")), style = MaterialTheme.typography.bodySmall, color = c.successFg) }
                }
            }
            "ordering" -> {
                val items = q.items.associate { it.id to it.text }
                ReviewLine(stringResource(R.string.myReview_orderGiven), Answers.list(q.answer).mapIndexed { i, id -> "${i + 1}. ${items[id].orEmpty()}" }.joinToString("\n"))
                key?.order?.takeIf { it.isNotEmpty() }?.let { o -> ReviewLine(stringResource(R.string.myReview_orderRight), o.mapIndexed { i, id -> "${i + 1}. ${items[id].orEmpty()}" }.joinToString("\n"), c.successFg) }
            }
        }
        if (q.comment.isNotBlank()) {
            Text(stringResource(R.string.review_comment), style = label, color = c.fgMuted, modifier = Modifier.padding(top = 8.dp))
            Markdown(q.comment)
        }
    }
}

@Composable
private fun ReviewLine(head: String, text: String, tone: androidx.compose.ui.graphics.Color = KTheme.colors.fg) {
    Text(head, style = MaterialTheme.typography.labelMedium, color = KTheme.colors.fgMuted, modifier = Modifier.padding(top = 4.dp))
    Text(text.ifEmpty { "—" }, style = MaterialTheme.typography.bodyMedium, color = tone)
}
