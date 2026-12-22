package online.kourassa.app.ui.common

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import online.kourassa.app.api.ApiResult
import online.kourassa.app.ui.kit.ErrorState
import online.kourassa.app.ui.kit.Skeleton

/** A screen's data: the last good value stays on screen while it reloads (no flash). */
class Loaded<T>(val value: T?, val failure: ApiResult<*>?, val loading: Boolean, val reload: () -> Unit)

/** Loads with [load] when [key] or [refresh] change; keeps the last value during a reload. */
@Composable
fun <T> rememberLoaded(vararg key: Any?, refresh: Any? = null, load: suspend () -> ApiResult<T>): Loaded<T> {
    var value by remember(*key) { mutableStateOf<T?>(null) }
    var failure by remember(*key) { mutableStateOf<ApiResult<*>?>(null) }
    var loading by remember(*key) { mutableStateOf(true) }
    var tick by remember(*key) { mutableIntStateOf(0) }
    LaunchedEffect(*key, refresh, tick) {
        loading = true
        when (val r = load()) {
            is ApiResult.Ok -> {
                value = r.value
                failure = null
            }
            else -> failure = r
        }
        loading = false
    }
    return Loaded(value, failure, loading, reload = { tick++ })
}

/** Skeleton while the first load runs, the error with a retry, else [content]. */
@Composable
fun <T> LoadedContent(state: Loaded<T>, modifier: Modifier = Modifier, content: @Composable (T) -> Unit) {
    val v = state.value
    when {
        v != null -> content(v)
        state.failure != null -> ErrorState(ErrorText.text(state.failure) ?: "", onRetry = state.reload, modifier = modifier)
        else -> Column(modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
            repeat(4) { Skeleton(Modifier.fillMaxWidth(), height = 56.dp) }
        }
    }
}
