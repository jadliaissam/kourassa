package online.kourassa.app

import android.content.Context
import android.os.Build
import java.io.File
import okhttp3.HttpUrl.Companion.toHttpUrl
import online.kourassa.app.api.AuthApi
import online.kourassa.app.api.Http
import online.kourassa.app.auth.KeystoreTokenCipher
import online.kourassa.app.auth.SessionCookies
import online.kourassa.app.auth.SessionRepository
import online.kourassa.app.config.RemoteSettings
import online.kourassa.app.settings.AppSettings

/**
 * The app's object graph, built by hand (no DI library, as in smsgate):
 * every dependency is a lazy singleton created on first use.
 */
class AppGraph(val context: Context) {
    val appSettings: AppSettings by lazy { AppSettings(context) }

    /** The app's semantic version (android/version.properties). */
    val version: String get() = BuildConfig.VERSION_NAME

    /** Remote Config: server, default colours (docs/specs/mobile.md). */
    val remote: RemoteSettings by lazy { RemoteSettings(context) }

    /** The Kourassa server (the web's origin: the API is served on the same host). */
    val serverUrl: String get() = remote.serverUrl

    val cookies: SessionCookies by lazy {
        SessionCookies(serverUrl.toHttpUrl().host, File(context.filesDir, "session.bin"), KeystoreTokenCipher())
    }

    val http: Http by lazy {
        Http(serverUrl, Http.client(Http.userAgent(version, Build.VERSION.RELEASE ?: "", Build.MODEL ?: ""), cookies))
    }

    /** Where the latest APK is (the GitHub release); the server's value wins when it gives one. */
    val downloadUrl: String get() = "https://github.com/jadliaissam/kourassa/releases/latest/download/kourassa.apk"

    val authApi: AuthApi by lazy { AuthApi(http) }

    val session: SessionRepository by lazy { SessionRepository(context, authApi, cookies) }
}
