package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// The class chat's moderation for its owner (web chat-api.ts, chat-reports-api.ts;
// server: docs/specs/chat.md "Moderation v2 (UX3-T04s)") and the class's absence
// justifications (web attendance/justifications-api.ts).

@Serializable
data class ChatReportPerson(val id: String = "", val name: String = "")

/** What the owner decided: delete, mute, warn or dismiss; [warned]: the author was also warned in private. */
@Serializable
data class ChatReportDecision(
    val kind: String = "dismiss",
    val warned: Boolean = false,
    @SerialName("mute_until") val muteUntil: String? = null,
    val at: String? = null,
)

/** A row of the owner's reports list; the message as the channel shows it to the owner. */
@Serializable
data class ChatReport(
    val id: String,
    val message: ChatMessage,
    val reporter: ChatReportPerson = ChatReportPerson(),
    val reason: String? = null,
    val kind: String? = null,
    val details: String? = null,
    @SerialName("created_at") val createdAt: String? = null,
    @SerialName("handled_at") val handledAt: String? = null,
    val decision: ChatReportDecision? = null,
) {
    /** A report without a kind reads as "other" (reports made before the enum). */
    val kindOrOther: String get() = kind ?: "other"

    /** The details the reporter wrote, whichever field carries them. */
    val detailsText: String get() = (details ?: reason ?: "").trim()
}

@Serializable
data class ChatReportCounts(val open: Int = 0, val handled: Int = 0)

@Serializable
data class ChatReportsPage(val reports: List<ChatReport> = emptyList(), val more: Boolean = false, val counts: ChatReportCounts? = null)

@Serializable
data class ChatReportAuthor(@SerialName("member_id") val memberId: String = "", val name: String = "")

@Serializable
data class ChatReportHistoryItem(
    val id: String,
    val kind: String = "other",
    @SerialName("created_at") val createdAt: String? = null,
    @SerialName("handled_at") val handledAt: String? = null,
    val decision: ChatReportDecision? = null,
    @SerialName("message_id") val messageId: String = "",
)

@Serializable
data class ChatReportStats(
    val semester: String = "",
    val since: String? = null,
    val until: String? = null,
    val messages: Int = 0,
    val reports: Int = 0,
    val deleted: Int = 0,
    val muted: Int = 0,
    val warned: Int = 0,
    val dismissed: Int = 0,
)

/** The messages around the reported one, newest first; [target] is the reported message. */
@Serializable
data class ChatReportContext(
    val messages: List<ChatMessage> = emptyList(),
    val more: Boolean = false,
    @SerialName("more_after") val moreAfter: Boolean = false,
    val target: String = "",
)

/** GET .../chat/reports/{reportId}: the report in context, the author's history and semester stats; [author] is null when gone. */
@Serializable
data class ChatReportReview(
    val report: ChatReport,
    val author: ChatReportAuthor? = null,
    val stats: ChatReportStats? = null,
    val history: List<ChatReportHistoryItem> = emptyList(),
    val context: ChatReportContext = ChatReportContext(),
)

@Serializable
data class ChatRecentDecision(
    @SerialName("report_id") val reportId: String,
    @SerialName("message_id") val messageId: String = "",
    val kind: String = "other",
    val decision: ChatReportDecision = ChatReportDecision(),
    @SerialName("decided_by") val decidedBy: String? = null,
    val author: ChatReportAuthor? = null,
)

@Serializable
data class ChatDecisionsPage(val decisions: List<ChatRecentDecision> = emptyList(), val more: Boolean = false)

@Serializable
data class ChatWarnText(val text: String)

/** The body of POST .../chat/reports/{reportId}/decision. */
@Serializable
data class ChatDecisionInput(
    val decision: String,
    @SerialName("mute_until") val muteUntil: String? = null,
    val warn: ChatWarnText? = null,
)

@Serializable
data class ChatDecisionResult(val id: String = "", @SerialName("handled_at") val handledAt: String? = null, val decision: ChatReportDecision = ChatReportDecision())

@Serializable
private data class ChatDecisionAnswer(val report: ChatDecisionResult)

/** PUT .../chat-settings: the class channel's and the DMs' switches (one or both). */
@Serializable
data class ChatSettingsBody(
    @SerialName("class_enabled") val classEnabled: Boolean? = null,
    @SerialName("dm_enabled") val dmEnabled: Boolean? = null,
)

@Serializable
private data class ChatSettingsAnswer(val chat: ClassChat)

@Serializable
data class ChatMute(
    @SerialName("member_id") val memberId: String = "",
    val muted: Boolean = false,
    @SerialName("muted_at") val mutedAt: String? = null,
    val until: String? = null,
)

@Serializable
private data class ChatMuteBody(val muted: Boolean, val until: String? = null)

@Serializable
private data class ChatMuteAnswer(val mute: ChatMute)

/** A justification as the professor reads it. */
@Serializable
data class ClassJustification(
    val id: String,
    @SerialName("member_id") val memberId: String = "",
    val name: String = "",
    @SerialName("session_id") val sessionId: String = "",
    @SerialName("opened_at") val openedAt: String? = null,
    @SerialName("group_name") val groupName: String = "",
    @SerialName("record_status") val recordStatus: String = "absent",
    val note: String? = null,
    @SerialName("file_name") val fileName: String? = null,
    @SerialName("file_url") val fileUrl: String? = null,
    val status: String = "pending",
    @SerialName("decision_note") val decisionNote: String? = null,
    @SerialName("created_at") val createdAt: String? = null,
    @SerialName("decided_at") val decidedAt: String? = null,
)

@Serializable
private data class ClassJustifications(val justifications: List<ClassJustification> = emptyList())

@Serializable
private data class JustificationDecisionBody(val note: String? = null)

class ModerationApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")

    private fun base(classId: String) = "app/classes/${enc(classId)}"

    /** Turns the class channel or the DMs on or off; the answer is the professor's chat. */
    suspend fun setSettings(classId: String, body: ChatSettingsBody): ApiResult<ClassChat> =
        http.send("PUT", "${base(classId)}/chat-settings", body, ChatSettingsBody.serializer(), ChatSettingsAnswer.serializer()).map { it.chat }

    /** Mutes or unmutes a member in the class channel; [until] (RFC 3339) only with a mute, none: no end. */
    suspend fun setMute(classId: String, memberId: String, muted: Boolean, until: String? = null): ApiResult<ChatMute> =
        http.send("PUT", "${base(classId)}/members/${enc(memberId)}/chat-mute", ChatMuteBody(muted, if (muted) until else null), ChatMuteBody.serializer(), ChatMuteAnswer.serializer()).map { it.mute }

    /** The owner's reports, newest first, keyset on the report's id. */
    suspend fun reports(classId: String, status: String, before: String? = null): ApiResult<ChatReportsPage> {
        val url = http.url("${base(classId)}/chat/reports").newBuilder().apply {
            addQueryParameter("status", status)
            addQueryParameter("limit", REPORTS_PAGE.toString())
            before?.let { addQueryParameter("before", it) }
        }.build()
        return http.call("GET", url, null, ChatReportsPage.serializer())
    }

    /** One report in context ([REVIEW_CONTEXT] messages on each side), the author's history and the semester's stats. */
    suspend fun review(classId: String, reportId: String): ApiResult<ChatReportReview> {
        val url = http.url("${base(classId)}/chat/reports/${enc(reportId)}").newBuilder().addQueryParameter("limit", REVIEW_CONTEXT.toString()).build()
        return http.call("GET", url, null, ChatReportReview.serializer())
    }

    /** Recent decisions, newest first, keyset on the last row's decision time and report id. */
    suspend fun decisions(classId: String, beforeAt: String? = null, before: String? = null): ApiResult<ChatDecisionsPage> {
        val url = http.url("${base(classId)}/chat/decisions").newBuilder().apply {
            addQueryParameter("limit", DECISIONS_PAGE.toString())
            if (beforeAt != null && before != null) {
                addQueryParameter("before_at", beforeAt)
                addQueryParameter("before", before)
            }
        }.build()
        return http.call("GET", url, null, ChatDecisionsPage.serializer())
    }

    /** Decides a report, once. */
    suspend fun decide(classId: String, reportId: String, input: ChatDecisionInput): ApiResult<ChatDecisionResult> =
        http.send("POST", "${base(classId)}/chat/reports/${enc(reportId)}/decision", input, ChatDecisionInput.serializer(), ChatDecisionAnswer.serializer()).map { it.report }

    /** The class's justifications; [status]: pending, approved or rejected (none: all). */
    suspend fun justifications(classId: String, status: String? = null): ApiResult<List<ClassJustification>> {
        val url = http.url("${base(classId)}/justifications").newBuilder().apply { status?.let { addQueryParameter("status", it) } }.build()
        return http.call("GET", url, null, ClassJustifications.serializer()).map { it.justifications }
    }

    /** Approves (the record becomes excused) or rejects; the student is emailed with the note. */
    suspend fun decideJustification(classId: String, id: String, approve: Boolean, note: String): ApiResult<Unit> =
        http.send(
            "POST",
            "${base(classId)}/justifications/${enc(id)}/${if (approve) "approve" else "reject"}",
            JustificationDecisionBody(note.trim().ifEmpty { null }),
            JustificationDecisionBody.serializer(),
            null,
        )

    companion object {
        const val REPORTS_PAGE = 50
        const val DECISIONS_PAGE = 10
        const val REVIEW_CONTEXT = 2
        const val WARN_MAX = 2000
        const val DECISION_NOTE_MAX = 500
    }
}
