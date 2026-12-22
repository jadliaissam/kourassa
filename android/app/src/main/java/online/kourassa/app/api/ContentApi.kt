package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// The professor's courses (web workspace/courses-api.ts, sections-api.ts, items-api.ts,
// materials-api.ts, questions-api.ts, ai-drafts-api.ts).

@Serializable
data class Owner(val id: String = "", @SerialName("display_name") val displayName: String = "")

@Serializable
data class Course(
    val id: String,
    val title: String = "",
    val description: String = "",
    val language: String = "fr",
    @SerialName("updated_at") val updatedAt: String = "",
    val access: String = "owner",
    val owner: Owner? = null,
    @SerialName("syllabus_md") val syllabusMd: String = "",
    @SerialName("question_count") val questionCount: Int = 0,
    @SerialName("class_count") val classCount: Int = 0,
) {
    val canEdit: Boolean get() = access == "owner" || access == "edit"
}

@Serializable
data class CoursePage(val courses: List<Course> = emptyList(), val next: String = "")

@Serializable
private data class CourseAnswer(val course: Course)

@Serializable
data class CourseInput(val title: String, val description: String, val language: String)

@Serializable
private data class SyllabusBody(@SerialName("syllabus_md") val syllabusMd: String)

@Serializable
data class Section(
    val id: String,
    @SerialName("parent_id") val parentId: String? = null,
    val title: String = "",
    val position: Int = 0,
    val items: Int = 0,
    val chapters: List<Section> = emptyList(),
)

@Serializable
private data class CourseSections(val sections: List<Section> = emptyList())

@Serializable
private data class SectionAnswer(val section: Section)

@Serializable
private data class NewSection(val title: String, @SerialName("parent_id") val parentId: String? = null)

@Serializable
private data class TitleOnly(val title: String)

@Serializable
private data class Order(@SerialName("parent_id") val parentId: String? = null, val ids: List<String>)

@Serializable
private data class IdsOnly(val ids: List<String>)

@Serializable
data class CourseItem(
    val id: String,
    @SerialName("section_id") val sectionId: String = "",
    val kind: String = "page",
    val title: String = "",
    val url: String? = null,
    val position: Int = 0,
    @SerialName("body_md") val bodyMd: String? = null,
    val file: StudentFile? = null,
)

@Serializable
private data class Items(val items: List<CourseItem> = emptyList())

@Serializable
private data class ItemAnswer(val item: CourseItem)

@Serializable
data class ItemCreate(val kind: String, val title: String, val url: String? = null, @SerialName("file_id") val fileId: String? = null)

@Serializable
data class ItemUpdate(val title: String, @SerialName("body_md") val bodyMd: String? = null, val url: String? = null)

@Serializable
data class Release(val mode: String = "hidden", @SerialName("opens_at") val opensAt: String? = null, @SerialName("released_at") val releasedAt: String? = null, @SerialName("prerequisite_title") val prerequisiteTitle: String? = null)

@Serializable
data class MaterialNode(val id: String, val title: String = "", val items: Int = 0, val release: Release = Release(), val visible: Boolean = false, val chapters: List<MaterialNode> = emptyList())

@Serializable
data class Materials(@SerialName("course_id") val courseId: String = "", val sections: List<MaterialNode> = emptyList())

@Serializable
private data class ReleaseBody(val mode: String, @SerialName("opens_at") val opensAt: String? = null)

@Serializable
data class Colleague(val id: String, @SerialName("display_name") val displayName: String = "", val email: String = "")

@Serializable
data class Collaborator(val professor: Colleague, val role: String = "read", val active: Boolean = true)

@Serializable
private data class Collaborators(val collaborators: List<Collaborator> = emptyList())

@Serializable
private data class LookupEmail(val email: String)

@Serializable
private data class LookupAnswer(val professor: Colleague? = null)

@Serializable
private data class RoleBody(val role: String)

@Serializable
data class QuestionRow(val id: String, val kind: String = "", val excerpt: String = "", val points: Double = 1.0, val tags: List<String> = emptyList(), @SerialName("retired_at") val retiredAt: String? = null)

@Serializable
data class BankPage(val questions: List<QuestionRow> = emptyList(), val next: String = "")

@Serializable
data class DraftChoice(val id: String = "", val text: String = "", val correct: Boolean = false)

@Serializable
data class AiDraft(
    val id: String,
    val kind: String = "single",
    @SerialName("prompt_md") val promptMd: String = "",
    val choices: List<DraftChoice> = emptyList(),
    val value: Boolean? = null,
    val number: Double? = null,
    val accepted: List<String> = emptyList(),
    val points: Double = 1.0,
    val status: String = "ready",
    val tags: List<String> = emptyList(),
)

@Serializable
private data class Drafts(val drafts: List<AiDraft> = emptyList())

@Serializable
data class Generation(val id: String, val topic: String = "", val count: Int = 0, val status: String = "queued", val stage: String = "", @SerialName("error_code") val errorCode: String? = null, val drafts: Int = 0, @SerialName("created_at") val createdAt: String = "")

@Serializable
private data class Generations(val generations: List<Generation> = emptyList())

@Serializable
data class GenerateInput(
    val provider: String,
    val topic: String? = null,
    val counts: Map<String, Int>,
    val level: String? = null,
    val language: String,
    @SerialName("item_ids") val itemIds: List<String>? = null,
)

@Serializable
data class GenerateAnswer(val id: String, val status: String = "queued")

@Serializable
private data class Nothing2(val ok: Boolean? = null)

class ContentApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun coursePath(id: String) = "app/courses/${enc(id)}"

    suspend fun courses(shared: Boolean = false, cursor: String = ""): ApiResult<CoursePage> {
        val url = http.url("app/courses").newBuilder().apply {
            if (shared) addQueryParameter("shared", "1")
            if (cursor.isNotEmpty()) addQueryParameter("cursor", cursor)
        }.build()
        return http.call("GET", url, null, CoursePage.serializer())
    }

    suspend fun course(id: String): ApiResult<Course> = http.get(coursePath(id), CourseAnswer.serializer()).map { it.course }
    suspend fun createCourse(input: CourseInput): ApiResult<Course> = http.send("POST", "app/courses", input, CourseInput.serializer(), CourseAnswer.serializer()).map { it.course }
    suspend fun updateCourse(id: String, input: CourseInput): ApiResult<Course> = http.send("PUT", coursePath(id), input, CourseInput.serializer(), CourseAnswer.serializer()).map { it.course }
    suspend fun saveSyllabus(id: String, md: String): ApiResult<Course> =
        http.send("PUT", "${coursePath(id)}/syllabus", SyllabusBody(md), SyllabusBody.serializer(), CourseAnswer.serializer()).map { it.course }

    suspend fun sections(courseId: String): ApiResult<List<Section>> = http.get("${coursePath(courseId)}/sections", CourseSections.serializer()).map { it.sections }
    suspend fun createSection(courseId: String, title: String, parentId: String?): ApiResult<Section> =
        http.send("POST", "${coursePath(courseId)}/sections", NewSection(title, parentId), NewSection.serializer(), SectionAnswer.serializer()).map { it.section }
    suspend fun renameSection(courseId: String, id: String, title: String): ApiResult<Unit> =
        http.send("PUT", "${coursePath(courseId)}/sections/${enc(id)}", TitleOnly(title), TitleOnly.serializer(), null)
    suspend fun orderSections(courseId: String, parentId: String?, ids: List<String>): ApiResult<Unit> =
        http.send("PUT", "${coursePath(courseId)}/sections/order", Order(parentId, ids), Order.serializer(), null)
    suspend fun deleteSection(courseId: String, id: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${coursePath(courseId)}/sections/${enc(id)}", null)

    suspend fun items(courseId: String, sectionId: String): ApiResult<List<CourseItem>> = http.get("${coursePath(courseId)}/sections/${enc(sectionId)}/items", Items.serializer()).map { it.items }
    suspend fun item(courseId: String, id: String): ApiResult<CourseItem> = http.get("${coursePath(courseId)}/items/${enc(id)}", ItemAnswer.serializer()).map { it.item }
    suspend fun createItem(courseId: String, sectionId: String, input: ItemCreate): ApiResult<CourseItem> =
        http.send("POST", "${coursePath(courseId)}/sections/${enc(sectionId)}/items", input, ItemCreate.serializer(), ItemAnswer.serializer()).map { it.item }
    suspend fun updateItem(courseId: String, id: String, input: ItemUpdate): ApiResult<CourseItem> =
        http.send("PUT", "${coursePath(courseId)}/items/${enc(id)}", input, ItemUpdate.serializer(), ItemAnswer.serializer()).map { it.item }
    suspend fun orderItems(courseId: String, sectionId: String, ids: List<String>): ApiResult<Unit> =
        http.send("PUT", "${coursePath(courseId)}/sections/${enc(sectionId)}/items/order", IdsOnly(ids), IdsOnly.serializer(), null)
    suspend fun deleteItem(courseId: String, id: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${coursePath(courseId)}/items/${enc(id)}", null)

    suspend fun materials(classId: String): ApiResult<Materials> = http.get("app/classes/${enc(classId)}/materials", Materials.serializer())
    suspend fun setRelease(classId: String, sectionId: String, mode: String, opensAt: String?): ApiResult<Unit> =
        http.send("PUT", "app/classes/${enc(classId)}/materials/${enc(sectionId)}", ReleaseBody(mode, opensAt), ReleaseBody.serializer(), null)

    suspend fun collaborators(courseId: String): ApiResult<List<Collaborator>> = http.get("${coursePath(courseId)}/collaborators", Collaborators.serializer()).map { it.collaborators }
    suspend fun lookup(courseId: String, email: String): ApiResult<Colleague?> =
        http.send("POST", "${coursePath(courseId)}/collaborators/lookup", LookupEmail(email), LookupEmail.serializer(), LookupAnswer.serializer()).map { it.professor }
    suspend fun share(courseId: String, professorId: String, role: String): ApiResult<Unit> =
        http.send("PUT", "${coursePath(courseId)}/collaborators/${enc(professorId)}", RoleBody(role), RoleBody.serializer(), null)
    suspend fun unshare(courseId: String, professorId: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${coursePath(courseId)}/collaborators/${enc(professorId)}", null)

    suspend fun bank(courseId: String, cursor: String = ""): ApiResult<BankPage> {
        val url = http.url("${coursePath(courseId)}/questions").newBuilder().apply { if (cursor.isNotEmpty()) addQueryParameter("cursor", cursor) }.build()
        return http.call("GET", url, null, BankPage.serializer())
    }
    suspend fun deleteQuestion(courseId: String, id: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${coursePath(courseId)}/questions/${enc(id)}", null)

    suspend fun drafts(courseId: String): ApiResult<List<AiDraft>> = http.get("${coursePath(courseId)}/ai/drafts", Drafts.serializer()).map { it.drafts }
    suspend fun generations(courseId: String): ApiResult<List<Generation>> = http.get("${coursePath(courseId)}/ai/generations", Generations.serializer()).map { it.generations }
    suspend fun generate(courseId: String, input: GenerateInput): ApiResult<GenerateAnswer> =
        http.send("POST", "${coursePath(courseId)}/ai/generate", input, GenerateInput.serializer(), GenerateAnswer.serializer())
    suspend fun acceptDraft(courseId: String, id: String): ApiResult<Unit> =
        http.send("POST", "${coursePath(courseId)}/ai/drafts/${enc(id)}/accept", Nothing2(), Nothing2.serializer(), null)
    suspend fun discardDraft(courseId: String, id: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${coursePath(courseId)}/ai/drafts/${enc(id)}", null)

    companion object {
        val ITEM_ERRORS = mapOf(
            "invalid_title" to online.kourassa.app.R.string.items_error_title,
            "invalid_url" to online.kourassa.app.R.string.items_error_url,
            "invalid_body" to online.kourassa.app.R.string.items_error_body,
            "too_many" to online.kourassa.app.R.string.items_error_tooMany,
            "not_found" to online.kourassa.app.R.string.items_error_gone,
            "used_by_classes" to online.kourassa.app.R.string.items_error_usedByClasses,
            "forbidden" to online.kourassa.app.R.string.items_error_forbidden,
            "invalid_file" to online.kourassa.app.R.string.items_error_file,
            "invalid_video" to online.kourassa.app.R.string.items_error_video,
            "file_too_large" to online.kourassa.app.R.string.items_error_fileTooLarge,
            "type_not_allowed" to online.kourassa.app.R.string.items_error_fileType,
            "upload_refused" to online.kourassa.app.R.string.items_error_upload,
            "upload_missing" to online.kourassa.app.R.string.items_error_upload,
            "files_not_configured" to online.kourassa.app.R.string.items_error_noStorage,
            "invalid_language" to online.kourassa.app.R.string.course_error_language,
            "invalid_description" to online.kourassa.app.R.string.course_error_description,
        )

        val GENERATE_ERRORS = mapOf(
            "invalid_topic" to online.kourassa.app.R.string.aiGen_error_topic,
            "invalid_counts" to online.kourassa.app.R.string.aiGen_error_count,
            "invalid_count" to online.kourassa.app.R.string.aiGen_error_count,
            "invalid_kinds" to online.kourassa.app.R.string.aiGen_error_kinds,
            "invalid_language" to online.kourassa.app.R.string.aiGen_error_language,
            "invalid_provider" to online.kourassa.app.R.string.aiGen_error_provider,
            "ai_no_key" to online.kourassa.app.R.string.aiGen_error_noKey,
            "ai_unsupported" to online.kourassa.app.R.string.aiGen_error_unsupported,
            "not_found" to online.kourassa.app.R.string.aiGen_error_courseGone,
        )
    }
}
