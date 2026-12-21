package online.kourassa.app

import android.content.Context
import online.kourassa.app.settings.AppSettings

/**
 * The app's object graph, built by hand (no DI library, as in smsgate):
 * every dependency is a lazy singleton created on first use.
 */
class AppGraph(val context: Context) {
    val appSettings: AppSettings by lazy { AppSettings(context) }

    /** The app's semantic version (android/version.properties). */
    val version: String get() = BuildConfig.VERSION_NAME
}
