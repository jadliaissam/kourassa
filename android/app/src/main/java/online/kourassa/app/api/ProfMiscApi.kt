package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
data class GrantProvider(val id: String = "", val name: String = "")

@Serializable
data class GrantClient(val name: String = "", val kind: String = "", val verified: Boolean = false)

@Serializable
data class GrantOrg(val id: String = "", val name: String = "")

/** An AI assistant the professor connected to Kourassa (MCP, OAuth grant). */
@Serializable
data class McpGrant(
    val id: String,
    val provider: GrantProvider = GrantProvider(),
    val client: GrantClient = GrantClient(),
    val org: GrantOrg = GrantOrg(),
    val scopes: List<String> = emptyList(),
    @SerialName("created_at") val createdAt: String? = null,
    @SerialName("last_used_at") val lastUsedAt: String? = null,
)

@Serializable
private data class McpGrants(val grants: List<McpGrant> = emptyList())

@Serializable
data class AppFeedbackInput(val page: String, @SerialName("app_sha") val appSha: String, val body: String)

/** The professor's account tools: feedback to the Kourassa team and the connected AI assistants. */
class ProfMiscApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")

    suspend fun sendFeedback(input: AppFeedbackInput): ApiResult<Unit> = http.send("POST", "app/feedback", input, AppFeedbackInput.serializer(), null)

    suspend fun grants(): ApiResult<List<McpGrant>> = http.get("app/mcp/grants", McpGrants.serializer()).map { it.grants }

    suspend fun revokeGrant(id: String): ApiResult<Unit> = http.sendEmpty("DELETE", "app/mcp/grants/${enc(id)}", null)

    companion object {
        /** The connector address an assistant is given: the site and /mcp. */
        fun mcpUrl(serverUrl: String) = serverUrl.trimEnd('/') + "/mcp"

        /** The feedback's page: where in the app it was sent from. */
        fun feedbackPage(version: String) = "android/$version"

        val FEEDBACK_ERRORS = mapOf(
            "invalid_body" to online.kourassa.app.R.string.feedback_error_body,
            "rate_limited" to online.kourassa.app.R.string.feedback_error_rateLimited,
        )
    }
}
