package online.kourassa.app.ui.student

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.MyClass
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLiveRefresh
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.SectionTitle

/** The student's classes (web /home's list), then their projects and PhD records; a tap opens one. */
@Composable
fun StudentClasses(graph: AppGraph, onClass: (MyClass) -> Unit) {
    val live = rememberLiveRefresh(graph, *CLASS_EVENTS)
    val classes = rememberLoaded(refresh = live) { graph.studentApi.classes() }
    val projects = rememberLoaded(refresh = live) { graph.projectsApi.list() }
    val phds = rememberLoaded(refresh = live) { graph.phdApi.list() }
    var project by rememberSaveable { mutableStateOf<String?>(null) }
    var phd by rememberSaveable { mutableStateOf<String?>(null) }
    project?.let { ProjectScreen(graph, it, onBack = { project = null; projects.reload() }); return }
    phd?.let { PhdScreen(graph, it, onBack = { phd = null; phds.reload() }); return }
    LoadedContent(classes) { list ->
        val myProjects = projects.value.orEmpty()
        val myPhds = phds.value.orEmpty()
        if (list.isEmpty() && myProjects.isEmpty() && myPhds.isEmpty()) {
            EmptyState(stringResource(R.string.home_noClasses), body = stringResource(R.string.home_noClassesHint), icon = R.drawable.ic_school)
        } else {
            LazyColumn(
                Modifier.fillMaxSize().testTag("student-classes"),
                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 4.dp, bottom = 24.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                if (list.isNotEmpty()) item(key = "classes") { ClassList(list, onClass, Modifier.widthIn(max = 720.dp).fillMaxWidth()) }
                if (myProjects.isNotEmpty()) {
                    item(key = "projects-title") { online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.projects_studentTitle), Modifier.widthIn(max = 720.dp).padding(top = 4.dp)) }
                    items(myProjects, key = { "p" + it.id }) { p -> ProjectCard(p, Modifier.widthIn(max = 720.dp)) { project = p.id } }
                }
                if (myPhds.isNotEmpty()) {
                    item(key = "phd-title") { online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.phd_studentTitle), Modifier.widthIn(max = 720.dp).padding(top = 4.dp)) }
                    items(myPhds, key = { "d" + it.id }) { d -> PhdCard(d, Modifier.widthIn(max = 720.dp)) { phd = d.id } }
                }
            }
        }
    }
}
