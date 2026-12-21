package online.kourassa.app.i18n

import android.content.Context
import android.content.res.Configuration
import java.util.Locale

/**
 * The app's language: French or Arabic (the site's two), stored on the device
 * so it applies before the first frame (attachBaseContext reads it
 * synchronously). Empty: follow the system (Arabic if the system is Arabic,
 * else French). The account's own locale is applied after sign-in.
 */
object AppLocale {
    private const val PREFS = "kourassa_locale"
    private const val KEY = "locale"
    val Supported = listOf("fr", "ar")

    fun stored(context: Context): String =
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getString(KEY, "").orEmpty()

    fun store(context: Context, tag: String) {
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putString(KEY, if (tag in Supported) tag else "").apply()
    }

    /** The language in effect: the stored one, else the system's when supported, else French. */
    fun effective(stored: String, system: Locale = Locale.getDefault()): String = when {
        stored in Supported -> stored
        system.language == "ar" -> "ar"
        else -> "fr"
    }

    /** [base] with the app's language (and its layout direction) applied. */
    fun wrap(base: Context): Context {
        val tag = effective(stored(base), systemLocale(base))
        val locale = Locale.forLanguageTag(tag)
        Locale.setDefault(locale)
        val config = Configuration(base.resources.configuration)
        config.setLocale(locale)
        config.setLayoutDirection(locale)
        return base.createConfigurationContext(config)
    }

    private fun systemLocale(context: Context): Locale {
        val locales = context.resources.configuration.locales
        return if (locales.isEmpty) Locale.getDefault() else locales[0]
    }
}
