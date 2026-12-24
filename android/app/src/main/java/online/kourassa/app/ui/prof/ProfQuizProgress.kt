package online.kourassa.app.ui.prof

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
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiJson
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.ClassDataApi
import online.kourassa.app.api.ProfQuiz
import online.kourassa.app.api.ProfQuizApi
import online.kourassa.app.api.QuizProgressList
import online.kourassa.app.api.QuizProgressRow
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.i18n.tr
import online.kourassa.app.realtime.RealtimeEvent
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
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private val PROGRESS_COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()
private const val EXTENSION_MAX = 480

private fun progressStateLabel(state: String) = when (state) {
    "in_progress" -> R.string.progress_state_in_progress
    "submitted" -> R.string.progress_state_submitted
    "grading" -> R.string.progress_state_grading
    "scored" -> R.string.progress_state_scored
    else -> R.string.progress_state_not_started
}

private fun progressStateTone(state: String) = when (state) {
    "in_progress" -> Tone.Brand
    "submitted", "scored" -> Tone.Success
    "grading" -> Tone.Warning
    else -> Tone.Neutral
}

/** `12:05` or `1:02:05`, in Latin digits (web clock). */
private fun clockText(ms: Long): String {
    val s = maxOf(0L, (ms + 999) / 1000)
    val h = s / 3600
    val m = (s % 3600) / 60
    val sec = s % 60
    return (if (h > 0) "$h:" else "") + (if (h > 0) "%02d".format(java.util.Locale.ROOT, m) else "$m") + ":" + "%02d".format(java.util.Locale.ROOT, sec)
}

/**
 * Merges a pushed row (only the fields it carries) into the list (web
 * mergeRow): a row of another attempt is taken only when it starts a new one
 * or is a later one.
 */
private fun mergePushed(list: QuizProgressList, data: JsonObject): QuizProgressList {
    val memberId = (data["member_id"] as? JsonPrimitive)?.contentOrNull ?: return list
    return list.copy(students = list.students.map { s ->
        if (s.memberId != memberId) return@map s
        val attemptId = (data["attempt_id"] as? JsonPrimitive)?.contentOrNull
        val state = (data["state"] as? JsonPrimitive)?.contentOrNull
        val attemptNo = (data["attempt_no"] as? JsonPrimitive)?.intOrNull
        val other = data.containsKey("attempt_id") && attemptId != s.attemptId
        val later = state == "in_progress" || (attemptNo != null && (s.attemptNo == null || attemptNo > s.attemptNo))
        if (other && !later) return@map s
        val fresh = other && state == "in_progress"
        val mine = ApiJson.encodeToJsonElement(QuizProgressRow.serializer(), s).jsonObject
        val merged = JsonObject(mine + data.filterKeys { it != "name" && it != "session_id" })
        val row = runCatching { ApiJson.decodeFromJsonElement(QuizProgressRow.serializer(), merged) }.getOrNull() ?: return@map s
        row.copy(name = s.name, attemptsUsed = s.attemptsUsed + if (fresh) 1 else 0)
    })
}

/**
 * A quiz's live progress (web QuizProgress.tsx): each student's state, the
 * questions answered and the time left (counted on the server's clock),
 * the submission time, extra time for one student, and the copy to review
 * or grade ([onAttempt], with the attempt's id). Pushed rows update it.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ProfQuizProgress(
    graph: AppGraph,
    klass: SchoolClass,
    quizId: String,
    onBack: () -> Unit,
    readOnly: Boolean = klass.archived || graph.session.account?.impersonating == true,
    onAttempt: ((String) -> Unit)? = null,
) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val api = remember(graph) { ClassDataApi(graph.http) }
    val zone = graph.session.account?.activeOrgTimezone
    var tick by remember(quizId) { mutableIntStateOf(0) }
    val quiz = rememberLoaded(klass.id, quizId) { graph.profQuizApi.quiz(klass.id, quizId) }
    val loaded = rememberLoaded(klass.id, quizId, refresh = tick) { api.quizProgress(klass.id, quizId) }
    var list by remember(quizId) { mutableStateOf<QuizProgressList?>(null) }
    var receivedAt by remember(quizId) { mutableLongStateOf(0L) }
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    var extending by remember(quizId) { mutableStateOf<String?>(null) }
    var failure by remember(quizId) { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember(quizId) { mutableStateOf<String?>(null) }
    LaunchedEffect(loaded.value) {
        loaded.value?.let { list = it; receivedAt = System.currentTimeMillis() }
    }
    // Attaches to the quiz's staff channel, then reads the list again (nothing pushed meanwhile is missed).
    LaunchedEffect(quizId) {
        graph.realtime.request("quiz.progress_watch", buildJsonObject { put("quiz_id", quizId) })
        tick++
    }
    LaunchedEffect(quizId) {
        graph.realtime.events.collect { e ->
            when {
                e is RealtimeEvent.Message && e.type == "attempt.progress" && e.topic == "assessment:$quizId:staff" -> { list = list?.let { mergePushed(it, e.data) } }
                e is RealtimeEvent.Reconnected || (e is RealtimeEvent.Resync && e.topic == "assessment:$quizId:staff") -> {
                    graph.realtime.request("quiz.progress_watch", buildJsonObject { put("quiz_id", quizId) })
                    tick++
                }
            }
        }
    }
    DisposableEffect(quizId) { onDispose { graph.scope.launch { graph.realtime.request("quiz.progress_leave", buildJsonObject { }, 5_000) } } }
    LaunchedEffect(Unit) {
        while (true) {
            delay(1_000)
            now = System.currentTimeMillis()
        }
    }
    Column(Modifier.fillMaxSize().testTag("prof-quiz-progress")) {
        BackHeader(stringResource(R.string.progress_title), quiz.value?.title ?: klass.title, onBack)
        LoadedContent(loaded) { _ ->
            val l = list ?: loaded.value ?: return@LoadedContent
            val offset = (Dates.parse(l.serverTime)?.time ?: receivedAt) - receivedAt
            val serverNow = now + offset
            val started = l.students.count { it.state == "in_progress" }
            val waiting = l.students.count { it.state == "not_started" }
            val doneCount = l.students.size - started - waiting
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                item(key = "head") {
                    Column(PROGRESS_COLUMN, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text(tr(R.string.progress_counts, "started" to started, "done" to doneCount, "waiting" to waiting), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
                        ErrorText.text(failure, ProfQuizApi.QUIZ_ERRORS)?.let { Banner(it, Tone.Danger, onDismiss = { failure = null }) }
                        notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
                    }
                }
                if (l.students.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.progress_empty), icon = R.drawable.ic_groups) }
                items(l.students, key = { it.memberId }) { row ->
                    ProgressRowCard(
                        row, quiz.value, serverNow, zone, readOnly, extending == row.memberId, PROGRESS_COLUMN,
                        onAttempt = onAttempt,
                        onOpenExtend = { extending = if (extending == row.memberId) null else row.memberId },
                    ) { added, text ->
                        scope.launch {
                            when (val r = graph.profQuizApi.setExtension(klass.id, quizId, row.memberId, row.extensionMinutes + added)) {
                                is ApiResult.Ok -> { extending = null; failure = null; notice = text; tick++ }
                                else -> failure = r
                            }
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ProgressRowCard(
    row: QuizProgressRow,
    quiz: ProfQuiz?,
    serverNow: Long,
    zone: String?,
    readOnly: Boolean,
    open: Boolean,
    modifier: Modifier,
    onAttempt: ((String) -> Unit)?,
    onOpenExtend: () -> Unit,
    onExtend: (Int, String) -> Unit,
) {
    val c = KTheme.colors
    val left = (Dates.parse(row.deadlineAt)?.time ?: serverNow) - serverNow
    val running = row.state == "in_progress" && left > 0
    val finished = row.state == "submitted" || row.state == "grading" || row.state == "scored"
    val extendable = !readOnly && quiz != null && (if (quiz.state == "open") !finished else running)
    var minutes by remember(row.memberId, open) { mutableStateOf("") }
    val parsed = online.kourassa.app.grade.Grader.numberOf(minutes)
    val added = parsed?.takeIf { it == Math.floor(it) && it >= 1 && row.extensionMinutes + it <= EXTENSION_MAX }?.toInt()
    KCard(modifier, contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp)) {
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(4.dp), itemVerticalAlignment = Alignment.CenterVertically) {
            Text(row.name, style = MaterialTheme.typography.titleSmall, color = c.fg)
            StatusChip(stringResource(progressStateLabel(row.state)), progressStateTone(row.state))
            if (row.questions != null && row.state == "in_progress") Text(tr(R.string.progress_answered, "answered" to (row.answered ?: 0), "questions" to row.questions), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            if (row.state == "in_progress") Text(clockText(left), style = MaterialTheme.typography.labelLarge, color = if (left <= 60_000) c.warningFg else c.fgMuted)
            if (finished) Dates.parse(row.submittedAt)?.let { Text(Dates.time(it, zone), style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
            if (row.extensionMinutes > 0) Text(tr(R.string.progress_extension, "minutes" to row.extensionMinutes), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            val attempt = row.attemptId
            if (finished && attempt != null && onAttempt != null) GhostButton(stringResource(if (row.state == "grading") R.string.progress_grade else R.string.progress_review), onClick = { onAttempt(attempt) })
            if (extendable && !open) SecondaryButton(stringResource(R.string.progress_extend), onClick = onOpenExtend)
        }
        if (open) {
            val done = tr(R.string.progress_extended, "name" to row.name, "minutes" to (added ?: 0))
            Column(Modifier.padding(top = 6.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    for (m in listOf(5, 10, 15)) GhostButton("+$m", onClick = { minutes = m.toString() })
                }
                KTextField(
                    minutes, { minutes = it.take(3) }, stringResource(R.string.progress_extendMinutes),
                    error = if (minutes.isNotEmpty() && added == null) tr(R.string.progress_extendInvalid, "max" to EXTENSION_MAX - row.extensionMinutes) else null,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    GhostButton(stringResource(R.string.common_cancel), onClick = onOpenExtend)
                    PrimaryButton(stringResource(R.string.progress_extendSubmit), onClick = { added?.let { onExtend(it, done) } }, enabled = added != null)
                }
            }
        }
    }
}
