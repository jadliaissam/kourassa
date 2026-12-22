package online.kourassa.app.ui.common

import android.content.Intent
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.core.net.toUri
import online.kourassa.app.R
import online.kourassa.app.ui.auth.AuthScaffold
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.theme.KTheme

/** Shown when the server's min_version is above this app's version (GET /public/app/android). */
@Composable
fun UpdateRequired(version: String, downloadUrl: String) {
    val context = LocalContext.current
    AuthScaffold(stringResource(R.string.mobile_update_title), version, modifier = Modifier.testTag("update-required")) {
        Text(stringResource(R.string.mobile_update_body), style = MaterialTheme.typography.bodyMedium, color = KTheme.colors.fgMuted)
        PrimaryButton(
            stringResource(R.string.mobile_update_button),
            onClick = { runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, downloadUrl.toUri())) } },
            modifier = Modifier.fillMaxWidth(),
            icon = R.drawable.ic_download,
        )
    }
}

/** True when semantic version [a] is lower than [b] (missing parts count as 0; junk counts as 0.0.0). */
fun versionBelow(a: String, b: String): Boolean {
    fun parts(v: String) = v.substringBefore('-').split('.').map { it.toIntOrNull() ?: 0 } + listOf(0, 0, 0)
    val x = parts(a)
    val y = parts(b)
    for (i in 0 until 3) if (x[i] != y[i]) return x[i] < y[i]
    return false
}
