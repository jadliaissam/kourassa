package online.kourassa.app.ui.prof

import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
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
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.Choice
import online.kourassa.app.api.ClassDataApi
import online.kourassa.app.api.NotFinishedStudent
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.api.SupportsItem
import online.kourassa.app.api.SupportsNode
import online.kourassa.app.api.SupportsOverview
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Avatar
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.DangerButton
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.FilterPill
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.ProgressRing
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionHeader
import online.kourassa.app.ui.kit.Segmented
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.student.Picker
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private val SUPPORTS_COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

/** What the students see for a node (web supports-release.ts Eff): its state, the date it carries, and whether a parent imposes it. */
private data class SupportsEff(val state: String, val opensAt: String?, val inherited: Boolean)

private fun stateRank(state: String) = when (state) {
    "visible" -> 0
    "scheduled" -> 1
    "after_item" -> 2
    else -> 3
}

/** web effective(): a node follows its parent when the parent is more restrictive, or opens later. */
private fun effectiveOf(node: SupportsNode, parent: SupportsEff?): SupportsEff {
    val own = SupportsEff(node.state, node.release.opensAt, false)
    if (parent == null) return own
    if (stateRank(parent.state) > stateRank(own.state)) return parent.copy(inherited = true)
    if (parent.state == "scheduled" && own.state == "scheduled" && (parent.opensAt ?: "") > (own.opensAt ?: "")) return parent.copy(inherited = true)
    return own
}

/** An item shows what its section or chapter shows (web itemEff). */
private fun itemEffOf(parent: SupportsEff) = parent.copy(inherited = parent.state != "visible")

/** The counts of the filter pills: sections and chapters by the state their students see (web tally). */
private fun tallyOf(sections: List<SupportsNode>): Map<String, Int> {
    val counts = mutableMapOf("all" to 0, "visible" to 0, "scheduled" to 0, "after_item" to 0, "hidden" to 0)
    for (s in sections) {
        val se = effectiveOf(s, null)
        counts["all"] = counts.getValue("all") + 1
        counts[se.state] = (counts[se.state] ?: 0) + 1
        for (ch in s.chapters) {
            val ce = effectiveOf(ch, se)
            counts["all"] = counts.getValue("all") + 1
            counts[ce.state] = (counts[ce.state] ?: 0) + 1
        }
    }
    return counts
}

private data class SupportsPrereq(val id: String, val title: String, val group: String)

/** The items a node can wait for (web prerequisitesFor): those of the open sections and chapters before it in reading order. */
private fun prerequisitesBefore(sections: List<SupportsNode>, nodeId: String): List<SupportsPrereq> {
    val out = mutableListOf<SupportsPrereq>()
    fun open(n: SupportsNode) = n.release.mode == "visible" || n.release.mode == "scheduled"
    for (s in sections) {
        for (n in listOf(s) + s.chapters) {
            if (n.id == nodeId) return out
            if (!open(n) || (n !== s && !open(s))) continue
            for (it in n.items) out += SupportsPrereq(it.id, it.title, n.title)
        }
    }
    return out
}

/** The schedule's quick dates from today's `YYYY-MM-DD` in the org's zone (web quickPicks): tomorrow, next Monday and in a week, at 8:00. */
private fun quickPicksFrom(today: String): List<Pair<String, String>> {
    val utc = java.util.TimeZone.getTimeZone("UTC")
    val fmt = java.text.SimpleDateFormat("yyyy-MM-dd", java.util.Locale.ROOT).apply { timeZone = utc }
    val base = runCatching { fmt.parse(today) }.getOrNull() ?: return emptyList()
    fun at(days: Int) = fmt.format(java.util.Date(base.time + days * 86_400_000L))
    val dow = java.util.Calendar.getInstance(utc).apply { time = base }.get(java.util.Calendar.DAY_OF_WEEK) - 1
    val toMonday = ((8 - dow) % 7).let { if (it == 0) 7 else it }
    val picks = mutableListOf("tomorrow" to at(1))
    if (toMonday != 1 && toMonday != 7) picks += "monday" to at(toMonday)
    picks += "week" to at(7)
    return picks
}

/** A release as the input that saves it again (the undo): mode, wall-clock date, prerequisite. */
private data class ReleaseInput(val mode: String, val date: String? = null, val prerequisite: String? = null)

private fun inputOf(node: SupportsNode, zone: String?): ReleaseInput {
    val r = node.release
    val date = Dates.parse(r.opensAt)?.let { val (d, t) = wallClock(it, zone); "${d}T$t" }
    return ReleaseInput(r.mode, date, r.prerequisiteItemId)
}

private fun kindText(kind: String) = when (kind) {
    "file" -> R.string.materials_kind_file
    "video" -> R.string.materials_kind_video
    "link" -> R.string.materials_kind_link
    else -> R.string.materials_kind_page
}

/** A release's saved outcome, as the web's toast says it (with the undo). */
private data class ReleaseDone(val node: SupportsNode, val input: ReleaseInput, val previous: ReleaseInput, val item: String?, val all: Boolean)

/**
 * The class's supports (web ClassMaterials.tsx, SupportsRelease.tsx,
 * SupportsNotFinished.tsx): the class's progress, the notify switch and
 * show / hide all, who has not finished anything, then each section and
 * chapter with its completion, what its students see, and a switch to make
 * it visible, hidden or scheduled (at a date in the org's zone, or after an
 * item). The items show how many students finished them.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ProfSupportsRelease(graph: AppGraph, klass: SchoolClass, readOnly: Boolean, onBack: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val api = remember(graph) { ClassDataApi(graph.http) }
    val zone = graph.session.account?.activeOrgTimezone
    val impersonating = graph.session.account?.impersonating == true
    val locked = readOnly || impersonating
    val data = rememberLoaded(klass.id) { api.supports(klass.id) }
    var filter by rememberSaveable(klass.id) { mutableStateOf("all") }
    val collapsed = remember(klass.id) { mutableStateListOf<String>() }
    var bulk by remember { mutableStateOf<String?>(null) }
    var scheduling by remember { mutableStateOf<SupportsNode?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var done by remember { mutableStateOf<ReleaseDone?>(null) }
    var bulkDone by remember { mutableStateOf<Pair<String, Int>?>(null) }
    var undone by remember { mutableStateOf(false) }
    var notifyBusy by remember { mutableStateOf<Boolean?>(null) }
    fun save(node: SupportsNode, input: ReleaseInput, item: String? = null, after: (Boolean) -> Unit = {}) {
        val previous = inputOf(node, zone)
        val kids = node.chapters.size + node.items.size + node.chapters.sumOf { it.items.size } > 0
        scope.launch {
            when (val r = api.setRelease(klass.id, node.id, input.mode, input.date, input.prerequisite)) {
                is ApiResult.Ok -> {
                    failure = null
                    undone = false
                    bulkDone = null
                    done = ReleaseDone(node, input, previous, item, kids && input.mode != "visible")
                    after(true)
                    data.reload()
                }
                else -> { failure = r; after(false) }
            }
        }
    }
    Column(Modifier.fillMaxSize().testTag("prof-supports")) {
        BackHeader(stringResource(R.string.materials_title), klass.title, onBack)
        LoadedContent(data) { o ->
            val counts = tallyOf(o.sections)
            val shown = o.sections.mapNotNull { s ->
                val se = effectiveOf(s, null)
                val own = filter == "all" || se.state == filter
                val chapters = s.chapters.map { it to effectiveOf(it, se) }.filter { (_, ce) -> own || filter == "all" || ce.state == filter }
                if (own || chapters.isNotEmpty()) Triple(s, se, chapters) else null
            }
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                item(key = "head") {
                    Column(SUPPORTS_COLUMN, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        if (locked) Banner(stringResource(if (impersonating) R.string.materials_readOnly_impersonation else R.string.materials_readOnly_archived), Tone.Neutral)
                        Text(stringResource(R.string.materials_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        if (data.failure != null) Text(stringResource(R.string.materials_stale), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        ErrorText.text(failure, ClassDataApi.RELEASE_ERRORS)?.let { Banner(it, Tone.Danger, onDismiss = { failure = null }) }
                        done?.let { d -> ReleaseNotice(d, undone, zone, onDismiss = { done = null }) { save(d.node, d.previous) { ok -> if (ok) { done = null; undone = true } } } }
                        if (undone) Banner(stringResource(R.string.materials_toast_undone), Tone.Neutral, onDismiss = { undone = false })
                        bulkDone?.let { (mode, n) ->
                            Banner(if (n == 0) stringResource(R.string.materials_bulk_unchanged) else trp(if (mode == "visible") R.plurals.materials_bulk_shown else R.plurals.materials_bulk_hidden, n), if (n == 0) Tone.Neutral else Tone.Success, onDismiss = { bulkDone = null })
                        }
                    }
                }
                item(key = "progress") { SupportsProgressCard(o, SUPPORTS_COLUMN) }
                item(key = "publication") {
                    KCard(SUPPORTS_COLUMN) {
                        SectionHeader(stringResource(R.string.materials_publication_title))
                        SwitchRow(stringResource(R.string.materials_notify_label), notifyBusy ?: o.notifyOnRelease, enabled = !locked && notifyBusy == null) { on ->
                            notifyBusy = on
                            scope.launch {
                                val r = api.setNotifyOnRelease(klass.id, on)
                                failure = if (r is ApiResult.Ok) null else r
                                notifyBusy = null
                                data.reload()
                            }
                        }
                        Text(stringResource(R.string.materials_notify_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                        Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            SecondaryButton(stringResource(R.string.materials_bulk_showAll), onClick = { bulk = "visible" }, modifier = Modifier.weight(1f), enabled = !locked && o.sections.isNotEmpty(), icon = R.drawable.ic_visibility)
                            SecondaryButton(stringResource(R.string.materials_bulk_hideAll), onClick = { bulk = "hidden" }, modifier = Modifier.weight(1f), enabled = !locked && o.sections.isNotEmpty(), icon = R.drawable.ic_visibility_off)
                        }
                    }
                }
                if ((counts["visible"] ?: 0) > 0 && o.notFinished.count > 0) {
                    item(key = "not-finished") { NotFinishedCard(api, klass, o.notFinished.count, SUPPORTS_COLUMN) }
                }
                if (o.sections.isEmpty()) {
                    item(key = "empty") { EmptyState(stringResource(R.string.materials_empty), icon = R.drawable.ic_book) }
                } else {
                    item(key = "filters") {
                        Row(SUPPORTS_COLUMN.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            val pills = listOfNotNull(
                                "all" to R.string.materials_filter_all,
                                "visible" to R.string.materials_filter_visible,
                                "scheduled" to R.string.materials_filter_scheduled,
                                if ((counts["after_item"] ?: 0) > 0) "after_item" to R.string.materials_filter_afterItem else null,
                                "hidden" to R.string.materials_filter_hidden,
                            )
                            for ((k, label) in pills) FilterPill("${stringResource(label)} ${counts[k] ?: 0}", filter == k, { filter = k })
                        }
                    }
                    if (shown.isEmpty()) item(key = "filter-empty") { EmptyState(stringResource(R.string.materials_filter_empty), icon = R.drawable.ic_book) }
                    items(shown, key = { it.first.id }) { (s, se, chapters) ->
                        val index = o.sections.indexOf(s) + 1
                        SectionCard(
                            s, se, index, chapters, o.students, zone, locked, collapsed, SUPPORTS_COLUMN,
                            onSet = { node, mode -> if (node.release.mode != mode) save(node, ReleaseInput(mode)) },
                            onSchedule = { scheduling = it },
                        )
                    }
                }
            }
            bulk?.let { mode ->
                val show = mode == "visible"
                AlertDialog(
                    onDismissRequest = { bulk = null },
                    title = { Text(stringResource(if (show) R.string.materials_bulk_showAll else R.string.materials_bulk_hideAll)) },
                    text = {
                        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Text(tr(if (show) R.string.materials_bulk_body_showAll else R.string.materials_bulk_body_hideAll, "students" to o.students))
                            if (show) Text(stringResource(if (o.notifyOnRelease) R.string.materials_bulk_notifyOn else R.string.materials_bulk_notifyOff), color = c.fgMuted)
                        }
                    },
                    confirmButton = {
                        val go = {
                            bulk = null
                            scope.launch {
                                when (val r = api.bulkRelease(klass.id, mode)) {
                                    is ApiResult.Ok -> { failure = null; done = null; bulkDone = mode to r.value.changed; data.reload() }
                                    else -> failure = r
                                }
                            }
                            Unit
                        }
                        if (show) PrimaryButton(stringResource(R.string.materials_bulk_confirm_show), onClick = go) else DangerButton(stringResource(R.string.materials_bulk_confirm_hide), onClick = go)
                    },
                    dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { bulk = null }) },
                    containerColor = c.surface,
                )
            }
            scheduling?.let { node ->
                ScheduleDialog(node, zone, prerequisitesBefore(o.sections, node.id), onDismiss = { scheduling = null }) { input, item ->
                    save(node, input, item) { ok -> if (ok) scheduling = null }
                }
            }
        }
    }
}

/** The saved release as the web's toast says it, with "Annuler" (the same PUT with the previous release). */
@Composable
private fun ReleaseNotice(d: ReleaseDone, undone: Boolean, zone: String?, onDismiss: () -> Unit, onUndo: () -> Unit) {
    val date = d.input.date?.let { wall ->
        val (day, time) = wall.split("T").let { it[0] to it.getOrElse(1) { "00:00" } }
        runCatching {
            java.text.SimpleDateFormat("yyyy-MM-dd HH:mm", java.util.Locale.ROOT).apply { timeZone = zone?.let { java.util.TimeZone.getTimeZone(it) } ?: java.util.TimeZone.getDefault() }.parse("$day $time")
        }.getOrNull()?.let { Dates.dateTime(it, zone) }
    }.orEmpty()
    val res = when (d.input.mode) {
        "visible" -> R.string.materials_toast_visible
        "hidden" -> if (d.all) R.string.materials_toast_hiddenAll else R.string.materials_toast_hidden
        "scheduled" -> if (d.all) R.string.materials_toast_scheduledAll else R.string.materials_toast_scheduled
        else -> if (d.all) R.string.materials_toast_after_itemAll else R.string.materials_toast_after_item
    }
    if (undone) return
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Banner(tr(res, "title" to d.node.title, "date" to date, "item" to d.item.orEmpty()), Tone.Success, onDismiss = onDismiss)
        GhostButton(stringResource(R.string.common_cancel), onClick = onUndo)
    }
}

/** The class's progress (web ProgressCard): a ring, done / possible, visible items, students, last activity. */
@Composable
private fun SupportsProgressCard(o: SupportsOverview, modifier: Modifier) {
    val c = KTheme.colors
    val p = o.progress
    KCard(modifier) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            ProgressRing(((p.percent ?: 0.0) / 100.0).toFloat(), p.percent?.let { "${Math.round(it)}%" } ?: "–", size = 64.dp, color = c.accent)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                Text(stringResource(R.string.materials_progressCard_title), style = MaterialTheme.typography.titleSmall, color = c.fg)
                if (p.percent == null) {
                    Text(stringResource(if (p.visibleItems == 0) R.string.materials_progressCard_nothingVisible else R.string.materials_progressCard_noStudents), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                } else {
                    Text(
                        listOf(
                            tr(R.string.materials_progressCard_done, "done" to p.done, "possible" to p.possible),
                            trp(R.plurals.materials_progressCard_visibleItems, p.visibleItems),
                            trp(R.plurals.materials_progressCard_students, o.students),
                        ).joinToString(" · "),
                        style = MaterialTheme.typography.bodySmall, color = c.fg,
                    )
                }
                p.lastActivityAt?.let { Text(tr(R.string.materials_progressCard_last, "when" to relativeTime(it)), style = MaterialTheme.typography.labelSmall, color = c.fgMuted) }
                Text(stringResource(R.string.materials_progress_hint), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
            }
        }
    }
}

/** The students who finished nothing the class sees (web SupportsNotFinished.tsx), read page by page once opened. */
@Composable
private fun NotFinishedCard(api: ClassDataApi, klass: SchoolClass, count: Int, modifier: Modifier) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var open by remember { mutableStateOf(false) }
    val students = remember { mutableStateListOf<NotFinishedStudent>() }
    var next by remember { mutableStateOf<String?>(null) }
    var loading by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    fun load(cursor: String) {
        loading = true
        scope.launch {
            when (val r = api.notFinished(klass.id, cursor)) {
                is ApiResult.Ok -> { if (cursor.isEmpty()) students.clear(); students += r.value.students; next = r.value.next; failure = null }
                else -> failure = r
            }
            loading = false
        }
    }
    KCard(modifier) {
        SectionHeader(stringResource(R.string.materials_notFinished_title))
        Text(trp(R.plurals.materials_notFinished_summary, count), style = MaterialTheme.typography.bodyMedium, color = c.fg)
        Text(stringResource(R.string.materials_notFinished_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        SecondaryButton(stringResource(if (open) R.string.materials_notFinished_hide else R.string.materials_notFinished_show), onClick = {
            open = !open
            if (open && students.isEmpty()) load("")
        }, modifier = Modifier.padding(top = 8.dp))
        if (open) {
            ErrorText.text(failure)?.let { Banner(it, Tone.Danger, Modifier.padding(top = 8.dp)) }
            for (s in students) {
                Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Avatar(s.displayName, size = 32.dp)
                    Column(Modifier.weight(1f)) {
                        Text(s.displayName, style = MaterialTheme.typography.bodyMedium, color = c.fg)
                        Text(s.email, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    }
                }
            }
            val more = next
            if (!more.isNullOrEmpty()) SecondaryButton(stringResource(R.string.pagination_showMore), onClick = { if (!loading) load(more) }, enabled = !loading)
        }
    }
}

/** The status pill of a node or an item (web pillOf): text and tone. */
@Composable
private fun EffPill(e: SupportsEff, zone: String?) {
    val date = Dates.parse(e.opensAt)?.let { Dates.dateTime(it, zone) }
    when (e.state) {
        "visible" -> StatusChip(stringResource(R.string.materials_status_visible), Tone.Success)
        "hidden" -> StatusChip(stringResource(R.string.materials_status_hidden), Tone.Neutral)
        "after_item" -> StatusChip(stringResource(R.string.materials_status_afterItem), Tone.Warning)
        else -> StatusChip(if (date != null) tr(R.string.materials_status_opens, "date" to date) else stringResource(R.string.materials_status_scheduled), Tone.Accent)
    }
}

/** The saved after-item rule as a sentence (web nodeRule), or null. */
@Composable
private fun ruleText(node: SupportsNode, zone: String?): String? {
    if (node.release.mode != "after_item") return null
    val title = node.release.prerequisiteTitle.orEmpty()
    val date = Dates.parse(node.release.opensAt)?.let { Dates.dateTime(it, zone) }
    return if (date != null) tr(R.string.materials_rule_afterItemDate, "title" to title, "date" to date) else tr(R.string.materials_rule_afterItem, "title" to title)
}

/** How many students finished a node: "n / students terminé", or a dash before any tracking. */
@Composable
private fun completionText(node: SupportsNode, completed: Int?, students: Int): String =
    if (node.donePct == null || completed == null) "—" else tr(R.string.materials_progress_done, "done" to completed, "total" to students)

/** The three-way switch of a section or chapter (web VisibilityControl): visible, scheduled (opens the form), hidden. */
@Composable
private fun VisibilitySwitch(node: SupportsNode, locked: Boolean, onSet: (String) -> Unit, onSchedule: () -> Unit) {
    if (locked) return
    val on = when (node.release.mode) { "visible" -> "visible"; "hidden" -> "hidden"; else -> "scheduled" }
    Segmented(
        listOf("visible" to stringResource(R.string.materials_legend_visible), "scheduled" to stringResource(R.string.materials_legend_scheduled), "hidden" to stringResource(R.string.materials_legend_hidden)),
        on, { if (it == "scheduled") onSchedule() else onSet(it) }, Modifier.padding(top = 8.dp),
    )
}

@Composable
private fun SectionCard(
    s: SupportsNode,
    eff: SupportsEff,
    index: Int,
    chapters: List<Pair<SupportsNode, SupportsEff>>,
    students: Int,
    zone: String?,
    locked: Boolean,
    collapsed: MutableList<String>,
    modifier: Modifier,
    onSet: (SupportsNode, String) -> Unit,
    onSchedule: (SupportsNode) -> Unit,
) {
    val c = KTheme.colors
    val open = s.id !in collapsed
    val all = s.items.size + s.chapters.sumOf { it.items.size }
    val hasKids = s.items.size + s.chapters.size > 0
    KCard(modifier) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            StatusChip(index.toString(), Tone.Neutral, decorative = true)
            Column(Modifier.weight(1f)) {
                Text(s.title, style = MaterialTheme.typography.titleSmall, color = if (eff.state == "visible") c.fg else c.fgMuted)
                Text(trp(R.plurals.materials_meta_chapters, s.chapters.size) + " · " + trp(R.plurals.materials_meta_items, all), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
            EffPill(eff, zone)
        }
        Row(Modifier.padding(top = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(completionText(s, s.subtreeCompletedStudents ?: s.completedStudents, students), Modifier.weight(1f), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
            GhostButton(tr(if (open) R.string.materials_collapse else R.string.materials_expand, "title" to s.title), onClick = { if (open) collapsed += s.id else collapsed -= s.id })
        }
        VisibilitySwitch(s, locked, { onSet(s, it) }, { onSchedule(s) })
        if (open) {
            val note = if (!hasKids) null else when (eff.state) { "hidden" -> R.string.materials_note_hidden; "scheduled" -> R.string.materials_note_scheduled; else -> null }
            if (note != null) {
                val date = Dates.parse(eff.opensAt)?.let { Dates.dateTime(it, zone) }.orEmpty()
                Banner(tr(note, "date" to date), if (eff.state == "scheduled") Tone.Warning else Tone.Neutral, Modifier.padding(top = 8.dp))
            }
            ruleText(s, zone)?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 6.dp)) }
            if (s.items.isNotEmpty()) {
                Text(stringResource(R.string.materials_items_section).uppercase(), style = MaterialTheme.typography.labelSmall, color = c.fgMuted, modifier = Modifier.padding(top = 10.dp))
                ItemsList(s.items, itemEffOf(eff), students, zone)
            }
            for ((ch, ce) in chapters) ChapterBlock(ch, ce, students, zone, locked, collapsed, onSet, onSchedule)
            if (!hasKids) Text(stringResource(R.string.materials_empty_section), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 8.dp))
        }
    }
}

@Composable
private fun ChapterBlock(
    ch: SupportsNode,
    eff: SupportsEff,
    students: Int,
    zone: String?,
    locked: Boolean,
    collapsed: MutableList<String>,
    onSet: (SupportsNode, String) -> Unit,
    onSchedule: (SupportsNode) -> Unit,
) {
    val c = KTheme.colors
    val open = ch.id !in collapsed
    Column(
        Modifier.fillMaxWidth().padding(top = 10.dp)
            .background(c.surfaceSunken, online.kourassa.app.ui.theme.Radii.Tile)
            .padding(12.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Column(Modifier.weight(1f)) {
                Text(ch.title, style = MaterialTheme.typography.bodyMedium, color = if (eff.state == "visible") c.fg else c.fgMuted)
                Text(if (ch.items.isNotEmpty()) trp(R.plurals.materials_meta_items, ch.items.size) else stringResource(R.string.materials_meta_none), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
            EffPill(eff, zone)
        }
        Row(Modifier.padding(top = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(completionText(ch, ch.completedStudents, students), Modifier.weight(1f), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
            if (ch.items.isNotEmpty()) GhostButton(tr(if (open) R.string.materials_collapse else R.string.materials_expand, "title" to ch.title), onClick = { if (open) collapsed += ch.id else collapsed -= ch.id })
        }
        ch.donePct?.let { LinearProgressIndicator(progress = { (it / 100.0).toFloat() }, modifier = Modifier.fillMaxWidth().padding(top = 4.dp), color = if (eff.state == "visible") c.success else c.accent, trackColor = c.surface) }
        VisibilitySwitch(ch, locked, { onSet(ch, it) }, { onSchedule(ch) })
        ruleText(ch, zone)?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 6.dp)) }
        if (open && ch.items.isNotEmpty()) ItemsList(ch.items, itemEffOf(eff), students, zone)
        if (ch.items.isEmpty() && !locked) Text(stringResource(R.string.materials_empty_chapter), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 6.dp))
    }
}

/** The items of a section or chapter, read-only: kind, how many finished, last done, and the parent's state (web ItemRow). */
@Composable
private fun ItemsList(items: List<SupportsItem>, eff: SupportsEff, students: Int, zone: String?) {
    val c = KTheme.colors
    for (it in items) {
        Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Column(Modifier.weight(1f)) {
                Text(it.title, style = MaterialTheme.typography.bodyMedium, color = if (eff.state == "visible") c.fg else c.fgMuted)
                val sub = listOfNotNull(
                    stringResource(kindText(it.kind)),
                    tr(R.string.materials_progress_done, "done" to it.done, "total" to students),
                    it.lastDoneAt?.let { at -> tr(R.string.materials_lastDone, "when" to relativeTime(at)) },
                ).joinToString(" · ")
                Text(sub, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
            it.donePct?.let { p -> Text("${Math.round(p)} %", style = MaterialTheme.typography.labelMedium, color = c.fg) }
            EffPill(eff, zone)
        }
    }
}

/** The schedule form (web SchedulePanel): a date and time with quick picks, or after an item with an optional "not before". */
@Composable
private fun ScheduleDialog(node: SupportsNode, zone: String?, prerequisites: List<SupportsPrereq>, onDismiss: () -> Unit, onSave: (ReleaseInput, String?) -> Unit) {
    val c = KTheme.colors
    val r = node.release
    val saved = Dates.parse(r.opensAt)?.let { wallClock(it, zone) }
    val picks = quickPicksFrom(wallClock(java.util.Date(), zone).first)
    var tab by remember(node.id) { mutableStateOf(if (r.mode == "after_item") "after" else "date") }
    var date by remember(node.id) { mutableStateOf(if (r.mode == "scheduled" && saved != null) saved.first else picks.firstOrNull()?.second.orEmpty()) }
    var time by remember(node.id) { mutableStateOf(if (r.mode == "scheduled" && saved != null) saved.second else "08:00") }
    var notBefore by remember(node.id) { mutableStateOf(if (r.mode == "after_item" && saved != null) "${saved.first}T${saved.second}" else "") }
    var prereq by remember(node.id) { mutableStateOf(r.prerequisiteItemId.orEmpty()) }
    val options = prerequisites.map { Choice(it.id, "${it.title} · ${it.group}") }.toMutableList()
    if (r.prerequisiteItemId != null && options.none { it.id == r.prerequisiteItemId }) options.add(0, Choice(r.prerequisiteItemId, r.prerequisiteTitle.orEmpty()))
    val wallOk = Regex("""\d{4}-\d{2}-\d{2}""").matches(date.trim()) && Regex("""\d{2}:\d{2}""").matches(time.trim())
    val ready = if (tab == "date") wallOk else prereq.isNotEmpty()
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.materials_sched_title)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(tr(R.string.materials_sched_hint, "title" to node.title), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                Segmented(listOf("date" to stringResource(R.string.materials_sched_byDate), "after" to stringResource(R.string.materials_mode_afterItem)), tab, { tab = it })
                if (tab == "date") {
                    Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        for ((key, day) in picks) {
                            val label = when (key) { "tomorrow" -> R.string.materials_sched_quick_tomorrow; "monday" -> R.string.materials_sched_quick_monday; else -> R.string.materials_sched_quick_week }
                            FilterPill(stringResource(label), date == day && time == "08:00", { date = day; time = "08:00" })
                        }
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        KTextField(date, { date = it.take(10) }, stringResource(R.string.materials_sched_date), Modifier.weight(1f), hint = "YYYY-MM-DD")
                        KTextField(time, { time = it.take(5) }, stringResource(R.string.materials_sched_time), Modifier.weight(1f), hint = "HH:MM")
                    }
                    Text(tr(R.string.materials_sched_zone, "zone" to (zone ?: java.util.TimeZone.getDefault().id)), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                } else {
                    Picker(stringResource(R.string.materials_prerequisite), options, prereq, stringResource(R.string.materials_prerequisite_placeholder), enabled = true) { prereq = it }
                    if (options.isEmpty()) Text(stringResource(R.string.materials_prerequisite_none), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    KTextField(notBefore, { notBefore = it.take(16) }, tr(R.string.materials_notBefore, "zone" to (zone ?: java.util.TimeZone.getDefault().id)), hint = "YYYY-MM-DDTHH:MM")
                }
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(if (tab == "date") R.string.materials_sched_confirm else R.string.common_save), enabled = ready, onClick = {
                if (tab == "date") onSave(ReleaseInput("scheduled", "${date.trim()}T${time.trim()}"), null)
                else onSave(ReleaseInput("after_item", notBefore.trim().ifEmpty { null }, prereq), options.firstOrNull { it.id == prereq }?.text?.substringBefore(" · "))
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = c.surface,
    )
}
