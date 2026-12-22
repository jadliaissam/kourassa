package online.kourassa.app.ui.auth

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import online.kourassa.app.R
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.LogoTile
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.VersionCorner
import online.kourassa.app.ui.kit.autoMirror
import online.kourassa.app.ui.theme.KTheme

/**
 * The web's AuthLayout: the logo, a title and lead, one card, centred and at
 * most 440 dp wide (phones, tablets, landscape), scrolling above the keyboard.
 */
@Composable
fun AuthScaffold(
    title: String,
    version: String,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
    onBack: (() -> Unit)? = null,
    footer: (@Composable () -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val c = KTheme.colors
    Box(modifier.fillMaxSize().background(c.canvas)) {
        Column(
            Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing).verticalScroll(rememberScrollState()).padding(horizontal = 20.dp, vertical = 16.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Box(Modifier.fillMaxWidth().widthIn(max = 440.dp)) {
                if (onBack != null) {
                    IconButton(onClick = onBack, modifier = Modifier.align(Alignment.CenterStart)) {
                        Icon(painterResource(R.drawable.ic_arrow_back), stringResource(R.string.forgot_back), tint = c.fgMuted, modifier = Modifier.autoMirror())
                    }
                }
            }
            Spacer(Modifier.height(16.dp))
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                LogoTile(size = 40.dp)
                Text(stringResource(R.string.app_name), style = MaterialTheme.typography.titleLarge, color = c.fg)
            }
            Spacer(Modifier.height(28.dp))
            Column(Modifier.fillMaxWidth().widthIn(max = 440.dp), verticalArrangement = Arrangement.spacedBy(16.dp)) {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(title, style = MaterialTheme.typography.headlineSmall, color = c.fg, modifier = Modifier.semantics { heading() })
                    if (subtitle != null) Text(subtitle, style = MaterialTheme.typography.bodyMedium, color = c.fgMuted)
                }
                KCard(Modifier.fillMaxWidth()) {
                    Column(verticalArrangement = Arrangement.spacedBy(14.dp), content = content)
                }
                footer?.invoke()
            }
            Spacer(Modifier.height(24.dp))
            VersionCorner(version)
        }
    }
}

/** An email field (email keyboard, no autocorrect). */
@Composable
fun EmailField(value: String, onValue: (String) -> Unit, modifier: Modifier = Modifier, error: String? = null, imeAction: ImeAction = ImeAction.Next) {
    KTextField(
        value = value,
        onValueChange = onValue,
        label = stringResource(R.string.login_email),
        modifier = modifier.fillMaxWidth(),
        error = error,
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email, imeAction = imeAction, autoCorrectEnabled = false),
    )
}

/** A password field with a show/hide toggle (48 dp, labelled for TalkBack). */
@Composable
fun PasswordField(
    value: String,
    onValue: (String) -> Unit,
    label: String,
    modifier: Modifier = Modifier,
    hint: String? = null,
    error: String? = null,
    onDone: (() -> Unit)? = null,
) {
    var shown by rememberSaveable { mutableStateOf(false) }
    KTextField(
        value = value,
        onValueChange = onValue,
        label = label,
        modifier = modifier.fillMaxWidth(),
        hint = hint,
        error = error,
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = if (onDone != null) ImeAction.Done else ImeAction.Next, autoCorrectEnabled = false),
        keyboardActions = KeyboardActions(onDone = { onDone?.invoke() }),
        visualTransformation = if (shown) VisualTransformation.None else PasswordVisualTransformation(),
        trailingIcon = {
            IconButton(onClick = { shown = !shown }) {
                Icon(
                    painterResource(if (shown) R.drawable.ic_visibility_off else R.drawable.ic_visibility),
                    contentDescription = stringResource(if (shown) R.string.mobile_hide_password else R.string.mobile_show_password),
                    tint = KTheme.colors.fgMuted,
                    modifier = Modifier.size(22.dp),
                )
            }
        },
    )
}
