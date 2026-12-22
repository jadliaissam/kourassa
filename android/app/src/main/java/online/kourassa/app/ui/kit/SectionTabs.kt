package online.kourassa.app.ui.kit

import androidx.annotation.DrawableRes
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import online.kourassa.app.R
import online.kourassa.app.ui.theme.Elevation
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Radii
import online.kourassa.app.ui.theme.Tone
import online.kourassa.app.ui.theme.elevation

/** One section of a [SectionTabs] bar: its value, label, icon (in the sheet) and an optional count. */
class SectionTab<T>(val value: T, val label: String, @DrawableRes val icon: Int, val count: Int = 0)

/**
 * The redesign's section tabs (a class): the first [primary] sections as
 * underlined tabs, then "Plus", which opens a bottom sheet with every section
 * as a tile. When the open section is not among the first ones, the last tab
 * names it and stays underlined.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun <T> SectionTabs(
    tabs: List<SectionTab<T>>,
    selected: T,
    onSelect: (T) -> Unit,
    sheetTitle: String,
    moreLabel: String,
    modifier: Modifier = Modifier,
    primary: Int = 4,
) {
    val c = KTheme.colors
    var sheet by rememberSaveable { mutableStateOf(false) }
    val first = tabs.take(primary)
    val extra = tabs.drop(primary).firstOrNull { it.value == selected }
    Column(modifier.fillMaxWidth()) {
        Row(
            Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(start = 16.dp, end = 16.dp, top = 8.dp).selectableGroup(),
            horizontalArrangement = Arrangement.spacedBy(20.dp),
        ) {
            for (t in first) TabLabel(t.label, t.count, t.value == selected) { onSelect(t.value) }
            if (tabs.size > primary) {
                TabLabel(extra?.label ?: moreLabel, 0, extra != null, chevron = true) { sheet = true }
            }
        }
        HorizontalDivider(color = c.border, thickness = 1.dp)
    }
    if (sheet) {
        val state = rememberModalBottomSheetState(skipPartiallyExpanded = true)
        ModalBottomSheet(
            onDismissRequest = { sheet = false },
            sheetState = state,
            containerColor = c.canvas,
            shape = Radii.Sheet,
            dragHandle = {
                Box(Modifier.padding(top = 10.dp, bottom = 4.dp).size(width = 40.dp, height = 5.dp).clip(Radii.Pill).background(c.borderStrong))
            },
        ) {
            Column(
                Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(start = 16.dp, end = 16.dp, bottom = 24.dp).navigationBarsPadding(),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Text(sheetTitle, style = MaterialTheme.typography.titleLarge.copy(fontSize = 19.sp), color = c.fg, modifier = Modifier.semantics { heading() })
                for (row in tabs.chunked(3)) {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        for (t in row) {
                            SheetTile(t.label, t.icon, t.count, t.value == selected, Modifier.weight(1f)) {
                                sheet = false
                                onSelect(t.value)
                            }
                        }
                        repeat(3 - row.size) { Box(Modifier.weight(1f)) }
                    }
                }
            }
        }
    }
}

@Composable
private fun TabLabel(label: String, count: Int, on: Boolean, chevron: Boolean = false, onClick: () -> Unit) {
    val c = KTheme.colors
    Column(
        Modifier.width(IntrinsicSize.Max).heightIn(min = 44.dp).selectable(selected = on, role = Role.Tab, onClick = onClick),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Row(
            Modifier.padding(top = 8.dp, bottom = 11.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(3.dp),
        ) {
            Text(
                label,
                style = MaterialTheme.typography.labelLarge.copy(fontSize = 13.sp, fontWeight = FontWeight.SemiBold),
                color = if (on) c.primary else c.fgMuted,
                maxLines = 1,
            )
            if (count > 0) {
                Box(Modifier.clip(Radii.Pill).background(c.danger).padding(horizontal = 5.dp, vertical = 1.dp)) {
                    Text(if (count > 99) "99+" else count.toString(), style = MaterialTheme.typography.labelSmall.copy(fontWeight = FontWeight.Bold), color = c.fgOnDanger)
                }
            }
            if (chevron) {
                Icon(painterResource(R.drawable.ic_arrow_down), contentDescription = null, tint = if (on) c.primary else c.fgMuted, modifier = Modifier.size(16.dp))
            }
        }
        Box(Modifier.height(3.dp).fillMaxWidth().clip(RoundedCornerShape(topStart = 3.dp, topEnd = 3.dp)).background(if (on) c.primary else c.canvas.copy(alpha = 0f)))
    }
}

@Composable
private fun SheetTile(label: String, @DrawableRes icon: Int, count: Int, on: Boolean, modifier: Modifier, onClick: () -> Unit) {
    val c = KTheme.colors
    val shape = RoundedCornerShape(16.dp)
    Box(
        modifier
            .elevation(Elevation.Card, shape).clip(shape).background(c.surface)
            .then(if (on) Modifier.border(2.dp, c.primary, shape) else if (KTheme.isDark) Modifier.border(1.dp, c.border, shape) else Modifier)
            .selectable(selected = on, role = Role.Tab, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Column(
            Modifier.padding(horizontal = 4.dp, vertical = 12.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(7.dp),
        ) {
            IconTile(icon, Tone.Brand)
            Text(
                if (count > 0) "$label · $count" else label,
                style = MaterialTheme.typography.labelMedium,
                color = c.fg,
                textAlign = TextAlign.Center,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

/** The redesign's plain underlined tabs, for a screen whose sections all fit (no "Plus" sheet). */
@Composable
fun <T> UnderlineTabs(tabs: List<Pair<T, String>>, selected: T, onSelect: (T) -> Unit, modifier: Modifier = Modifier) {
    val c = KTheme.colors
    Column(modifier.fillMaxWidth()) {
        Row(
            Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(start = 16.dp, end = 16.dp, top = 4.dp).selectableGroup(),
            horizontalArrangement = Arrangement.spacedBy(20.dp),
        ) {
            for ((t, label) in tabs) TabLabel(label, 0, t == selected) { onSelect(t) }
        }
        HorizontalDivider(color = c.border, thickness = 1.dp)
    }
}
