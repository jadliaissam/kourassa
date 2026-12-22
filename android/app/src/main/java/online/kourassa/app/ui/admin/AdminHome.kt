package online.kourassa.app.ui.admin

import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.AdminApi
import online.kourassa.app.api.AuditRow
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLiveRefresh
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.ListRow
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

internal val ADMIN_COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

/** One audit row: the action, who, where and when. */
@Composable
internal fun AuditLine(e: AuditRow) {
    // The redesign: the actor's initials, the action, then who, where and when.
    val who = e.actorName ?: e.actorEmail ?: stringResource(R.string.audit_anonymous)
    androidx.compose.foundation.layout.Row(
        Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        online.kourassa.app.ui.kit.Avatar(who, size = 36.dp)
        Column(Modifier.weight(1f)) {
            Text(e.action, style = MaterialTheme.typography.titleSmall, color = KTheme.colors.fg)
            Text(listOfNotNull(who, e.orgName, Dates.parse(e.at)?.let { Dates.dateTime(it, e.orgTimezone) }).joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fgMuted)
        }
        if (e.impersonatorId != null) StatusChip(stringResource(R.string.audit_family_impersonation), Tone.Warning)
    }
}

/** The console's home (web /admin): activity, system health, pending invites, storage and recent audit. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun AdminHomeScreen(graph: AppGraph, onAudit: () -> Unit) {
    val c = KTheme.colors
    val live = rememberLiveRefresh(graph, "admin.*")
    val home = rememberLoaded(Unit, refresh = live) { graph.adminApi.home() }
    LoadedContent(home) { h ->
        LazyColumn(Modifier.fillMaxSize().testTag("admin-home"), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            item(key = "activity") {
                Column(ADMIN_COLUMN, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    SectionTitle(stringResource(R.string.admin_home_activity_title))
                    val a = h.activity
                    val tiles = listOf(
                        R.string.admin_home_activity_orgs to a.orgs,
                        R.string.admin_home_activity_professors to a.professors,
                        R.string.admin_home_activity_seen to a.professorsSeenThisWeek,
                        R.string.admin_home_activity_students to a.students,
                        R.string.admin_home_activity_classes to a.classes,
                        R.string.admin_home_activity_sessions to a.sessionsThisWeek,
                        R.string.admin_home_activity_quizzes to a.quizzesOpen,
                        R.string.admin_home_activity_attempts to a.attemptsThisWeek,
                        R.string.admin_home_activity_publications to a.gradePublicationsThisWeek,
                        R.string.admin_home_activity_accepted to a.invitesAcceptedThisWeek,
                        R.string.admin_home_activity_noClass to a.professorsWithoutClass,
                    )
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp), maxItemsInEachRow = 2) {
                        for ((label, n) in tiles) online.kourassa.app.ui.kit.StatTile(n.toString(), stringResource(label), Modifier.weight(1f))
                    }
                }
            }
            item(key = "health") {
                KCard(ADMIN_COLUMN) {
                    SectionTitle(stringResource(R.string.admin_home_health_title))
                    val s = h.system
                    for ((label, v) in listOf(
                        stringResource(R.string.admin_home_health_revision) to s.revision.take(12),
                        stringResource(R.string.admin_home_health_ws) to s.wsConnections.toString(),
                        stringResource(R.string.admin_home_health_db) to AdminApi.size(s.storage.dbBytes),
                        stringResource(R.string.admin_home_health_files) to tr(R.string.admin_home_health_filesValue, "count" to s.storage.files, "size" to AdminApi.size(s.storage.fileBytes)),
                        stringResource(R.string.admin_home_health_backup) to (s.backup?.let { b -> tr(R.string.admin_home_health_backupAt, "at" to (Dates.parse(b.at)?.let { Dates.dateTime(it, null) } ?: ""), "size" to AdminApi.size(b.bytes)) } ?: stringResource(R.string.admin_home_health_backupNone)),
                    )) {
                        Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                            Text(label, Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
                            Text(v, style = MaterialTheme.typography.titleSmall, color = c.fg)
                        }
                    }
                }
            }
            item(key = "onboarding") {
                KCard(ADMIN_COLUMN, contentPadding = PaddingValues(vertical = 12.dp)) {
                    SectionTitle(stringResource(R.string.admin_home_onboarding_title), Modifier.padding(horizontal = 20.dp))
                    Text(
                        "${tr(R.string.admin_home_onboarding_pending, "count" to h.onboarding.pending)} · ${tr(R.string.admin_home_onboarding_expired, "count" to h.onboarding.expired)}",
                        Modifier.padding(horizontal = 20.dp), style = MaterialTheme.typography.bodySmall, color = c.fgMuted,
                    )
                    if (h.onboarding.invites.isEmpty()) Text(stringResource(R.string.admin_home_onboarding_empty), Modifier.padding(20.dp), color = c.fgMuted)
                    for (i in h.onboarding.invites) {
                        val at = Dates.parse(i.expiresAt)?.let { Dates.day(it, i.orgTimezone) } ?: ""
                        ListRow(i.email, subtitle = "${i.orgName} · ${tr(if (i.status == "expired") R.string.admin_home_onboarding_expiredOn else R.string.admin_home_onboarding_expiresOn, "at" to at)}")
                    }
                }
            }
            item(key = "storage") {
                KCard(ADMIN_COLUMN, contentPadding = PaddingValues(vertical = 12.dp)) {
                    SectionTitle(stringResource(R.string.admin_home_storage_title), Modifier.padding(horizontal = 20.dp))
                    val st = h.system.storage
                    if (st.topOrgs.isEmpty() && st.topProfessors.isEmpty()) Text(stringResource(R.string.admin_home_storage_empty), Modifier.padding(20.dp), color = c.fgMuted)
                    if (st.topOrgs.isNotEmpty()) Text(stringResource(R.string.admin_home_storage_orgs), Modifier.padding(horizontal = 20.dp, vertical = 4.dp), style = MaterialTheme.typography.labelLarge, color = c.fgMuted)
                    for (o in st.topOrgs) ListRow(o.orgName, subtitle = "${o.files} · ${AdminApi.size(o.bytes)}")
                    if (st.topProfessors.isNotEmpty()) Text(stringResource(R.string.admin_home_storage_professors), Modifier.padding(horizontal = 20.dp, vertical = 4.dp), style = MaterialTheme.typography.labelLarge, color = c.fgMuted)
                    for (p in st.topProfessors) ListRow(p.displayName, subtitle = "${p.files} · ${AdminApi.size(p.bytes)}")
                }
            }
            item(key = "audit") {
                KCard(ADMIN_COLUMN, contentPadding = PaddingValues(vertical = 12.dp)) {
                    SectionTitle(stringResource(R.string.admin_home_audit_title), Modifier.padding(horizontal = 20.dp))
                    for (e in h.audit.take(10)) AuditLine(e)
                    ListRow(stringResource(R.string.admin_home_audit_all), onClick = onAudit)
                }
            }
        }
    }
}
