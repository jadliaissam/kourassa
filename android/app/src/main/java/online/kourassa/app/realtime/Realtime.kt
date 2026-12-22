package online.kourassa.app.realtime

import java.util.UUID
import java.util.concurrent.TimeUnit
import kotlin.math.min
import kotlin.random.Random
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import online.kourassa.app.api.ApiJson
import online.kourassa.app.auth.Session

/**
 * The app's one WebSocket to `/app/ws?v=1` (docs/specs/realtime.md), the same
 * as the web's: open while the app is in the foreground and signed in, with
 * reconnects (1 s to 30 s, jittered), resume after a drop, and 4401 (session
 * ended) signing out. In the background, push notifications take over.
 */
class Realtime(
    serverUrl: String,
    client: OkHttpClient,
    private val scope: CoroutineScope,
    private val session: StateFlow<Session>,
    private val onSessionEnded: suspend () -> Unit,
) {
    private val url = serverUrl.trimEnd('/').replaceFirst("https://", "wss://").replaceFirst("http://", "ws://") + "/app/ws?v=1"
    private val client = client.newBuilder().readTimeout(0, TimeUnit.MILLISECONDS).callTimeout(0, TimeUnit.MILLISECONDS).build()
    private val state = RealtimeState { UUID.randomUUID().toString() }
    private val foreground = MutableStateFlow(false)
    private val _events = MutableSharedFlow<RealtimeEvent>(extraBufferCapacity = 64)
    private val _connected = MutableStateFlow(false)

    /** What arrives on the socket. */
    val events: SharedFlow<RealtimeEvent> = _events.asSharedFlow()

    /** True while the socket is open. */
    val connected: StateFlow<Boolean> = _connected.asStateFlow()

    private var job: Job? = null

    @Volatile
    private var socket: WebSocket? = null
    private val pending = java.util.concurrent.ConcurrentHashMap<String, CompletableDeferred<JsonObject>>()

    /**
     * Sends a client message (`{id, type, data}`) and waits for its ack
     * (docs/specs/realtime.md "Client messages"). Null when the socket is not
     * open or no ack came in [timeoutMs]; else the ack frame (`ok`, `data`,
     * `error {code, message}`).
     */
    suspend fun request(type: String, data: JsonObject, timeoutMs: Long = 10_000): JsonObject? {
        val ws = socket ?: return null
        val id = UUID.randomUUID().toString()
        val wait = CompletableDeferred<JsonObject>()
        pending[id] = wait
        try {
            val frame = kotlinx.serialization.json.buildJsonObject {
                put("id", kotlinx.serialization.json.JsonPrimitive(id))
                put("type", kotlinx.serialization.json.JsonPrimitive(type))
                put("data", data)
            }
            if (!ws.send(frame.toString())) return null
            return kotlinx.coroutines.withTimeoutOrNull(timeoutMs) { wait.await() }
        } finally {
            pending.remove(id)
        }
    }

    /** Called from the activity's onStart/onStop. */
    fun setForeground(on: Boolean) {
        foreground.value = on
    }

    /** Starts following the session and the foreground; call once. */
    fun start() {
        if (job != null) return
        job = scope.launch {
            combine(session, foreground) { s, fg -> fg && s is Session.SignedIn }
                .distinctUntilChanged()
                .collectLatest { wanted ->
                    if (!wanted) {
                        if (session.value is Session.SignedOut) state.reset()
                        return@collectLatest
                    }
                    runLoop()
                }
        }
    }

    /** Connects, waits for the close, and reconnects until cancelled. */
    private suspend fun runLoop() {
        var attempt = 0
        var everOpened = false
        while (true) {
            val closed = CompletableDeferred<Int>()
            val ws = client.newWebSocket(
                Request.Builder().url(url).build(),
                object : WebSocketListener() {
                    override fun onOpen(webSocket: WebSocket, response: Response) {
                        this@Realtime.socket = webSocket
                        state.opened()
                        _connected.value = true
                        if (everOpened) _events.tryEmit(RealtimeEvent.Reconnected)
                        everOpened = true
                        attempt = 0
                    }

                    override fun onMessage(webSocket: WebSocket, text: String) {
                        val frame = runCatching { ApiJson.parseToJsonElement(text) as? JsonObject }.getOrNull() ?: return
                        val ackId = (frame["id"] as? kotlinx.serialization.json.JsonPrimitive)?.contentOrNullSafe()
                        if (ackId != null && (frame["type"] as? kotlinx.serialization.json.JsonPrimitive)?.contentOrNullSafe() == "ack") {
                            pending[ackId]?.let { it.complete(frame); return }
                        }
                        val (reply, out) = synchronized(state) { state.onFrame(frame) }
                        reply?.let { webSocket.send(it.toString()) }
                        out.forEach { _events.tryEmit(it) }
                    }

                    override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                        webSocket.close(1000, null)
                        closed.complete(code)
                    }

                    override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                        closed.complete(code)
                    }

                    override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                        closed.complete(if (response?.code == 401) CLOSE_SESSION_ENDED else -1)
                    }
                },
            )
            val code = try {
                closed.await()
            } finally {
                _connected.value = false
                this@Realtime.socket = null
                ws.cancel()
            }
            if (code == CLOSE_SESSION_ENDED) {
                onSessionEnded()
                return
            }
            attempt++
            val backoff = min(30_000L, 1_000L shl min(attempt - 1, 5))
            delay(backoff / 2 + Random.nextLong(backoff / 2 + 1))
        }
    }

    companion object {
        /** The server closes with 4401 when the session ended (logout, revocation, expiry). */
        const val CLOSE_SESSION_ENDED = 4401
    }
}

private fun kotlinx.serialization.json.JsonPrimitive.contentOrNullSafe(): String? = if (isString) content else null
