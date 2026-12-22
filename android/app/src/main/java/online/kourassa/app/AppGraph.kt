package online.kourassa.app

import android.content.Context
import android.os.Build
import java.io.File
import okhttp3.HttpUrl.Companion.toHttpUrl
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import online.kourassa.app.api.AuthApi
import online.kourassa.app.api.FilesApi
import online.kourassa.app.api.NotificationsApi
import online.kourassa.app.api.StudentApi
import online.kourassa.app.notifications.NotificationsRepository
import online.kourassa.app.push.PushRegistrar
import online.kourassa.app.realtime.Realtime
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

    val session: SessionRepository by lazy { SessionRepository(context, authApi, cookies, beforeLogout = { push.unregister() }) }

    /** Work that outlives a screen (push registration, the socket). */
    val scope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    /** True while an activity of the app is visible (App counts them). */
    @Volatile
    var foreground: Boolean = false
        set(value) {
            field = value
            realtime.setForeground(value)
        }

    val notificationsApi: NotificationsApi by lazy { NotificationsApi(http) }

    val studentApi: StudentApi by lazy { StudentApi(http) }

    val filesApi: FilesApi by lazy { FilesApi(http, context.contentResolver) }

    val chatApi: online.kourassa.app.api.ChatApi by lazy { online.kourassa.app.api.ChatApi(http) }

    val projectsApi: online.kourassa.app.api.ProjectsApi by lazy { online.kourassa.app.api.ProjectsApi(http) }

    val phdApi: online.kourassa.app.api.PhdApi by lazy { online.kourassa.app.api.PhdApi(http) }

    val presentationsApi: online.kourassa.app.api.PresentationsApi by lazy { online.kourassa.app.api.PresentationsApi(http) }

    val labsApi: online.kourassa.app.api.LabsApi by lazy { online.kourassa.app.api.LabsApi(http) }

    val engagementApi: online.kourassa.app.api.EngagementApi by lazy { online.kourassa.app.api.EngagementApi(http) }

    val surveysApi: online.kourassa.app.api.SurveysApi by lazy { online.kourassa.app.api.SurveysApi(http) }

    val quizApi: online.kourassa.app.api.QuizApi by lazy { online.kourassa.app.api.QuizApi(http, realtime) }

    val profApi: online.kourassa.app.api.ProfApi by lazy { online.kourassa.app.api.ProfApi(http, realtime) }

    val assessApi: online.kourassa.app.api.AssessApi by lazy { online.kourassa.app.api.AssessApi(http) }

    val profQuizApi: online.kourassa.app.api.ProfQuizApi by lazy { online.kourassa.app.api.ProfQuizApi(http) }

    val gradebookApi: online.kourassa.app.api.GradebookApi by lazy { online.kourassa.app.api.GradebookApi(http) }

    val profWorkApi: online.kourassa.app.api.ProfWorkApi by lazy { online.kourassa.app.api.ProfWorkApi(http) }

    val contentApi: online.kourassa.app.api.ContentApi by lazy { online.kourassa.app.api.ContentApi(http) }
    val profSurveyApi: online.kourassa.app.api.ProfSurveyApi by lazy { online.kourassa.app.api.ProfSurveyApi(http) }
    val profMentorApi: online.kourassa.app.api.ProfMentorApi by lazy { online.kourassa.app.api.ProfMentorApi(http) }
    val profMiscApi: online.kourassa.app.api.ProfMiscApi by lazy { online.kourassa.app.api.ProfMiscApi(http) }
    val adminApi: online.kourassa.app.api.AdminApi by lazy { online.kourassa.app.api.AdminApi(http) }

    val accountApi: online.kourassa.app.api.AccountApi by lazy { online.kourassa.app.api.AccountApi(http) }

    val notifications: NotificationsRepository by lazy { NotificationsRepository(notificationsApi, scope) }

    val push: PushRegistrar by lazy { PushRegistrar(context, authApi, version) }

    val realtime: Realtime by lazy {
        Realtime(serverUrl, http.client, scope, session.state, onSessionEnded = { session.signOutLocally() }).also { rt ->
            rt.start()
            scope.launch { rt.events.collect { notifications.onEvent(it) } }
        }
    }

    /** After a sign-in or a restored session: the bell's count and this phone's push token. */
    fun onSignedIn() {
        notifications.refresh()
        scope.launch { push.register() }
    }
}
