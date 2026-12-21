package online.kourassa.app.ui.prof

import androidx.activity.compose.BackHandler
import androidx.annotation.DrawableRes
import androidx.annotation.StringRes
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.ListRow
import online.kourassa.app.ui.kit.SectionTitle

/** The professor's tools reached from the More tab, each a full screen. */
enum class ProfTool(@StringRes val label: Int, @DrawableRes val icon: Int, val webPath: String) {
    Search(R.string.search_label, R.drawable.ic_search, "/workspace"),
    Surveys(R.string.nav_surveys, R.drawable.ic_list, "/workspace/surveys"),
    Projects(R.string.nav_projects, R.drawable.ic_groups, "/workspace/projects"),
    Phd(R.string.nav_phd, R.drawable.ic_school, "/workspace/phd"),
    Rubrics(R.string.nav_rubrics, R.drawable.ic_grades, "/workspace/rubrics"),
    Feedback(R.string.nav_feedback, R.drawable.ic_chat, "/workspace/feedback"),
    Mcp(R.string.nav_mcp, R.drawable.ic_link, "/workspace/mcp"),
}

/** The card of tool links shown on the More tab. */
@Composable
fun ProfToolLinks(onOpen: (ProfTool) -> Unit) {
    KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(vertical = 12.dp)) {
        SectionTitle(stringResource(R.string.mobile_tools), Modifier.padding(horizontal = 20.dp))
        for (t in ProfTool.entries) ListRow(stringResource(t.label), icon = t.icon, onClick = { onOpen(t) })
    }
}

/** One open tool, full screen, with back to the More tab. */
@Composable
fun ProfToolScreen(graph: AppGraph, tool: ProfTool, onBack: () -> Unit, onClass: (String, String) -> Unit) {
    var course by rememberSaveable { mutableStateOf<String?>(null) }
    course?.let { id ->
        BackHandler { course = null }
        CourseScreen(graph, id, onBack = { course = null })
        return
    }
    BackHandler(onBack = onBack)
    when (tool) {
        ProfTool.Search -> ProfSearch(graph, onBack, onClass, onCourse = { course = it })
        ProfTool.Surveys -> Column(Modifier.fillMaxSize()) {
            BackHeader(stringResource(R.string.gsurveys_title), null, onBack)
            ProfSurveysTab(graph, null, graph.session.account?.impersonating == true)
        }
        else -> Column(Modifier.fillMaxSize()) {
            BackHeader(stringResource(tool.label), null, onBack)
            WebTab(graph, tool.webPath)
        }
    }
}
