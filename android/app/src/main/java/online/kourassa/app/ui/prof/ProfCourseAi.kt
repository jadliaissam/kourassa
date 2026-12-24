package online.kourassa.app.ui.prof

import android.content.ClipData
import android.content.ClipboardManager
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.AuthoringApi
import online.kourassa.app.api.Choice
import online.kourassa.app.api.ImportOutline
import online.kourassa.app.api.Section
import online.kourassa.app.api.SectionDraft
import online.kourassa.app.i18n.tr
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.LoadedContent
import online.kourassa.app.ui.common.rememberLoaded
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.StatusChip
import online.kourassa.app.ui.markdown.Markdown
import online.kourassa.app.ui.me.PromptCard
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

// A course's AI and outline tools (web workspace/ai-prompts-api.ts,
// pages/GeneratePageDialog.tsx, ImportSectionsDialog.tsx, CopySectionsDialog.tsx):
// a section's prompt and its content generation (a Markdown draft, never saved
// by the AI), a page's content generation, the import of a pasted outline and
// the copy of sections from another course.

private val PROVIDERS = listOf("openai", "anthropic", "gemini")

private fun providerName(p: String) = when (p) {
    "anthropic" -> R.string.ai_provider_anthropic
    "gemini" -> R.string.ai_provider_gemini
    else -> R.string.ai_provider_openai
}

/** The professor's own key providers (GET /app/ai/keys), empty on any failure. */
private suspend fun ownProviders(graph: AppGraph): List<String> = (graph.accountApi.aiKeys() as? ApiResult.Ok)?.value?.map { it.provider }.orEmpty()

/** A failed run in words: a whole sentence, or "La génération a échoué : …". */
@Composable
private fun failureText(code: String?, expired: Boolean = false): String {
    AuthoringApi.WHOLE_FAILURES[code]?.let { return stringResource(it) }
    val part = if (expired) R.string.pageAi_failure_expired else AuthoringApi.GENERATION_FAILURES[code]
    return if (part != null) tr(R.string.pageAi_failed, "reason" to stringResource(part)) else stringResource(R.string.pageAi_failedGeneric)
}

/**
 * A section's AI panel: its prompt (the course owner's) and "generate the section's
 * content" with a provider and one of the professor's classes of the course (its key
 * and language). The drafts of the last 7 days are read again while one runs.
 */
@Composable
fun SectionAiPanel(graph: AppGraph, courseId: String, sectionId: String, readOnly: Boolean) {
    val api = remember(graph) { AuthoringApi(graph.http) }
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val zone = graph.session.account?.activeOrgTimezone
    val drafts = rememberLoaded(courseId, sectionId) { api.sectionDrafts(courseId, sectionId) }
    val classes = rememberLoaded(courseId) { api.classesOf(courseId) }
    val own = rememberLoaded(Unit) { ApiResult.Ok(ownProviders(graph)) }
    var provider by remember { mutableStateOf("") }
    var classId by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var open by remember { mutableStateOf<String?>(null) }
    val copiedText = stringResource(R.string.authoring_sectionAi_copied)
    // A run in progress: read the drafts again every few seconds until it ends.
    val running = drafts.value.orEmpty().any { it.running }
    LaunchedEffect(running) {
        if (running) while (true) {
            delay(3000)
            drafts.reload()
        }
    }
    Column(Modifier.fillMaxWidth().testTag("section-ai"), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        PromptCard(graph, "app/courses/$courseId/sections/$sectionId/ai/prompt", title = R.string.aiPrompt_section_label, label = R.string.aiPrompt_section_label, hint = R.string.aiPrompt_section_hint, readOnly = readOnly)
        KCard(Modifier.fillMaxWidth()) {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                SectionTitle(stringResource(R.string.authoring_sectionAi_title))
                HintText(stringResource(R.string.authoring_sectionAi_hint))
                notice?.let { Banner(it, Tone.Success, onDismiss = { notice = null }) }
                if (!readOnly) {
                    val ownList = own.value.orEmpty()
                    val chosen = provider.ifEmpty { ownList.firstOrNull() ?: PROVIDERS[0] }
                    AuthorSelect(
                        stringResource(R.string.aiGen_provider),
                        PROVIDERS.map { p -> Choice(p, if (p in ownList) tr(R.string.aiGen_ownKey, "provider" to stringResource(providerName(p))) else stringResource(providerName(p))) },
                        chosen, !busy,
                    ) { provider = it }
                    LoadedContent(classes) { list ->
                        if (list.isEmpty()) HintText(stringResource(R.string.authoring_sectionAi_noClass))
                        else {
                            val cls = classId.ifEmpty { list[0].id }
                            AuthorSelect(stringResource(R.string.authoring_sectionAi_class), list.map { Choice(it.id, it.title) }, cls, !busy) { classId = it }
                            PrimaryButton(stringResource(R.string.authoring_sectionAi_generate), loading = busy, enabled = !running, onClick = {
                                busy = true
                                scope.launch {
                                    val r = api.generateSection(courseId, sectionId, chosen, cls)
                                    failure = if (r is ApiResult.Ok) null else r
                                    busy = false
                                    drafts.reload()
                                }
                            })
                        }
                    }
                    ErrorText.text(failure, AuthoringApi.GENERATE_ERRORS)?.let { Banner(it, Tone.Danger) }
                }
                SectionTitle(stringResource(R.string.authoring_sectionAi_drafts))
                LoadedContent(drafts) { list ->
                    if (list.isEmpty()) HintText(stringResource(R.string.authoring_sectionAi_empty))
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        for (d in list) DraftRow(d, zone, open == d.id, onToggle = { open = if (open == d.id) null else d.id }, onCopy = { md ->
                            context.getSystemService(ClipboardManager::class.java)?.setPrimaryClip(ClipData.newPlainText("markdown", md))
                            notice = copiedText
                        })
                    }
                }
            }
        }
    }
}

@Composable
private fun DraftRow(d: SectionDraft, zone: String?, open: Boolean, onToggle: () -> Unit, onCopy: (String) -> Unit) {
    val c = KTheme.colors
    KCard(Modifier.fillMaxWidth(), contentPadding = androidx.compose.foundation.layout.PaddingValues(12.dp), onClick = if (d.markdown != null) onToggle else null) {
        Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            when {
                d.running -> StatusChip(stringResource(R.string.pageAi_running), Tone.Brand)
                d.status == "done" && d.markdown != null -> StatusChip(stringResource(R.string.authoring_sectionAi_done), Tone.Success)
                d.status == "canceled" -> StatusChip(stringResource(R.string.authoring_sectionAi_canceled), Tone.Neutral)
                else -> StatusChip(stringResource(R.string.pageAi_failedGeneric), Tone.Danger)
            }
            Text(
                listOfNotNull(stringResource(providerName(d.provider)), Dates.parse(d.createdAt)?.let { Dates.dateTime(it, zone) }).joinToString(" · "),
                style = MaterialTheme.typography.bodySmall, color = c.fgMuted,
            )
        }
        if (d.running) LinearProgressIndicator(Modifier.fillMaxWidth().padding(top = 8.dp))
        if (d.status == "failed" || (d.status == "done" && d.markdown == null)) Text(failureText(d.errorCode, d.status == "done"), style = MaterialTheme.typography.bodySmall, color = c.dangerFg, modifier = Modifier.padding(top = 6.dp))
        val md = d.markdown
        if (md != null) {
            if (open) Markdown(md, Modifier.padding(top = 8.dp))
            else Text(md.take(240), style = MaterialTheme.typography.bodySmall, color = c.fg, maxLines = 3, modifier = Modifier.padding(top = 6.dp))
            GhostButton(stringResource(R.string.authoring_sectionAi_copy), onClick = { onCopy(md) })
        }
    }
}

/**
 * "Générer avec l'IA" on a course page (web GeneratePageDialog): optional instructions
 * and a provider among the professor's own keys. The run is polled; its Markdown goes to
 * [onDone] (the caller pastes it into the page editor). Closing while it runs stops it.
 */
@Composable
fun ItemAiGenerate(graph: AppGraph, courseId: String, itemId: String, pageTitle: String, onDismiss: () -> Unit, onDone: (String) -> Unit) {
    val api = remember(graph) { AuthoringApi(graph.http) }
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val own = rememberLoaded(Unit) { ApiResult.Ok(ownProviders(graph)) }
    var prompt by remember { mutableStateOf("") }
    var provider by remember { mutableStateOf("") }
    var runId by remember { mutableStateOf<String?>(null) }
    var starting by remember { mutableStateOf(false) }
    var stopping by remember { mutableStateOf(false) }
    var startFailure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var failed by remember { mutableStateOf<Pair<String?, Boolean>?>(null) }
    var canceled by remember { mutableStateOf(false) }
    val done by rememberUpdatedState(onDone)
    val ownList = own.value
    val noKey = ownList != null && ownList.isEmpty()
    val chosen = provider.ifEmpty { ownList?.firstOrNull() ?: PROVIDERS[0] }
    // The run, read again until it settles; done with its text: handed over once.
    LaunchedEffect(runId) {
        val id = runId ?: return@LaunchedEffect
        while (true) {
            delay(2000)
            val r = api.aiRun(id)
            if (r !is ApiResult.Ok) continue
            val run = r.value
            when (run.status) {
                "done" -> {
                    runId = null
                    val md = run.markdown
                    if (md != null) done(md) else failed = run.errorCode to true
                    return@LaunchedEffect
                }
                "failed" -> { runId = null; failed = run.errorCode to false; return@LaunchedEffect }
                "canceled" -> { runId = null; canceled = true; return@LaunchedEffect }
            }
        }
    }
    // Leaving while it runs is a Stop: nothing is pasted behind the professor's back.
    val currentRun by rememberUpdatedState(runId)
    DisposableEffect(Unit) {
        onDispose {
            currentRun?.let { id -> graph.scope.launch { api.cancelGeneration(courseId, id) } }
        }
    }
    val running = runId != null
    AlertDialog(
        onDismissRequest = { if (!starting) onDismiss() },
        title = { Text(stringResource(R.string.pageAi_title)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()).testTag("page-ai"), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(tr(R.string.pageAi_desc, "page" to pageTitle), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                if (running) {
                    Text(stringResource(R.string.pageAi_running), style = MaterialTheme.typography.titleSmall, color = c.fg)
                    LinearProgressIndicator(Modifier.fillMaxWidth())
                    HintText(stringResource(R.string.pageAi_runningHint))
                } else {
                    if (canceled) Banner(stringResource(R.string.pageAi_canceled), Tone.Warning)
                    if (noKey) Banner(stringResource(R.string.pageAi_noKey), Tone.Warning)
                    KTextField(prompt, { prompt = it.take(4000) }, stringResource(R.string.pageAi_prompt), hint = stringResource(R.string.pageAi_promptHint), singleLine = false, minLines = 4)
                    AuthorSelect(
                        stringResource(R.string.aiGen_provider),
                        ownList.orEmpty().map { p -> Choice(p, tr(R.string.aiGen_ownKey, "provider" to stringResource(providerName(p)))) },
                        chosen, !noKey,
                    ) { provider = it }
                    HintText(stringResource(R.string.pageAi_ownKeyHint))
                    failed?.let { (code, expired) -> Banner(failureText(code, expired), Tone.Danger) }
                    ErrorText.text(startFailure, AuthoringApi.PAGE_START_ERRORS)?.let { Banner(it, Tone.Danger) }
                }
            }
        },
        confirmButton = {
            if (running) SecondaryButton(stringResource(R.string.pageAi_stop), enabled = !stopping, onClick = {
                runId?.let { id ->
                    stopping = true
                    scope.launch {
                        // 409 not_cancelable: it just finished, the next read hands the text over.
                        if (api.cancelGeneration(courseId, id) is ApiResult.Ok) { runId = null; canceled = true }
                        stopping = false
                    }
                }
            })
            else PrimaryButton(stringResource(R.string.pageAi_submit), loading = starting, enabled = !noKey && ownList != null, onClick = {
                starting = true
                failed = null
                canceled = false
                scope.launch {
                    when (val r = api.generatePage(courseId, itemId, chosen, prompt.trim().ifEmpty { null })) {
                        is ApiResult.Ok -> { startFailure = null; runId = r.value.id }
                        else -> startFailure = r
                    }
                    starting = false
                }
            })
        },
        dismissButton = { if (!running) GhostButton(stringResource(R.string.common_cancel), enabled = !starting, onClick = onDismiss) },
        containerColor = c.surface,
    )
}

/**
 * "Importer" on the course outline (parentId null: sections and chapters) or in a
 * section (its id: chapters): paste a text, preview (the server's dry run), import.
 */
@Composable
fun ImportSectionsDialog(graph: AppGraph, courseId: String, parentId: String? = null, onDone: () -> Unit) {
    val api = remember(graph) { AuthoringApi(graph.http) }
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val course = rememberLoaded(courseId) { graph.contentApi.course(courseId) }
    val readOnly = course.value?.canEdit == false || graph.session.account?.impersonating == true
    val level = if (parentId == null) "course" else "section"
    var text by remember { mutableStateOf("") }
    var preview by remember { mutableStateOf<ImportOutline?>(null) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var line by remember { mutableStateOf<Int?>(null) }
    var checking by remember { mutableStateOf(false) }
    var running by remember { mutableStateOf(false) }
    fun go(dryRun: Boolean) {
        if (dryRun) checking = true else running = true
        scope.launch {
            val d = api.importSections(courseId, text, parentId, dryRun)
            checking = false
            running = false
            when (val r = d.result) {
                is ApiResult.Ok -> { failure = null; line = null; if (dryRun) preview = r.value else onDone() }
                else -> { failure = r; line = AuthoringApi.errorLine(d) }
            }
        }
    }
    AlertDialog(
        onDismissRequest = { if (!running) onDone() },
        title = { Text(stringResource(if (level == "course") R.string.import_titleCourse else R.string.import_titleSection)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()).testTag("import"), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                HintText(stringResource(if (level == "course") R.string.import_hintCourse else R.string.import_hintSection))
                if (readOnly) Banner(stringResource(R.string.import_readOnly), Tone.Warning)
                KTextField(
                    text, { text = it.take(200_000); preview = null; failure = null; line = null }, stringResource(R.string.import_text),
                    hint = stringResource(if (level == "course") R.string.import_placeholderCourse else R.string.import_placeholderSection),
                    enabled = !readOnly && !running, singleLine = false, minLines = 8,
                )
                ErrorText.text(failure, AuthoringApi.IMPORT_ERRORS)?.let { msg ->
                    Banner(listOfNotNull(msg, line?.let { tr(R.string.import_errorLine, "line" to it) }).joinToString(" · "), Tone.Danger)
                }
                val p = preview
                if (p != null && failure == null) {
                    Text(
                        tr(if (level == "course") R.string.import_countsCourse else R.string.import_countsSection, "sections" to p.counts.sections, "chapters" to p.counts.chapters, "items" to p.counts.items),
                        style = MaterialTheme.typography.labelLarge, color = c.fg,
                    )
                    val hasPage = stringResource(R.string.import_hasPage)
                    for (s in p.sections) {
                        Text("• ${s.title}" + if (s.hasBody) " · $hasPage" else "", style = MaterialTheme.typography.bodyMedium, color = c.fg)
                        for (ch in s.chapters) Text("    – ${ch.title}" + if (ch.hasBody) " · $hasPage" else "", style = MaterialTheme.typography.bodySmall, color = c.fg)
                    }
                }
            }
        },
        confirmButton = {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                SecondaryButton(stringResource(R.string.import_preview), enabled = !readOnly && text.isNotBlank() && !running && !checking, onClick = { go(true) })
                PrimaryButton(stringResource(R.string.import_submit), loading = running, enabled = !readOnly && text.isNotBlank() && !checking, onClick = { go(false) })
            }
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), enabled = !running, onClick = onDone) },
        containerColor = c.surface,
    )
}

/** The most sections and chapters one copy creates (the server's MaxCopySections). */
private const val COPY_SECTIONS_MAX = 100

/**
 * "Copier depuis un autre cours": pick one of the professor's other courses (or one shared at
 * copy or edit), tick its sections and chapters, copy them to the end of this course's outline.
 */
@Composable
fun CopySectionsDialog(graph: AppGraph, courseId: String, onDone: () -> Unit) {
    val api = remember(graph) { AuthoringApi(graph.http) }
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val sources = rememberLoaded(courseId) { copySources(graph, courseId) }
    var source by remember { mutableStateOf("") }
    var picked by remember { mutableStateOf(setOf<String>()) }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val outline = rememberLoaded(source) { if (source.isEmpty()) ApiResult.Ok(emptyList<Section>()) else graph.contentApi.sections(source) }
    fun toggle(s: Section) {
        // A section takes its chapters: they need not be listed too.
        picked = if (s.id in picked) picked - s.id else picked + s.id - s.chapters.map { it.id }.toSet()
    }
    val sections = outline.value.orEmpty()
    // What the copy would create: a picked section with its chapters, a chapter alone.
    val planned = sections.sumOf { s -> if (s.id in picked) 1 + s.chapters.size else s.chapters.count { it.id in picked } }
    val tooMany = planned > COPY_SECTIONS_MAX
    AlertDialog(
        onDismissRequest = { if (!busy) onDone() },
        title = { Text(stringResource(R.string.copy_title)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()).testTag("copy-sections"), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                HintText(stringResource(R.string.copy_hint))
                LoadedContent(sources) { list ->
                    if (list.isEmpty()) HintText(stringResource(R.string.copy_noCourses))
                    else AuthorSelect(stringResource(R.string.copy_source), list.map { Choice(it.id, sourceLabel(it)) }, source, !busy, placeholder = stringResource(R.string.copy_sourcePlaceholder)) {
                        source = it; picked = emptySet(); failure = null
                    }
                }
                if (source.isNotEmpty()) LoadedContent(outline) { list ->
                    if (list.isEmpty()) HintText(stringResource(R.string.copy_empty))
                    else {
                        Text(stringResource(R.string.copy_pick), style = MaterialTheme.typography.labelLarge, color = c.fg)
                        for (s in list) {
                            val whole = s.id in picked
                            CheckLine(s.title, whole, !busy, hint = trp(R.plurals.copy_counts, s.items)) { toggle(s) }
                            for (ch in s.chapters) {
                                CheckLine(ch.title, whole || ch.id in picked, !busy && !whole, Modifier.padding(start = 24.dp), hint = if (whole) stringResource(R.string.copy_withSection) else trp(R.plurals.copy_counts, ch.items)) { toggle(ch) }
                            }
                        }
                    }
                }
                if (tooMany) Text(trp(R.plurals.copy_error_pickedTooMany, planned), style = MaterialTheme.typography.bodySmall, color = c.dangerFg)
                ErrorText.text(failure, AuthoringApi.COPY_ERRORS)?.let { Banner(it, Tone.Danger) }
            }
        },
        confirmButton = {
            PrimaryButton(stringResource(R.string.copy_submit), loading = busy, enabled = picked.isNotEmpty() && !tooMany, onClick = {
                busy = true
                scope.launch {
                    val r = api.copySections(courseId, source, picked.toList())
                    busy = false
                    if (r is ApiResult.Ok) onDone() else { failure = r; outline.reload() }
                }
            })
        },
        dismissButton = { GhostButton(stringResource(R.string.common_cancel), enabled = !busy, onClick = onDone) },
        containerColor = c.surface,
    )
}
