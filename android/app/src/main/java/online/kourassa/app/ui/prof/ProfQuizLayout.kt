package online.kourassa.app.ui.prof

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.AuthoringApi
import online.kourassa.app.api.Choice
import online.kourassa.app.api.LayoutEntryIn
import online.kourassa.app.api.LayoutQuiz
import online.kourassa.app.api.PoolIn
import online.kourassa.app.api.ProfQuizApi
import online.kourassa.app.api.QuestionRow
import online.kourassa.app.grade.Grader
import online.kourassa.app.i18n.Strings
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Radii
import online.kourassa.app.ui.theme.Tone

// The quiz builder's questions (web pages/QuizQuestions.tsx, QuizPool.tsx,
// QuizBankPicker.tsx, QuizBankPanel.tsx; workspace/quiz-layout.ts): the
// hand-picked questions and the draws in one ordered list, then the course
// bank to add from. The professor edits the layout; the save replaces the
// stored one as a whole (PUT …/items).

private val LAYOUT_COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

internal data class LayoutCandidate(val questionId: String, val kind: String, val excerpt: String)

internal sealed interface LayoutEntry {
    val key: String

    data class Item(override val key: String, val questionId: String, val kind: String, val excerpt: String, val points: String) : LayoutEntry

    data class Pool(override val key: String, val title: String, val pick: String, val points: String, val candidates: List<LayoutCandidate>) : LayoutEntry
}

internal object QuizLayoutRules {
    const val QUIZ_ITEMS_MAX = 100
    const val POOLS_MAX = 20
    const val POOL_QUESTIONS_MAX = 200
    const val POOL_TITLE_MAX = 60
    const val DRAW_PICK = 3

    /** The stored layout: items and draws merged by position. */
    fun layoutOf(q: LayoutQuiz): List<LayoutEntry> {
        val all = q.items.map { it.position to (LayoutEntry.Item(it.questionId, it.questionId, it.kind, it.excerpt, QuestionRules.numText(it.points)) as LayoutEntry) } +
            q.pools.map { p -> p.position to LayoutEntry.Pool(p.id, p.title, p.pickCount.toString(), QuestionRules.numText(p.points), p.questions.map { LayoutCandidate(it.questionId, it.kind, it.excerpt) }) }
        return all.sortedBy { it.first }.map { it.second }
    }

    fun pointsOk(text: String): Boolean {
        val p = QuestionRules.numberOf(text) ?: return false
        return p > 0 && p <= 100 && Math.abs(p * 100 - Math.round(p * 100)) < 1e-6
    }

    /** A draw's size: a whole number from 1 to 100; null when it is not one. */
    fun pickOf(text: String): Int? {
        val n = QuestionRules.numberOf(text) ?: return null
        return if (n % 1.0 == 0.0 && n >= 1 && n <= 100) n.toInt() else null
    }

    /** empty, pick, points, title or null. */
    fun poolProblem(p: LayoutEntry.Pool): String? {
        if (p.candidates.isEmpty()) return "empty"
        val n = pickOf(p.pick)
        if (n == null || n > p.candidates.size) return "pick"
        if (!pointsOk(p.points)) return "points"
        if (p.title.trim().codePointCount(0, p.title.trim().length) > POOL_TITLE_MAX) return "title"
        return null
    }

    /** Fewer candidates than twice the draw: two attempts would barely differ. */
    fun poolAdvice(p: LayoutEntry.Pool): Boolean {
        val n = pickOf(p.pick) ?: return false
        return p.candidates.isNotEmpty() && p.candidates.size < 2 * n
    }

    fun perAttempt(entries: List<LayoutEntry>): Int = entries.sumOf { e -> (if (e is LayoutEntry.Pool) pickOf(e.pick) ?: 0 else 1).toInt() }

    fun totalPoints(entries: List<LayoutEntry>): Double {
        val sum = entries.sumOf {
            when (it) {
                is LayoutEntry.Item -> QuestionRules.numberOf(it.points) ?: 0.0
                is LayoutEntry.Pool -> (pickOf(it.pick) ?: 0) * (QuestionRules.numberOf(it.points) ?: 0.0)
            }
        }
        return Math.round(sum * 100) / 100.0
    }

    fun takenIds(entries: List<LayoutEntry>): Set<String> = entries.flatMap {
        when (it) {
            is LayoutEntry.Item -> listOf(it.questionId)
            is LayoutEntry.Pool -> it.candidates.map { c -> c.questionId }
        }
    }.toSet()

    fun poolCount(entries: List<LayoutEntry>) = entries.count { it is LayoutEntry.Pool }

    /** points, pool, tooMany or null. */
    fun layoutProblem(entries: List<LayoutEntry>): String? {
        for (e in entries) {
            when (e) {
                is LayoutEntry.Item -> if (!pointsOk(e.points)) return "points"
                is LayoutEntry.Pool -> poolProblem(e)?.let { return if (it == "points") "points" else "pool" }
            }
        }
        if (perAttempt(entries) > QUIZ_ITEMS_MAX || poolCount(entries) > POOLS_MAX) return "tooMany"
        return null
    }

    fun requestOf(entries: List<LayoutEntry>): List<LayoutEntryIn> = entries.map {
        when (it) {
            is LayoutEntry.Item -> LayoutEntryIn(questionId = it.questionId, points = QuestionRules.numberOf(it.points) ?: 0.0)
            is LayoutEntry.Pool -> LayoutEntryIn(pool = PoolIn(it.title.trim(), pickOf(it.pick) ?: 1, QuestionRules.numberOf(it.points) ?: 0.0, it.candidates.map { c -> c.questionId }))
        }
    }
}

/**
 * The quiz's questions and draws, edited as one layout with the course bank to add
 * from (the web's builder). Read only once the quiz is open or closed. [onAdded] after a save.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun QuizAddQuestions(graph: AppGraph, classId: String, quizId: String, courseId: String, onBack: () -> Unit, onAdded: () -> Unit) {
    val api = remember(graph) { AuthoringApi(graph.http) }
    val quiz = rememberLoaded(classId, quizId) { api.quizLayout(classId, quizId) }
    Column(Modifier.fillMaxSize().testTag("quiz-add-questions")) {
        BackHeader(stringResource(R.string.quizzes_questions), quiz.value?.title, onBack)
        LoadedContent(quiz) { q ->
            val editable = graph.session.account?.impersonating != true && (q.state == "draft" || q.state == "scheduled")
            LayoutEditor(api, classId, courseId, q, editable, onAdded)
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun LayoutEditor(api: AuthoringApi, classId: String, courseId: String, quiz: LayoutQuiz, editable: Boolean, onSaved: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var saved by remember(quiz.id) { mutableStateOf(QuizLayoutRules.layoutOf(quiz)) }
    var entries by remember(quiz.id) { mutableStateOf(saved) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var counter by remember { mutableIntStateOf(0) }
    val savedText = stringResource(R.string.quizzes_questionsSaved)
    val dirty = entries != saved
    val problem = QuizLayoutRules.layoutProblem(entries)
    val taken = QuizLayoutRules.takenIds(entries)
    val attempt = QuizLayoutRules.perAttempt(entries)
    val pools = QuizLayoutRules.poolCount(entries)
    val total = QuizLayoutRules.totalPoints(entries)
    val full = attempt >= QuizLayoutRules.QUIZ_ITEMS_MAX
    fun patch(key: String, f: (LayoutEntry) -> LayoutEntry) { entries = entries.map { if (it.key == key) f(it) else it } }
    fun addCandidates(key: String, fresh: List<LayoutCandidate>) {
        val used = QuizLayoutRules.takenIds(entries).toMutableSet()
        entries = entries.map { e ->
            if (e !is LayoutEntry.Pool || e.key != key) e
            else e.copy(candidates = (e.candidates + fresh.filter { used.add(it.questionId) }).take(QuizLayoutRules.POOL_QUESTIONS_MAX))
        }
    }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        item(key = "head") {
            Column(LAYOUT_COLUMN, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
                Text(tr(R.string.qbuild_countPts, "count" to entries.size, "points" to Grader.num(total)), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                if (entries.isEmpty()) Text(stringResource(R.string.quizzes_questionsEmpty), color = c.fgMuted)
            }
        }
        var poolNo = 0
        entries.forEachIndexed { i, e ->
            when (e) {
                is LayoutEntry.Item -> {
                    val n = i + 1
                    item(key = "i-${e.key}") {
                        KCard(LAYOUT_COLUMN, contentPadding = PaddingValues(12.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Text("$n.", style = MaterialTheme.typography.labelLarge, color = c.fgMuted)
                                Column(Modifier.weight(1f)) {
                                    Text(QuestionRules.excerptText(e.excerpt).ifEmpty { stringResource(R.string.questions_untitled) }, style = MaterialTheme.typography.bodyMedium, color = c.fg, maxLines = 2, overflow = TextOverflow.Ellipsis)
                                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                                        Text(stringResource(kindName(e.kind)), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                                        if (QuestionRules.isManual(e.kind)) StatusChip(stringResource(R.string.qbuild_row_manual), Tone.Warning)
                                    }
                                }
                                KTextField(
                                    e.points, { v -> patch(e.key) { (it as LayoutEntry.Item).copy(points = v.take(6)) } }, tr(R.string.quizzes_pointsOf, "n" to n), Modifier.width(92.dp),
                                    enabled = editable, error = if (!QuizLayoutRules.pointsOk(e.points)) "" else null,
                                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                                )
                            }
                            if (editable) RowMoves(
                                i, entries.size, 0, true,
                                tr(R.string.quizzes_up, "n" to n), tr(R.string.quizzes_down, "n" to n), tr(R.string.quizzes_remove, "n" to n),
                                onMove = { by -> entries = QuestionRules.move(entries, i, by) },
                                onRemove = { entries = entries.filterIndexed { k, _ -> k != i } },
                            )
                        }
                    }
                }
                is LayoutEntry.Pool -> {
                    val pn = poolNo + 1
                    item(key = "p-${e.key}") {
                        PoolCard(
                            api, courseId, e, i, pn, entries.size, editable, taken,
                            onChange = { next -> patch(e.key) { next } },
                            onAddCandidates = { fresh -> addCandidates(e.key, fresh) },
                            onMove = { by -> entries = QuestionRules.move(entries, i, by) },
                            onRemove = { entries = entries.filterIndexed { k, _ -> k != i } },
                        )
                    }
                    poolNo++
                }
            }
        }
        item(key = "foot") {
            Column(LAYOUT_COLUMN, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (editable || entries.isNotEmpty()) Text(trp(R.plurals.quizzes_totalPerAttempt, attempt, "points" to Grader.num(total)), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                if (editable) {
                    if (problem == "points") Banner(stringResource(R.string.quizzes_error_points), Tone.Danger)
                    if (problem == "tooMany") Banner(stringResource(if (pools > QuizLayoutRules.POOLS_MAX) R.string.quizzes_pool_error_tooManyPools else R.string.quizzes_error_tooManyItems), Tone.Danger)
                    ErrorText.text(failure, ProfQuizApi.QUIZ_ERRORS)?.let { Banner(it, Tone.Danger) }
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        SecondaryButton(stringResource(R.string.quizzes_pool_add), enabled = pools < QuizLayoutRules.POOLS_MAX, icon = R.drawable.ic_add, onClick = {
                            counter++
                            entries = entries + LayoutEntry.Pool("new-$counter", "", "1", "1", emptyList())
                        })
                        GhostButton(stringResource(R.string.common_cancel), enabled = dirty && !busy, onClick = { entries = saved })
                        PrimaryButton(stringResource(R.string.quizzes_saveQuestions), enabled = dirty && problem == null, loading = busy, onClick = {
                            busy = true
                            scope.launch {
                                when (val r = api.saveLayout(classId, quiz.id, QuizLayoutRules.requestOf(entries))) {
                                    is ApiResult.Ok -> {
                                        val next = QuizLayoutRules.layoutOf(r.value)
                                        saved = next
                                        entries = next
                                        failure = null
                                        notice = savedText
                                        onSaved()
                                    }
                                    else -> failure = r
                                }
                                busy = false
                            }
                        })
                    }
                }
            }
        }
        if (editable) item(key = "bank") {
            BankPicker(
                api, courseId, taken, full, LAYOUT_COLUMN,
                onAdd = { row -> entries = entries + LayoutEntry.Item(row.id, row.id, row.kind, row.excerpt, QuestionRules.numText(row.points)) },
                drawFull = pools >= QuizLayoutRules.POOLS_MAX,
                onDraw = { rows, tag ->
                    // "Tirer N au hasard": a draw of the tag's questions, three of them per attempt.
                    val candidates = rows.take(QuizLayoutRules.POOL_QUESTIONS_MAX).map { LayoutCandidate(it.id, it.kind, it.excerpt) }
                    counter++
                    entries = entries + LayoutEntry.Pool(
                        "new-$counter", firstChars(tag, QuizLayoutRules.POOL_TITLE_MAX),
                        minOf(QuizLayoutRules.DRAW_PICK, candidates.size).toString(), QuestionRules.numText(rows.firstOrNull()?.points ?: 1.0), candidates,
                    )
                    candidates.size
                },
            )
        }
    }
}

/** The first [n] characters of [s] (code points, as the server counts them). */
private fun firstChars(s: String, n: Int): String {
    val cps = s.codePoints().limit(n.toLong()).toArray()
    return String(cps, 0, cps.size)
}

@Composable
private fun PoolCard(
    api: AuthoringApi,
    courseId: String,
    pool: LayoutEntry.Pool,
    place: Int,
    n: Int,
    count: Int,
    editable: Boolean,
    taken: Set<String>,
    onChange: (LayoutEntry.Pool) -> Unit,
    onAddCandidates: (List<LayoutCandidate>) -> Unit,
    onMove: (Int) -> Unit,
    onRemove: () -> Unit,
) {
    val c = KTheme.colors
    var picking by remember { mutableStateOf(false) }
    val problem = QuizLayoutRules.poolProblem(pool)
    fun addRows(rows: List<QuestionRow>): Int {
        val room = QuizLayoutRules.POOL_QUESTIONS_MAX - pool.candidates.size
        val fresh = rows.take(maxOf(room, 0)).map { LayoutCandidate(it.id, it.kind, it.excerpt) }
        if (fresh.isNotEmpty()) onAddCandidates(fresh)
        return fresh.size
    }
    KCard(LAYOUT_COLUMN, contentPadding = PaddingValues(12.dp)) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("${place + 1}.", style = MaterialTheme.typography.labelLarge, color = c.fgMuted)
                StatusChip(stringResource(R.string.quizzes_pool_badge), Tone.Accent)
                Spacer(Modifier.weight(1f))
                if (editable) RowMoves(
                    place, count, 0, true,
                    tr(R.string.quizzes_pool_up, "n" to n), tr(R.string.quizzes_pool_down, "n" to n), tr(R.string.quizzes_pool_remove, "n" to n),
                    onMove = onMove, onRemove = onRemove,
                )
            }
            KTextField(pool.title, { onChange(pool.copy(title = it.replace(Regex("[\\r\\n]+"), " ").take(QuizLayoutRules.POOL_TITLE_MAX))) }, stringResource(R.string.quizzes_pool_title), hint = stringResource(R.string.quizzes_pool_titlePlaceholder), enabled = editable)
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.Bottom) {
                KTextField(
                    pool.pick, { onChange(pool.copy(pick = it.take(3))) }, stringResource(R.string.quizzes_pool_pick), Modifier.weight(1f), enabled = editable,
                    hint = trp(R.plurals.quizzes_pool_among, QuizLayoutRules.pickOf(pool.pick) ?: 1, "total" to pool.candidates.size),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                )
                KTextField(
                    pool.points, { onChange(pool.copy(points = it.take(6))) }, stringResource(R.string.quizzes_pool_points), Modifier.weight(1f), enabled = editable,
                    error = if (problem == "points") "" else null, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                )
            }
            if (editable && (problem == "pick" || problem == "empty")) {
                Text(
                    if (problem == "empty") stringResource(R.string.quizzes_pool_error_empty) else trp(R.plurals.quizzes_pool_error_pick, pool.candidates.size),
                    style = MaterialTheme.typography.bodySmall, color = c.dangerFg,
                )
            }
            if (QuizLayoutRules.poolAdvice(pool)) HintText(stringResource(R.string.quizzes_pool_advice))
            if (pool.candidates.isEmpty()) HintText(stringResource(R.string.quizzes_pool_candidatesEmpty))
            else {
                Text(stringResource(R.string.quizzes_pool_candidates), style = MaterialTheme.typography.labelLarge, color = c.fg)
                for (cand in pool.candidates) {
                    val text = QuestionRules.excerptText(cand.excerpt).ifEmpty { stringResource(R.string.questions_untitled) }
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(text, Modifier.weight(1f), style = MaterialTheme.typography.bodySmall, color = c.fg, maxLines = 2, overflow = TextOverflow.Ellipsis)
                        if (editable) IconAct(R.drawable.ic_close, tr(R.string.quizzes_pool_removeCandidate, "title" to text)) { onChange(pool.copy(candidates = pool.candidates.filter { it.questionId != cand.questionId })) }
                    }
                }
            }
            if (editable) {
                GhostButton(stringResource(if (picking) R.string.quizzes_pool_closePicker else R.string.quizzes_pool_openPicker), onClick = { picking = !picking })
                if (picking) BankPicker(
                    api, courseId, taken, pool.candidates.size >= QuizLayoutRules.POOL_QUESTIONS_MAX, Modifier.fillMaxWidth(),
                    onAdd = { row -> addRows(listOf(row)) },
                    onAddAll = { rows -> addRows(rows) },
                )
            }
        }
    }
}

/**
 * The course bank as a picker (web QuizBankPicker / QuizBankPanel): a tag filter, each question
 * not yet in the quiz with its add button; with a tag, [onAddAll] adds all its questions (a draw's
 * candidates) and [onDraw] makes a draw of them. Retired questions are never offered.
 */
@Composable
internal fun BankPicker(
    api: AuthoringApi,
    courseId: String,
    taken: Set<String>,
    full: Boolean,
    modifier: Modifier = Modifier,
    onAdd: (QuestionRow) -> Unit,
    onAddAll: ((List<QuestionRow>) -> Int)? = null,
    drawFull: Boolean = false,
    onDraw: ((List<QuestionRow>, String) -> Int)? = null,
) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val res = androidx.compose.ui.platform.LocalResources.current
    var tag by remember(courseId) { mutableStateOf("") }
    val first = rememberLoaded(courseId, tag) { api.bank(courseId, tag) }
    var more by remember(courseId, tag) { mutableStateOf<List<QuestionRow>>(emptyList()) }
    var next by remember(courseId, tag) { mutableStateOf<String?>(null) }
    var loadingMore by remember { mutableStateOf(false) }
    var adding by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    val noneTpl = stringResource(R.string.quizzes_pool_addedNone)
    val drawnTpl = stringResource(R.string.qbuild_bank_drawn)
    val drawNone = stringResource(R.string.qbuild_bank_drawNone)
    KCard(modifier, contentPadding = PaddingValues(12.dp)) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            SectionTitle(stringResource(R.string.quizzes_fromBank))
            LoadedContent(first) { page ->
                val cursor = next ?: page.next
                val rows = (page.questions + more).filter { it.id !in taken }
                val tags = page.tags
                AuthorSelect(
                    stringResource(R.string.questions_filter_tag),
                    listOf(Choice("", stringResource(R.string.questions_filter_allTags))) + tags.map { Choice(it, it) }, tag, true,
                ) { tag = it; notice = null; failure = null }
                notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
                ErrorText.text(failure)?.let { Banner(it, Tone.Danger) }
                if (tag.isNotEmpty() && (onAddAll != null || onDraw != null)) {
                    val pick = minOf(QuizLayoutRules.DRAW_PICK, maxOf(rows.size, 1))
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        val all = suspend {
                            // Every page of the tag, not only the ones on screen.
                            when (val r = api.wholeBank(courseId, tag)) {
                                is ApiResult.Ok -> r.value.filter { it.id !in taken }
                                else -> { failure = r; null }
                            }
                        }
                        if (onAddAll != null) SecondaryButton(stringResource(R.string.quizzes_pool_addTag), enabled = !full && !adding, onClick = {
                            adding = true
                            scope.launch {
                                all()?.let { list ->
                                    val n = onAddAll(list)
                                    notice = if (n > 0) Strings.fill(res.getQuantityString(R.plurals.quizzes_pool_addedTag, n), "count" to n, "tag" to tag) else Strings.fill(noneTpl, "tag" to tag)
                                }
                                adding = false
                            }
                        })
                        if (onDraw != null) SecondaryButton(tr(R.string.qbuild_bank_draw, "count" to pick), enabled = !drawFull && !adding && rows.isNotEmpty(), onClick = {
                            adding = true
                            scope.launch {
                                all()?.let { list ->
                                    val n = if (list.isNotEmpty()) onDraw(list, tag) else 0
                                    notice = if (n > 0) Strings.fill(drawnTpl, "count" to minOf(QuizLayoutRules.DRAW_PICK, n), "total" to n) else drawNone
                                }
                                adding = false
                            }
                        })
                    }
                }
                if (rows.isEmpty()) HintText(stringResource(R.string.quizzes_bankEmpty))
                for (q in rows) {
                    val text = QuestionRules.excerptText(q.excerpt).ifEmpty { stringResource(R.string.questions_untitled) }
                    Row(
                        Modifier.fillMaxWidth().background(c.surfaceSunken, Radii.Control).padding(start = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(Modifier.weight(1f).padding(vertical = 6.dp)) {
                            Text(text, style = MaterialTheme.typography.bodySmall, color = c.fg, maxLines = 2, overflow = TextOverflow.Ellipsis)
                            Text("${stringResource(kindName(q.kind))} · ${tr(R.string.questions_pointsValue, "points" to Grader.num(q.points))}", style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                        }
                        IconAct(R.drawable.ic_add, tr(R.string.quizzes_addOf, "title" to text), !full) { onAdd(q) }
                    }
                }
                if (cursor.isNotEmpty()) SecondaryButton(stringResource(R.string.orgs_loadMore), enabled = !loadingMore, onClick = {
                    loadingMore = true
                    scope.launch {
                        when (val r = api.bank(courseId, tag, cursor)) {
                            is ApiResult.Ok -> { more = more + r.value.questions; next = r.value.next }
                            else -> failure = r
                        }
                        loadingMore = false
                    }
                })
            }
        }
    }
}
