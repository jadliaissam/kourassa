package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// A student's points, badges and the class leaderboard (backend engagement/).

@Serializable
data class PointsLine(val kind: String, val count: Int = 0, val each: Int = 0, val points: Int = 0)

@Serializable
data class EarnedBadge(val badge: String, @SerialName("earned_at") val earnedAt: String? = null)

@Serializable
data class MyEngagement(
    val enabled: Boolean = false,
    val total: Int? = null,
    val breakdown: List<PointsLine>? = null,
    val badges: List<EarnedBadge>? = null,
)

@Serializable
private data class MyEngagementAnswer(val engagement: MyEngagement)

@Serializable
data class BoardRow(val rank: Int = 0, val name: String = "", val points: Int = 0, val me: Boolean = false)

@Serializable
data class Leaderboard(
    val enabled: Boolean = false,
    @SerialName("opted_in") val optedIn: Boolean? = null,
    val points: Int? = null,
    val rank: Int? = null,
    val top: List<BoardRow> = emptyList(),
)

@Serializable
private data class BoardAnswer(val leaderboard: Leaderboard)

@Serializable
private data class OptinBody(val optin: Boolean)

class EngagementApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")

    suspend fun mine(classId: String): ApiResult<MyEngagement> =
        http.get("app/me/classes/${enc(classId)}/engagement", MyEngagementAnswer.serializer()).map { it.engagement }

    suspend fun leaderboard(classId: String): ApiResult<Leaderboard> =
        http.get("app/me/classes/${enc(classId)}/leaderboard", BoardAnswer.serializer()).map { it.leaderboard }

    suspend fun setOptin(classId: String, optin: Boolean): ApiResult<Leaderboard> =
        http.send("PUT", "app/me/classes/${enc(classId)}/engagement/leaderboard", OptinBody(optin), OptinBody.serializer(), BoardAnswer.serializer()).map { it.leaderboard }

    companion object {
        /** The badge catalogue, in its order (engagement/badges.go). */
        val BADGES = listOf("first_checkin", "steady_5", "quiz_ace", "on_time_3", "reader", "participant")
    }
}
