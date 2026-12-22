package online.kourassa.app.config

import android.content.Context
import android.util.Log
import com.google.firebase.FirebaseApp
import com.google.firebase.remoteconfig.ConfigUpdate
import com.google.firebase.remoteconfig.ConfigUpdateListener
import com.google.firebase.remoteconfig.FirebaseRemoteConfig
import com.google.firebase.remoteconfig.FirebaseRemoteConfigException
import com.google.firebase.remoteconfig.FirebaseRemoteConfigSettings

/** The Firebase side of [RemoteSettings], kept apart so builds without Firebase never touch it. */
internal object FirebaseRemote {
    private const val TAG = "FirebaseRemote"
    private const val FETCH_INTERVAL_SECONDS = 3600L

    fun start(context: Context, onValues: (baseUrl: String, primary: String, secondary: String) -> Unit) {
        if (FirebaseApp.getApps(context).isEmpty() && FirebaseApp.initializeApp(context) == null) return
        val rc = FirebaseRemoteConfig.getInstance()
        rc.setConfigSettingsAsync(FirebaseRemoteConfigSettings.Builder().setMinimumFetchIntervalInSeconds(FETCH_INTERVAL_SECONDS).build())
        fun publish() = onValues(
            rc.getString(RemoteSettings.KEY_BASE_URL),
            rc.getString(RemoteSettings.KEY_PRIMARY),
            rc.getString(RemoteSettings.KEY_SECONDARY),
        )
        rc.fetchAndActivate().addOnCompleteListener { publish() }
        rc.addOnConfigUpdateListener(object : ConfigUpdateListener {
            override fun onUpdate(configUpdate: ConfigUpdate) {
                rc.activate().addOnCompleteListener { publish() }
            }

            override fun onError(error: FirebaseRemoteConfigException) {
                Log.w(TAG, "Remote Config live updates stopped: ${error.code}")
            }
        })
    }
}
