package online.kourassa.app.ui.kit

import online.kourassa.app.ui.theme.gradientStops
import androidx.annotation.DrawableRes
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.ripple
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.foundation.layout.fillMaxWidth
import online.kourassa.app.R
import online.kourassa.app.ui.theme.Elevation
import online.kourassa.app.ui.theme.Motion
import online.kourassa.app.ui.theme.Radii
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone
import online.kourassa.app.ui.theme.elevation
import online.kourassa.app.ui.theme.elevationHighlight
import online.kourassa.app.ui.theme.rememberReducedMotion
import online.kourassa.app.ui.theme.toneColors

// Compose counterparts of the web kit (Card, Button, Badge, Input), ported from
// smsgate and built on the generated tokens only. 48 dp minimum touch targets.

/** The redesign's card: 18 dp corners, white, a soft two-layer shadow; a hairline border in dark mode only. */
@Composable
fun KCard(
    modifier: Modifier = Modifier,
    level: Elevation = Elevation.Card,
    contentPadding: PaddingValues = PaddingValues(16.dp),
    onClick: (() -> Unit)? = null,
    onClickLabel: String? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val colors = KTheme.colors
    var m = modifier
        .elevation(level, Radii.Card)
        .clip(Radii.Card)
        .background(colors.surface)
        .elevationHighlight(level, Radii.Card)
    if (KTheme.isDark || level == Elevation.Flat) m = m.border(1.dp, colors.border, Radii.Card)
    if (onClick != null) m = m.clickable(onClickLabel = onClickLabel, role = Role.Button, onClick = onClick)
    Column(m.padding(contentPadding), content = content)
}

private enum class ButtonKind { Primary, Secondary, Tonal, Ghost, Danger }

/** The redesign's primary button: solid primary, white bold label, 14 dp corners. */
@Composable
fun PrimaryButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    loading: Boolean = false,
    loadingLabel: String? = null,
    @DrawableRes icon: Int? = null,
) = KButton(ButtonKind.Primary, text, onClick, modifier, enabled, loading, loadingLabel, icon)

/** The redesign's white button: surface, hairline border, ink label. */
@Composable
fun SecondaryButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    @DrawableRes icon: Int? = null,
) = KButton(ButtonKind.Secondary, text, onClick, modifier, enabled, loading = false, loadingLabel = null, icon = icon)

/**
 * The redesign's quiet button: a light grey fill, ink label (second actions
 * beside a primary one, such as "Créer un compte").
 */
@Composable
fun TonalButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    @DrawableRes icon: Int? = null,
) = KButton(ButtonKind.Tonal, text, onClick, modifier, enabled, loading = false, loadingLabel = null, icon = icon)

/** The redesign's destructive button: a rose tint with a deep rose label. */
@Composable
fun DangerButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    loading: Boolean = false,
    loadingLabel: String? = null,
) = KButton(ButtonKind.Danger, text, onClick, modifier, enabled, loading, loadingLabel, icon = null)

/** web Button variant="ghost", in brand: secondary actions and links. */
@Composable
fun GhostButton(text: String, onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true) =
    KButton(ButtonKind.Ghost, text, onClick, modifier, enabled, loading = false, loadingLabel = null, icon = null)

@Composable
private fun KButton(
    kind: ButtonKind,
    text: String,
    onClick: () -> Unit,
    modifier: Modifier,
    enabled: Boolean,
    loading: Boolean,
    loadingLabel: String?,
    @DrawableRes icon: Int?,
) {
    val colors = KTheme.colors
    val reduced = rememberReducedMotion()
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val scale by animateFloatAsState(if (pressed && !reduced) 0.98f else 1f, Motion.spec(reduced, Motion.FAST_MS), label = "press")
    val active = enabled && !loading
    val content = when (kind) {
        ButtonKind.Primary -> colors.fgOnBrand
        ButtonKind.Secondary, ButtonKind.Tonal -> colors.fg
        ButtonKind.Ghost -> colors.primaryFg
        ButtonKind.Danger -> colors.dangerFg
    }
    var m = modifier
        .heightIn(min = 48.dp)
        .graphicsLayer { scaleX = scale; scaleY = scale }
    m = when (kind) {
        ButtonKind.Primary -> m.clip(Radii.Control).background(colors.primary)
        ButtonKind.Secondary -> m.clip(Radii.Control).background(colors.surface).border(1.dp, colors.border, Radii.Control)
        ButtonKind.Tonal -> m.clip(Radii.Control).background(colors.surfaceSunken)
        ButtonKind.Ghost -> m.clip(Radii.Control)
        ButtonKind.Danger -> m.clip(Radii.Control).background(colors.dangerSubtle)
    }
    m = m.clickable(interactionSource = interaction, indication = ripple(), enabled = active, role = Role.Button, onClick = onClick)
        .alpha(if (enabled) 1f else 0.55f)
    if (loading) {
        val busy = loadingLabel ?: text
        m = m.semantics { stateDescription = busy }
    }
    Row(
        m.padding(horizontal = if (kind == ButtonKind.Ghost) 12.dp else 16.dp, vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(7.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (loading) {
            CircularProgressIndicator(Modifier.size(16.dp), color = content, strokeWidth = 2.dp)
        } else if (icon != null) {
            Icon(painterResource(icon), contentDescription = null, tint = content, modifier = Modifier.size(18.dp))
        }
        Text(text, style = MaterialTheme.typography.labelLarge, color = content)
    }
}

/**
 * The redesign's status pill: 24 dp, tinted by [tone], bold 11 sp. [decorative] hides it
 * from TalkBack when the parent already announces the same text (stateDescription).
 */
@Composable
fun StatusChip(text: String, tone: Tone, modifier: Modifier = Modifier, decorative: Boolean = false) {
    val t = toneColors(tone, KTheme.colors, KTheme.brand, KTheme.accent, KTheme.isDark)
    Row(
        (if (decorative) modifier.clearAndSetSemantics { } else modifier)
            .heightIn(min = 24.dp)
            .clip(Radii.Pill)
            .background(t.container)
            .padding(horizontal = 9.dp, vertical = 3.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(text, style = MaterialTheme.typography.labelSmall.copy(fontWeight = FontWeight.Bold), color = t.content)
    }
}

/** The redesign's icon bubble: a rounded tile tinted by [tone]. */
@Composable
fun IconTile(@DrawableRes icon: Int, tone: Tone, modifier: Modifier = Modifier, size: Int = 36) {
    val t = toneColors(tone, KTheme.colors, KTheme.brand, KTheme.accent, KTheme.isDark)
    Box(
        modifier.size(size.dp).clip(if (size >= 44) Radii.Control else Radii.Tile).background(t.container),
        contentAlignment = Alignment.Center,
    ) {
        Icon(painterResource(icon), contentDescription = null, tint = t.content, modifier = Modifier.size((size * 0.5f).dp))
    }
}

/**
 * Inline alert (the redesign's banner): tinted 14 dp panel, announced politely by TalkBack.
 * [onDismiss] adds a 48 dp close button.
 */
@Composable
fun Banner(text: String, tone: Tone, modifier: Modifier = Modifier, onDismiss: (() -> Unit)? = null) {
    val t = toneColors(tone, KTheme.colors, KTheme.brand, KTheme.accent, KTheme.isDark)
    Row(
        modifier
            .clip(Radii.Control)
            .background(t.container)
            .semantics { liveRegion = LiveRegionMode.Polite }
            .padding(start = 13.dp, end = if (onDismiss != null) 2.dp else 13.dp, top = 3.dp, bottom = 3.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(9.dp),
    ) {
        Icon(painterResource(R.drawable.ic_alert), contentDescription = null, tint = t.content, modifier = Modifier.size(18.dp))
        Text(text, style = MaterialTheme.typography.bodyMedium.copy(fontSize = 13.sp, lineHeight = 18.sp, fontWeight = FontWeight.Medium), color = t.content, modifier = Modifier.weight(1f).padding(vertical = 8.dp))
        if (onDismiss != null) {
            val label = stringResource(R.string.mobile_app_dismiss)
            IconButton(onClick = onDismiss, modifier = Modifier.semantics { contentDescription = label }) {
                Icon(painterResource(R.drawable.ic_close), contentDescription = null, tint = t.content, modifier = Modifier.size(18.dp))
            }
        }
    }
}

/**
 * The redesign's field: the label above (12 sp semibold, muted), a 48 dp box with
 * 14 dp corners, hint or error below. The label stays the field's accessible name;
 * error text is exposed to TalkBack through Material's isError semantics.
 */
@Composable
fun KTextField(
    value: String,
    onValueChange: (String) -> Unit,
    label: String,
    modifier: Modifier = Modifier,
    hint: String? = null,
    error: String? = null,
    enabled: Boolean = true,
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
    keyboardActions: KeyboardActions = KeyboardActions.Default,
    visualTransformation: VisualTransformation = VisualTransformation.None,
    trailingIcon: (@Composable () -> Unit)? = null,
    singleLine: Boolean = true,
    minLines: Int = 1,
) {
    val colors = KTheme.colors
    val dangerText = colors.dangerFg
    val note = error ?: hint
    Column(modifier, verticalArrangement = Arrangement.spacedBy(5.dp)) {
    Text(
        label,
        style = MaterialTheme.typography.labelMedium,
        color = if (error != null) dangerText else colors.fgMuted,
        modifier = Modifier.clearAndSetSemantics { },
    )
    OutlinedTextField(
        value = value,
        onValueChange = onValueChange,
        modifier = Modifier.fillMaxWidth().semantics { contentDescription = label },
        enabled = enabled,
        singleLine = singleLine,
        minLines = minLines,
        trailingIcon = trailingIcon,
        supportingText = note?.let { { Text(it) } },
        isError = error != null,
        keyboardOptions = keyboardOptions,
        keyboardActions = keyboardActions,
        visualTransformation = visualTransformation,
        shape = Radii.Control,
        textStyle = MaterialTheme.typography.bodyLarge,
        colors = OutlinedTextFieldDefaults.colors(
            focusedContainerColor = colors.surface,
            unfocusedContainerColor = colors.surface,
            disabledContainerColor = colors.surfaceSunken,
            errorContainerColor = colors.surface,
            focusedBorderColor = colors.focusRing,
            unfocusedBorderColor = colors.borderStrong,
            disabledBorderColor = colors.border,
            errorBorderColor = colors.danger,
            focusedLabelColor = colors.primaryFg,
            unfocusedLabelColor = colors.fgMuted,
            errorLabelColor = dangerText,
            focusedSupportingTextColor = colors.fgMuted,
            unfocusedSupportingTextColor = colors.fgMuted,
            errorSupportingTextColor = dangerText,
            focusedTextColor = colors.fg,
            unfocusedTextColor = colors.fg,
            disabledTextColor = colors.fgMuted,
            errorTextColor = colors.fg,
            cursorColor = colors.primary,
        ),
    )
    }
}
