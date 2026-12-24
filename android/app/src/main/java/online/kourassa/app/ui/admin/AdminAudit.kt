package online.kourassa.app.ui.admin

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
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
import online.kourassa.app.api.AuditRow
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.theme.Tone

/** The audit log (web /admin/audit), newest first, by action prefix, a page at a time. */
@Composable
fun AdminAuditScreen(graph: AppGraph) {
    val scope = rememberCoroutineScope()
    var action by rememberSaveable { mutableStateOf("") }
    var rows by remember { mutableStateOf<List<AuditRow>>(emptyList()) }
    var next by remember { mutableStateOf("") }
    var loading by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    suspend fun load(reset: Boolean) {
        loading = true
        when (val r = graph.adminApi.audit(action.trim(), if (reset) "" else next)) {
            is ApiResult.Ok -> { rows = if (reset) r.value.items else rows + r.value.items; next = r.value.next; failure = null }
            else -> failure = r
        }
        loading = false
    }
    LaunchedEffect(action) { kotlinx.coroutines.delay(300); load(true) }
    Column(Modifier.fillMaxSize().testTag("admin-audit"), horizontalAlignment = Alignment.CenterHorizontally) {
        KTextField(action, { action = it.take(64) }, stringResource(R.string.audit_filter_action), ADMIN_COLUMN.padding(horizontal = 16.dp, vertical = 8.dp))
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            failure?.let { f -> item(key = "err") { Banner(ErrorText.text(f) ?: "", Tone.Danger, ADMIN_COLUMN) } }
            if (!loading && rows.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.audit_empty), icon = R.drawable.ic_list) }
            if (rows.isNotEmpty()) item(key = "rows") { online.kourassa.app.ui.kit.GroupCard(rows, ADMIN_COLUMN) { e -> AuditLine(e) } }
            if (next.isNotEmpty()) item(key = "more") { SecondaryButton(stringResource(R.string.orgs_loadMore), onClick = { scope.launch { load(false) } }, modifier = ADMIN_COLUMN.fillMaxWidth()) }
        }
    }
}
