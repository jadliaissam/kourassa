package online.kourassa.app.ui.prof

import androidx.annotation.DrawableRes
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Checkbox
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import online.kourassa.app.R
import online.kourassa.app.api.Choice
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Radii

// Small form parts shared by the authoring screens (question editor, rubrics,
// survey rules, quiz layout): a select without an empty choice, an icon
// action with its accessible name, a radio and a checkbox line.

/** A labelled select (web Select): the options only; [placeholder] shows while nothing is chosen. */
@Composable
internal fun AuthorSelect(label: String, options: List<Choice>, value: String, enabled: Boolean, modifier: Modifier = Modifier, placeholder: String = "", onPick: (String) -> Unit) {
    val c = KTheme.colors
    var open by remember { mutableStateOf(false) }
    val current = options.firstOrNull { it.id == value }?.text
    Column(modifier, verticalArrangement = Arrangement.spacedBy(5.dp)) {
        Text(label, style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
        Box {
            Row(
                Modifier.fillMaxWidth().heightIn(min = 48.dp).background(if (enabled) c.surface else c.surfaceSunken, Radii.Control).border(1.dp, c.borderStrong, Radii.Control)
                    .clickable(enabled = enabled, onClickLabel = label, role = Role.DropdownList) { open = true }
                    .padding(horizontal = 12.dp, vertical = 10.dp)
                    .semantics { contentDescription = label + ": " + (current ?: placeholder) },
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(current ?: placeholder, style = MaterialTheme.typography.bodyLarge, color = if (current != null) c.fg else c.fgSubtle, modifier = Modifier.weight(1f))
                Icon(painterResource(R.drawable.ic_arrow_down), contentDescription = null, tint = c.fgMuted, modifier = Modifier.size(18.dp))
            }
            DropdownMenu(open, onDismissRequest = { open = false }, containerColor = c.surface) {
                options.forEach { o -> DropdownMenuItem(text = { Text(o.text, color = c.fg) }, onClick = { open = false; onPick(o.id) }) }
            }
        }
    }
}

/** A 48 dp icon button named for TalkBack (move, remove). */
@Composable
internal fun IconAct(@DrawableRes icon: Int, label: String, enabled: Boolean = true, onClick: () -> Unit) {
    IconButton(onClick = onClick, enabled = enabled) {
        Icon(painterResource(icon), contentDescription = label, tint = if (enabled) KTheme.colors.fgMuted else KTheme.colors.fgSubtle, modifier = Modifier.size(20.dp))
    }
}

/** Up, down and remove for one row of a list. */
@Composable
internal fun RowMoves(index: Int, count: Int, min: Int, enabled: Boolean, up: String, down: String, remove: String, onMove: (Int) -> Unit, onRemove: () -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        IconAct(R.drawable.ic_arrow_up, up, enabled && index > 0) { onMove(-1) }
        IconAct(R.drawable.ic_arrow_down, down, enabled && index < count - 1) { onMove(1) }
        IconAct(R.drawable.ic_close, remove, enabled && count > min, onRemove)
    }
}

@Composable
internal fun RadioLine(label: String, selected: Boolean, enabled: Boolean, modifier: Modifier = Modifier, onClick: () -> Unit) {
    Row(
        modifier.fillMaxWidth().heightIn(min = 48.dp).clickable(enabled = enabled, role = Role.RadioButton, onClick = onClick).padding(end = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        RadioButton(selected = selected, onClick = null, enabled = enabled)
        Text(label, style = MaterialTheme.typography.bodyMedium, color = KTheme.colors.fg, modifier = Modifier.padding(start = 8.dp))
    }
}

@Composable
internal fun CheckLine(label: String, checked: Boolean, enabled: Boolean, modifier: Modifier = Modifier, hint: String? = null, onChange: (Boolean) -> Unit) {
    Row(
        modifier.fillMaxWidth().heightIn(min = 48.dp).clickable(enabled = enabled, role = Role.Checkbox) { onChange(!checked) }.padding(end = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Checkbox(checked = checked, onCheckedChange = null, enabled = enabled)
        Column(Modifier.padding(start = 8.dp).weight(1f)) {
            Text(label, style = MaterialTheme.typography.bodyMedium, color = KTheme.colors.fg)
            if (hint != null) Text(hint, style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fgMuted)
        }
    }
}

/** A muted hint line. */
@Composable
internal fun HintText(text: String, modifier: Modifier = Modifier) {
    Text(text, modifier, style = MaterialTheme.typography.bodySmall, color = KTheme.colors.fgMuted)
}
