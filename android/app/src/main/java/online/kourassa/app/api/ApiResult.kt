package online.kourassa.app.api

import java.io.IOException

/** The outcome of an API call: never an exception for HTTP or network failures. */
sealed interface ApiResult<out T> {
    /** 2xx with a parsed body ([Unit] for 204 endpoints). */
    data class Ok<out T>(val value: T) : ApiResult<T>

    /**
     * Non-2xx answer: [code] is the API's `error.code` (`invalid_credentials`,
     * `rate_limited`…), or `http_<status>` when the body is not the JSON error.
     */
    data class HttpError(
        val status: Int,
        val code: String,
        val message: String,
        val retryAfterSeconds: Long? = null,
        /** `error.fields` (a survey's refused answers: key, grid row, code). */
        val fields: List<FieldIssue> = emptyList(),
    ) : ApiResult<Nothing>

    /** No HTTP answer (offline, DNS, timeout, TLS). */
    data class NetworkError(val cause: IOException) : ApiResult<Nothing>

    companion object {
        const val CODE_INVALID_RESPONSE = "invalid_response"
        const val CODE_NETWORK = "network"
    }
}

/** One refused field of an error body. */
@kotlinx.serialization.Serializable
data class FieldIssue(val key: String = "", val item: String? = null, val code: String = "")

/** The value, or null on any failure. */
fun <T> ApiResult<T>.valueOrNull(): T? = if (this is ApiResult.Ok) value else null

/** The error code of a failure (`network` for no answer), or null on success. */
val ApiResult<*>.errorCode: String?
    get() = when (this) {
        is ApiResult.Ok -> null
        is ApiResult.HttpError -> code
        is ApiResult.NetworkError -> ApiResult.CODE_NETWORK
    }

/** True for a 401: the session is missing, expired or ended. */
val ApiResult<*>.isUnauthenticated: Boolean get() = this is ApiResult.HttpError && status == 401
