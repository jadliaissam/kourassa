package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// The console's extras (web app/ai-api.ts aiClassesQuery, orgAiUsageQuery;
// api/files.ts usageQuery; admin/mcp-api.ts professorMcpUsageQuery,
// putProfessorLimits, deleteProfessorLimits): an org's classes with the org
// key switch, its AI usage by month with the estimate, storage by org and
// professor, a professor's MCP usage and limits.

/** A class of an org with the org-key switch (off by default). */
@Serializable
data class AiClass(
    val id: String,
    val title: String = "",
    @SerialName("owner_name") val ownerName: String = "",
    val archived: Boolean = false,
    @SerialName("org_key_enabled") val orgKeyEnabled: Boolean = false,
)

/** The next page's cursor (by title, then id); null: the last page. */
@Serializable
data class AiClassCursor(@SerialName("after_title") val afterTitle: String = "", @SerialName("after_id") val afterId: String = "")

@Serializable
data class AiClassPage(val classes: List<AiClass> = emptyList(), val next: AiClassCursor? = null)

@Serializable
private data class OrgKeyBody(@SerialName("org_key_enabled") val orgKeyEnabled: Boolean)

@Serializable
data class OrgKeySwitch(val id: String = "", @SerialName("org_key_enabled") val orgKeyEnabled: Boolean = false)

/** One row of an org's AI usage: the org key's requests by professor and provider. */
@Serializable
data class OrgAiUsageRowFull(
    @SerialName("professor_id") val professorId: String = "",
    @SerialName("professor_name") val professorName: String = "",
    val provider: String = "",
    val requests: Long = 0,
    @SerialName("tokens_in") val tokensIn: Long = 0,
    @SerialName("tokens_out") val tokensOut: Long = 0,
    /** USD, when both prices are set on the org's key. */
    @SerialName("estimate_usd") val estimateUsd: Double? = null,
)

@Serializable
data class OrgAiUsageFull(
    val month: String = "",
    val rows: List<OrgAiUsageRowFull> = emptyList(),
    val requests: Long = 0,
    @SerialName("tokens_in") val tokensIn: Long = 0,
    @SerialName("tokens_out") val tokensOut: Long = 0,
    @SerialName("monthly_tokens") val monthlyTokens: Long = 0,
)

/** Storage taken by one org (org files) or one professor (professor files). */
@Serializable
data class FilesUsage(
    @SerialName("org_id") val orgId: String? = null,
    @SerialName("account_id") val accountId: String? = null,
    val files: Long = 0,
    val bytes: Long = 0,
)

@Serializable
data class FilesUsageAnswer(val orgs: List<FilesUsage> = emptyList(), val professors: List<FilesUsage> = emptyList())

@Serializable
data class McpLimits(
    @SerialName("calls_per_minute") val callsPerMinute: Long = 0,
    @SerialName("calls_per_day") val callsPerDay: Long = 0,
    @SerialName("writes_per_hour") val writesPerHour: Long = 0,
)

/** The per-professor override: null inherits the global value (and enabled null: on). */
@Serializable
data class McpOverride(
    val enabled: Boolean? = null,
    @SerialName("calls_per_minute") val callsPerMinute: Long? = null,
    @SerialName("calls_per_day") val callsPerDay: Long? = null,
    @SerialName("writes_per_hour") val writesPerHour: Long? = null,
    val note: String? = null,
    @SerialName("updated_at") val updatedAt: String? = null,
)

@Serializable
data class McpLimitsView(
    val override: McpOverride = McpOverride(),
    val global: McpLimits = McpLimits(),
    val effective: McpLimits = McpLimits(),
    val enabled: Boolean = true,
)

@Serializable
data class McpDayPoint(val day: String = "", val calls: Long = 0, val writes: Long = 0, val errors: Long = 0, val refused: Long = 0)

@Serializable
data class McpToolUsage(val tool: String = "", val calls: Long = 0, val writes: Long = 0, val errors: Long = 0, val refused: Long = 0)

@Serializable
data class McpProfessorRef(val id: String = "", val name: String = "", @SerialName("alt_name") val altName: String = "", val email: String = "")

/** A grant as the admin sees it: revoked ones too. */
@Serializable
data class AdminMcpGrant(
    val id: String,
    val provider: GrantProvider = GrantProvider(),
    val client: GrantClient = GrantClient(),
    val org: GrantOrg = GrantOrg(),
    val scopes: List<String> = emptyList(),
    @SerialName("created_at") val createdAt: String? = null,
    @SerialName("last_used_at") val lastUsedAt: String? = null,
    @SerialName("revoked_at") val revokedAt: String? = null,
    @SerialName("revoked_reason") val revokedReason: String? = null,
)

@Serializable
data class ProfessorMcpUsage(
    val professor: McpProfessorRef = McpProfessorRef(),
    val days: Int = 30,
    val from: String = "",
    val to: String = "",
    val timezone: String = "Africa/Casablanca",
    val totals: McpCounts = McpCounts(),
    val daily: List<McpDayPoint> = emptyList(),
    val tools: List<McpToolUsage> = emptyList(),
    @SerialName("calls_today") val callsToday: Long = 0,
    /** Today's calls as a percentage of the daily quota; null when the quota is 0. */
    @SerialName("quota_percent") val quotaPercent: Double? = null,
    @SerialName("refused_today") val refusedToday: Long = 0,
    @SerialName("writes_hour") val writesHour: Long = 0,
    val grants: List<AdminMcpGrant> = emptyList(),
    val limits: McpLimitsView = McpLimitsView(),
    val overridden: Boolean = false,
)

@Serializable
private data class LimitsAnswer(val limits: McpLimitsView)

class AdminExtrasApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun orgPath(id: String) = "app/admin/orgs/${enc(id)}"
    private fun professorPath(id: String) = "app/admin/professors/${enc(id)}"

    /** The org's classes with the org-key switch, by title, 100 a page. */
    suspend fun aiClasses(orgId: String, after: AiClassCursor?): ApiResult<AiClassPage> {
        val url = http.url("${orgPath(orgId)}/ai/classes").newBuilder().apply {
            if (after != null) {
                addQueryParameter("after_title", after.afterTitle)
                addQueryParameter("after_id", after.afterId)
            }
        }.build()
        return http.call("GET", url, null, AiClassPage.serializer())
    }

    suspend fun setAiClassOrgKey(orgId: String, classId: String, enabled: Boolean): ApiResult<OrgKeySwitch> =
        http.send("PUT", "${orgPath(orgId)}/ai/classes/${enc(classId)}", OrgKeyBody(enabled), OrgKeyBody.serializer(), OrgKeySwitch.serializer())

    /** The org key's usage for [month] (YYYY-MM; null: this month, which the answer names). */
    suspend fun orgAiUsage(orgId: String, month: String?): ApiResult<OrgAiUsageFull> {
        val url = http.url("${orgPath(orgId)}/ai/usage").newBuilder().apply { if (!month.isNullOrEmpty()) addQueryParameter("month", month) }.build()
        return http.call("GET", url, null, OrgAiUsageFull.serializer())
    }

    /** Bytes and file counts per org and per professor, largest first. */
    suspend fun filesUsage(): ApiResult<FilesUsageAnswer> = http.get("app/admin/files/usage", FilesUsageAnswer.serializer())

    suspend fun professorMcpUsage(id: String, days: Int = 30): ApiResult<ProfessorMcpUsage> {
        val url = http.url("${professorPath(id)}/mcp-usage").newBuilder().addQueryParameter("days", days.toString()).build()
        return http.call("GET", url, null, ProfessorMcpUsage.serializer())
    }

    /** Null fields are left out of the body, which the server reads as null (inherit). */
    suspend fun putProfessorLimits(id: String, o: McpOverride): ApiResult<McpLimitsView> =
        http.send("PUT", "${professorPath(id)}/mcp-limits", o.copy(updatedAt = null), McpOverride.serializer(), LimitsAnswer.serializer()).map { it.limits }

    suspend fun deleteProfessorLimits(id: String): ApiResult<McpLimitsView> =
        http.sendEmpty("DELETE", "${professorPath(id)}/mcp-limits", LimitsAnswer.serializer()).map { it.limits }

    companion object {
        /** The largest budget the web accepts. */
        const val MAX_BUDGET = 1_000_000_000_000L

        /** The grant scope that lets an assistant write. */
        const val SCOPE_WRITE = "kourassa.write"

        /** Arabic-Indic digits as ASCII ones. */
        fun westernDigits(s: String): String = s.map { if (it in '\u0660'..'\u0669') ('0' + (it - '\u0660')) else it }.joinToString("")

        /** A typed budget: 0 to 10^12, digits only (spaces dropped); null when invalid. */
        fun parseBudget(raw: String): Long? {
            val v = westernDigits(raw.trim()).filterNot { it.isWhitespace() }
            if (!Regex("""^\d{1,13}$""").matches(v)) return null
            return v.toLong().takeIf { it <= MAX_BUDGET }
        }

        /** A typed MCP limit: empty is null (inherit), else 0 to 1 000 000; [INVALID] otherwise. */
        fun parseLimit(raw: String): Long? {
            val s = westernDigits(raw.trim())
            if (s.isEmpty()) return null
            if (!Regex("""^\d+$""").matches(s) || s.length > 7) return INVALID
            val n = s.toLong()
            return if (n <= 1_000_000) n else INVALID
        }

        /** [parseLimit]'s answer for an unreadable value. */
        const val INVALID = -1L

        /** The months a usage page offers, newest first: from 2026-01 up to [current] (YYYY-MM), 36 at most. */
        fun monthsUpTo(current: String): List<String> {
            val m = Regex("""^(\d{4})-(\d{2})$""").find(current) ?: return emptyList()
            var y = m.groupValues[1].toInt()
            var mo = m.groupValues[2].toInt()
            val out = mutableListOf<String>()
            while (y > 2026 || (y == 2026 && mo >= 1)) {
                out += "%04d-%02d".format(java.util.Locale.ROOT, y, mo)
                if (out.size >= 36) break
                mo -= 1
                if (mo == 0) { mo = 12; y -= 1 }
            }
            return out
        }
    }
}
