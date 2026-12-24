package online.kourassa.app.ui.prof

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.delay
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.Http
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.rememberLiveRefresh
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.ErrorState
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.Skeleton
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.kit.TonalButton
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

// A live lab's projector (web pages/LabProjector.tsx, "Projeter
// l'avancement"; read workspace/lab-live-api.ts projectionQuery): counts only,
// no name and no note (the room sees it). Each exercise handed in over the
// room, the requests waiting, the professor's message. Read again on every
// push of the lab's staff channel and every 30 s.

/** The projector's read: `title` is null for an exercise the students do not see yet. */
@Serializable
data class LabProjectionExercise(
    val id: String,
    val position: Int = 0,
    @SerialName("released_at") val releasedAt: String? = null,
    val title: String? = null,
    val answered: Int = 0,
)

@Serializable
data class LabProjectionMessage(val text: String = "", val at: String = "", val until: String = "")

@Serializable
data class LabProjection(
    @SerialName("lab_id") val labId: String = "",
    val title: String = "",
    val state: String = "draft",
    @SerialName("started_at") val startedAt: String? = null,
    val room: Int = 0,
    val exercises: List<LabProjectionExercise> = emptyList(),
    @SerialName("help_waiting") val helpWaiting: Int = 0,
    val message: LabProjectionMessage? = null,
    @SerialName("server_time") val serverTime: String = "",
)

/** GET /app/classes/{id}/labs/{lid}/projection. */
internal suspend fun labProjection(http: Http, classId: String, labId: String): ApiResult<LabProjection> {
    fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    return http.get("app/classes/${enc(classId)}/labs/${enc(labId)}/projection", LabProjection.serializer())
}

private val PROJECTOR_ERRORS = mapOf(
    "not_live" to R.string.labs_error_notLive,
    "lab_closed" to R.string.labs_error_closed,
    "lab_open" to R.string.labs_error_open,
)

/** Hides the system bars while [on] (the web's full screen), back on leaving. */
@Composable
private fun Immersive(on: Boolean) {
    val view = LocalView.current
    DisposableEffect(view, on) {
        var ctx = view.context
        while (ctx is android.content.ContextWrapper && ctx !is android.app.Activity) ctx = (ctx as android.content.ContextWrapper).baseContext
        val window = (ctx as? android.app.Activity)?.window
        val controller = window?.let { androidx.core.view.WindowCompat.getInsetsController(it, view) }
        if (on) {
            controller?.systemBarsBehavior = androidx.core.view.WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
            controller?.hide(androidx.core.view.WindowInsetsCompat.Type.systemBars())
        }
        onDispose { if (on) controller?.show(androidx.core.view.WindowInsetsCompat.Type.systemBars()) }
    }
}

/**
 * The lab's projector, full screen, the screen kept on: the room's count,
 * each exercise's progress (hidden ones locked), the help requests waiting
 * and the message to the room. Back leaves (the web's Quitter / Échap).
 */
@Composable
fun ProfLabProjector(graph: AppGraph, classId: String, labId: String, onBack: () -> Unit) {
    val c = KTheme.colors
    var poll by remember { mutableIntStateOf(0) }
    var full by rememberSaveable { mutableStateOf(false) }
    val live = rememberLiveRefresh(
        graph, "lab.help_updated", "lab.room_message", "lab.submission_updated", "lab.exercise_released", "lab.state_changed",
    )
    val p = rememberLoaded(classId, labId, refresh = live + poll) { labProjection(graph.http, classId, labId) }
    // The lab's staff channel (the web's watchGrid): attached on each connection,
    // again a moment later and on each poll, so a leave sent by the screen left
    // behind cannot detach it. The lab screen leaves it when it closes.
    LaunchedEffect(labId) {
        graph.realtime.connected.collect { up ->
            if (up) {
                val body = kotlinx.serialization.json.buildJsonObject { put("lab_id", kotlinx.serialization.json.JsonPrimitive(labId)) }
                graph.realtime.request("lab.grid_watch", body)
                delay(1_500)
                graph.realtime.request("lab.grid_watch", body)
            }
        }
    }
    // Inactivity and counts are computed on read: read again every 30 s, as the web's refetchInterval.
    LaunchedEffect(labId) {
        while (true) {
            delay(30_000)
            graph.realtime.request("lab.grid_watch", kotlinx.serialization.json.buildJsonObject { put("lab_id", kotlinx.serialization.json.JsonPrimitive(labId)) }, 5_000)
            poll++
        }
    }
    KeepScreenOn()
    Immersive(full)
    BackHandler(onBack = onBack)
    val x = p.value
    Column(Modifier.fillMaxSize().background(c.canvas).testTag("lab-projector")) {
        BackHeader(
            x?.title?.ifEmpty { null } ?: stringResource(R.string.lpage_live_project),
            x?.let { s ->
                listOfNotNull(trp(R.plurals.lpage_live_present, s.room), Dates.parse(s.startedAt)?.let { Dates.time(it, graph.session.account?.activeOrgTimezone) }).joinToString(" · ")
            },
            onBack,
        ) {
            TonalButton(stringResource(R.string.projector_fullscreen), onClick = { full = !full })
        }
        when {
            x == null && p.failure != null -> ErrorState(ErrorText.text(p.failure, PROJECTOR_ERRORS) ?: "", onRetry = p.reload)
            x == null -> Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(16.dp)) {
                repeat(3) { Skeleton(Modifier.fillMaxWidth(), height = 80.dp) }
            }
            else -> ProjectionBody(x)
        }
    }
}

@Composable
private fun ProjectionBody(p: LabProjection) {
    val c = KTheme.colors
    val column = Modifier.widthIn(max = 1100.dp).fillMaxWidth()
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        Column(
            column.verticalScroll(rememberScrollState()).padding(horizontal = 20.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            if (p.state == "open") StatusChip(stringResource(R.string.lpage_live_pill), Tone.Success)
            else Banner(stringResource(if (p.state == "closed") R.string.lpage_projector_closed else R.string.lpage_projector_draft), Tone.Neutral)
            p.message?.takeIf { it.text.isNotBlank() }?.let { m ->
                KCard(Modifier.fillMaxWidth()) {
                    Text(m.text, style = MaterialTheme.typography.titleLarge, color = c.fg)
                }
            }
            if (p.helpWaiting > 0) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    Icon(painterResource(R.drawable.ic_alert), contentDescription = null, tint = c.warningFg, modifier = Modifier.size(26.dp))
                    Text(trp(R.plurals.lpage_projector_help, p.helpWaiting), style = MaterialTheme.typography.titleLarge, color = c.fg)
                }
            }
            val steps = stringResource(R.string.lpage_live_steps_title)
            Column(Modifier.fillMaxWidth().semantics { contentDescription = steps }, verticalArrangement = Arrangement.spacedBy(14.dp)) {
                p.exercises.sortedBy { it.position }.forEachIndexed { i, e -> ExerciseRow(i + 1, e, p.room) }
            }
            if (p.exercises.isNotEmpty() && p.exercises.none { it.releasedAt != null }) {
                Text(stringResource(R.string.lpage_projector_waiting), style = MaterialTheme.typography.titleMedium, color = c.fgMuted)
            }
            if (p.exercises.isEmpty()) EmptyState(stringResource(R.string.lpage_projector_waiting), icon = R.drawable.ic_school)
        }
    }
}

@Composable
private fun ExerciseRow(n: Int, e: LabProjectionExercise, room: Int) {
    val c = KTheme.colors
    val open = e.releasedAt != null
    val pct = if (room > 0) (e.answered.toFloat() / room).coerceIn(0f, 1f) else 0f
    KCard(Modifier.fillMaxWidth().alpha(if (open) 1f else 0.7f), contentPadding = androidx.compose.foundation.layout.PaddingValues(18.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            Box(Modifier.size(44.dp).clip(RoundedCornerShape(10.dp)).background(c.surfaceSunken), contentAlignment = Alignment.Center) {
                Text("$n", style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold, color = c.fg)
            }
            Text(
                if (open) e.title.orEmpty() else stringResource(R.string.lpage_projector_hidden),
                Modifier.weight(1f),
                style = MaterialTheme.typography.titleLarge,
                fontWeight = FontWeight.SemiBold,
                color = if (open) c.fg else c.fgMuted,
            )
            if (open) Text("${e.answered} / $room", fontSize = 30.sp, fontWeight = FontWeight.Bold, color = c.fg)
            else Icon(painterResource(R.drawable.ic_visibility_off), contentDescription = null, tint = c.fgMuted, modifier = Modifier.size(26.dp))
        }
        if (open) {
            val label = tr(R.string.lpage_live_steps_progressLabel, "n" to n)
            val text = tr(R.string.lpage_live_steps_progressText, "done" to e.answered, "total" to room)
            Box(
                Modifier.padding(top = 12.dp).fillMaxWidth().height(12.dp).clip(RoundedCornerShape(50)).background(c.surfaceHover)
                    .semantics {
                        contentDescription = label
                        stateDescription = text
                        progressBarRangeInfo = ProgressBarRangeInfo(pct, 0f..1f)
                    },
            ) {
                Box(Modifier.fillMaxWidth(pct).height(12.dp).clip(RoundedCornerShape(50)).background(c.success))
            }
        }
    }
}
