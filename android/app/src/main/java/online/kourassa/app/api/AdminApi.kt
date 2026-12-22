package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject

// The platform admin's console (web src/admin/*-api.ts): home, institutions,
// invites, years and semesters, student logins and merges, professors, AI
// usage, the AI connector (usage, alerts, providers, settings), feedback and
// the audit log.

@Serializable
data class AdminBackup(val at: String? = null, val bytes: Long = 0)

@Serializable
data class StorageTop(@SerialName("org_name") val orgName: String = "", @SerialName("display_name") val displayName: String = "", val files: Long = 0, val bytes: Long = 0)

@Serializable
data class AdminStorage(
    @SerialName("db_bytes") val dbBytes: Long = 0,
    val files: Long = 0,
    @SerialName("file_bytes") val fileBytes: Long = 0,
    @SerialName("top_orgs") val topOrgs: List<StorageTop> = emptyList(),
    @SerialName("top_professors") val topProfessors: List<StorageTop> = emptyList(),
)

@Serializable
data class AdminSystem(val revision: String = "", @SerialName("ws_connections") val wsConnections: Int = 0, val backup: AdminBackup? = null, val storage: AdminStorage = AdminStorage())

@Serializable
data class OnboardingInvite(
    val id: String,
    @SerialName("org_id") val orgId: String = "",
    @SerialName("org_name") val orgName: String = "",
    val email: String = "",
    val status: String = "pending",
    @SerialName("expires_at") val expiresAt: String? = null,
    @SerialName("org_timezone") val orgTimezone: String? = null,
)

@Serializable
data class AdminOnboarding(val pending: Int = 0, val expired: Int = 0, val invites: List<OnboardingInvite> = emptyList())

@Serializable
data class AdminActivity(
    val orgs: Int = 0,
    val professors: Int = 0,
    @SerialName("professors_seen_this_week") val professorsSeenThisWeek: Int = 0,
    @SerialName("invites_accepted_this_week") val invitesAcceptedThisWeek: Int = 0,
    val classes: Int = 0,
    val students: Int = 0,
    @SerialName("sessions_this_week") val sessionsThisWeek: Int = 0,
    @SerialName("professors_without_class") val professorsWithoutClass: Int = 0,
    @SerialName("quizzes_open") val quizzesOpen: Int = 0,
    @SerialName("attempts_this_week") val attemptsThisWeek: Int = 0,
    @SerialName("grade_publications_this_week") val gradePublicationsThisWeek: Int = 0,
)

@Serializable
data class AuditRow(
    val id: String,
    val at: String? = null,
    val action: String = "",
    @SerialName("org_name") val orgName: String? = null,
    @SerialName("org_timezone") val orgTimezone: String? = null,
    @SerialName("actor_email") val actorEmail: String? = null,
    @SerialName("actor_name") val actorName: String? = null,
    @SerialName("impersonator_id") val impersonatorId: String? = null,
    @SerialName("target_type") val targetType: String? = null,
    val meta: JsonObject? = null,
)

@Serializable
data class AdminHome(
    @SerialName("generated_at") val generatedAt: String? = null,
    val system: AdminSystem = AdminSystem(),
    val onboarding: AdminOnboarding = AdminOnboarding(),
    val activity: AdminActivity = AdminActivity(),
    val audit: List<AuditRow> = emptyList(),
)

@Serializable
data class AdminOrg(
    val id: String,
    val name: String = "",
    val slug: String = "",
    val timezone: String = "Africa/Casablanca",
    @SerialName("locale_default") val localeDefault: String = "fr",
    @SerialName("upload_max_bytes") val uploadMaxBytes: Long? = null,
    @SerialName("upload_types") val uploadTypes: List<String>? = null,
    @SerialName("grade_email_enabled") val gradeEmailEnabled: Boolean = false,
    @SerialName("public_surveys_enabled") val publicSurveysEnabled: Boolean = false,
    @SerialName("archived_at") val archivedAt: String? = null,
) {
    val archived get() = archivedAt != null
}

@Serializable
private data class AdminOrgPage(val orgs: List<AdminOrg> = emptyList(), val next: String = "")

@Serializable
private data class AdminOrgOne(val org: AdminOrg)

@Serializable
data class NewOrgInput(val name: String, val slug: String, val timezone: String, @SerialName("locale_default") val localeDefault: String)

/** The settings an update replaces; upload limits are kept as they were. */
@Serializable
data class OrgSettingsInput(
    val name: String,
    val slug: String,
    val timezone: String,
    @SerialName("locale_default") val localeDefault: String,
    @SerialName("upload_max_bytes") val uploadMaxBytes: Long?,
    @SerialName("upload_types") val uploadTypes: List<String>?,
    @SerialName("grade_email_enabled") val gradeEmailEnabled: Boolean,
)

@Serializable
private data class EnabledBody(val enabled: Boolean)

@Serializable
data class OrgInvite(
    val id: String,
    val email: String = "",
    val locale: String = "fr",
    val status: String = "pending",
    @SerialName("expires_at") val expiresAt: String? = null,
    @SerialName("created_at") val createdAt: String? = null,
)

@Serializable
private data class OrgInvites(val invites: List<OrgInvite> = emptyList())

@Serializable
private data class InviteInput(val email: String, val locale: String)

@Serializable
data class AdminSemester(val id: String, val label: String = "", @SerialName("starts_on") val startsOn: String = "", @SerialName("ends_on") val endsOn: String = "")

@Serializable
data class AdminYear(val id: String, val label: String = "", @SerialName("starts_on") val startsOn: String = "", @SerialName("ends_on") val endsOn: String = "", val semesters: List<AdminSemester> = emptyList())

@Serializable
private data class AdminYears(val years: List<AdminYear> = emptyList())

@Serializable
data class PeriodInput(val label: String, @SerialName("starts_on") val startsOn: String, @SerialName("ends_on") val endsOn: String)

@Serializable
data class OrgStudent(
    val id: String,
    @SerialName("display_name") val displayName: String = "",
    val email: String = "",
    val status: String = "active",
    @SerialName("institutional_id") val institutionalId: String? = null,
    @SerialName("last_seen_at") val lastSeenAt: String? = null,
    val classes: Int = 0,
)

@Serializable
private data class OrgStudents(val students: List<OrgStudent> = emptyList())

@Serializable
data class LoginEmail(
    val id: String,
    val email: String = "",
    val verified: Boolean = false,
    @SerialName("has_password") val hasPassword: Boolean = false,
    val pending: Boolean = false,
)

@Serializable
data class LoginAccount(
    val id: String,
    val kind: String = "student",
    @SerialName("org_id") val orgId: String? = null,
    val email: String = "",
    @SerialName("email_verified") val emailVerified: Boolean = false,
    val status: String = "active",
    @SerialName("google_linked") val googleLinked: Boolean = false,
    @SerialName("has_password") val hasPassword: Boolean = false,
)

@Serializable
data class AccountLogins(val account: LoginAccount, val emails: List<LoginEmail> = emptyList())

@Serializable
private data class PrimaryEmailBody(val email: String, @SerialName("send_reset") val sendReset: Boolean)

@Serializable
private data class AdminEmailBody(val email: String)

@Serializable
data class MergeAccount(
    val id: String,
    @SerialName("display_name") val displayName: String = "",
    val email: String = "",
    val status: String = "active",
    @SerialName("institutional_id") val institutionalId: String? = null,
)

@Serializable
data class MergeClass(val id: String, val title: String = "", val status: String = "")

@Serializable
data class MergeConflict(@SerialName("class_id") val classId: String = "", val title: String = "", @SerialName("keep_status") val keepStatus: String = "", @SerialName("absorb_status") val absorbStatus: String = "")

@Serializable
data class MergePreview(
    val keep: MergeAccount,
    val absorb: MergeAccount,
    val classes: List<MergeClass> = emptyList(),
    val counts: Map<String, Int> = emptyMap(),
    val conflicts: List<MergeConflict> = emptyList(),
)

@Serializable
data class MergeResult(@SerialName("kept_id") val keptId: String = "", val counts: Map<String, Int> = emptyMap())

@Serializable
private data class MergeBody(@SerialName("keep_id") val keepId: String, @SerialName("absorb_id") val absorbId: String)

@Serializable
data class AdminProfessor(
    val id: String,
    val email: String = "",
    @SerialName("display_name") val displayName: String = "",
    val status: String = "active",
    @SerialName("last_seen_at") val lastSeenAt: String? = null,
    @SerialName("created_at") val createdAt: String? = null,
)

@Serializable
private data class AdminProfessorPage(val professors: List<AdminProfessor> = emptyList(), val next: String = "")

@Serializable
private data class AdminProfessorOne(val professor: AdminProfessor)

@Serializable
data class ProfessorMembership(
    @SerialName("org_id") val orgId: String,
    @SerialName("org_name") val orgName: String = "",
    @SerialName("org_archived") val orgArchived: Boolean = false,
    val status: String = "active",
    val since: String? = null,
)

@Serializable
data class ProfessorPendingInvite(val id: String, @SerialName("org_name") val orgName: String = "", @SerialName("expires_at") val expiresAt: String? = null, val expired: Boolean = false)

@Serializable
data class AdminProfessorDetail(
    val professor: AdminProfessor,
    val orgs: List<ProfessorMembership> = emptyList(),
    val invites: List<ProfessorPendingInvite> = emptyList(),
)

@Serializable
private data class AuditPage(val entries: List<AuditRow> = emptyList(), val next: String = "")

@Serializable
data class OrgAiRow(
    @SerialName("professor_name") val professorName: String = "",
    val provider: String = "",
    val requests: Long = 0,
    @SerialName("tokens_in") val tokensIn: Long = 0,
    @SerialName("tokens_out") val tokensOut: Long = 0,
)

@Serializable
data class OrgAiUsage(
    val month: String = "",
    val rows: List<OrgAiRow> = emptyList(),
    val requests: Long = 0,
    @SerialName("tokens_in") val tokensIn: Long = 0,
    @SerialName("tokens_out") val tokensOut: Long = 0,
    @SerialName("monthly_tokens") val monthlyTokens: Long = 0,
)

@Serializable
private data class BudgetBody(@SerialName("monthly_tokens") val monthlyTokens: Long)

@Serializable
data class McpCounts(val calls: Long = 0, val writes: Long = 0, val errors: Long = 0, val refused: Long = 0)

@Serializable
data class McpTotals(
    val calls: Long = 0,
    val writes: Long = 0,
    val errors: Long = 0,
    val refused: Long = 0,
    @SerialName("active_professors") val activeProfessors: Int = 0,
    @SerialName("connected_professors") val connectedProfessors: Int = 0,
    @SerialName("active_grants") val activeGrants: Int = 0,
)

@Serializable
data class McpProviderUsage(val id: String = "", val name: String? = null, val professors: Int = 0, val calls: Long = 0, val refused: Long = 0)

@Serializable
data class McpProfessorLoad(
    val id: String,
    val name: String = "",
    val email: String = "",
    @SerialName("calls_today") val callsToday: Long = 0,
    @SerialName("quota_percent") val quotaPercent: Double? = null,
    @SerialName("refused_today") val refusedToday: Long = 0,
    @SerialName("calls_range") val callsRange: Long = 0,
    @SerialName("last_call_at") val lastCallAt: String? = null,
)

@Serializable
data class McpUsage(
    val from: String = "",
    val to: String = "",
    val totals: McpTotals = McpTotals(),
    val providers: List<McpProviderUsage> = emptyList(),
    val professors: List<McpProfessorLoad> = emptyList(),
)

@Serializable
data class McpAlertProfessor(val id: String = "", val name: String = "")

@Serializable
data class McpAlert(
    val id: String,
    val kind: String = "",
    val limit: String = "",
    @SerialName("limit_value") val limitValue: Long = 0,
    @SerialName("window_start") val windowStart: String? = null,
    @SerialName("created_at") val createdAt: String? = null,
    @SerialName("read_at") val readAt: String? = null,
    val professor: McpAlertProfessor? = null,
)

@Serializable
private data class McpAlerts(val alerts: List<McpAlert> = emptyList(), @SerialName("next_cursor") val nextCursor: String? = null)

@Serializable
private data class AlertIds(val ids: List<String>)

@Serializable
private data class AlertAll(val all: Boolean = true)

@Serializable
data class McpSettings(
    val enabled: Boolean = true,
    @SerialName("calls_per_minute") val callsPerMinute: Int = 0,
    @SerialName("calls_per_day") val callsPerDay: Int = 0,
    @SerialName("writes_per_hour") val writesPerHour: Int = 0,
    @SerialName("alerts_enabled") val alertsEnabled: Boolean = true,
    @SerialName("alert_warn_percent") val alertWarnPercent: Int = 80,
    @SerialName("alert_email") val alertEmail: Boolean = false,
    @SerialName("global_capacity_per_day") val globalCapacityPerDay: Long? = null,
    @SerialName("alert_warning") val alertWarning: Boolean = true,
    @SerialName("alert_repeated_email") val alertRepeatedEmail: Boolean = false,
    @SerialName("alert_capacity_email") val alertCapacityEmail: Boolean = false,
)

@Serializable
private data class McpSettingsOne(val settings: McpSettings)

@Serializable
data class ProviderMatch(val kind: String = "redirect_host", val value: String = "")

@Serializable
data class McpProvider(
    val id: String,
    val name: String = "",
    @SerialName("logo_url") val logoUrl: String? = null,
    val enabled: Boolean = true,
    val matches: List<ProviderMatch> = emptyList(),
    val professors: Int = 0,
)

@Serializable
private data class McpProviders(val providers: List<McpProvider> = emptyList())

@Serializable
data class ProviderInput(val name: String, @SerialName("logo_url") val logoUrl: String?, val enabled: Boolean, val matches: List<ProviderMatch>)

@Serializable
data class AdminFeedback(
    val id: String,
    @SerialName("org_name") val orgName: String = "",
    @SerialName("org_timezone") val orgTimezone: String? = null,
    @SerialName("author_name") val authorName: String = "",
    @SerialName("author_email") val authorEmail: String = "",
    val page: String = "",
    @SerialName("app_sha") val appSha: String = "",
    val body: String = "",
    @SerialName("screenshot_url") val screenshotUrl: String = "",
    @SerialName("created_at") val createdAt: String? = null,
    @SerialName("handled_at") val handledAt: String? = null,
)

@Serializable
private data class AdminFeedbackPage(val feedback: List<AdminFeedback> = emptyList(), @SerialName("next_cursor") val nextCursor: String = "")

@Serializable
private data class HandledBody(val handled: Boolean)

@Serializable
private data class PasswordBody(val password: String)

@Serializable
data class ImpersonationInput(@SerialName("account_id") val accountId: String, @SerialName("org_id") val orgId: String, val reason: String)

/** One page of a cursor list. */
data class Paged<T>(val items: List<T>, val next: String)

class AdminApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun orgPath(id: String) = "app/admin/orgs/${enc(id)}"
    private fun accountPath(id: String) = "app/admin/accounts/${enc(id)}"
    private fun professorPath(id: String) = "app/admin/professors/${enc(id)}"
    private fun query(path: String, vararg params: Pair<String, String>) = http.url(path).newBuilder().apply {
        for ((k, v) in params) if (v.isNotEmpty()) addQueryParameter(k, v)
    }.build()

    suspend fun home(): ApiResult<AdminHome> = http.get("app/admin/home", AdminHome.serializer())

    // Institutions

    suspend fun orgs(status: String, cursor: String = ""): ApiResult<Paged<AdminOrg>> =
        http.call("GET", query("app/admin/orgs", "status" to status, "cursor" to cursor), null, AdminOrgPage.serializer()).map { Paged(it.orgs, it.next) }

    suspend fun org(id: String): ApiResult<AdminOrg> = http.get(orgPath(id), AdminOrgOne.serializer()).map { it.org }

    suspend fun createOrg(input: NewOrgInput): ApiResult<AdminOrg> = http.send("POST", "app/admin/orgs", input, NewOrgInput.serializer(), AdminOrgOne.serializer()).map { it.org }

    suspend fun updateOrg(id: String, input: OrgSettingsInput): ApiResult<AdminOrg> =
        http.send("PUT", orgPath(id), input, OrgSettingsInput.serializer(), AdminOrgOne.serializer()).map { it.org }

    suspend fun setOrgArchived(id: String, archived: Boolean): ApiResult<AdminOrg> =
        http.sendEmpty("POST", "${orgPath(id)}/${if (archived) "archive" else "unarchive"}", AdminOrgOne.serializer()).map { it.org }

    suspend fun setPublicSurveys(id: String, enabled: Boolean): ApiResult<AdminOrg> =
        http.send("PUT", "${orgPath(id)}/public-surveys", EnabledBody(enabled), EnabledBody.serializer(), AdminOrgOne.serializer()).map { it.org }

    suspend fun invites(orgId: String, all: Boolean): ApiResult<List<OrgInvite>> =
        http.get("${orgPath(orgId)}/invites?status=${if (all) "all" else "open"}", OrgInvites.serializer()).map { it.invites }

    suspend fun invite(orgId: String, email: String, locale: String): ApiResult<Unit> =
        http.send("POST", "${orgPath(orgId)}/invites", InviteInput(email, locale), InviteInput.serializer(), null)

    /** resend or revoke. */
    suspend fun inviteAction(orgId: String, id: String, action: String): ApiResult<Unit> = http.sendEmpty("POST", "${orgPath(orgId)}/invites/${enc(id)}/$action", null)

    suspend fun years(orgId: String): ApiResult<List<AdminYear>> = http.get("${orgPath(orgId)}/years", AdminYears.serializer()).map { it.years }

    suspend fun saveYear(orgId: String, yearId: String?, p: PeriodInput): ApiResult<Unit> =
        if (yearId == null) http.send("POST", "${orgPath(orgId)}/years", p, PeriodInput.serializer(), null)
        else http.send("PUT", "${orgPath(orgId)}/years/${enc(yearId)}", p, PeriodInput.serializer(), null)

    suspend fun deleteYear(orgId: String, yearId: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${orgPath(orgId)}/years/${enc(yearId)}", null)

    suspend fun saveSemester(orgId: String, yearId: String, semesterId: String?, p: PeriodInput): ApiResult<Unit> {
        val base = "${orgPath(orgId)}/years/${enc(yearId)}/semesters"
        return if (semesterId == null) http.send("POST", base, p, PeriodInput.serializer(), null)
        else http.send("PUT", "$base/${enc(semesterId)}", p, PeriodInput.serializer(), null)
    }

    suspend fun deleteSemester(orgId: String, yearId: String, semesterId: String): ApiResult<Unit> =
        http.sendEmpty("DELETE", "${orgPath(orgId)}/years/${enc(yearId)}/semesters/${enc(semesterId)}", null)

    suspend fun students(orgId: String, q: String): ApiResult<List<OrgStudent>> =
        http.call("GET", query("${orgPath(orgId)}/students", "q" to q), null, OrgStudents.serializer()).map { it.students }

    suspend fun logins(accountId: String): ApiResult<AccountLogins> = http.get("${accountPath(accountId)}/logins", AccountLogins.serializer())

    suspend fun changePrimaryEmail(accountId: String, email: String, sendReset: Boolean): ApiResult<AccountLogins> =
        http.send("PUT", "${accountPath(accountId)}/email", PrimaryEmailBody(email, sendReset), PrimaryEmailBody.serializer(), AccountLogins.serializer())

    suspend fun addLoginEmail(accountId: String, email: String): ApiResult<AccountLogins> =
        http.send("POST", "${accountPath(accountId)}/emails", AdminEmailBody(email), AdminEmailBody.serializer(), AccountLogins.serializer())

    suspend fun removeLoginEmail(accountId: String, emailId: String): ApiResult<AccountLogins> =
        http.sendEmpty("DELETE", "${accountPath(accountId)}/emails/${enc(emailId)}", AccountLogins.serializer())

    /** The password link to the primary address (emailId null) or to one login address. */
    suspend fun sendReset(accountId: String, emailId: String?): ApiResult<Unit> =
        http.sendEmpty("POST", if (emailId == null) "${accountPath(accountId)}/password-reset" else "${accountPath(accountId)}/emails/${enc(emailId)}/password-reset", null)

    suspend fun mergePreview(orgId: String, keepId: String, absorbId: String): ApiResult<MergePreview> =
        http.send("POST", "${orgPath(orgId)}/student-merges/preview", MergeBody(keepId, absorbId), MergeBody.serializer(), MergePreview.serializer())

    suspend fun merge(orgId: String, keepId: String, absorbId: String): ApiResult<MergeResult> =
        http.send("POST", "${orgPath(orgId)}/student-merges", MergeBody(keepId, absorbId), MergeBody.serializer(), MergeResult.serializer())

    suspend fun orgAiUsage(orgId: String, month: String?): ApiResult<OrgAiUsage> =
        http.call("GET", query("${orgPath(orgId)}/ai/usage", "month" to month.orEmpty()), null, OrgAiUsage.serializer())

    suspend fun setAiBudget(orgId: String, monthlyTokens: Long): ApiResult<Unit> =
        http.send("PUT", "${orgPath(orgId)}/ai/budget", BudgetBody(monthlyTokens), BudgetBody.serializer(), null)

    // Professors

    suspend fun professors(q: String, status: String, cursor: String = ""): ApiResult<Paged<AdminProfessor>> =
        http.call("GET", query("app/admin/professors", "q" to q, "status" to status, "cursor" to cursor), null, AdminProfessorPage.serializer()).map { Paged(it.professors, it.next) }

    suspend fun professor(id: String): ApiResult<AdminProfessorDetail> = http.get(professorPath(id), AdminProfessorDetail.serializer())

    suspend fun setProfessorActive(id: String, active: Boolean): ApiResult<Unit> =
        http.sendEmpty("POST", "${professorPath(id)}/${if (active) "reactivate" else "deactivate"}", null)

    suspend fun professorReset(id: String): ApiResult<Unit> = http.sendEmpty("POST", "${professorPath(id)}/password-reset", null)

    suspend fun professorGrants(id: String): ApiResult<List<McpGrant>> =
        http.get("${professorPath(id)}/mcp-usage?days=30", ProfessorMcp.serializer()).map { it.grants }

    suspend fun revokeProfessorGrant(id: String, grantId: String): ApiResult<Unit> = http.sendEmpty("POST", "${professorPath(id)}/mcp-grants/${enc(grantId)}/revoke", null)

    // Audit

    suspend fun audit(action: String, cursor: String = ""): ApiResult<Paged<AuditRow>> =
        http.call("GET", query("app/admin/audit", "action" to action, "cursor" to cursor), null, AuditPage.serializer()).map { Paged(it.entries, it.next) }

    // AI connector

    suspend fun mcpUsage(from: String, to: String): ApiResult<McpUsage> =
        http.call("GET", query("app/admin/mcp/usage", "from" to from, "to" to to, "limit" to "50"), null, McpUsage.serializer())

    suspend fun mcpAlerts(unread: Boolean): ApiResult<List<McpAlert>> =
        http.call("GET", query("app/admin/mcp/alerts", "limit" to "50", "unread" to if (unread) "1" else ""), null, McpAlerts.serializer()).map { it.alerts }

    suspend fun readAlerts(ids: List<String>?): ApiResult<Unit> =
        if (ids == null) http.send("POST", "app/admin/mcp/alerts/read", AlertAll(), AlertAll.serializer(), null)
        else http.send("POST", "app/admin/mcp/alerts/read", AlertIds(ids), AlertIds.serializer(), null)

    suspend fun mcpSettings(): ApiResult<McpSettings> = http.get("app/admin/mcp/settings", McpSettingsOne.serializer()).map { it.settings }

    suspend fun saveMcpSettings(s: McpSettings): ApiResult<McpSettings> =
        http.send("PUT", "app/admin/mcp/settings", s, McpSettings.serializer(), McpSettingsOne.serializer()).map { it.settings }

    suspend fun providers(): ApiResult<List<McpProvider>> = http.get("app/admin/mcp/providers", McpProviders.serializer()).map { it.providers }

    suspend fun saveProvider(id: String?, input: ProviderInput): ApiResult<Unit> =
        if (id == null) http.send("POST", "app/admin/mcp/providers", input, ProviderInput.serializer(), null)
        else http.send("PUT", "app/admin/mcp/providers/${enc(id)}", input, ProviderInput.serializer(), null)

    suspend fun deleteProvider(id: String): ApiResult<Unit> = http.sendEmpty("DELETE", "app/admin/mcp/providers/${enc(id)}", null)

    // Feedback

    suspend fun feedback(all: Boolean, cursor: String = ""): ApiResult<Paged<AdminFeedback>> =
        http.call("GET", query("app/admin/feedback", "status" to if (all) "all" else "open", "cursor" to cursor), null, AdminFeedbackPage.serializer()).map { Paged(it.feedback, it.nextCursor) }

    suspend fun setHandled(id: String, handled: Boolean): ApiResult<Unit> =
        http.send("PUT", "app/admin/feedback/${enc(id)}/handled", HandledBody(handled), HandledBody.serializer(), null)

    // Read-only impersonation

    suspend fun reauth(password: String): ApiResult<Unit> = http.send("POST", "app/auth/reauth", PasswordBody(password), PasswordBody.serializer(), null)

    suspend fun startImpersonation(input: ImpersonationInput): ApiResult<Account> =
        http.send("POST", "app/admin/impersonations", input, ImpersonationInput.serializer(), AccountResponse.serializer()).map { it.account }

    suspend fun stopImpersonation(): ApiResult<Unit> = http.sendEmpty("POST", "app/auth/impersonation/stop", null)

    companion object {
        /** A slug from a name, as the web makes it. */
        fun slugify(name: String): String = java.text.Normalizer.normalize(name, java.text.Normalizer.Form.NFD)
            .replace(Regex("\\p{Mn}+"), "")
            .lowercase()
            .replace(Regex("[^a-z0-9]+"), "-")
            .trim('-')
            .take(63)
            .trimEnd('-')

        /** Bytes for people: 1.2 Go, 340 Mo… */
        fun size(bytes: Long): String {
            val units = listOf("o", "Ko", "Mo", "Go", "To")
            var v = bytes.toDouble()
            var i = 0
            while (v >= 1024 && i < units.lastIndex) { v /= 1024; i++ }
            return if (i == 0) "$bytes o" else String.format(java.util.Locale.ROOT, "%.1f %s", v, units[i])
        }

        val INVITE_ERRORS = mapOf(
            "invalid_email" to online.kourassa.app.R.string.invite_error_invalid_email,
            "already_member" to online.kourassa.app.R.string.invite_error_already_member,
            "not_a_professor" to online.kourassa.app.R.string.invite_error_not_a_professor,
            "invite_pending" to online.kourassa.app.R.string.invite_error_invite_pending,
            "invite_closed" to online.kourassa.app.R.string.invite_error_invite_closed,
            "org_archived" to online.kourassa.app.R.string.invite_error_org_archived,
        )
        val PERIOD_ERRORS = mapOf(
            "invalid_label" to online.kourassa.app.R.string.period_error_invalid_label,
            "invalid_dates" to online.kourassa.app.R.string.period_error_invalid_dates,
            "period_too_long" to online.kourassa.app.R.string.period_error_period_too_long,
            "year_overlap" to online.kourassa.app.R.string.period_error_year_overlap,
            "semester_overlap" to online.kourassa.app.R.string.period_error_semester_overlap,
            "semester_outside_year" to online.kourassa.app.R.string.period_error_semester_outside_year,
            "semesters_outside_year" to online.kourassa.app.R.string.period_error_semesters_outside_year,
            "year_has_semesters" to online.kourassa.app.R.string.period_error_year_has_semesters,
        )
        val LOGIN_ERRORS = mapOf(
            "invalid_email" to online.kourassa.app.R.string.logins_error_invalidEmail,
            "email_taken" to online.kourassa.app.R.string.logins_error_taken,
            "same_email" to online.kourassa.app.R.string.logins_error_same,
            "google_account" to online.kourassa.app.R.string.logins_error_google,
            "account_disabled" to online.kourassa.app.R.string.logins_error_disabled,
            "too_many_emails" to online.kourassa.app.R.string.logins_error_tooMany,
            "not_found" to online.kourassa.app.R.string.logins_error_notFound,
            "email_pending" to online.kourassa.app.R.string.logins_error_pending,
        )
        val MERGE_ERRORS = mapOf(
            "wrong_password" to online.kourassa.app.R.string.merge_error_wrongPassword,
            "reauth_required" to online.kourassa.app.R.string.merge_error_reauth,
            "same_account" to online.kourassa.app.R.string.merge_error_sameAccount,
            "invalid_ids" to online.kourassa.app.R.string.merge_error_notFound,
            "not_found" to online.kourassa.app.R.string.merge_error_notFound,
            "account_not_active" to online.kourassa.app.R.string.merge_error_notActive,
            "pending_deletion" to online.kourassa.app.R.string.merge_error_pendingDeletion,
            "merge_conflict" to online.kourassa.app.R.string.merge_error_conflict,
            "merge_busy" to online.kourassa.app.R.string.merge_error_busy,
            "invalid_query" to online.kourassa.app.R.string.merge_error_invalidQuery,
        )
    }
}

@Serializable
private data class ProfessorMcp(val grants: List<McpGrant> = emptyList())
