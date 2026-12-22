package online.kourassa.app.ui.prof

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.SearchHit
import online.kourassa.app.api.SearchResult
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.ListRow
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.theme.Tone

private val SEARCH_COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

/** Search rules shared with the server: 3 to 100 characters, trimmed. */
object SearchRules {
    const val MIN = 3
    const val MAX = 100
    fun ready(q: String) = q.trim().length in MIN..MAX
    fun count(r: SearchResult) = r.students.size + r.assignments.size + r.quizzes.size + r.labs.size + r.materials.size + r.classes.size
}

/**
 * The professor's search across the active institution: students, work,
 * materials and classes. A hit opens its class (or its course for a
 * material); typing waits 300 ms before asking.
 */
@Composable
fun ProfSearch(graph: AppGraph, onBack: () -> Unit, onClass: (String, String) -> Unit, onCourse: (String) -> Unit) {
    val org = graph.session.account?.activeOrgId.orEmpty()
    var q by rememberSaveable { mutableStateOf("") }
    var result by remember { mutableStateOf<SearchResult?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var loading by remember { mutableStateOf(false) }
    var attempt by remember { mutableStateOf(0) }
    LaunchedEffect(q, attempt) {
        failure = null
        if (!SearchRules.ready(q)) { result = null; return@LaunchedEffect }
        delay(300)
        loading = true
        when (val r = graph.profApi.search(org, q.trim())) {
            is ApiResult.Ok -> result = r.value
            else -> { failure = r; result = null }
        }
        loading = false
    }
    Column(Modifier.fillMaxSize().testTag("prof-search"), horizontalAlignment = Alignment.CenterHorizontally) {
        BackHeader(stringResource(R.string.search_label), null, onBack)
        KTextField(
            q, { q = it.take(SearchRules.MAX) }, stringResource(R.string.search_label),
            SEARCH_COLUMN.padding(horizontal = 16.dp),
            hint = if (q.isNotEmpty() && !SearchRules.ready(q)) stringResource(R.string.search_hint) else stringResource(R.string.search_placeholder),
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
            keyboardActions = KeyboardActions(onSearch = { attempt++ }),
            trailingIcon = if (q.isEmpty()) null else ({
                IconButton(onClick = { q = "" }) { Icon(painterResource(R.drawable.ic_close), stringResource(R.string.search_clear)) }
            }),
        )
        val r = result
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            failure?.let { f ->
                item(key = "err") {
                    Banner(ErrorText.text(f, mapOf("invalid_q" to R.string.search_invalid, "q_too_long" to R.string.search_invalid)) ?: "", Tone.Danger, SEARCH_COLUMN)
                }
            }
            if (r != null) {
                val n = SearchRules.count(r)
                item(key = "count") {
                    androidx.compose.material3.Text(
                        trp(R.plurals.search_count, n),
                        SEARCH_COLUMN.semantics { liveRegion = LiveRegionMode.Polite },
                        style = androidx.compose.material3.MaterialTheme.typography.labelMedium,
                        color = online.kourassa.app.ui.theme.KTheme.colors.fgMuted,
                    )
                }
                if (n == 0) item(key = "empty") { EmptyState(tr(R.string.search_empty, "q" to q.trim()), body = stringResource(R.string.search_emptyHint), icon = R.drawable.ic_search) }
                group("students", R.string.search_group_students, r.students, { it.name.orEmpty() }, { listOfNotNull(it.email, it.classTitle).joinToString(" · ") }) { onClass(it.classId.orEmpty(), it.classTitle.orEmpty()) }
                group("assignments", R.string.search_group_assignments, r.assignments, { it.title.orEmpty() }, { it.classTitle.orEmpty() }) { onClass(it.classId.orEmpty(), it.classTitle.orEmpty()) }
                group("quizzes", R.string.search_group_quizzes, r.quizzes, { it.title.orEmpty() }, { it.classTitle.orEmpty() }) { onClass(it.classId.orEmpty(), it.classTitle.orEmpty()) }
                group("labs", R.string.search_group_labs, r.labs, { it.title.orEmpty() }, { it.classTitle.orEmpty() }) { onClass(it.classId.orEmpty(), it.classTitle.orEmpty()) }
                group("materials", R.string.search_group_materials, r.materials, { it.title.orEmpty() }, { listOfNotNull(it.courseTitle, it.sectionTitle).joinToString(" · ") }) { onCourse(it.courseId.orEmpty()) }
                group("classes", R.string.search_group_classes, r.classes, { it.title.orEmpty() }, { it.courseTitle.orEmpty() }) { onClass(it.id, it.title.orEmpty()) }
            } else if (loading) {
                item(key = "loading") { androidx.compose.material3.LinearProgressIndicator(SEARCH_COLUMN) }
            }
        }
    }
}

private fun androidx.compose.foundation.lazy.LazyListScope.group(
    key: String,
    title: Int,
    hits: List<SearchHit>,
    name: (SearchHit) -> String,
    sub: (SearchHit) -> String,
    open: (SearchHit) -> Unit,
) {
    if (hits.isEmpty()) return
    item(key = "g-$key") {
        KCard(SEARCH_COLUMN, contentPadding = PaddingValues(vertical = 8.dp)) {
            SectionTitle(stringResource(title), Modifier.padding(horizontal = 16.dp))
            for (h in hits) {
                val archived = h.classArchived || h.archived
                ListRow(
                    name(h),
                    subtitle = listOf(sub(h), if (archived) stringResource(R.string.search_classArchived) else "").filter { it.isNotBlank() }.joinToString(" · ").ifBlank { null },
                    onClick = { open(h) },
                )
            }
        }
    }
}
