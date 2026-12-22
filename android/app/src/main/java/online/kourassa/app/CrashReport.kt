package online.kourassa.app

import android.app.Activity
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.graphics.Typeface
import android.os.Build
import android.util.Log
import android.view.ViewGroup
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import java.io.File

/**
 * Keeps the stack trace of the last crash on the device and shows it on the next
 * start, so a tester can copy or share it without a computer. Plain views only:
 * it must work even when the app's own start-up is what crashes.
 */
object CrashReport {
    private const val FILE = "last_crash.txt"

    fun install(context: Context) {
        val app = context.applicationContext
        val previous = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { thread, error ->
            runCatching { Log.e("Kourassa", "Crash on ${thread.name}", error) }
            runCatching {
                val text = buildString {
                    append("Kourassa ").append(BuildConfig.VERSION_NAME)
                    append(" · Android ").append(Build.VERSION.RELEASE).append(" (API ").append(Build.VERSION.SDK_INT).append(")")
                    append(" · ").append(Build.MANUFACTURER).append(' ').append(Build.MODEL).append('\n')
                    append("Thread: ").append(thread.name).append("\n\n")
                    append(error.stackTraceToString())
                }
                File(app.filesDir, FILE).writeText(text.take(60_000))
            }
            previous?.uncaughtException(thread, error)
        }
    }

    /** The last crash's report, or null. */
    fun pending(context: Context): String? =
        File(context.filesDir, FILE).takeIf { it.isFile }?.let { runCatching { it.readText() }.getOrNull() }

    private fun clear(context: Context) {
        File(context.filesDir, FILE).delete()
    }

    /** Shows [report] with Copy, Share and Continue. Continue restarts the activity normally. */
    fun show(activity: Activity, report: String) {
        val pad = (16 * activity.resources.displayMetrics.density).toInt()
        val title = TextView(activity).apply {
            text = activity.getString(R.string.mobile_crash_title)
            textSize = 18f
            setTypeface(typeface, Typeface.BOLD)
        }
        val body = TextView(activity).apply {
            text = report
            textSize = 12f
            typeface = Typeface.MONOSPACE
            setTextIsSelectable(true)
        }
        fun button(label: Int, onClick: () -> Unit) = Button(activity).apply {
            text = activity.getString(label)
            setOnClickListener { onClick() }
        }
        val actions = LinearLayout(activity).apply {
            orientation = LinearLayout.HORIZONTAL
            addView(button(R.string.mobile_crash_copy) {
                val cm = activity.getSystemService(ClipboardManager::class.java)
                cm?.setPrimaryClip(ClipData.newPlainText("Kourassa crash", report))
            })
            addView(button(R.string.mobile_crash_share) {
                val send = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, report)
                runCatching { activity.startActivity(Intent.createChooser(send, null)) }
            })
            addView(button(R.string.mobile_crash_continue) {
                clear(activity)
                activity.recreate()
            })
        }
        val column = LinearLayout(activity).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(pad, pad * 3, pad, pad * 3)
            addView(title)
            addView(actions)
            addView(body)
        }
        activity.setContentView(
            ScrollView(activity).apply { addView(column, ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT) },
        )
    }
}
