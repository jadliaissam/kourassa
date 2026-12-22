package online.kourassa.app

import android.app.Activity
import android.app.Application
import android.content.Context
import android.os.Bundle
import android.util.Log
import androidx.work.Configuration

/**
 * Application entry point. WorkManager is initialised on demand from this
 * [Configuration.Provider] (its App Startup initializer is removed in the
 * manifest), so it costs nothing at cold start.
 */
class App : Application(), Configuration.Provider {
    /** Lazy singletons (no DI framework); see [AppGraph]. */
    val graph: AppGraph by lazy { AppGraph(this) }

    override fun onCreate() {
        super.onCreate()
        CrashReport.install(this)
        // Foreground = at least one started activity: the socket runs then, push shows otherwise.
        registerActivityLifecycleCallbacks(object : ActivityLifecycleCallbacks {
            private var started = 0

            override fun onActivityStarted(activity: Activity) {
                if (started++ == 0) runCatching { graph.foreground = true }
            }

            override fun onActivityStopped(activity: Activity) {
                if (--started == 0) runCatching { graph.foreground = false }
            }

            override fun onActivityCreated(activity: Activity, savedInstanceState: Bundle?) = Unit
            override fun onActivityResumed(activity: Activity) = Unit
            override fun onActivityPaused(activity: Activity) = Unit
            override fun onActivitySaveInstanceState(activity: Activity, outState: Bundle) = Unit
            override fun onActivityDestroyed(activity: Activity) = Unit
        })
    }

    override val workManagerConfiguration: Configuration
        get() = Configuration.Builder()
            .setMinimumLoggingLevel(if (BuildConfig.DEBUG) Log.INFO else Log.ERROR)
            .build()
}

/** The application's [AppGraph]. */
val Context.appGraph: AppGraph get() = (applicationContext as App).graph
