package online.kourassa.app.i18n

import androidx.annotation.PluralsRes
import androidx.annotation.StringRes
import androidx.compose.runtime.Composable
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource

/**
 * The web dictionaries keep their {name} placeholders (gen-strings.mjs). This
 * fills them; an unknown {placeholder} is left as it is, so a missing value
 * shows rather than crashing.
 */
object Strings {
    private val placeholder = Regex("""\{([A-Za-z0-9_]+)\}""")

    fun fill(template: String, vararg args: Pair<String, Any?>): String {
        if (args.isEmpty() || '{' !in template) return template
        val values = args.toMap()
        return placeholder.replace(template) { m ->
            val key = m.groupValues[1]
            if (values.containsKey(key)) values[key]?.toString().orEmpty() else m.value
        }
    }
}

/** A web string with its {placeholders} filled. */
@Composable
fun tr(@StringRes id: Int, vararg args: Pair<String, Any?>): String = Strings.fill(stringResource(id), *args)

/** A web plural for [count], with {count} and the other placeholders filled. */
@Composable
fun trp(@PluralsRes id: Int, count: Int, vararg args: Pair<String, Any?>): String =
    Strings.fill(pluralStringResource(id, count), "count" to count, *args)
