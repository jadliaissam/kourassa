package online.kourassa.app.ui.common

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import androidx.core.content.FileProvider
import java.io.File
import java.io.IOException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody

/**
 * Opens a Kourassa file in another app: downloaded with the session (a
 * download route answers with a redirect to a signed URL, which a browser
 * without the cookie could not follow), kept in the cache, and handed over
 * through a FileProvider with a read grant.
 */
object FileOpener {
    private const val MAX_BYTES = 50L * 1024 * 1024

    suspend fun open(context: Context, client: OkHttpClient, serverUrl: String, url: String, name: String, mime: String = "", postJson: String? = null): Boolean {
        if (url.isEmpty()) return false
        val absolute = if (url.startsWith("/")) serverUrl.trimEnd('/') + url else url
        if (!absolute.startsWith("https://") && !absolute.startsWith("http://")) return false
        val file = withContext(Dispatchers.IO) {
            try {
                val req = Request.Builder().url(absolute).apply {
                    if (postJson != null) post(postJson.toRequestBody("application/json".toMediaType()))
                }.build()
                client.newCall(req).execute().use { res ->
                    if (!res.isSuccessful) return@withContext null
                    val body = res.body
                    if (body.contentLength() > MAX_BYTES) return@withContext null
                    val dir = File(context.cacheDir, "open").apply { mkdirs() }
                    val safe = name.replace(Regex("""[\\/:*?"<>|\u0000-\u001f]"""), "_").take(120).ifBlank { "file" }
                    val out = File(dir, safe)
                    out.outputStream().use { o -> body.byteStream().copyTo(o) }
                    out to (mime.ifBlank { body.contentType()?.let { "${it.type}/${it.subtype}" } ?: "application/octet-stream" })
                }
            } catch (_: IOException) {
                null
            } catch (_: IllegalArgumentException) {
                null
            }
        } ?: return false
        val uri = FileProvider.getUriForFile(context, context.packageName + ".files", file.first)
        val intent = Intent(Intent.ACTION_VIEW).setDataAndType(uri, file.second).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
        return try {
            context.startActivity(Intent.createChooser(intent, name).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            true
        } catch (_: ActivityNotFoundException) {
            false
        }
    }
}

/** A function that opens a file (url, name, mime) with [FileOpener] in the screen's scope. */
@androidx.compose.runtime.Composable
fun rememberFileOpener(graph: online.kourassa.app.AppGraph): (String, String, String) -> Unit {
    val context = androidx.compose.ui.platform.LocalContext.current
    val scope = androidx.compose.runtime.rememberCoroutineScope()
    return androidx.compose.runtime.remember(graph) {
        { url: String, name: String, mime: String ->
            scope.launch { FileOpener.open(context, graph.http.client, graph.serverUrl, url, name, mime) }
            Unit
        }
    }
}

/** A function that posts a JSON body (url, body, name) and opens the file answered, in the screen's scope; false when it failed. */
@androidx.compose.runtime.Composable
fun rememberPostFileOpener(graph: online.kourassa.app.AppGraph): (String, String, String, (Boolean) -> Unit) -> Unit {
    val context = androidx.compose.ui.platform.LocalContext.current
    val scope = androidx.compose.runtime.rememberCoroutineScope()
    return androidx.compose.runtime.remember(graph) {
        { url: String, body: String, name: String, done: (Boolean) -> Unit ->
            scope.launch { done(FileOpener.open(context, graph.http.client, graph.serverUrl, url, name, postJson = body)) }
            Unit
        }
    }
}
