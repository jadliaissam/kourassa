package online.kourassa.app.ui.prof

import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.ui.unit.sp
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.clickable
import androidx.compose.foundation.background
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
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
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.ContentApi
import online.kourassa.app.api.Course
import online.kourassa.app.api.CourseInput
import online.kourassa.app.api.CourseItem
import online.kourassa.app.api.GenerateInput
import online.kourassa.app.api.ItemCreate
import online.kourassa.app.api.ItemUpdate
import online.kourassa.app.api.MaterialNode
import online.kourassa.app.api.SchoolClass
import online.kourassa.app.api.Section
import online.kourassa.app.grade.Grader
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberFileOpener
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.DangerButton
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.ListRow
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.Segmented
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.markdown.Markdown
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

private val COLUMN = Modifier.widthIn(max = 720.dp).fillMaxWidth()

/** The professor's courses (web /workspace/courses): their own and those shared with them. */
@Composable
fun ProfCourses(graph: AppGraph) {
    val c = KTheme.colors
    var shared by rememberSaveable { mutableStateOf(false) }
    var open by rememberSaveable { mutableStateOf<String?>(null) }
    var creating by remember { mutableStateOf(false) }
    val list = rememberLoaded(shared) { graph.contentApi.courses(shared) }
    open?.let { id ->
        BackHandler { open = null; list.reload() }
        CourseScreen(graph, id, onBack = { open = null; list.reload() })
        return
    }
    Column(Modifier.fillMaxSize().testTag("prof-courses"), horizontalAlignment = Alignment.CenterHorizontally) {
        androidx.compose.foundation.layout.Row(COLUMN.padding(horizontal = 16.dp, vertical = 2.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            for ((v, label) in listOf(false to stringResource(R.string.courses_list_mine), true to stringResource(R.string.courses_list_shared))) {
                online.kourassa.app.ui.kit.FilterPill(label, shared == v, { shared = v })
            }
        }
        LoadedContent(list) { page ->
            online.kourassa.app.ui.kit.FabBox(if (!shared && graph.session.account?.impersonating != true) stringResource(R.string.course_new) else null, { creating = true }) {
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 8.dp, bottom = 96.dp), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                if (page.courses.isEmpty()) item(key = "empty") {
                    if (shared) EmptyState(stringResource(R.string.courses_shared_empty), body = stringResource(R.string.courses_shared_emptyHint), icon = R.drawable.ic_book)
                    else EmptyState(stringResource(R.string.workspace_courses_empty), body = stringResource(R.string.workspace_courses_emptyHint), icon = R.drawable.ic_book)
                }
                if (page.courses.isNotEmpty()) item(key = "list") {
                    online.kourassa.app.ui.kit.GroupCard(page.courses, COLUMN) { co ->
                        val sub = listOfNotNull(co.owner?.takeIf { co.access != "owner" }?.displayName, co.description.takeIf { it.isNotBlank() }?.lineSequence()?.first()?.take(80)).joinToString(" · ")
                        online.kourassa.app.ui.kit.KRow(co.title, subtitle = sub, icon = R.drawable.ic_book, tone = Tone.Brand, onClick = { open = co.id }) {
                            if (co.access != "owner") StatusChip(stringResource(accessLabel(co.access)), Tone.Brand)
                        }
                    }
                }
            }
            }
        }
    }
    if (creating) CourseInfoDialog(graph, null, onDismiss = { creating = false }) { creating = false; open = it.id }
}

private fun accessLabel(a: String) = when (a) {
    "read" -> R.string.course_access_read
    "copy" -> R.string.course_access_copy
    "edit" -> R.string.course_access_edit
    else -> R.string.course_access_owner
}

@Composable
private fun CourseInfoDialog(graph: AppGraph, course: Course?, onDismiss: () -> Unit, onSaved: (Course) -> Unit) {
    val scope = rememberCoroutineScope()
    var title by remember { mutableStateOf(course?.title.orEmpty()) }
    var description by remember { mutableStateOf(course?.description.orEmpty()) }
    var language by remember { mutableStateOf(course?.language ?: "fr") }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(if (course == null) R.string.course_new else R.string.course_info_title)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                ErrorText.text(failure, ContentApi.ITEM_ERRORS)?.let { Banner(it, Tone.Danger) }
                KTextField(title, { title = it.take(200) }, stringResource(R.string.course_field_title))
                KTextField(description, { description = it.take(2000) }, stringResource(R.string.course_field_description), singleLine = false, minLines = 3)
                Text(stringResource(R.string.course_field_language), style = MaterialTheme.typography.labelMedium)
                Segmented(listOf("fr" to stringResource(R.string.course_language_fr), "ar" to stringResource(R.string.course_language_ar), "en" to stringResource(R.string.course_language_en)), language, { language = it })
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(R.string.common_save), enabled = title.isNotBlank(), onClick = {
                scope.launch {
                    val input = CourseInput(title.trim(), description.trim(), language)
                    when (val r = if (course == null) graph.contentApi.createCourse(input) else graph.contentApi.updateCourse(course.id, input)) {
                        is ApiResult.Ok -> onSaved(r.value)
                        else -> failure = r
                    }
                }
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

private enum class CourseTab { Content, Syllabus, Questions, Sharing }

/** One course (web /workspace/courses/{id}): its outline, syllabus, question bank and sharing. */
@Composable
internal fun CourseScreen(graph: AppGraph, id: String, onBack: () -> Unit) {
    val c = KTheme.colors
    val course = rememberLoaded(id) { graph.contentApi.course(id) }
    var tab by rememberSaveable(id) { mutableStateOf(CourseTab.Content) }
    var editing by remember { mutableStateOf(false) }
    val co = course.value
    Column(Modifier.fillMaxSize().testTag("prof-course")) {
        val sharedBy = co?.let { x -> x.owner?.takeIf { x.access != "owner" }?.let { o -> tr(R.string.course_sharedBy, "name" to o.displayName, "access" to stringResource(accessLabel(x.access))) } }
        BackHeader(co?.title ?: "", sharedBy, onBack) {
            if (co?.access == "owner") IconButton(onClick = { editing = true }) { Icon(painterResource(R.drawable.ic_settings), stringResource(R.string.course_info_title), tint = c.fgMuted) }
        }
        val tabs = buildList {
            add(CourseTab.Content to stringResource(R.string.course_tab_content))
            add(CourseTab.Syllabus to stringResource(R.string.syllabus_title))
            add(CourseTab.Questions to stringResource(R.string.course_tab_questions))
            if (co?.access == "owner") add(CourseTab.Sharing to stringResource(R.string.share_title))
        }
        online.kourassa.app.ui.kit.UnderlineTabs(tabs, tab, { tab = it })
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
            LoadedContent(course) { x ->
                when (tab) {
                    CourseTab.Content -> OutlineTab(graph, x)
                    CourseTab.Syllabus -> MarkdownEditor(x.syllabusMd, x.canEdit, stringResource(R.string.syllabus_hint), stringResource(R.string.syllabus_saved)) { md -> graph.contentApi.saveSyllabus(x.id, md).also { if (it is ApiResult.Ok) course.reload() } }
                    CourseTab.Questions -> QuestionsTab(graph, x)
                    CourseTab.Sharing -> SharingTab(graph, x)
                }
            }
        }
    }
    if (editing && co != null) CourseInfoDialog(graph, co, onDismiss = { editing = false }) { editing = false; course.reload() }
}

/** A Markdown text with Write and Preview, saved on demand. */
@Composable
internal fun MarkdownEditor(initial: String, editable: Boolean, hint: String?, savedText: String, save: suspend (String) -> ApiResult<*>) {
    val scope = rememberCoroutineScope()
    var text by remember(initial) { mutableStateOf(initial) }
    var preview by rememberSaveable { mutableStateOf(!editable) }
    var result by remember { mutableStateOf<ApiResult<*>?>(null) }
    var busy by remember { mutableStateOf(false) }
    Column(COLUMN.verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        if (editable) Segmented(listOf(false to stringResource(R.string.markdown_write), true to stringResource(R.string.markdown_preview)), preview, { preview = it })
        when (val r = result) {
            is ApiResult.Ok -> Banner(savedText, Tone.Success)
            null -> {}
            else -> ErrorText.text(r, ContentApi.ITEM_ERRORS)?.let { Banner(it, Tone.Danger) }
        }
        if (preview) {
            KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) { Markdown(text) }
        } else {
            KTextField(text, { text = it.take(100_000); result = null }, stringResource(R.string.items_body), hint = hint, singleLine = false, minLines = 12)
        }
        if (editable) PrimaryButton(stringResource(R.string.common_save), loading = busy, enabled = text != initial || result != null, modifier = Modifier.fillMaxWidth(), onClick = {
            busy = true
            scope.launch { result = save(text); busy = false }
        })
    }
}

/** The course outline: sections and chapters; a tap opens a section's items. */
@Composable
private fun OutlineTab(graph: AppGraph, course: Course) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val sections = rememberLoaded(course.id) { graph.contentApi.sections(course.id) }
    var open by rememberSaveable(course.id) { mutableStateOf<Pair<String, String>?>(null) }
    var naming by remember { mutableStateOf<Triple<String?, String?, String>?>(null) }
    var deleting by remember { mutableStateOf<Section?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var importing by remember { mutableStateOf(false) }
    var copying by remember { mutableStateOf(false) }
    if (importing) ImportSectionsDialog(graph, course.id, null) { importing = false; sections.reload() }
    if (copying) CopySectionsDialog(graph, course.id) { copying = false; sections.reload() }
    open?.let { (sid, title) ->
        BackHandler { open = null; sections.reload() }
        SectionItems(graph, course, sid, title, onBack = { open = null; sections.reload() })
        return
    }
    fun move(list: List<Section>, parent: String?, s: Section, by: Int) {
        val ids = list.map { it.id }.toMutableList()
        val i = ids.indexOf(s.id)
        val j = i + by
        if (i < 0 || j !in ids.indices) return
        ids[i] = ids[j].also { ids[j] = ids[i] }
        scope.launch { val r = graph.contentApi.orderSections(course.id, parent, ids); failure = if (r is ApiResult.Ok) null else r; sections.reload() }
    }
    LoadedContent(sections) { list ->
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            item(key = "err") { ErrorText.text(failure, ContentApi.ITEM_ERRORS)?.let { Banner(it, Tone.Danger, COLUMN) } }
            if (course.canEdit) item(key = "add") { SecondaryButton(stringResource(R.string.outline_addSectionGhost), onClick = { naming = Triple(null, null, "") }, modifier = COLUMN) }
            if (course.canEdit) item(key = "import") {
                Row(COLUMN, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    GhostButton(stringResource(R.string.import_open), onClick = { importing = true })
                    GhostButton(stringResource(R.string.copy_open), onClick = { copying = true })
                }
            }
            if (list.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.materials_empty), icon = R.drawable.ic_book) }
            items(list, key = { it.id }) { s ->
                // The redesign's outline: a card per part, its chapters on a tinted band under it.
                KCard(COLUMN, contentPadding = PaddingValues(vertical = 2.dp)) {
                    OutlineRow(s, course.canEdit, part = true, onOpen = { open = s.id to s.title }, onRename = { naming = Triple(s.id, null, s.title) }, onDelete = { deleting = s }, onUp = { move(list, null, s, -1) }, onDown = { move(list, null, s, 1) })
                    for (ch in s.chapters) {
                        online.kourassa.app.ui.kit.RowDivider(start = 14.dp)
                        Box(Modifier.background(c.surfaceSunken.copy(alpha = 0.5f))) {
                            OutlineRow(ch, course.canEdit, part = false, onOpen = { open = ch.id to ch.title }, onRename = { naming = Triple(ch.id, s.id, ch.title) }, onDelete = { deleting = ch }, onUp = { move(s.chapters, s.id, ch, -1) }, onDown = { move(s.chapters, s.id, ch, 1) })
                        }
                    }
                    if (course.canEdit) {
                        online.kourassa.app.ui.kit.RowDivider(start = 14.dp)
                        Text(
                            stringResource(R.string.section_addChapter),
                            style = MaterialTheme.typography.labelLarge.copy(fontSize = 13.sp),
                            color = c.primary,
                            modifier = Modifier.fillMaxWidth().clickable(role = androidx.compose.ui.semantics.Role.Button) { naming = Triple(null, s.id, "") }.padding(horizontal = 14.dp, vertical = 14.dp),
                        )
                    }
                }
            }
        }
    }
    naming?.let { (sid, parent, title0) ->
        var title by remember(sid, parent) { mutableStateOf(title0) }
        AlertDialog(
            onDismissRequest = { naming = null },
            title = { Text(stringResource(if (parent != null && sid == null) R.string.section_addChapter else R.string.outline_newSection)) },
            text = { KTextField(title, { title = it.take(200) }, stringResource(R.string.items_title)) },
            confirmButton = {
                PrimaryButton(stringResource(R.string.common_save), enabled = title.isNotBlank(), onClick = {
                    naming = null
                    scope.launch {
                        val r = if (sid == null) graph.contentApi.createSection(course.id, title.trim(), parent) else graph.contentApi.renameSection(course.id, sid, title.trim())
                        failure = if (r is ApiResult.Ok) null else r
                        sections.reload()
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { naming = null }) },
            containerColor = c.surface,
        )
    }
    deleting?.let { s ->
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text(tr(R.string.items_deleteTitle, "title" to s.title)) },
            text = { Text(stringResource(R.string.items_deleteBody)) },
            confirmButton = { DangerButton(stringResource(R.string.common_delete), onClick = { deleting = null; scope.launch { val r = graph.contentApi.deleteSection(course.id, s.id); failure = if (r is ApiResult.Ok) null else r; sections.reload() } }) },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { deleting = null }) },
            containerColor = c.surface,
        )
    }
}

@Composable
private fun OutlineRow(s: Section, canEdit: Boolean, part: Boolean, onOpen: () -> Unit, onRename: () -> Unit, onDelete: () -> Unit, onUp: () -> Unit, onDown: () -> Unit) {
    val c = KTheme.colors
    var menu by remember { mutableStateOf(false) }
    Row(
        Modifier.fillMaxWidth().heightIn(min = 54.dp).clickable(onClickLabel = s.title, onClick = onOpen)
            .padding(start = if (part) 14.dp else 26.dp, end = 6.dp, top = 8.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (!part) Box(Modifier.size(width = 2.dp, height = 28.dp).background(c.successSubtle))
        Column(Modifier.weight(1f)) {
            Text(s.title, style = if (part) MaterialTheme.typography.titleSmall else MaterialTheme.typography.bodyMedium.copy(fontWeight = androidx.compose.ui.text.font.FontWeight.SemiBold), color = c.fg)
            Text(online.kourassa.app.i18n.trp(R.plurals.materials_meta_items, s.items), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
        }
        if (canEdit) Box {
            IconButton(onClick = { menu = true }) { Icon(painterResource(R.drawable.ic_menu), stringResource(R.string.common_edit), tint = c.fgMuted) }
            androidx.compose.material3.DropdownMenu(expanded = menu, onDismissRequest = { menu = false }, containerColor = c.surface) {
                androidx.compose.material3.DropdownMenuItem(text = { Text(stringResource(R.string.surveys_builder_moveUp)) }, onClick = { menu = false; onUp() })
                androidx.compose.material3.DropdownMenuItem(text = { Text(stringResource(R.string.surveys_builder_moveDown)) }, onClick = { menu = false; onDown() })
                androidx.compose.material3.DropdownMenuItem(text = { Text(stringResource(R.string.common_edit)) }, onClick = { menu = false; onRename() })
                androidx.compose.material3.DropdownMenuItem(text = { Text(stringResource(R.string.common_delete), color = c.dangerFg) }, onClick = { menu = false; onDelete() })
            }
        }
    }
}

private fun kindIcon(kind: String) = when (kind) {
    "link" -> R.drawable.ic_link
    "file" -> R.drawable.ic_download
    "video" -> R.drawable.ic_visibility
    else -> R.drawable.ic_book
}

/** A section's items: pages, links, files and videos; add, edit, reorder, delete. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SectionItems(graph: AppGraph, course: Course, sectionId: String, title: String, onBack: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val open = rememberFileOpener(graph)
    val items = rememberLoaded(sectionId) { graph.contentApi.items(course.id, sectionId) }
    var editing by rememberSaveable { mutableStateOf<String?>(null) }
    var adding by remember { mutableStateOf<String?>(null) }
    var deleting by remember { mutableStateOf<CourseItem?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var busy by remember { mutableStateOf(false) }
    var importing by remember { mutableStateOf(false) }
    if (importing) ImportSectionsDialog(graph, course.id, parentId = sectionId) { importing = false; items.reload() }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        val p = graph.filesApi.describe(uri) ?: return@rememberLauncherForActivityResult
        busy = true
        scope.launch {
            when (val up = graph.filesApi.uploadCourseFile(course.id, p)) {
                is ApiResult.Ok -> {
                    val r = graph.contentApi.createItem(course.id, sectionId, ItemCreate("file", p.name.substringBeforeLast('.').ifBlank { p.name }.take(200), fileId = up.value.id))
                    failure = if (r is ApiResult.Ok) null else r
                }
                else -> failure = up
            }
            busy = false
            items.reload()
        }
    }
    editing?.let { iid ->
        BackHandler { editing = null; items.reload() }
        ItemEditor(graph, course, iid, onBack = { editing = null; items.reload() })
        return
    }
    Column(Modifier.fillMaxSize()) {
        BackHeader(title, null, onBack)
        LoadedContent(items) { list ->
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                item(key = "err") { ErrorText.text(failure, ContentApi.ITEM_ERRORS)?.let { Banner(it, Tone.Danger, COLUMN) } }
                if (busy) item(key = "busy") { Text(stringResource(R.string.items_uploading), color = c.fgMuted) }
                if (course.canEdit) item(key = "add") {
                    FlowRow(COLUMN, horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        SecondaryButton(stringResource(R.string.items_addPage), onClick = { adding = "page" })
                        SecondaryButton(stringResource(R.string.items_addLink), onClick = { adding = "link" })
                        SecondaryButton(stringResource(R.string.items_addVideo), onClick = { adding = "video" })
                        SecondaryButton(stringResource(R.string.items_addFile), onClick = { picker.launch(arrayOf("*/*")) }, enabled = !busy)
                        GhostButton(stringResource(R.string.import_openChapters), onClick = { importing = true })
                    }
                }
                if (list.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.items_empty), icon = R.drawable.ic_book) }
                items(list.sortedBy { it.position }, key = { it.id }) { it ->
                    KCard(COLUMN, contentPadding = PaddingValues(horizontal = 8.dp, vertical = 4.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Box(Modifier.weight(1f)) {
                                ListRow(it.title, subtitle = it.url ?: it.file?.name, icon = kindIcon(it.kind), onClick = {
                                    when {
                                        course.canEdit -> editing = it.id
                                        it.file != null -> open(it.file.url, it.file.name, it.file.mime)
                                        else -> editing = it.id
                                    }
                                })
                            }
                            if (course.canEdit) {
                                val sorted = list.sortedBy { x -> x.position }
                                IconButton(onClick = {
                                    val ids = sorted.map { x -> x.id }.toMutableList(); val i = ids.indexOf(it.id)
                                    if (i > 0) { ids[i] = ids[i - 1].also { ids[i - 1] = ids[i] }; scope.launch { graph.contentApi.orderItems(course.id, sectionId, ids); items.reload() } }
                                }) { Icon(painterResource(R.drawable.ic_arrow_up), stringResource(R.string.surveys_builder_moveUp), tint = c.fgMuted) }
                                IconButton(onClick = { deleting = it }) { Icon(painterResource(R.drawable.ic_close), stringResource(R.string.common_delete), tint = c.fgMuted) }
                            }
                        }
                    }
                }
                item(key = "ai") { Box(COLUMN) { SectionAiPanel(graph, course.id, sectionId, readOnly = course.access != "owner") } }
            }
        }
    }
    adding?.let { kind ->
        var t by remember(kind) { mutableStateOf("") }
        var url by remember(kind) { mutableStateOf("") }
        AlertDialog(
            onDismissRequest = { adding = null },
            title = { Text(stringResource(when (kind) { "link" -> R.string.items_addLink; "video" -> R.string.items_addVideo; else -> R.string.items_addPage })) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    KTextField(t, { t = it.take(200) }, stringResource(R.string.items_title))
                    if (kind != "page") KTextField(url, { url = it.take(2000) }, stringResource(if (kind == "video") R.string.items_videoUrl else R.string.items_url), hint = if (kind == "video") stringResource(R.string.items_videoHint) else null)
                }
            },
            confirmButton = {
                PrimaryButton(stringResource(R.string.common_create), enabled = t.isNotBlank() && (kind == "page" || url.isNotBlank()), onClick = {
                    adding = null
                    scope.launch {
                        when (val r = graph.contentApi.createItem(course.id, sectionId, ItemCreate(kind, t.trim(), url.trim().ifEmpty { null }))) {
                            is ApiResult.Ok -> { failure = null; if (kind == "page") editing = r.value.id }
                            else -> failure = r
                        }
                        items.reload()
                    }
                })
            },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { adding = null }) },
            containerColor = c.surface,
        )
    }
    deleting?.let { x ->
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text(tr(R.string.items_deleteTitle, "title" to x.title)) },
            text = { Text(stringResource(R.string.items_deleteBody)) },
            confirmButton = { DangerButton(stringResource(R.string.common_delete), onClick = { deleting = null; scope.launch { val r = graph.contentApi.deleteItem(course.id, x.id); failure = if (r is ApiResult.Ok) null else r; items.reload() } }) },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { deleting = null }) },
            containerColor = c.surface,
        )
    }
}

/** One item: a page's Markdown with preview, or a link's or video's address; a file opens. */
@Composable
private fun ItemEditor(graph: AppGraph, course: Course, itemId: String, onBack: () -> Unit) {
    val scope = rememberCoroutineScope()
    val open = rememberFileOpener(graph)
    val item = rememberLoaded(itemId) { graph.contentApi.item(course.id, itemId) }
    Column(Modifier.fillMaxSize()) {
        BackHeader(item.value?.title ?: "", null, onBack)
        LoadedContent(item) { it ->
            var title by remember(it.id) { mutableStateOf(it.title) }
            var url by remember(it.id) { mutableStateOf(it.url.orEmpty()) }
            var result by remember { mutableStateOf<ApiResult<*>?>(null) }
            when (it.kind) {
                "page" -> Column {
                    var aiOpen by remember(it.id) { mutableStateOf(false) }
                    var aiText by remember(it.id) { mutableStateOf<String?>(null) }
                    KTextField(title, { v -> title = v.take(200) }, stringResource(R.string.items_title), COLUMN.padding(horizontal = 16.dp), enabled = course.canEdit)
                    if (course.canEdit) GhostButton(stringResource(R.string.section_aiGenerate), onClick = { aiOpen = true }, modifier = Modifier.padding(horizontal = 16.dp))
                    if (aiOpen) ItemAiGenerate(graph, course.id, it.id, title, onDismiss = { aiOpen = false }, onDone = { md -> aiOpen = false; aiText = md })
                    androidx.compose.runtime.key(aiText) {
                        MarkdownEditor(aiText ?: it.bodyMd.orEmpty(), course.canEdit, stringResource(R.string.items_pageHint), stringResource(R.string.items_saved)) { md -> graph.contentApi.updateItem(course.id, it.id, ItemUpdate(title.trim(), bodyMd = md)) }
                    }
                }
                else -> Column(COLUMN.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    when (val r = result) {
                        is ApiResult.Ok -> Banner(stringResource(R.string.items_saved), Tone.Success)
                        null -> {}
                        else -> ErrorText.text(r, ContentApi.ITEM_ERRORS)?.let { msg -> Banner(msg, Tone.Danger) }
                    }
                    KTextField(title, { v -> title = v.take(200) }, stringResource(R.string.items_title), enabled = course.canEdit)
                    if (it.kind != "file") KTextField(url, { v -> url = v.take(2000) }, stringResource(if (it.kind == "video") R.string.items_videoUrl else R.string.items_url), enabled = course.canEdit)
                    it.file?.let { f -> ListRow(f.name, subtitle = tr(R.string.items_sizeKb, "size" to (f.size / 1024)), icon = R.drawable.ic_download, onClick = { open(f.url, f.name, f.mime) }) }
                    if (course.canEdit) PrimaryButton(stringResource(R.string.common_save), onClick = {
                        scope.launch { result = graph.contentApi.updateItem(course.id, it.id, ItemUpdate(title.trim(), url = if (it.kind == "file") null else url.trim())) }
                    })
                }
            }
        }
    }
}

/** The question bank: the questions, AI generation and its drafts to accept or discard. */
@Composable
private fun QuestionsTab(graph: AppGraph, course: Course) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val bank = rememberLoaded(course.id) { graph.contentApi.bank(course.id) }
    var tick by remember { mutableStateOf(0) }
    val drafts = rememberLoaded(course.id, refresh = tick) { graph.contentApi.drafts(course.id) }
    val gens = rememberLoaded(course.id, refresh = tick) { graph.contentApi.generations(course.id) }
    var generating by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var editing by rememberSaveable(course.id) { mutableStateOf<String?>(null) }
    var copying by remember { mutableStateOf(false) }
    editing?.let { qid ->
        BackHandler { editing = null; bank.reload() }
        QuestionEditorScreen(graph, course.id, qid.ifEmpty { null }, onBack = { editing = null; bank.reload() }, onSaved = { editing = null; bank.reload() })
        return
    }
    if (copying) CopyQuestionsDialog(graph, course.id, onDone = { copying = false; bank.reload() })
    // A running generation: read it again every few seconds until it ends.
    val running = gens.value.orEmpty().any { it.status == "queued" || it.status == "running" }
    LaunchedEffect(running) { while (running) { delay(4_000); tick++ } }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        item(key = "err") { ErrorText.text(failure, ContentApi.GENERATE_ERRORS)?.let { Banner(it, Tone.Danger, COLUMN) } }
        if (course.canEdit) item(key = "new") { PrimaryButton(stringResource(R.string.questions_new), onClick = { editing = "" }, modifier = COLUMN, icon = R.drawable.ic_add) }
        if (course.canEdit) item(key = "gen") { SecondaryButton(stringResource(R.string.aiGen_generate), onClick = { generating = true }, modifier = COLUMN) }
        if (course.access == "owner") item(key = "copy") { GhostButton(stringResource(R.string.qcopy_open), onClick = { copying = true }, modifier = COLUMN) }
        val g = gens.value.orEmpty().take(3)
        if (g.isNotEmpty()) item(key = "gens") {
            KCard(COLUMN, contentPadding = PaddingValues(14.dp)) {
                SectionTitle(stringResource(R.string.aiGen_recent))
                for (x in g) Text(listOf(x.topic.ifBlank { "—" }, x.status, if (x.drafts > 0) tr(R.string.aiGen_done, "drafts" to x.drafts) else "").filter(String::isNotEmpty).joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
            }
        }
        val d = drafts.value.orEmpty()
        if (d.isNotEmpty()) {
            item(key = "dt") { online.kourassa.app.ui.kit.SectionHeader("${stringResource(R.string.aiGen_drafts)} · ${d.size}", COLUMN.padding(top = 6.dp)) }
            items(d, key = { "d" + it.id }) { x ->
                KCard(COLUMN, contentPadding = PaddingValues(14.dp)) {
                    Text(stringResource(kindName(x.kind)) + " · ${Grader.num(x.points)} pts", style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    Markdown(x.promptMd)
                    for (ch in x.choices) Text((if (ch.correct) "✓ " else "• ") + ch.text, style = MaterialTheme.typography.bodySmall, color = if (ch.correct) c.successFg else c.fg)
                    if (course.canEdit) Row(Modifier.padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        SecondaryButton(stringResource(R.string.aiGen_discard), onClick = { scope.launch { graph.contentApi.discardDraft(course.id, x.id); tick++ } }, modifier = Modifier.weight(1f))
                        PrimaryButton(stringResource(R.string.aiGen_acceptToBank), onClick = { scope.launch { val r = graph.contentApi.acceptDraft(course.id, x.id); failure = if (r is ApiResult.Ok) null else r; tick++; bank.reload() } }, modifier = Modifier.weight(2f))
                    }
                }
            }
        }
        item(key = "bt") { online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.course_tab_questions), COLUMN.padding(top = 6.dp)) }
        val qs = bank.value?.questions.orEmpty()
        if (qs.isEmpty()) item(key = "be") { Text(stringResource(R.string.quizzes_bankEmpty), color = c.fgMuted) }
        if (qs.isNotEmpty()) item(key = "bank") {
            online.kourassa.app.ui.kit.GroupCard(qs.withIndex().toList(), COLUMN) { (i, q) ->
                online.kourassa.app.ui.kit.KRow(
                    q.excerpt,
                    subtitle = listOf(stringResource(kindName(q.kind)), "${Grader.num(q.points)} pts", q.tags.joinToString(", ")).filter(String::isNotEmpty).joinToString(" · "),
                    icon = R.drawable.ic_list,
                    tone = listOf(Tone.Brand, Tone.Accent, Tone.Warning, Tone.Success)[i % 4],
                    onClick = if (course.canEdit) ({ editing = q.id }) else null,
                )
            }
        }
    }
    if (generating) GenerateDialog(graph, course, onDismiss = { generating = false }) { generating = false; tick++ }
}

@Composable
private fun GenerateDialog(graph: AppGraph, course: Course, onDismiss: () -> Unit, onStarted: () -> Unit) {
    val scope = rememberCoroutineScope()
    var topic by remember { mutableStateOf("") }
    var provider by remember { mutableStateOf("anthropic") }
    var level by remember { mutableStateOf("mixed") }
    var counts by remember { mutableStateOf(mapOf("single" to 3, "multiple" to 0, "true_false" to 0, "short_text" to 0, "essay" to 0)) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.aiGen_dialogTitle)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                ErrorText.text(failure, ContentApi.GENERATE_ERRORS)?.let { Banner(it, Tone.Danger) }
                KTextField(topic, { topic = it.take(500) }, stringResource(R.string.aiGen_topic), hint = stringResource(R.string.aiGen_topicHint), singleLine = false)
                Text(stringResource(R.string.aiGen_counts), style = MaterialTheme.typography.labelMedium)
                for ((k, n) in counts) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(stringResource(kindName(k)), Modifier.weight(1f))
                        GhostButton("−", onClick = { counts = counts + (k to (n - 1).coerceAtLeast(0)) })
                        Text(n.toString(), Modifier.padding(horizontal = 8.dp))
                        GhostButton("+", onClick = { counts = counts + (k to (n + 1).coerceAtMost(10)) })
                    }
                }
                Text(stringResource(R.string.aiGen_level), style = MaterialTheme.typography.labelMedium)
                online.kourassa.app.ui.student.Picker(
                    stringResource(R.string.aiGen_level),
                    listOf("discovery" to R.string.aiGen_level_discovery, "intermediate" to R.string.aiGen_level_intermediate, "advanced" to R.string.aiGen_level_advanced, "mixed" to R.string.aiGen_level_mixed).map { online.kourassa.app.api.Choice(it.first, stringResource(it.second)) },
                    level, "—", true,
                ) { level = it }
                online.kourassa.app.ui.student.Picker(
                    stringResource(R.string.aiGen_provider),
                    listOf("anthropic" to R.string.ai_provider_anthropic, "openai" to R.string.ai_provider_openai, "gemini" to R.string.ai_provider_gemini).map { online.kourassa.app.api.Choice(it.first, stringResource(it.second)) },
                    provider, "—", true,
                ) { provider = it }
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(R.string.aiGen_generate), enabled = topic.isNotBlank() && counts.values.sum() > 0, onClick = {
                scope.launch {
                    val input = GenerateInput(provider, topic.trim(), counts.filterValues { it > 0 }, level, course.language)
                    when (val r = graph.contentApi.generate(course.id, input)) {
                        is ApiResult.Ok -> onStarted()
                        else -> failure = r
                    }
                }
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = onDismiss) },
        containerColor = KTheme.colors.surface,
    )
}

/** Sharing (owner): the colleagues who have the course and their access; find one by email to add. */
@Composable
private fun SharingTab(graph: AppGraph, course: Course) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val list = rememberLoaded(course.id) { graph.contentApi.collaborators(course.id) }
    var email by remember { mutableStateOf("") }
    var found by remember { mutableStateOf<online.kourassa.app.api.Colleague?>(null) }
    var notFound by remember { mutableStateOf(false) }
    var role by remember { mutableStateOf("read") }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    Column(COLUMN.verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        ErrorText.text(failure)?.let { Banner(it, Tone.Danger) }
        // The redesign: one card for finding a colleague and choosing the access, then the list of people as rows.
        KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(stringResource(R.string.share_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                KTextField(email, { email = it.take(200); found = null; notFound = false }, stringResource(R.string.share_email))
                SecondaryButton(stringResource(R.string.share_find), enabled = email.contains('@'), modifier = Modifier.fillMaxWidth(), onClick = {
                    scope.launch {
                        when (val r = graph.contentApi.lookup(course.id, email.trim())) {
                            is ApiResult.Ok -> { found = r.value; notFound = r.value == null; failure = null }
                            else -> failure = r
                        }
                    }
                })
                if (notFound) Text(stringResource(R.string.share_notFound), color = c.fgMuted)
                found?.let { p ->
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        online.kourassa.app.ui.kit.Avatar(p.displayName, size = 36.dp)
                        Text(p.displayName, style = MaterialTheme.typography.titleSmall, color = c.fg)
                    }
                    Segmented(listOf("read" to stringResource(R.string.course_access_read), "copy" to stringResource(R.string.course_access_copy), "edit" to stringResource(R.string.course_access_edit)), role, { role = it })
                    PrimaryButton(tr(R.string.share_add, "name" to p.displayName), modifier = Modifier.fillMaxWidth(), onClick = {
                        scope.launch {
                            val r = graph.contentApi.share(course.id, p.id, role)
                            failure = if (r is ApiResult.Ok) null else r
                            if (r is ApiResult.Ok) { found = null; email = "" }
                            list.reload()
                        }
                    })
                }
            }
        }
        online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.share_listTitle), Modifier.padding(top = 4.dp))
        val people = list.value.orEmpty()
        if (people.isEmpty()) Text(stringResource(R.string.share_listEmpty), color = c.fgMuted)
        else online.kourassa.app.ui.kit.GroupCard(people) { x ->
            Row(Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 9.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                online.kourassa.app.ui.kit.Avatar(x.professor.displayName, size = 36.dp)
                Column(Modifier.weight(1f)) {
                    Text(x.professor.displayName, style = MaterialTheme.typography.titleSmall, color = c.fg)
                    Text(stringResource(accessLabel(x.role)), style = MaterialTheme.typography.bodySmall, color = if (x.active) c.fgMuted else c.fgSubtle)
                }
                online.kourassa.app.ui.kit.CircleIconButton(R.drawable.ic_close, tr(R.string.share_remove, "name" to x.professor.displayName), { scope.launch { graph.contentApi.unshare(course.id, x.professor.id); list.reload() } })
            }
        }
    }
}

/** The class's materials (web: the Materials tab): each section's visibility for this class. */
@Composable
fun ProfMaterialsTab(graph: AppGraph, klass: SchoolClass, live: Int, readOnly: Boolean) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val zone = graph.session.account?.activeOrgTimezone
    val mats = rememberLoaded(klass.id, refresh = live) { graph.contentApi.materials(klass.id) }
    var scheduling by remember { mutableStateOf<MaterialNode?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    fun set(node: MaterialNode, mode: String, at: String? = null) {
        scope.launch { val r = graph.contentApi.setRelease(klass.id, node.id, mode, at); failure = if (r is ApiResult.Ok) null else r; mats.reload() }
    }
    LoadedContent(mats) { m ->
        LazyColumn(Modifier.fillMaxSize().testTag("prof-materials"), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            item(key = "hint") { Text(stringResource(R.string.materials_hint), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = COLUMN) }
            item(key = "err") { ErrorText.text(failure)?.let { Banner(it, Tone.Danger, COLUMN) } }
            if (m.sections.isEmpty()) item(key = "empty") { EmptyState(stringResource(R.string.materials_empty), icon = R.drawable.ic_book) }
            items(m.sections, key = { it.id }) { s ->
                KCard(COLUMN, contentPadding = PaddingValues(14.dp)) {
                    MaterialRow(s, zone, readOnly, onMode = { mode -> if (mode == "scheduled") scheduling = s else set(s, mode) })
                    for (ch in s.chapters) Box(Modifier.padding(start = 16.dp, top = 6.dp)) { Text("• " + ch.title + " (" + online.kourassa.app.i18n.trp(R.plurals.materials_meta_items, ch.items) + ")", style = MaterialTheme.typography.bodySmall, color = c.fgMuted) }
                }
            }
        }
    }
    scheduling?.let { s ->
        val (d0, _) = wallClock(java.util.Date(System.currentTimeMillis() + 86_400_000L), zone)
        var day by remember(s.id) { mutableStateOf(d0) }
        var time by remember(s.id) { mutableStateOf("08:00") }
        AlertDialog(
            onDismissRequest = { scheduling = null },
            title = { Text(s.title) },
            text = {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    KTextField(day, { day = it.take(10) }, "YYYY-MM-DD", Modifier.weight(1f))
                    KTextField(time, { time = it.take(5) }, "HH:MM", Modifier.weight(1f))
                }
            },
            confirmButton = { PrimaryButton(stringResource(R.string.common_save), onClick = { scheduling = null; set(s, "scheduled", "${day.trim()}T${time.trim()}") }) },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { scheduling = null }) },
            containerColor = c.surface,
        )
    }
}

@Composable
private fun MaterialRow(s: MaterialNode, zone: String?, readOnly: Boolean, onMode: (String) -> Unit) {
    val c = KTheme.colors
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(s.title, Modifier.weight(1f), style = MaterialTheme.typography.titleSmall, color = c.fg)
        StatusChip(
            stringResource(when (s.release.mode) { "visible" -> R.string.materials_legend_visible; "scheduled" -> R.string.materials_legend_scheduled; "after_item" -> R.string.materials_mode_afterItem; else -> R.string.materials_legend_hidden }),
            when (s.release.mode) { "visible" -> Tone.Success; "scheduled", "after_item" -> Tone.Brand; else -> Tone.Neutral },
        )
    }
    val note = when (s.release.mode) {
        "scheduled" -> Dates.parse(s.release.opensAt)?.let { Dates.dateTime(it, zone) }
        "after_item" -> s.release.prerequisiteTitle
        else -> null
    }
    if (note != null) Text(note, style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
    if (!readOnly) {
        Segmented(
            listOf("hidden" to stringResource(R.string.materials_legend_hidden), "visible" to stringResource(R.string.materials_legend_visible), "scheduled" to stringResource(R.string.materials_legend_scheduled)),
            if (s.release.mode == "after_item") "scheduled" else s.release.mode,
            onMode, Modifier.padding(top = 6.dp),
        )
    }
}
