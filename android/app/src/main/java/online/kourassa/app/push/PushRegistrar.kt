package online.kourassa.app.push

import android.content.Context
import android.util.Log
import kotlin.coroutines.resume
import kotlinx.coroutines.suspendCancellableCoroutine
import online.kourassa.app.BuildConfig
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.AuthApi
import online.kourassa.app.api.PushDeviceBody
import online.kourassa.app.i18n.AppLocale

/**
 * The phone's FCM token on the server (PUT/DELETE /app/me/push-device,
 * docs/specs/mobile.md): registered after each sign-in and when FCM gives a
 * new token, removed before sign-out. Nothing without Firebase in the build.
 */
class PushRegistrar(private val context: Context, private val api: AuthApi, private val version: String) {
    private val prefs = context.getSharedPreferences("push", Context.MODE_PRIVATE)

    /** Registers [token] (or the current one) for the signed-in account. */
    suspend fun register(token: String? = null): Boolean {
        if (!BuildConfig.FIREBASE) return false
        val t = token ?: currentToken() ?: return false
        val locale = AppLocale.effective(AppLocale.stored(context))
        val ok = api.registerPush(PushDeviceBody(token = t, appVersion = version, locale = locale)) is ApiResult.Ok
        if (ok) prefs.edit().putString(KEY_TOKEN, t).apply()
        return ok
    }

    /** Removes this phone's token from the account (best effort), before sign-out. */
    suspend fun unregister() {
        val t = prefs.getString(KEY_TOKEN, null) ?: return
        api.unregisterPush(t)
        prefs.edit().remove(KEY_TOKEN).apply()
    }

    private suspend fun currentToken(): String? = runCatching {
        suspendCancellableCoroutine { cont ->
            com.google.firebase.messaging.FirebaseMessaging.getInstance().token
                .addOnCompleteListener { task -> cont.resume(if (task.isSuccessful) task.result else null) }
        }
    }.onFailure { Log.w(TAG, "no FCM token", it) }.getOrNull()

    companion object {
        private const val TAG = "PushRegistrar"
        private const val KEY_TOKEN = "token"
    }
}
