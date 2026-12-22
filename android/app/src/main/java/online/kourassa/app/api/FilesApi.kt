package online.kourassa.app.api

import android.content.ContentResolver
import android.net.Uri
import android.provider.OpenableColumns
import java.io.IOException
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import okhttp3.Call
import okhttp3.Callback
import okhttp3.MediaType
import okhttp3.MediaType.Companion.toMediaTypeOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.Response
import okio.BufferedSink
import okio.source

@Serializable
data class FileView(val id: String, val purpose: String = "", val name: String = "", val mime: String = "", val size: Long = 0, val url: String = "", @kotlinx.serialization.SerialName("created_at") val createdAt: String = "")

@Serializable
data class Presigned(val method: String = "PUT", val url: String, val headers: Map<String, String> = emptyMap(), @kotlinx.serialization.SerialName("expires_at") val expiresAt: String = "")

@Serializable
private data class SignBody(val purpose: String, val name: String, val size: Long, @kotlinx.serialization.SerialName("channel_id") val channelId: String? = null)

@Serializable
private data class SignResponse(val file: FileView, val upload: Presigned)

@Serializable
private data class CourseSignBody(val name: String, val size: Long, val image: Boolean)

@Serializable
private data class FileAnswer(val file: FileView)

/** A file picked on the phone: its name, size and type, read from the content resolver. */
data class Picked(val uri: Uri, val name: String, val size: Long, val mime: String)

/**
 * The files service (docs/specs/files.md), as the web's api/files.ts: the API
 * signs an upload, the phone sends the bytes straight to the bucket (no
 * cookies: the URL is the credential), and a consumer route takes the id.
 */
class FilesApi(private val http: Http, private val resolver: ContentResolver) {
    /** A client without the session's cookies, for the bucket. */
    private val bucket: OkHttpClient = OkHttpClient.Builder().cookieJar(okhttp3.CookieJar.NO_COOKIES).retryOnConnectionFailure(false)
        .readTimeout(120, java.util.concurrent.TimeUnit.SECONDS).writeTimeout(300, java.util.concurrent.TimeUnit.SECONDS).build()

    fun describe(uri: Uri): Picked? = runCatching {
        var name = "file"
        var size = -1L
        resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { c ->
            if (c.moveToFirst()) {
                name = c.getString(0) ?: name
                if (!c.isNull(1)) size = c.getLong(1)
            }
        }
        Picked(uri, name, size, resolver.getType(uri) ?: "application/octet-stream")
    }.getOrNull()

    /** Signs and uploads [picked]; the recorded file, or the API's error (`file_too_large`, `type_not_allowed`…). */
    suspend fun upload(purpose: String, picked: Picked, channelId: String? = null): ApiResult<FileView> {
        val signed = http.send("POST", "app/files", SignBody(purpose, picked.name, picked.size, channelId), SignBody.serializer(), SignResponse.serializer())
        if (signed !is ApiResult.Ok) return when (signed) {
            is ApiResult.HttpError -> signed
            is ApiResult.NetworkError -> signed
            else -> ApiResult.HttpError(0, ApiResult.CODE_INVALID_RESPONSE, "")
        }
        return send(signed.value.upload, picked, signed.value.file)
    }

    /** A course file (`POST /app/courses/{id}/files`, the bytes to the bucket, then `…/confirm`), as the web's uploadCourseFile. */
    suspend fun uploadCourseFile(courseId: String, picked: Picked, image: Boolean = false): ApiResult<FileView> {
        val enc = java.net.URLEncoder.encode(courseId, "UTF-8").replace("+", "%20")
        val signed = http.send("POST", "app/courses/$enc/files", CourseSignBody(picked.name, picked.size, image), CourseSignBody.serializer(), SignResponse.serializer())
        if (signed !is ApiResult.Ok) return when (signed) {
            is ApiResult.HttpError -> signed
            is ApiResult.NetworkError -> signed
            else -> ApiResult.HttpError(0, ApiResult.CODE_INVALID_RESPONSE, "")
        }
        val sent = send(signed.value.upload, picked, signed.value.file)
        if (sent !is ApiResult.Ok) return sent
        val fid = java.net.URLEncoder.encode(signed.value.file.id, "UTF-8").replace("+", "%20")
        return http.sendEmpty("POST", "app/courses/$enc/files/$fid/confirm", FileAnswer.serializer()).map { it.file }
    }

    private suspend fun send(up: Presigned, picked: Picked, file: FileView): ApiResult<FileView> {
        val type = (up.headers.entries.firstOrNull { it.key.equals("Content-Type", true) }?.value ?: picked.mime).toMediaTypeOrNull()
        val body = object : RequestBody() {
            override fun contentType(): MediaType? = type
            override fun contentLength(): Long = picked.size
            override fun writeTo(sink: BufferedSink) {
                resolver.openInputStream(picked.uri)?.source()?.use { sink.writeAll(it) } ?: throw IOException("cannot read the file")
            }
        }
        val req = Request.Builder().url(up.url).method(up.method, body).apply {
            up.headers.forEach { (k, v) -> if (!k.equals("Content-Length", true) && !k.equals("Host", true)) header(k, v) }
        }.build()
        return try {
            val code = withContext(Dispatchers.IO) { bucket.newCall(req).awaitCode() }
            if (code in 200..299) ApiResult.Ok(file) else ApiResult.HttpError(code, UPLOAD_REFUSED, "the storage refused the upload")
        } catch (e: IOException) {
            ApiResult.NetworkError(e)
        }
    }

    private suspend fun Call.awaitCode(): Int = suspendCancellableCoroutine { cont ->
        cont.invokeOnCancellation { cancel() }
        enqueue(object : Callback {
            override fun onFailure(call: Call, e: IOException) = cont.resumeWithException(e)
            override fun onResponse(call: Call, response: Response) = response.use { cont.resume(it.code) }
        })
    }

    companion object {
        const val UPLOAD_REFUSED = "upload_refused"
        const val MAX_SUBMISSION_BYTES = 10L * 1024 * 1024
    }
}
