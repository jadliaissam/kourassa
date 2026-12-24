package online.kourassa.app.ui.prof

import androidx.compose.foundation.clickable
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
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
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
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
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.AssessApi
import online.kourassa.app.api.ProfQuiz
import online.kourassa.app.api.ProfQuizApi
import online.kourassa.app.api.QuizSettings
import online.kourassa.app.api.ResultsStudent
import online.kourassa.app.api.ReviewQuestion
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.api.answerText
import online.kourassa.app.grade.Graded
import online.kourassa.app.grade.Grader
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.DangerButton
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.Segmented
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.markdown.Markdown
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone
import java.util.Date

private val COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

internal fun quizStateLabel(state: String) = when (state) {
    "scheduled" -> R.string.quizzes_state_scheduled
    "open" -> R.string.quizzes_state_open
    "closed" -> R.string.quizzes_state_closed
    else -> R.string.quizzes_state_draft
}

internal fun quizStateTone(state: String) = when (state) {
    "scheduled" -> Tone.Brand
    "open" -> Tone.Success
    "closed" -> Tone.Warning
    else -> Tone.Neutral
}

internal fun kindName(kind: String) = when (kind) {
    "cloze" -> R.string.questions_kind_cloze
    "code" -> R.string.questions_kind_code
    "essay" -> R.string.questions_kind_essay
    "matching" -> R.string.questions_kind_matching
    "multiple" -> R.string.questions_kind_multiple
    "numeric" -> R.string.questions_kind_numeric
    "ordering" -> R.string.questions_kind_ordering
    "short_text" -> R.string.questions_kind_short_text
    "true_false" -> R.string.questions_kind_true_false
    "word_bag" -> R.string.questions_kind_word_bag
    else -> R.string.questions_kind_single
}

/** The class's quizzes (web: the Quizzes tab). */
@Composable
fun ProfQuizzesTab(graph: AppGraph, klass: SchoolClass, live: Int, readOnly: Boolean) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val zone = graph.session.account?.activeOrgTimezone
    val list = rememberLoaded(klass.id, refresh = live) { graph.profQuizApi.quizzes(klass.id) }
    var open by rememberSaveable(klass.id) { mutableStateOf<String?>(null) }
    var creating by remember { mutableStateOf(false) }
    var title by remember { mutableStateOf("") }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    open?.let { id ->
        BackHandler { open = null; list.reload() }
        QuizScreen(graph, klass, id, live, readOnly, onBack = { open = null; list.reload() })
        return
    }
    LoadedContent(list) { quizzes ->
        online.kourassa.app.ui.kit.FabBox(if (!readOnly) stringResource(R.string.quizzes_newTitle) else null, { creating = true }) {
        LazyColumn(Modifier.fillMaxSize().testTag("prof-quizzes"), contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 96.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            if (quizzes.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.quizzes_empty), body = stringResource(R.string.quizzes_emptyHint), icon = R.drawable.ic_list) }
            if (quizzes.isNotEmpty()) item(key = "list") {
                online.kourassa.app.ui.kit.GroupCard(quizzes, COLUMN) { q ->
                    val window = listOfNotNull(Dates.parse(q.opensAt)?.let { Dates.dateTime(it, zone) }, Dates.parse(q.closesAt)?.let { Dates.dateTime(it, zone) }).joinToString(" → ")
                    val stats = q.stats?.let { s -> listOfNotNull("${s.submitted} / ${s.total}", s.average?.let { "${Grader.num(Grader.round2(it))} / 20" }).joinToString(" · ") }
                    val meta = listOfNotNull(window.ifEmpty { null }, trp(R.plurals.quizzes_summary, q.questions, "points" to Grader.num(q.maxPoints)), stats).joinToString(" · ")
                    val toGrade = q.stats?.toGrade ?: 0
                    online.kourassa.app.ui.kit.KRow(q.title, subtitle = meta, icon = R.drawable.ic_timer, tone = if (toGrade > 0) Tone.Brand else quizStateTone(q.state), onClick = { open = q.id }) {
                        if (toGrade > 0) StatusChip(trp(R.plurals.qgrader_toGrade, toGrade), Tone.Brand)
                        else StatusChip(stringResource(quizStateLabel(q.state)), quizStateTone(q.state))
                    }
                }
            }
        }
        }
    }
    if (creating) {
        AlertDialog(
            onDismissRequest = { creating = false },
            title = { Text(stringResource(R.string.quizzes_newTitle)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    ErrorText.text(failure, ProfQuizApi.QUIZ_ERRORS)?.let { Banner(it, Tone.Danger) }
                    KTextField(title, { title = it.take(200) }, stringResource(R.string.quizzes_field_title), hint = stringResource(R.string.quizzes_newPlaceholder))
                }
            },
            confirmButton = {
                PrimaryButton(stringResource(R.string.quizzes_new), enabled = title.isNotBlank(), onClick = {
                    scope.launch {
                        when (val r = graph.profQuizApi.create(klass.id, title.trim())) {
                            is ApiResult.Ok -> { creating = false; title = ""; failure = null; open = r.value.id }
                            else -> failure = r
                        }
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { creating = false }) },
            containerColor = c.surface,
        )
    }
}

private enum class QuizPart { Questions, Results }

/** One quiz: state actions, settings, its questions and its results. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun QuizScreen(graph: AppGraph, klass: SchoolClass, id: String, live: Int, readOnly: Boolean, onBack: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val zone = graph.session.account?.activeOrgTimezone
    val quiz = rememberLoaded(id, refresh = live) { graph.profQuizApi.quiz(klass.id, id) }
    val results = rememberLoaded(id, refresh = live) { graph.profQuizApi.results(klass.id, id) }
    var part by rememberSaveable(id) { mutableStateOf(QuizPart.Results) }
    var attempt by rememberSaveable(id) { mutableStateOf<String?>(null) }
    var queueQuestion by rememberSaveable(id) { mutableStateOf<String?>(null) }
    var watching by rememberSaveable(id) { mutableStateOf(false) }
    var layout by rememberSaveable(id) { mutableStateOf(false) }
    var settings by remember { mutableStateOf(false) }
    var confirm by remember { mutableStateOf<String?>(null) }
    var excusing by remember { mutableStateOf<ResultsStudent?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    val publishedText = stringResource(R.string.apage_published)
    attempt?.let { a ->
        BackHandler { attempt = null; results.reload() }
        AttemptScreen(graph, klass, id, a, readOnly, onBack = { attempt = null; results.reload() })
        return
    }
    if (watching) {
        BackHandler { watching = false }
        ProfQuizProgress(graph, klass, id, onBack = { watching = false; results.reload() }, onAttempt = { a -> watching = false; attempt = a })
        return
    }
    if (layout) {
        BackHandler { layout = false; quiz.reload() }
        QuizAddQuestions(graph, klass.id, id, klass.courseId, onBack = { layout = false; quiz.reload() }, onAdded = { quiz.reload() })
        return
    }
    queueQuestion?.let { qid ->
        BackHandler { queueQuestion = null; results.reload() }
        QuestionGrader(graph, klass, id, qid, readOnly, onBack = { queueQuestion = null; results.reload() })
        return
    }
    fun act(block: suspend () -> ApiResult<*>, done: String? = null) {
        scope.launch {
            val r = block()
            failure = if (r is ApiResult.Ok) null else r
            if (r is ApiResult.Ok) notice = done
            quiz.reload()
            results.reload()
        }
    }
    Column(Modifier.fillMaxSize().testTag("prof-quiz")) {
        BackHeader(quiz.value?.title ?: "", quiz.value?.let { trp(R.plurals.quizzes_summary, it.questions, "points" to Grader.num(it.maxPoints)) }, onBack) {
            if (!readOnly && quiz.value != null) online.kourassa.app.ui.kit.CircleIconButton(R.drawable.ic_settings, stringResource(R.string.quizzes_settings), { settings = true })
        }
        LoadedContent(quiz) { q ->
            Column(COLUMN.verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    StatusChip(stringResource(quizStateLabel(q.state)), quizStateTone(q.state))
                    val window = listOfNotNull(Dates.parse(q.opensAt)?.let { Dates.dateTime(it, zone) }, Dates.parse(q.closesAt)?.let { Dates.dateTime(it, zone) }).joinToString(" → ")
                    Text(window, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                }
                ErrorText.text(failure, ProfQuizApi.QUIZ_ERRORS + AssessApi.ASSIGNMENT_ERRORS)?.let { Banner(it, Tone.Danger) }
                notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
                if (!readOnly) {
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp), maxItemsInEachRow = 2) {
                        when (q.state) {
                            "draft" -> PrimaryButton(stringResource(R.string.quizzes_publish), onClick = { act({ graph.profQuizApi.transition(klass.id, id, "publish") }) }, modifier = Modifier.weight(1f))
                            "scheduled" -> SecondaryButton(stringResource(R.string.quizzes_unpublish), onClick = { act({ graph.profQuizApi.transition(klass.id, id, "unpublish") }) }, modifier = Modifier.weight(1f))
                            "open" -> SecondaryButton(stringResource(R.string.quizzes_close), onClick = { confirm = "close" }, modifier = Modifier.weight(1f))
                        }
                        if (q.state == "open" || q.state == "closed") SecondaryButton(stringResource(R.string.qres_publish), onClick = {
                            scope.launch {
                                when (val r = graph.assessApi.publish(klass.id, listOf(id))) {
                                    is ApiResult.Ok -> { failure = null; notice = publishedText }
                                    is ApiResult.HttpError -> if (r.code == "ungraded_work") confirm = "publish" else failure = r
                                    else -> failure = r
                                }
                            }
                        })
                        if (q.state == "open") SecondaryButton(stringResource(R.string.progress_title), onClick = { watching = true }, modifier = Modifier.weight(1f))
                        if (q.state == "draft") online.kourassa.app.ui.kit.DangerButton(stringResource(R.string.quizzes_delete), onClick = { confirm = "delete" }, modifier = Modifier.weight(1f))
                    }
                }
                Segmented(
                    listOf(QuizPart.Results to stringResource(R.string.qres_tab_results), QuizPart.Questions to tr(R.string.qres_tab_questions, "count" to q.items.size + q.pools.sumOf { it.pickCount })),
                    part, { part = it },
                )
                when (part) {
                    QuizPart.Questions -> {
                        if (q.state == "open") Text(stringResource(R.string.quizzes_lockedOpen), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        if (q.items.isEmpty() && q.pools.isEmpty()) Text(stringResource(R.string.quizzes_questionsEmpty), color = c.fgMuted)
                        if (!readOnly && (q.state == "draft" || q.state == "scheduled")) PrimaryButton(stringResource(R.string.quizzes_fromBank), onClick = { layout = true })
                        q.items.sortedBy { it.position }.forEachIndexed { i, it ->
                            // The redesign's question card: number and kind, the question, its points; remove at the end.
                            KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                                    Text(tr(R.string.take_question, "n" to (i + 1), "count" to q.items.size) + " · " + stringResource(kindName(it.kind)), Modifier.weight(1f), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                                    if (!readOnly && q.state == "draft") online.kourassa.app.ui.kit.CircleIconButton(R.drawable.ic_close, tr(R.string.quizzes_remove, "n" to (i + 1)), { act({ graph.profQuizApi.removeItem(klass.id, id, it.questionId) }) })
                                }
                                Text(it.excerpt, style = MaterialTheme.typography.titleSmall, color = c.fg, maxLines = 3)
                                Text("${Grader.num(it.points)} pts", style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 2.dp))
                            }
                        }
                        for (p in q.pools) {
                            KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
                                Text(p.title.ifEmpty { stringResource(R.string.review_poolUntitled) }, style = MaterialTheme.typography.titleSmall, color = c.fg)
                                Text("${p.pickCount} / ${p.questions.size} · ${Grader.num(p.points)} pts", style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                            }
                        }
                    }
                    QuizPart.Results -> ResultsPart(results.value, q, readOnly, onAttempt = { attempt = it }, onQuestion = { queueQuestion = it }, onExcuse = { excusing = it }, onUnexcuse = { s -> act({ graph.profQuizApi.unexcuse(klass.id, id, s.memberId) }) })
                }
            }
        }
    }
    val q = quiz.value
    if (settings && q != null) QuizSettingsDialog(graph, klass, q, zone, onDismiss = { settings = false }) { settings = false; quiz.reload() }
    confirm?.let { what ->
        AlertDialog(
            onDismissRequest = { confirm = null },
            title = { Text(when (what) { "delete" -> tr(R.string.quizzes_deleteTitle, "title" to (q?.title ?: "")); "publish" -> stringResource(R.string.qres_publishTitle); else -> stringResource(R.string.quizzes_close) }) },
            text = { if (what != "close") Text(stringResource(if (what == "delete") R.string.quizzes_deleteBody else R.string.apage_publish_confirmBody)) },
            confirmButton = {
                val go = {
                    confirm = null
                    when (what) {
                        "close" -> act({ graph.profQuizApi.transition(klass.id, id, "close") })
                        "publish" -> act({ graph.assessApi.publish(klass.id, listOf(id), true) }, publishedText)
                        else -> scope.launch { if (graph.profQuizApi.delete(klass.id, id) is ApiResult.Ok) onBack() }
                    }
                    Unit
                }
                if (what == "delete") DangerButton(stringResource(R.string.common_delete), onClick = go) else PrimaryButton(stringResource(if (what == "publish") R.string.gradebook_publish_confirmUngraded else R.string.quizzes_close), onClick = go)
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { confirm = null }) },
            containerColor = c.surface,
        )
    }
    excusing?.let { s ->
        var reason by remember(s.memberId) { mutableStateOf("") }
        AlertDialog(
            onDismissRequest = { excusing = null },
            title = { Text(tr(R.string.qres_excuseTitle, "name" to s.name)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(stringResource(R.string.qres_excuseDesc), color = c.fgMuted)
                    KTextField(reason, { reason = it.take(500) }, stringResource(R.string.gradebook_override_reason), singleLine = false)
                }
            },
            confirmButton = { PrimaryButton(stringResource(R.string.qres_excuse), enabled = reason.isNotBlank(), onClick = { excusing = null; act({ graph.profQuizApi.excuse(klass.id, id, s.memberId, reason.trim()) }) }) },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { excusing = null }) },
            containerColor = c.surface,
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ResultsPart(
    r: online.kourassa.app.api.QuizResults?,
    q: ProfQuiz,
    readOnly: Boolean,
    onAttempt: (String) -> Unit,
    onQuestion: (String) -> Unit,
    onExcuse: (ResultsStudent) -> Unit,
    onUnexcuse: (ResultsStudent) -> Unit,
) {
    val c = KTheme.colors
    if (r == null) return
    val k = r.kpis
    // The redesign: three figures (submitted, average, under 10), then the copies to grade as rows.
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        online.kourassa.app.ui.kit.StatTile("${k.submitted}/${k.total}", stringResource(R.string.qres_filter_submitted), Modifier.weight(1f), Tone.Brand)
        online.kourassa.app.ui.kit.StatTile(k.average?.let { Grader.num(Grader.round2(it)) } ?: "—", stringResource(R.string.qlist_average), Modifier.weight(1f))
        online.kourassa.app.ui.kit.StatTile(k.under10.toString(), stringResource(R.string.qres_kpi_under10), Modifier.weight(1f), Tone.Danger)
    }
    Text(
        listOfNotNull(
            if (k.absent > 0) trp(R.plurals.qres_kpi_absentPhone, k.absent) else stringResource(R.string.qres_kpi_noAbsent),
            k.median?.let { tr(R.string.qres_kpi_medianPhone, "median" to Grader.num(Grader.round2(it))) },
            if (q.stats?.published == true) stringResource(R.string.qres_phone_published) else stringResource(R.string.qres_phone_unpublished),
        ).joinToString(" · "),
        style = MaterialTheme.typography.bodySmall, color = c.fgMuted,
    )
    val manual = r.questions.filter { it.kind == "essay" || it.kind == "code" }
    if (manual.isNotEmpty() && !readOnly) {
        online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.qgrader_open), Modifier.padding(top = 4.dp))
        online.kourassa.app.ui.kit.GroupCard(manual) { m ->
            online.kourassa.app.ui.kit.KRow(tr(R.string.qres_success_question, "number" to m.position) + " · " + stringResource(kindName(m.kind)), icon = R.drawable.ic_grades, tone = Tone.Warning, onClick = { onQuestion(m.questionId) })
        }
    }
    val auto = r.questions.filter { it.correctRate != null }
    if (auto.isNotEmpty()) {
        online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.qres_success_title), Modifier.padding(top = 4.dp))
        KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
            for (x in auto.sortedBy { it.position }) {
                val rate = x.correctRate ?: 0.0
                Row(Modifier.fillMaxWidth().padding(vertical = 3.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text("Q${x.position}", style = MaterialTheme.typography.labelMedium, color = c.fgMuted, modifier = Modifier.widthIn(min = 36.dp))
                    androidx.compose.material3.LinearProgressIndicator(progress = { rate.toFloat().coerceIn(0f, 1f) }, modifier = Modifier.weight(1f), color = if (rate < 0.5) c.danger else c.primary, trackColor = c.surfaceSunken)
                    Text("${Math.round(rate * 100)} %", style = MaterialTheme.typography.labelMedium, color = c.fg)
                }
            }
        }
    }
    online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.qres_students_title), Modifier.padding(top = 4.dp))
    if (r.students.isEmpty()) Text(stringResource(R.string.qres_noMatch), color = c.fgMuted)
    else online.kourassa.app.ui.kit.GroupCard(r.students) { s ->
        Column(
            Modifier.fillMaxWidth()
                .then(if (s.attemptId != null) Modifier.clickable(onClickLabel = stringResource(R.string.qgrader_attempt)) { onAttempt(s.attemptId) } else Modifier)
                .padding(horizontal = 14.dp, vertical = 10.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                online.kourassa.app.ui.kit.Avatar(s.name, size = 36.dp)
                Column(Modifier.weight(1f)) {
                    Text(s.name, style = MaterialTheme.typography.titleSmall, color = c.fg)
                    Text(listOfNotNull(stringResource(resultStatus(s)), Dates.parse(s.submittedAt)?.let { Dates.dateTime(it, null) }).joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                }
                val grade = s.override ?: s.score
                Text(grade?.let { Grader.num(Grader.round2(it)) } ?: "—", style = MaterialTheme.typography.titleMedium, color = if ((grade ?: 20.0) < 10) c.dangerFg else c.fg)
            }
            if (!readOnly) {
                if (s.excused) GhostButton(stringResource(R.string.common_cancel) + " · " + stringResource(R.string.qres_status_excused), onClick = { onUnexcuse(s) })
                else if (s.status == "absent") GhostButton(stringResource(R.string.qres_excuse), onClick = { onExcuse(s) })
            }
        }
    }
}

private fun resultStatus(s: ResultsStudent) = when {
    s.excused -> R.string.qres_status_excused
    s.grading -> R.string.qres_status_grading
    s.status == "timed_out" -> R.string.qres_status_timedOut
    s.status == "submitted" -> R.string.qres_status_submitted
    else -> R.string.qres_status_absent
}

@Composable
private fun QuizSettingsDialog(graph: AppGraph, klass: SchoolClass, q: ProfQuiz, zone: String?, onDismiss: () -> Unit, onSaved: () -> Unit) {
    val scope = rememberCoroutineScope()
    var title by remember { mutableStateOf(q.title) }
    val o0 = Dates.parse(q.opensAt)?.let { wallClock(it, zone) } ?: wallClock(Date(System.currentTimeMillis() + 86_400_000L), zone)
    val c0 = Dates.parse(q.closesAt)?.let { wallClock(it, zone) } ?: wallClock(Date(System.currentTimeMillis() + 2 * 86_400_000L), zone)
    var od by remember { mutableStateOf(o0.first) }
    var ot by remember { mutableStateOf(if (q.opensAt != null) o0.second else "08:00") }
    var cd by remember { mutableStateOf(c0.first) }
    var ct by remember { mutableStateOf(if (q.closesAt != null) c0.second else "18:00") }
    var limit by remember { mutableStateOf(q.timeLimitMinutes?.toString().orEmpty()) }
    var attempts by remember { mutableStateOf(q.maxAttempts.toString()) }
    var sequential by remember { mutableStateOf(q.navigation == "sequential") }
    var shuffleQ by remember { mutableStateOf(q.shuffleQuestions) }
    var shuffleC by remember { mutableStateOf(q.shuffleChoices) }
    var policy by remember { mutableStateOf(q.scoringPolicy) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val tz = zone ?: java.util.TimeZone.getDefault().id
    val locked = q.state != "draft"
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.quizzes_settings)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                ErrorText.text(failure, ProfQuizApi.QUIZ_ERRORS)?.let { Banner(it, Tone.Danger) }
                if (locked) Text(stringResource(R.string.quizzes_lockedOpen), style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fgMuted)
                KTextField(title, { title = it.take(200) }, stringResource(R.string.quizzes_field_title))
                Text(tr(R.string.quizzes_field_opens, "zone" to tz), style = MaterialTheme.typography.labelMedium)
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    KTextField(od, { od = it.take(10) }, "YYYY-MM-DD", Modifier.weight(1f), enabled = !locked)
                    KTextField(ot, { ot = it.take(5) }, "HH:MM", Modifier.weight(1f), enabled = !locked)
                }
                Text(tr(R.string.quizzes_field_closes, "zone" to tz), style = MaterialTheme.typography.labelMedium)
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    KTextField(cd, { cd = it.take(10) }, "YYYY-MM-DD", Modifier.weight(1f))
                    KTextField(ct, { ct = it.take(5) }, "HH:MM", Modifier.weight(1f))
                }
                val num = KeyboardOptions(keyboardType = KeyboardType.Number)
                KTextField(limit, { limit = it.filter(Char::isDigit).take(3) }, stringResource(R.string.quizzes_field_limit), hint = stringResource(R.string.quizzes_field_limitHint), keyboardOptions = num, enabled = !locked)
                KTextField(attempts, { attempts = it.filter(Char::isDigit).take(2) }, stringResource(R.string.quizzes_field_attempts), keyboardOptions = num, enabled = !locked)
                Text(stringResource(R.string.quizzes_field_policy), style = MaterialTheme.typography.labelMedium)
                Segmented(listOf("best" to stringResource(R.string.quizzes_policy_best), "last" to stringResource(R.string.quizzes_policy_last), "average" to stringResource(R.string.quizzes_policy_average)), policy, { if (!locked) policy = it })
                SwitchRow(stringResource(R.string.quizzes_navigation_sequential), sequential, !locked) { sequential = it }
                SwitchRow(stringResource(R.string.quizzes_field_shuffleQuestions), shuffleQ, !locked) { shuffleQ = it }
                SwitchRow(stringResource(R.string.quizzes_field_shuffleChoices), shuffleC, !locked) { shuffleC = it }
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(R.string.common_save), enabled = title.isNotBlank(), onClick = {
                scope.launch {
                    val s = QuizSettings(
                        title.trim(), q.categoryId, "${od.trim()}T${ot.trim()}", "${cd.trim()}T${ct.trim()}",
                        limit.toIntOrNull(), attempts.toIntOrNull() ?: 1, policy, if (sequential) "sequential" else "free", shuffleQ, shuffleC, q.scoreRounding,
                    )
                    when (val r = graph.profQuizApi.saveSettings(klass.id, q.id, s)) {
                        is ApiResult.Ok -> onSaved()
                        else -> failure = r
                    }
                }
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

/** One student's attempt: each question with the answer, the points earned, and hand grading for essays and code. */
@Composable
private fun AttemptScreen(graph: AppGraph, klass: SchoolClass, quizId: String, attemptId: String, readOnly: Boolean, onBack: () -> Unit) {
    val c = KTheme.colors
    val loaded = rememberLoaded(attemptId) { graph.profQuizApi.attempt(klass.id, quizId, attemptId) }
    var review by remember(attemptId) { mutableStateOf<online.kourassa.app.api.AttemptReview?>(null) }
    val a = review ?: loaded.value
    Column(Modifier.fillMaxSize().testTag("prof-attempt")) {
        BackHeader(a?.name ?: "", a?.let { tr(R.string.review_attempt, "n" to it.attemptNo) }, onBack)
        LoadedContent(loaded) { _ ->
            val x = a ?: return@LoadedContent
            Column(COLUMN.verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(tr(R.string.review_score, "score" to Grader.num(Grader.round2(x.score)), "max" to Grader.num(x.maxPoints)), style = MaterialTheme.typography.titleLarge, color = c.fg)
                if (x.ungraded > 0) StatusChip(trp(R.plurals.review_ungraded, x.ungraded), Tone.Brand)
                for (qq in x.questions.sortedBy { it.position }) {
                    AnswerCard(graph, klass, quizId, attemptId, qq, readOnly) { review = it }
                }
            }
        }
    }
}

@Composable
private fun AnswerCard(graph: AppGraph, klass: SchoolClass, quizId: String, attemptId: String, q: ReviewQuestion, readOnly: Boolean, onSaved: (online.kourassa.app.api.AttemptReview) -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    KCard(Modifier.fillMaxWidth()) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(tr(R.string.qres_success_question, "number" to q.position), style = MaterialTheme.typography.labelLarge, color = c.fgMuted, modifier = Modifier.weight(1f))
            Text(tr(R.string.review_earned, "earned" to (q.earned?.let { Grader.num(Grader.round2(it)) } ?: "—"), "max" to Grader.num(q.points)), style = MaterialTheme.typography.labelLarge, color = c.fg)
        }
        Markdown(q.promptMd)
        Text(stringResource(R.string.qgrader_answer), style = MaterialTheme.typography.labelMedium, color = c.fgMuted, modifier = Modifier.padding(top = 8.dp))
        val text = answerText(q.answer, q.data.labels)
        if (text == null) Text(stringResource(R.string.review_noAnswer), color = c.fgMuted)
        else if (q.kind == "code") Text(text, style = MaterialTheme.typography.bodySmall.copy(fontFamily = androidx.compose.ui.text.font.FontFamily.Monospace), color = c.fg)
        else Text(text, color = c.fg)
        if (q.manual && !readOnly) {
            ErrorText.text(failure, ProfQuizApi.ANSWER_ERRORS)?.let { Banner(it, Tone.Danger) }
            val graded = Graded(q.grade?.points, q.grade?.comment.orEmpty(), q.grade?.rubricScores)
            var draft by remember(q.questionId, q.grade?.gradedAt) { mutableStateOf(Grader.initial(graded, null)) }
            val eval = Grader.evaluate(draft, graded, null, q.points)
            GradeForm(draft, null, q.points, eval, onChange = { draft = it.copy(touched = true) })
            PrimaryButton(stringResource(R.string.review_save), enabled = !eval.invalid && eval.total != null && !Grader.sameAsStored(eval, draft, graded), onClick = {
                scope.launch {
                    when (val r = graph.profQuizApi.gradeAnswer(klass.id, quizId, attemptId, q.questionId, Grader.body(eval, draft))) {
                        is ApiResult.Ok -> { failure = null; onSaved(r.value) }
                        else -> failure = r
                    }
                }
            })
        }
    }
}

/** All answers to one essay or code question, graded one after another (web: the question grader). */
@Composable
private fun QuestionGrader(graph: AppGraph, klass: SchoolClass, quizId: String, questionId: String, readOnly: Boolean, onBack: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val queue = rememberLoaded(questionId) { graph.profQuizApi.questionQueue(klass.id, quizId, questionId) }
    var index by rememberSaveable(questionId) { mutableIntStateOf(-1) }
    var grades by remember(questionId) { mutableStateOf<Map<String, online.kourassa.app.api.AnswerGrade?>>(emptyMap()) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    Column(Modifier.fillMaxSize().testTag("prof-qgrader")) {
        BackHeader(tr(R.string.qgrader_title, "kind" to stringResource(kindName(queue.value?.question?.kind ?: "essay"))), null, onBack)
        LoadedContent(queue) { qq ->
            val answers = qq.answers.filter { it.latest }
            if (answers.isEmpty()) { Text(stringResource(R.string.qgrader_empty), Modifier.padding(16.dp), color = c.fgMuted); return@LoadedContent }
            if (index < 0) index = answers.indexOfFirst { it.grade == null }.coerceAtLeast(0)
            val i = index.coerceIn(0, answers.lastIndex)
            val ans = answers[i]
            val stored = if (grades.containsKey(ans.attemptId)) grades[ans.attemptId] else ans.grade
            val graded = Graded(stored?.points, stored?.comment.orEmpty(), stored?.rubricScores)
            var draft by remember(ans.attemptId, stored?.gradedAt) { mutableStateOf(Grader.initial(graded, qq.rubric)) }
            val eval = Grader.evaluate(draft, graded, qq.rubric, ans.points)
            Column(COLUMN.verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                KCard(Modifier.fillMaxWidth()) { Markdown(qq.question.promptMd) }
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    GhostButton(stringResource(R.string.grader_prev), onClick = { index = (i - 1).mod(answers.size) })
                    Text(tr(R.string.grader_position, "n" to (i + 1), "total" to answers.size), Modifier.weight(1f), color = c.fgMuted)
                    GhostButton(stringResource(R.string.grader_next), onClick = { index = (i + 1).mod(answers.size) })
                }
                Text(ans.name, style = MaterialTheme.typography.titleLarge, color = c.fg)
                ErrorText.text(failure, ProfQuizApi.ANSWER_ERRORS)?.let { Banner(it, Tone.Danger) }
                KCard(Modifier.fillMaxWidth()) {
                    val text = ans.answer
                    if (text.isNullOrBlank()) Text(stringResource(R.string.review_noAnswer), color = c.fgMuted)
                    else if (qq.question.kind == "code") Text(text, style = MaterialTheme.typography.bodySmall.copy(fontFamily = androidx.compose.ui.text.font.FontFamily.Monospace), color = c.fg)
                    else Markdown(text)
                }
                if (!readOnly) {
                    GradeForm(draft, qq.rubric, ans.points, eval, onChange = { draft = it.copy(touched = true) })
                    PrimaryButton(stringResource(R.string.grader_saveNext), enabled = !eval.invalid && eval.total != null && !Grader.sameAsStored(eval, draft, graded), onClick = {
                        scope.launch {
                            when (val r = graph.profQuizApi.gradeAnswer(klass.id, quizId, ans.attemptId, questionId, Grader.body(eval, draft))) {
                                is ApiResult.Ok -> {
                                    failure = null
                                    grades = grades + (ans.attemptId to r.value.questions.firstOrNull { it.questionId == questionId }?.grade)
                                    val next = (1..answers.size).map { (i + it).mod(answers.size) }.firstOrNull { j -> val a = answers[j]; (if (grades.containsKey(a.attemptId)) grades[a.attemptId] else a.grade) == null }
                                    if (next != null) index = next
                                }
                                else -> failure = r
                            }
                        }
                    })
                }
            }
        }
    }
}
