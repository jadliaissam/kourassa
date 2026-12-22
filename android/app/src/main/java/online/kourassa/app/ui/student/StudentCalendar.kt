package online.kourassa.app.ui.student

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLiveRefresh
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.autoMirror
import online.kourassa.app.ui.theme.KTheme

private const val WINDOW_DAYS = 28

/**
 * The student's calendar as an agenda (web /home/calendar on a phone): four
 * weeks from today by default, grouped by day in the class's zone, with
 * previous and next windows.
 */
@Composable
fun StudentCalendar(graph: AppGraph, professor: Boolean = false) {
    val c = KTheme.colors
    var offset by rememberSaveable { mutableIntStateOf(0) }
    val live = rememberLiveRefresh(graph, "quiz.*", "lab.*", "assignment.*", "attendance.*", "membership.changed")
    val zone = graph.session.account?.activeOrgTimezone
    val loaded = rememberLoaded(offset, refresh = live) {
        val from = Dates.plusDays(Dates.startOfToday(zone), offset * WINDOW_DAYS)
        graph.studentApi.calendar(from, Dates.plusDays(from, WINDOW_DAYS), professor)
    }
    val from = Dates.plusDays(Dates.startOfToday(zone), offset * WINDOW_DAYS)
    Column(Modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally) {
    Row(
        Modifier.widthIn(max = 720.dp).fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Text(
            "${Dates.shortDay(from, zone)} – ${Dates.shortDay(Dates.plusDays(from, WINDOW_DAYS - 1), zone)}",
            style = MaterialTheme.typography.bodySmall,
            color = c.fgMuted,
            modifier = Modifier.weight(1f).semantics { heading() },
        )
        if (offset != 0) GhostButton(stringResource(R.string.calendar_today), onClick = { offset = 0 })
        online.kourassa.app.ui.kit.CircleIconButton(R.drawable.ic_arrow_back, stringResource(R.string.calendar_prevWeek), { offset-- }, mirror = true)
        online.kourassa.app.ui.kit.CircleIconButton(R.drawable.ic_chevron_right, stringResource(R.string.calendar_nextWeek), { offset++ }, mirror = true)
    }
    LoadedContent(loaded) { items ->
        if (items.isEmpty()) {
            EmptyState(stringResource(R.string.calendar_empty), icon = R.drawable.ic_calendar)
        } else {
            val days = items.sortedBy { it.start }.groupBy { Dates.parse(it.start)?.let { d -> Dates.dayKey(d, it.timezone) } ?: 0 }
            LazyColumn(Modifier.widthIn(max = 720.dp).fillMaxSize().testTag("student-calendar"), contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 8.dp, bottom = 24.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                for ((key, dayItems) in days) {
                    val first = Dates.parse(dayItems.first().start)
                    item(key = "d$key") {
                        online.kourassa.app.ui.kit.SectionHeader(first?.let { Dates.shortDay(it, dayItems.first().timezone) }.orEmpty(), Modifier.padding(top = 6.dp))
                    }
                    item(key = "c$key") {
                        online.kourassa.app.ui.kit.KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(vertical = 2.dp)) {
                            dayItems.forEachIndexed { i, it ->
                                if (i > 0) online.kourassa.app.ui.kit.RowDivider(start = 62.dp)
                                CalendarRow(it, Modifier.padding(horizontal = 14.dp, vertical = 10.dp))
                            }
                        }
                    }
                }
            }
        }
    }
}
}
