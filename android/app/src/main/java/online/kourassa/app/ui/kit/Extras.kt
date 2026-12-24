package online.kourassa.app.ui.kit

import online.kourassa.app.ui.theme.gradientStops
import androidx.annotation.DrawableRes
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import online.kourassa.app.R
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Radii
import online.kourassa.app.ui.theme.Tone
import online.kourassa.app.ui.theme.rememberReducedMotion
import online.kourassa.app.ui.theme.Elevation
import online.kourassa.app.ui.theme.elevation
import online.kourassa.app.ui.theme.toneColors
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.Canvas
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp

/** A loading placeholder bar with a soft shimmer (static when motion is reduced). */
@Composable
fun Skeleton(modifier: Modifier = Modifier, height: Dp = 14.dp) {
    val c = KTheme.colors
    val reduced = rememberReducedMotion()
    val alpha = if (reduced) {
        0.7f
    } else {
        val t = rememberInfiniteTransition(label = "skeleton")
        val a by t.animateFloat(0.45f, 0.95f, infiniteRepeatable(tween(800, easing = LinearEasing), RepeatMode.Reverse), label = "a")
        a
    }
    Box(
        modifier
            .heightIn(min = height)
            .clip(Radii.Small)
            .alpha(alpha)
            .background(c.surfaceSunken)
            .clearAndSetSemantics { },
    )
}

/** web EmptyState: icon tile, title, body and an optional action. */
@Composable
fun EmptyState(
    title: String,
    modifier: Modifier = Modifier,
    body: String? = null,
    @DrawableRes icon: Int = R.drawable.ic_inbox,
    action: (@Composable () -> Unit)? = null,
) {
    Column(
        modifier.fillMaxWidth().padding(vertical = 32.dp, horizontal = 16.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        // The redesign's empty and "soon" state: a large soft bubble, the heading face, then the line.
        Box(Modifier.size(72.dp).clip(androidx.compose.foundation.shape.RoundedCornerShape(24.dp)).background(KTheme.colors.primarySubtle), contentAlignment = Alignment.Center) {
            Icon(painterResource(icon), contentDescription = null, tint = KTheme.colors.primaryFg, modifier = Modifier.size(30.dp))
        }
        Text(title, style = MaterialTheme.typography.titleLarge.copy(fontSize = 19.sp), color = KTheme.colors.fg, textAlign = TextAlign.Center)
        if (body != null) {
            Text(body, style = MaterialTheme.typography.bodyMedium, color = KTheme.colors.fgMuted, textAlign = TextAlign.Center)
        }
        action?.invoke()
    }
}

/** An error panel with a retry button (failed loads). */
@Composable
fun ErrorState(message: String, onRetry: () -> Unit, modifier: Modifier = Modifier) {
    Column(modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Banner(message, Tone.Danger)
        SecondaryButton(stringResource(R.string.mobile_app_retry), onRetry, icon = R.drawable.ic_sync)
    }
}

/** A round avatar with the person's initials (no image library: initials only). */
@Composable
fun Avatar(name: String, modifier: Modifier = Modifier, size: Dp = 40.dp) {
    val initials = name.trim().split(Regex("\\s+")).filter { it.isNotEmpty() }.take(2)
        .joinToString("") { it.substring(0, it.offsetByCodePoints(0, 1)).uppercase() }
    val brand = KTheme.brand
    Box(
        modifier.size(size).clip(Radii.Pill)
            .background(Brush.linearGradient(gradientStops(listOf(brand.s600, brand.s400))))
            .clearAndSetSemantics { },
        contentAlignment = Alignment.Center,
    ) {
        Text(
            initials,
            style = MaterialTheme.typography.labelLarge.copy(fontFamily = online.kourassa.app.ui.theme.Jakarta, fontWeight = FontWeight.ExtraBold, fontSize = if (size >= 44.dp) 16.sp else 13.sp),
            color = KTheme.colors.fgOnBrand,
            maxLines = 1,
        )
    }
}

/** The brand tile with the K (the redesign's solid primary tile). */
@Composable
fun LogoTile(modifier: Modifier = Modifier, size: Dp = 36.dp) {
    val brand = KTheme.brand
    Box(
        modifier.size(size).clip(Radii.LogoTile).background(brand.s600),
        contentAlignment = Alignment.Center,
    ) {
        Icon(painterResource(R.drawable.ic_logo_k), contentDescription = null, tint = KTheme.colors.fgOnBrand, modifier = Modifier.size(size * 0.62f))
    }
}

/** A section heading (the redesign's 15 sp heading; announced as a heading by TalkBack). */
@Composable
fun SectionTitle(text: String, modifier: Modifier = Modifier) {
    Text(
        text,
        style = MaterialTheme.typography.titleLarge.copy(fontSize = 15.sp, lineHeight = 20.sp),
        color = KTheme.colors.fg,
        modifier = modifier.semantics { heading() }.padding(top = 8.dp, bottom = 4.dp),
    )
}

/**
 * A segmented control (web SegmentedControl): one choice among a few, each
 * segment a 48 dp radio target.
 */
@Composable
fun <T> Segmented(options: List<Pair<T, String>>, selected: T, onSelect: (T) -> Unit, modifier: Modifier = Modifier) {
    val c = KTheme.colors
    Row(
        modifier.clip(Radii.Control).background(c.surfaceHover).padding(4.dp).selectableGroup(),
        horizontalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        for ((value, label) in options) {
            val on = value == selected
            Box(
                Modifier.weight(1f).heightIn(min = 40.dp)
                    .then(if (on) Modifier.elevation(Elevation.Control, Radii.Small) else Modifier)
                    .clip(Radii.Small)
                    .background(if (on) c.surface else androidx.compose.ui.graphics.Color.Transparent)
                    .selectable(selected = on, role = Role.RadioButton, onClick = { onSelect(value) }),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    label,
                    style = MaterialTheme.typography.labelLarge.copy(fontSize = 13.sp, fontWeight = FontWeight.SemiBold),
                    color = if (on) c.fg else c.fgMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.padding(horizontal = 8.dp),
                )
            }
        }
    }
}

/** The redesign's list row: a tinted icon bubble, title and subtitle, trailing chevron when clickable. */
@Composable
fun ListRow(
    title: String,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
    @DrawableRes icon: Int? = null,
    trailing: (@Composable () -> Unit)? = null,
    onClick: (() -> Unit)? = null,
) {
    val c = KTheme.colors
    var m = modifier.fillMaxWidth().heightIn(min = 54.dp)
    if (onClick != null) m = m.clickable(role = Role.Button, onClick = onClick)
    Row(m.padding(horizontal = 14.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        if (icon != null) IconTile(icon, Tone.Brand)
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.titleSmall, color = c.fg)
            if (subtitle != null) Text(subtitle, style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 1.dp))
        }
        when {
            trailing != null -> trailing()
            onClick != null -> Icon(
                painterResource(R.drawable.ic_chevron_right),
                contentDescription = null,
                tint = c.fgSubtle,
                modifier = Modifier.size(20.dp).autoMirror(),
            )
        }
    }
}

/**
 * The app version, small and muted (owner's rule: every release shows its
 * version discreetly). Announced in full by TalkBack.
 */
@Composable
fun VersionCorner(version: String, modifier: Modifier = Modifier) {
    val label = stringResource(R.string.mobile_app_version, version)
    Text(
        "v$version",
        style = MaterialTheme.typography.labelSmall,
        color = KTheme.colors.fgSubtle.copy(alpha = 0.7f),
        modifier = modifier.semantics { contentDescription = label }.padding(8.dp),
    )
}

// ---------------------------------------------------------------------------
// The 2026-12 mobile redesign's shared pieces (the Design canvas "Kourassa
// mobile app — new design"): round header buttons, screen headers, section
// headers, feature tiles, rings, the floating action and filter pills.

/** A 44 dp white circle with a hairline border (header actions); [dot] adds the unread dot. */
@Composable
fun CircleIconButton(
    @DrawableRes icon: Int,
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    mirror: Boolean = false,
    dot: Boolean = false,
) {
    val c = KTheme.colors
    Box(
        modifier.size(44.dp).clip(Radii.Pill).background(c.surface).border(1.dp, c.border, Radii.Pill)
            .clickable(role = Role.Button, onClickLabel = null, onClick = onClick)
            .semantics { contentDescription = label },
        contentAlignment = Alignment.Center,
    ) {
        Icon(painterResource(icon), contentDescription = null, tint = c.fg, modifier = Modifier.size(20.dp).then(if (mirror) Modifier.autoMirror() else Modifier))
        if (dot) {
            Box(
                Modifier.align(Alignment.TopEnd).offset(x = (-10).dp, y = 9.dp).size(9.dp)
                    .clip(Radii.Pill).background(c.surface).padding(2.dp).clip(Radii.Pill).background(c.danger),
            )
        }
    }
}

/** The back button of a screen header: a round button with the arrow (mirrored in RTL). */
@Composable
fun BackButton(onClick: () -> Unit, label: String, modifier: Modifier = Modifier) =
    CircleIconButton(R.drawable.ic_arrow_back, label, onClick, modifier, mirror = true)

/**
 * A screen header (the redesign's `.hd`): an optional back button, the title in
 * 18 sp ExtraBold with a line under it, and [actions] at the end.
 */
@Composable
fun ScreenHeader(
    title: String,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
    onBack: (() -> Unit)? = null,
    backLabel: String? = null,
    actions: @Composable RowScope.() -> Unit = {},
) {
    val c = KTheme.colors
    Row(
        modifier.fillMaxWidth().heightIn(min = 62.dp).padding(start = 16.dp, end = 16.dp, top = 10.dp, bottom = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        if (onBack != null) BackButton(onBack, backLabel ?: stringResource(R.string.account_phone_back))
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.titleLarge, color = c.fg, modifier = Modifier.semantics { heading() })
            if (!subtitle.isNullOrEmpty()) Text(subtitle, style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 1.dp))
        }
        actions()
    }
}

/** A section header row: the 15 sp heading and an optional action link at the end ("Tout voir"). */
@Composable
fun SectionHeader(title: String, modifier: Modifier = Modifier, action: String? = null, onAction: (() -> Unit)? = null) {
    val c = KTheme.colors
    Row(modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        Text(
            title,
            style = MaterialTheme.typography.titleLarge.copy(fontSize = 15.sp, lineHeight = 20.sp),
            color = c.fg,
            modifier = Modifier.weight(1f).semantics { heading() },
        )
        if (action != null && onAction != null) {
            Text(
                action,
                style = MaterialTheme.typography.labelLarge.copy(fontSize = 13.sp, fontWeight = FontWeight.SemiBold),
                color = c.primary,
                modifier = Modifier.clip(Radii.Small).clickable(role = Role.Button, onClick = onAction).padding(horizontal = 4.dp, vertical = 12.dp),
            )
        }
    }
}

/** A group label above tiles (uppercase, 12 sp, muted). */
@Composable
fun GroupLabel(text: String, modifier: Modifier = Modifier) {
    Text(
        text.uppercase(),
        style = MaterialTheme.typography.labelMedium.copy(fontWeight = FontWeight.ExtraBold, letterSpacing = 0.72.sp),
        color = KTheme.colors.fgMuted,
        modifier = modifier.padding(start = 2.dp, end = 2.dp, bottom = 7.dp).semantics { heading() },
    )
}

/** A feature tile (More): a 76 dp card with a tinted icon bubble, the label and an optional red count. */
@Composable
fun FeatureTile(label: String, @DrawableRes icon: Int, tone: Tone, onClick: () -> Unit, modifier: Modifier = Modifier, count: Int = 0) {
    val c = KTheme.colors
    val shape = androidx.compose.foundation.shape.RoundedCornerShape(16.dp)
    Box(
        modifier.heightIn(min = 76.dp)
            .elevation(Elevation.Card, shape).clip(shape).background(c.surface)
            .then(if (KTheme.isDark) Modifier.border(1.dp, c.border, shape) else Modifier)
            .clickable(role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Column(Modifier.padding(horizontal = 4.dp, vertical = 8.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(6.dp)) {
            IconTile(icon, tone, size = 38)
            Text(label, style = MaterialTheme.typography.labelMedium, color = c.fg, textAlign = TextAlign.Center, maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
        if (count > 0) {
            Box(
                Modifier.align(Alignment.TopEnd).padding(top = 6.dp, end = 8.dp).heightIn(min = 18.dp).widthIn(min = 18.dp)
                    .clip(Radii.Pill).background(c.danger).padding(horizontal = 5.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(if (count > 99) "99+" else count.toString(), style = MaterialTheme.typography.labelSmall.copy(fontWeight = FontWeight.Bold), color = c.fgOnDanger)
            }
        }
    }
}

/** A ring with a percentage in its middle (class attendance); [fraction] in 0..1. */
@Composable
fun ProgressRing(fraction: Float, text: String, modifier: Modifier = Modifier, color: Color = KTheme.colors.primary, size: Dp = 46.dp) {
    val c = KTheme.colors
    val track = c.surfaceHover
    Box(modifier.size(size).clearAndSetSemantics { }, contentAlignment = Alignment.Center) {
        Canvas(Modifier.size(size)) {
            val w = this.size.width * 0.11f
            val d = this.size.width - w
            val tl = Offset(w / 2, w / 2)
            drawArc(track, 0f, 360f, false, tl, Size(d, d), style = Stroke(w))
            drawArc(color, -90f, 360f * fraction.coerceIn(0f, 1f), false, tl, Size(d, d), style = Stroke(w, cap = StrokeCap.Round))
        }
        val style = if (size >= 64.dp) MaterialTheme.typography.headlineSmall.copy(fontSize = 19.sp)
        else MaterialTheme.typography.labelSmall.copy(fontWeight = FontWeight.Bold, fontSize = if (size < 44.dp) 10.sp else 11.sp)
        Text(text, style = style, color = c.fg, maxLines = 1)
    }
}

/** The floating action (the redesign's pill FAB): primary, white bold label, a coloured shadow. */
@Composable
fun KFab(text: String, @DrawableRes icon: Int, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val c = KTheme.colors
    Row(
        modifier.heightIn(min = 52.dp)
            .elevation(Elevation.Raised, Radii.Pill).clip(Radii.Pill).background(c.primary)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(start = 16.dp, end = 20.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(painterResource(icon), contentDescription = null, tint = c.fgOnBrand, modifier = Modifier.size(20.dp))
        Text(text, style = MaterialTheme.typography.labelLarge.copy(fontSize = 15.sp), color = c.fgOnBrand)
    }
}

/** A filter pill: white with a border, ink-filled when selected (a 44 dp radio target). */
@Composable
fun FilterPill(text: String, selected: Boolean, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val c = KTheme.colors
    Box(
        modifier.heightIn(min = 44.dp).selectable(selected = selected, role = Role.RadioButton, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            Modifier.heightIn(min = 36.dp).clip(Radii.Pill)
                .background(if (selected) c.fg else c.surface)
                .border(1.dp, if (selected) c.fg else c.border, Radii.Pill)
                .padding(horizontal = 13.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text,
                style = MaterialTheme.typography.labelLarge.copy(fontSize = 13.sp, fontWeight = FontWeight.SemiBold),
                color = if (selected) c.canvas else c.fg,
                maxLines = 1,
            )
        }
    }
}

/** A stat tile (home): the big figure in ExtraBold, its label under it. */
@Composable
fun StatTile(value: String, label: String, modifier: Modifier = Modifier, tone: Tone? = null) {
    val c = KTheme.colors
    val color = tone?.let { toneColors(it, c, KTheme.brand, KTheme.accent, KTheme.isDark).content } ?: c.fg
    KCard(modifier, contentPadding = androidx.compose.foundation.layout.PaddingValues(start = 10.dp, end = 10.dp, top = 10.dp, bottom = 9.dp)) {
        Text(value, style = MaterialTheme.typography.headlineSmall.copy(fontSize = 19.sp, lineHeight = 24.sp), color = color, maxLines = 1)
        Text(label, style = MaterialTheme.typography.labelSmall.copy(fontWeight = FontWeight.Medium), color = c.fgMuted, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/** A hairline divider inset from the start (between rows of a card). */
@Composable
fun RowDivider(modifier: Modifier = Modifier, start: Dp = 14.dp) {
    Box(modifier.fillMaxWidth().padding(start = start, end = 14.dp).heightIn(min = 1.dp).background(KTheme.colors.surfaceHover))
}

/** One tile of a [ToolGrid]. */
class ToolItem(val label: String, @DrawableRes val icon: Int, val tone: Tone, val count: Int = 0, val onClick: () -> Unit)

/** A labelled group of feature tiles, four a row (the redesign's More). */
@Composable
fun ToolGrid(title: String, items: List<ToolItem>, modifier: Modifier = Modifier, perRow: Int = 4) {
    Column(modifier.fillMaxWidth()) {
        GroupLabel(title)
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            for (row in items.chunked(perRow)) {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    for (it in row) FeatureTile(it.label, it.icon, it.tone, it.onClick, Modifier.weight(1f), it.count)
                    repeat(perRow - row.size) { Box(Modifier.weight(1f)) }
                }
            }
        }
    }
}

/**
 * One row of a grouped card (the redesign's `.row`): a tinted icon bubble, the
 * title in 14 sp semibold, an optional line under it, then [trailing] (a pill,
 * a figure) at the end. Clickable when [onClick] is given.
 */
@Composable
fun KRow(
    title: String,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
    @DrawableRes icon: Int? = null,
    tone: Tone = Tone.Brand,
    onClick: (() -> Unit)? = null,
    trailing: (@Composable RowScope.() -> Unit)? = null,
) {
    val c = KTheme.colors
    var m = modifier.fillMaxWidth().heightIn(min = 54.dp)
    if (onClick != null) m = m.clickable(role = Role.Button, onClickLabel = title, onClick = onClick)
    Row(m.padding(horizontal = 14.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        if (icon != null) IconTile(icon, tone)
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.titleSmall, color = c.fg)
            if (!subtitle.isNullOrEmpty()) Text(subtitle, style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 1.dp))
        }
        trailing?.invoke(this)
    }
}

/** A grouped card: [items] as rows in one card, a hairline between them (inset past the bubbles). */
@Composable
fun <T> GroupCard(items: List<T>, modifier: Modifier = Modifier, dividerStart: Dp = 62.dp, row: @Composable (T) -> Unit) {
    KCard(modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(vertical = 2.dp)) {
        items.forEachIndexed { i, it ->
            if (i > 0) RowDivider(start = dividerStart)
            row(it)
        }
    }
}

/** The figure at the end of a row ("15 / 20"). */
@Composable
fun RowFigure(text: String) {
    Text(text, style = MaterialTheme.typography.titleSmall, color = KTheme.colors.fg, maxLines = 1)
}

/** A list with the redesign's floating action at the bottom end ([fab] null: none). */
@Composable
fun FabBox(fab: String?, onFab: () -> Unit, modifier: Modifier = Modifier, @DrawableRes icon: Int = R.drawable.ic_add, content: @Composable () -> Unit) {
    Box(modifier.fillMaxSize()) {
        content()
        if (fab != null) KFab(fab, icon, onFab, Modifier.align(Alignment.BottomEnd).padding(16.dp))
    }
}

/**
 * One row of a grouped card inside a lazy list (the list can page, so it can't
 * be one [GroupCard]): the white surface, rounded at the top of the first row
 * and the bottom of the last, with the inset divider above every other row.
 */
@Composable
fun GroupSegment(index: Int, count: Int, modifier: Modifier = Modifier, dividerStart: Dp = 62.dp, content: @Composable () -> Unit) {
    val c = KTheme.colors
    val r = 18.dp
    val top = if (index == 0) r else 0.dp
    val bottom = if (index == count - 1) r else 0.dp
    val shape = androidx.compose.foundation.shape.RoundedCornerShape(topStart = top, topEnd = top, bottomStart = bottom, bottomEnd = bottom)
    Column(
        modifier.fillMaxWidth().clip(shape).background(c.surface)
            .then(if (KTheme.isDark) Modifier.border(1.dp, c.border, shape) else Modifier),
    ) {
        if (index > 0) RowDivider(start = dividerStart)
        content()
    }
}

/** A label and its value on one row of a grouped card (the redesign's details lists). */
@Composable
fun KeyValueRow(label: String, value: String) {
    val c = KTheme.colors
    Row(
        Modifier.fillMaxWidth().heightIn(min = 48.dp).padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(label, style = MaterialTheme.typography.bodyMedium.copy(fontSize = 13.sp), color = c.fgMuted, modifier = Modifier.weight(1f))
        Text(value, style = MaterialTheme.typography.titleSmall, color = c.fg, textAlign = TextAlign.End)
    }
}
