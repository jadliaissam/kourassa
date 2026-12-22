package online.kourassa.app.ui.student

import androidx.compose.foundation.layout.heightIn
import androidx.compose.ui.unit.sp
import androidx.compose.ui.draw.clip
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.EngagementApi
import online.kourassa.app.api.Leaderboard
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Radii
import online.kourassa.app.ui.theme.Tone

private val KIND = mapOf(
    "attendance_present" to R.string.engagement_kind_attendance_present,
    "attendance_late" to R.string.engagement_kind_attendance_late,
    "quiz_submitted" to R.string.engagement_kind_quiz_submitted,
    "quiz_pass" to R.string.engagement_kind_quiz_pass,
    "lab_on_time" to R.string.engagement_kind_lab_on_time,
    "assignment_on_time" to R.string.engagement_kind_assignment_on_time,
    "material_done" to R.string.engagement_kind_material_done,
    "participation_plus" to R.string.engagement_kind_participation_plus,
    "participation_minus" to R.string.engagement_kind_participation_minus,
)

private val BADGE_NAME = mapOf(
    "first_checkin" to R.string.badge_name_first_checkin,
    "steady_5" to R.string.badge_name_steady_5,
    "quiz_ace" to R.string.badge_name_quiz_ace,
    "on_time_3" to R.string.badge_name_on_time_3,
    "reader" to R.string.badge_name_reader,
    "participant" to R.string.badge_name_participant,
)

private val BADGE_HINT = mapOf(
    "first_checkin" to R.string.badge_hint_first_checkin,
    "steady_5" to R.string.badge_hint_steady_5,
    "quiz_ace" to R.string.badge_hint_quiz_ace,
    "on_time_3" to R.string.badge_hint_on_time_3,
    "reader" to R.string.badge_hint_reader,
    "participant" to R.string.badge_hint_participant,
)

private val BOARD_ERRORS = mapOf("leaderboard_off" to R.string.leaderboard_error_off, "invalid_optin" to R.string.leaderboard_error_optin)

/** The student's points, badges and the leaderboard (web: "Mes points", "Mes badges", "Classement"). */
@Composable
fun PointsTab(graph: AppGraph, classId: String, zone: String?, live: Int, readOnly: Boolean) {
    val c = KTheme.colors
    val mine = rememberLoaded(classId, refresh = live) { graph.engagementApi.mine(classId) }
    val board = rememberLoaded(classId, refresh = live) { graph.engagementApi.leaderboard(classId) }
    LoadedContent(mine) { e ->
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            // The redesign: the total on a primary card, the breakdown in one card, badges as tiles.
            Column(Modifier.fillMaxWidth().clip(Radii.Hero).background(c.primary).padding(16.dp)) {
                Text(stringResource(R.string.engagement_mine_title), style = MaterialTheme.typography.labelMedium, color = c.fgOnBrand)
                Text(trp(R.plurals.engagement_total, e.total ?: 0), style = MaterialTheme.typography.displayMedium.copy(fontSize = 34.sp, lineHeight = 40.sp), color = c.fgOnBrand)
                Text(stringResource(R.string.engagement_mine_hint), style = MaterialTheme.typography.bodySmall, color = c.fgOnBrand, modifier = Modifier.padding(top = 2.dp))
            }
            val lines = e.breakdown.orEmpty().filter { it.count > 0 }
            if (lines.isEmpty()) {
                Text(stringResource(R.string.engagement_mine_empty), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
            } else {
                online.kourassa.app.ui.kit.GroupCard(lines, dividerStart = 14.dp) { l ->
                    Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).padding(horizontal = 14.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
                        Text(
                            (KIND[l.kind]?.let { stringResource(it) } ?: l.kind) + " · " + tr(R.string.engagement_line, "count" to l.count, "each" to l.each),
                            style = MaterialTheme.typography.bodyMedium.copy(fontSize = 13.sp),
                            color = c.fgMuted,
                            modifier = Modifier.weight(1f),
                        )
                        Text("${l.points}", style = MaterialTheme.typography.titleSmall, color = c.fg)
                    }
                }
            }
            online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.badges_title))
            val earned = e.badges.orEmpty().associateBy { it.badge }
            for (row in EngagementApi.BADGES.chunked(3)) {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    for (b in row) {
                        val got = earned[b]
                        online.kourassa.app.ui.kit.KCard(Modifier.weight(1f), contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 8.dp, vertical = 12.dp)) {
                            Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                online.kourassa.app.ui.kit.IconTile(R.drawable.ic_grades, if (got != null) Tone.Warning else Tone.Neutral)
                                Text(BADGE_NAME[b]?.let { stringResource(it) } ?: b, style = MaterialTheme.typography.titleSmall.copy(fontSize = 12.sp), color = if (got != null) c.fg else c.fgMuted, textAlign = androidx.compose.ui.text.style.TextAlign.Center)
                                Text(
                                    got?.let { g -> Dates.parse(g.earnedAt)?.let { tr(R.string.badges_earnedOn, "date" to Dates.shortDay(it, zone)) } } ?: (BADGE_HINT[b]?.let { stringResource(it) } ?: stringResource(R.string.badges_locked)),
                                    style = MaterialTheme.typography.labelSmall.copy(fontWeight = FontWeight.Normal),
                                    color = c.fgMuted,
                                    textAlign = androidx.compose.ui.text.style.TextAlign.Center,
                                )
                            }
                        }
                    }
                    repeat(3 - row.size) { androidx.compose.foundation.layout.Box(Modifier.weight(1f)) }
                }
            }
            board.value?.takeIf { it.enabled }?.let { b -> BoardCard(graph, classId, b, readOnly, onChanged = { board.reload() }) }
        }
    }
}

@Composable
private fun BoardCard(graph: AppGraph, classId: String, b: Leaderboard, readOnly: Boolean, onChanged: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    KCard(Modifier.fillMaxWidth()) {
        SectionTitle(stringResource(R.string.leaderboard_title))
        Text(stringResource(R.string.leaderboard_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        ErrorText.text(failure, BOARD_ERRORS)?.let { Banner(it, Tone.Danger, Modifier.padding(top = 8.dp)) }
        val joined = b.optedIn == true
        if (joined) {
            Row(Modifier.padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                b.rank?.let { Text(stringResource(R.string.leaderboard_rank) + " $it", style = MaterialTheme.typography.titleSmall, color = c.fg) }
                b.points?.let { Text(stringResource(R.string.leaderboard_yourPoints) + " $it", style = MaterialTheme.typography.titleSmall, color = c.fg) }
            }
            if (b.top.isNotEmpty()) {
                Text(stringResource(R.string.leaderboard_top), style = MaterialTheme.typography.labelMedium, color = c.fgMuted, modifier = Modifier.padding(top = 10.dp))
                for (r in b.top) {
                    Row(
                        Modifier.fillMaxWidth().background(if (r.me) c.primarySubtle else c.surface, Radii.Small).padding(horizontal = 8.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text("${r.rank}.", style = MaterialTheme.typography.labelLarge, color = c.fgMuted, modifier = Modifier.padding(end = 8.dp))
                        Text(r.name + if (r.me) " " + stringResource(R.string.leaderboard_me) else "", style = MaterialTheme.typography.bodyMedium, color = c.fg, modifier = Modifier.weight(1f))
                        Text("${r.points}", style = MaterialTheme.typography.titleSmall, color = c.fg)
                    }
                }
            }
        } else {
            Text(stringResource(R.string.leaderboard_notJoined), style = MaterialTheme.typography.bodyMedium, color = c.fg, modifier = Modifier.padding(top = 8.dp))
        }
        if (!readOnly) {
            val toggle: () -> Unit = {
                busy = true
                failure = null
                scope.launch {
                    val r = graph.engagementApi.setOptin(classId, !joined)
                    busy = false
                    if (r is ApiResult.Ok) onChanged() else failure = r
                }
            }
            if (joined) SecondaryButton(stringResource(R.string.leaderboard_leave), onClick = toggle, enabled = !busy, modifier = Modifier.padding(top = 10.dp))
            else PrimaryButton(stringResource(R.string.leaderboard_join), onClick = toggle, loading = busy, enabled = !busy, modifier = Modifier.padding(top = 10.dp))
        }
    }
}
