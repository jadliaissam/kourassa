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
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        IconTile(icon, Tone.Brand, size = 48)
        Text(title, style = MaterialTheme.typography.titleMedium, color = KTheme.colors.fg, textAlign = TextAlign.Center)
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
            .background(Brush.linearGradient(gradientStops(listOf(brand.s400, brand.s700))))
            .clearAndSetSemantics { },
        contentAlignment = Alignment.Center,
    ) {
        Text(initials, style = MaterialTheme.typography.labelLarge, color = KTheme.colors.fgOnBrand, maxLines = 1)
    }
}

/** The brand tile with the K, as the web header's logo. */
@Composable
fun LogoTile(modifier: Modifier = Modifier, size: Dp = 36.dp) {
    val brand = KTheme.brand
    Box(
        modifier.size(size).clip(Radii.LogoTile)
            .background(Brush.linearGradient(gradientStops(listOf(brand.s400, brand.s600, brand.s800)))),
        contentAlignment = Alignment.Center,
    ) {
        Icon(painterResource(R.drawable.ic_logo_k), contentDescription = null, tint = KTheme.colors.fgOnBrand, modifier = Modifier.size(size * 0.62f))
    }
}

/** A section heading (announced as a heading by TalkBack). */
@Composable
fun SectionTitle(text: String, modifier: Modifier = Modifier) {
    Text(
        text,
        style = MaterialTheme.typography.titleSmall,
        color = KTheme.colors.fgMuted,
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
        modifier.clip(Radii.Control).background(c.surfaceSunken).border(1.dp, c.border, Radii.Control).padding(3.dp).selectableGroup(),
        horizontalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        for ((value, label) in options) {
            val on = value == selected
            Box(
                Modifier.weight(1f).heightIn(min = 44.dp).clip(Radii.Small)
                    .background(if (on) c.surface else androidx.compose.ui.graphics.Color.Transparent)
                    .selectable(selected = on, role = Role.RadioButton, onClick = { onSelect(value) }),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    label,
                    style = MaterialTheme.typography.labelLarge,
                    color = if (on) c.fg else c.fgMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.padding(horizontal = 8.dp),
                )
            }
        }
    }
}

/** A list row: leading icon, title and subtitle, trailing chevron when clickable. */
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
    var m = modifier.fillMaxWidth().heightIn(min = 56.dp)
    if (onClick != null) m = m.clickable(role = Role.Button, onClick = onClick)
    Row(m.padding(horizontal = 16.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
        if (icon != null) Icon(painterResource(icon), contentDescription = null, tint = c.fgMuted, modifier = Modifier.size(22.dp))
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.bodyLarge, color = c.fg)
            if (subtitle != null) Text(subtitle, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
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
