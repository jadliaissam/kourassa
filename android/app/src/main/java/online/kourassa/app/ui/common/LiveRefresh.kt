package online.kourassa.app.ui.common

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import online.kourassa.app.AppGraph
import online.kourassa.app.realtime.RealtimeEvent

/**
 * A counter that goes up when the socket carries one of [types] (or a
 * resync, or a reconnect): pass it as `refresh` to [rememberLoaded] so the
 * screen refetches, as the web invalidates its queries.
 */
@Composable
fun rememberLiveRefresh(graph: AppGraph, vararg types: String): Int {
    var n by remember { mutableIntStateOf(0) }
    LaunchedEffect(Unit) {
        graph.realtime.events.collect { e ->
            val hit = when (e) {
                is RealtimeEvent.Message -> types.any { t -> if (t.endsWith("*")) e.type.startsWith(t.dropLast(1)) else e.type == t }
                is RealtimeEvent.Resync, RealtimeEvent.Reconnected -> true
            }
            if (hit) n++
        }
    }
    return n
}
