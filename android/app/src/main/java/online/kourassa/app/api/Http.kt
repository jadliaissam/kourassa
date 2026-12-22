package online.kourassa.app.api

import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.serialization.KSerializer
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import okhttp3.Call
import okhttp3.Callback
import okhttp3.CookieJar
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response

/**
 * The JSON client for the Kourassa API (`/app/…`, `/public/…`), the same
 * routes as the web. The session is the web's cookie, kept by [cookies].
 * Unsafe methods always send `Content-Type: application/json` (the API
 * answers 415 otherwise) and are never retried by OkHttp. Requests carry no
 * `Origin` header, which the API's origin check lets through.
 */
class Http(baseUrl: String, val client: OkHttpClient) {
    val base: HttpUrl = baseUrl.trimEnd('/').plus('/').toHttpUrl()
    private val unsafeClient = client.newBuilder().retryOnConnectionFailure(false).build()

    fun url(path: String): HttpUrl = base.resolve(path.trimStart('/')) ?: throw IllegalArgumentException("bad path $path")

    suspend fun <T> get(path: String, serializer: KSerializer<T>): ApiResult<T> = call("GET", url(path), null, serializer)

    suspend fun <B, T> send(method: String, path: String, body: B, bodySerializer: KSerializer<B>, serializer: KSerializer<T>?): ApiResult<T> =
        call(method, url(path), ApiJson.encodeToString(bodySerializer, body), serializer)

    suspend fun <T> sendEmpty(method: String, path: String, serializer: KSerializer<T>?): ApiResult<T> =
        call(method, url(path), "{}", serializer)

    @Suppress("UNCHECKED_CAST")
    suspend fun <T> call(method: String, url: HttpUrl, json: String?, serializer: KSerializer<T>?): ApiResult<T> {
        val unsafe = method != "GET"
        val builder = Request.Builder().url(url).header("Accept", JSON_TYPE)
        builder.method(method, if (unsafe) (json ?: "{}").encodeToByteArray().toRequestBody(JSON) else null)
        if (unsafe) builder.header("Content-Type", JSON_TYPE)
        val raw = try {
            (if (unsafe) unsafeClient else client).newCall(builder.build()).await()
        } catch (e: IOException) {
            return ApiResult.NetworkError(e)
        }
        if (raw.status !in 200..299) return httpError(raw)
        if (serializer == null || raw.status == 204) return ApiResult.Ok(Unit as T)
        return try {
            ApiResult.Ok(ApiJson.decodeFromString(serializer, raw.body))
        } catch (e: SerializationException) {
            ApiResult.HttpError(raw.status, ApiResult.CODE_INVALID_RESPONSE, "unexpected response body")
        } catch (e: IllegalArgumentException) {
            ApiResult.HttpError(raw.status, ApiResult.CODE_INVALID_RESPONSE, "unexpected response body")
        }
    }

    private fun httpError(raw: RawResponse): ApiResult.HttpError {
        val envelope = try {
            ApiJson.decodeFromString(ErrorEnvelope.serializer(), raw.body).error
        } catch (_: SerializationException) {
            null
        } catch (_: IllegalArgumentException) {
            null
        }
        val code = envelope?.code?.takeIf { it.isNotBlank() } ?: "http_${raw.status}"
        val message = envelope?.message?.takeIf { it.isNotBlank() } ?: "HTTP ${raw.status}"
        return ApiResult.HttpError(raw.status, code, message, raw.retryAfter?.trim()?.toLongOrNull()?.takeIf { it >= 0 }, envelope?.fields.orEmpty())
    }

    @Serializable
    private data class ErrorEnvelope(val error: ErrorBody? = null)

    @Serializable
    private data class ErrorBody(val code: String? = null, val message: String? = null, val fields: List<FieldIssue>? = null)

    private class RawResponse(val status: Int, val body: String, val retryAfter: String?)

    /** Enqueues on OkHttp's threads and reads the body there. */
    private suspend fun Call.await(): RawResponse = suspendCancellableCoroutine { cont ->
        cont.invokeOnCancellation { cancel() }
        enqueue(object : Callback {
            override fun onFailure(call: Call, e: IOException) {
                cont.resumeWithException(e)
            }

            override fun onResponse(call: Call, response: Response) {
                val raw = try {
                    response.use { RawResponse(it.code, it.body.readCapped(), it.header("Retry-After")) }
                } catch (e: IOException) {
                    cont.resumeWithException(e)
                    return
                }
                cont.resume(raw) { _, _, _ -> }
            }
        })
    }

    companion object {
        const val JSON_TYPE = "application/json"
        val JSON = JSON_TYPE.toMediaType()
        const val MAX_BODY_BYTES = 8L shl 20

        private fun okhttp3.ResponseBody.readCapped(): String {
            val source = source()
            source.request(MAX_BODY_BYTES + 1)
            if (source.buffer.size > MAX_BODY_BYTES) throw IOException("response body over $MAX_BODY_BYTES bytes")
            return source.buffer.readUtf8()
        }

        /** The app's single OkHttpClient (one connection pool), with the session's cookie jar. */
        fun client(userAgent: String, cookies: CookieJar): OkHttpClient = OkHttpClient.Builder()
            .connectTimeout(15, TimeUnit.SECONDS)
            .readTimeout(30, TimeUnit.SECONDS)
            .writeTimeout(60, TimeUnit.SECONDS)
            .callTimeout(120, TimeUnit.SECONDS)
            .cookieJar(cookies)
            .addInterceptor { chain -> chain.proceed(chain.request().newBuilder().header("User-Agent", userAgent).build()) }
            .build()

        /** `Kourassa-Android/<version> (Android <release>; <model>)`, printable ASCII only. */
        fun userAgent(versionName: String, release: String, model: String): String =
            "Kourassa-Android/$versionName (Android $release; $model)".map { if (it in ' '..'~') it else '_' }.joinToString("")
    }
}
