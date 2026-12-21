package online.kourassa.app

import android.app.Application
import android.content.Context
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

    override val workManagerConfiguration: Configuration
        get() = Configuration.Builder()
            .setMinimumLoggingLevel(if (BuildConfig.DEBUG) Log.INFO else Log.ERROR)
            .build()
}

/** The application's [AppGraph]. */
val Context.appGraph: AppGraph get() = (applicationContext as App).graph
