package online.kourassa.app.ui.shell

import android.content.Intent
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.SecondaryButton

/** A section the app does not have yet: says so and opens its web page (replaced milestone by milestone). */
@Composable
fun SoonScreen(graph: AppGraph, dest: Dest) {
    val context = LocalContext.current
    Box(Modifier.fillMaxSize().padding(24.dp), contentAlignment = Alignment.Center) {
        EmptyState(
            icon = dest.icon,
            title = stringResource(R.string.mobile_soon_title),
            body = stringResource(R.string.mobile_soon_body),
            modifier = Modifier.widthIn(max = 420.dp),
            action = {
                online.kourassa.app.ui.kit.PrimaryButton(
                    stringResource(R.string.mobile_open_web),
                    onClick = { runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, (graph.serverUrl + dest.webPath).toUri())) } },
                    modifier = Modifier.fillMaxWidth(),
                    icon = R.drawable.ic_link,
                )
            },
        )
    }
}
