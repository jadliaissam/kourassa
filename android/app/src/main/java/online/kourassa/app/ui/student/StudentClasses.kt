package online.kourassa.app.ui.student

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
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

/** The student's classes (web /home's list); a tap opens the class. */
@Composable
fun StudentClasses(graph: AppGraph, onClass: (MyClass) -> Unit) {
    val live = rememberLiveRefresh(graph, *CLASS_EVENTS)
    val classes = rememberLoaded(refresh = live) { graph.studentApi.classes() }
    LoadedContent(classes) { list ->
        if (list.isEmpty()) {
            EmptyState(stringResource(R.string.home_noClasses), body = stringResource(R.string.home_noClassesHint), icon = R.drawable.ic_school)
        } else {
            LazyColumn(
                Modifier.fillMaxSize().testTag("student-classes"),
                contentPadding = PaddingValues(16.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                items(list, key = { it.classId }) { c -> ClassCard(c, { onClass(c) }, Modifier.widthIn(max = 720.dp)) }
            }
        }
    }
}
