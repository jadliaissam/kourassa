package online.kourassa.app.push

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull
import online.kourassa.app.R
import online.kourassa.app.api.valueOrNull
import online.kourassa.app.appGraph
import online.kourassa.app.notifications.NotificationText
import online.kourassa.app.ui.MainActivity

/**
 * FCM's entry point. A push is a data message `{type: "notification", kind}`
 * (never content, docs/specs/mobile.md): in the foreground the socket already
 * updated the bell; in the background the app reads the newest unread
 * notification over the session and shows it in the system tray.
 */
class PushService : FirebaseMessagingService() {
    override fun onNewToken(token: String) {
        val graph = appGraph
        if (graph.cookies.hasSession()) graph.scope.launch { graph.push.register(token) }
    }

    override fun onMessageReceived(message: RemoteMessage) {
        if (message.data["type"] != "notification") return
        val graph = appGraph
        if (graph.foreground) {
            graph.notifications.refresh()
            return
        }
        if (!graph.cookies.hasSession()) return
        // Runs on FCM's worker thread with ~10 s to finish.
        val newest = runBlocking {
            withTimeoutOrNull(8_000) { graph.notificationsApi.list(limit = 1).valueOrNull()?.notifications?.firstOrNull { it.unread } }
        } ?: return
        val zone = graph.session.account?.activeOrgTimezone
        val shown = NotificationText.describe(newest, resources, zone)
        show(this, newest.id.hashCode(), shown.text)
    }

    companion object {
        const val CHANNEL = "notifications"
        const val EXTRA_OPEN = "open"
        const val OPEN_NOTIFICATIONS = "notifications"

        fun ensureChannel(context: Context) {
            if (Build.VERSION.SDK_INT < 26) return
            val nm = context.getSystemService(NotificationManager::class.java) ?: return
            if (nm.getNotificationChannel(CHANNEL) == null) {
                nm.createNotificationChannel(NotificationChannel(CHANNEL, context.getString(R.string.notifications_title), NotificationManager.IMPORTANCE_DEFAULT))
            }
        }

        fun show(context: Context, id: Int, text: String) {
            if (Build.VERSION.SDK_INT >= 33 && ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) return
            ensureChannel(context)
            val open = Intent(context, MainActivity::class.java)
                .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP)
                .putExtra(EXTRA_OPEN, OPEN_NOTIFICATIONS)
            val pending = PendingIntent.getActivity(context, 0, open, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
            val n = NotificationCompat.Builder(context, CHANNEL)
                .setSmallIcon(R.drawable.ic_logo_k)
                .setContentTitle(context.getString(R.string.app_name))
                .setContentText(text)
                .setStyle(NotificationCompat.BigTextStyle().bigText(text))
                .setAutoCancel(true)
                .setContentIntent(pending)
                .build()
            runCatching { NotificationManagerCompat.from(context).notify(id, n) }
        }
    }
}
