package online.kourassa.app.auth

import android.content.Context
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import androidx.datastore.preferences.preferencesDataStore
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import online.kourassa.app.api.Account
import online.kourassa.app.api.ApiJson
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.AuthApi
import online.kourassa.app.api.NativeGoogleBody
import online.kourassa.app.api.SignupBody

/** Where the session stands. */
sealed interface Session {
    data object Loading : Session

    data object SignedOut : Session

    /** [offline]: the account comes from the cache (the server could not be reached). */
    data class SignedIn(val account: Account, val offline: Boolean = false) : Session
}

private val Context.accountStore: DataStore<Preferences> by preferencesDataStore(name = "account")

/**
 * The signed-in account, kept in step with the server: restored at start
 * (GET /app/me), set by every sign-in, cleared by sign-out and by any 401
 * (an ended session). The last account is cached so the app opens offline.
 */
class SessionRepository(
    private val context: Context,
    private val api: AuthApi,
    private val cookies: SessionCookies,
    private val beforeLogout: suspend () -> Unit = {},
) {
    private val _state = MutableStateFlow<Session>(Session.Loading)
    val state: StateFlow<Session> = _state.asStateFlow()
    private val accountKey = stringPreferencesKey("account")

    /** The account, or null when signed out or loading. */
    val account: Account? get() = (state.value as? Session.SignedIn)?.account

    suspend fun restore() {
        if (!cookies.hasSession()) {
            _state.value = Session.SignedOut
            return
        }
        when (val r = api.me()) {
            is ApiResult.Ok -> signedIn(r.value)
            is ApiResult.HttpError -> if (r.status == 401) signOutLocally() else offline()
            is ApiResult.NetworkError -> offline()
        }
    }

    private suspend fun offline() {
        val cached = cached()
        _state.value = if (cached != null) Session.SignedIn(cached, offline = true) else Session.SignedOut
    }

    /** Reloads the account (after a change: verified email, org switch, preferences). */
    suspend fun refresh(): ApiResult<Account> {
        val r = api.me()
        when {
            r is ApiResult.Ok -> signedIn(r.value)
            r is ApiResult.HttpError && r.status == 401 -> signOutLocally()
        }
        return r
    }

    suspend fun login(email: String, password: String): ApiResult<Account> = api.login(email, password).also { it.onAccount() }

    suspend fun google(body: NativeGoogleBody): ApiResult<Account> = api.googleNative(body).also { it.onAccount() }

    suspend fun signup(body: SignupBody): ApiResult<Account> = api.signup(body).also { it.onAccount() }

    suspend fun verifyCode(code: String): ApiResult<Account> = api.verifyCode(code).also { it.onAccount() }

    suspend fun switchOrg(orgId: String): ApiResult<Account> = api.switchOrg(orgId).also { it.onAccount() }

    private suspend fun ApiResult<Account>.onAccount() {
        if (this is ApiResult.Ok) signedIn(value)
    }

    suspend fun signedIn(account: Account) {
        _state.value = Session.SignedIn(account)
        context.accountStore.edit { it[accountKey] = ApiJson.encodeToString(Account.serializer(), account) }
    }

    /** Ends the session on the server (best effort) and here. */
    suspend fun logout() {
        runCatching { beforeLogout() }
        api.logout()
        signOutLocally()
    }

    /** The server said the session ended (401): forget it here. */
    suspend fun signOutLocally() {
        cookies.clear()
        context.accountStore.edit { it.remove(accountKey) }
        _state.value = Session.SignedOut
    }

    private suspend fun cached(): Account? = context.accountStore.data.map { it[accountKey] }.first()?.let {
        runCatching { ApiJson.decodeFromString(Account.serializer(), it) }.getOrNull()
    }
}
