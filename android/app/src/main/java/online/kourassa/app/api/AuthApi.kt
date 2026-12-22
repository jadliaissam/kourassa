package online.kourassa.app.api

/** The sign-in and account routes (docs/specs/auth.md, mobile.md). */
class AuthApi(private val http: Http) {
    suspend fun me(): ApiResult<Account> = http.get("app/me", AccountResponse.serializer()).map { it.account }

    suspend fun login(email: String, password: String): ApiResult<Account> =
        http.send("POST", "app/auth/login", LoginBody(email, password), LoginBody.serializer(), AccountResponse.serializer()).map { it.account }

    suspend fun logout(): ApiResult<Unit> = http.sendEmpty("POST", "app/auth/logout", null)

    suspend fun providers(): ApiResult<Providers> = http.get("public/auth/providers", Providers.serializer())

    suspend fun googleNonce(): ApiResult<String> = http.sendEmpty("POST", "public/auth/google/nonce", NonceResponse.serializer()).map { it.nonce }

    suspend fun googleNative(body: NativeGoogleBody): ApiResult<Account> =
        http.send("POST", "app/auth/google/native", body, NativeGoogleBody.serializer(), AccountResponse.serializer()).map { it.account }

    suspend fun lookupClass(code: String): ApiResult<JoinClass> =
        http.send("POST", "public/classes/lookup", CodeBody(code), CodeBody.serializer(), JoinLookup.serializer()).map { it.klass }

    suspend fun signup(body: SignupBody): ApiResult<Account> =
        http.send("POST", "public/students/signup", body, SignupBody.serializer(), AccountResponse.serializer()).map { it.account }

    suspend fun verifyCode(code: String): ApiResult<Account> =
        http.send("POST", "app/me/email/verify", CodeBody(code), CodeBody.serializer(), AccountResponse.serializer()).map { it.account }

    suspend fun resendVerification(): ApiResult<Unit> = http.sendEmpty("POST", "app/me/email/resend", null)

    suspend fun verifyLink(token: String): ApiResult<Unit> = http.send("POST", "public/email/verify", TokenBody(token), TokenBody.serializer(), null)

    suspend fun forgot(email: String): ApiResult<Unit> = http.send("POST", "public/password/forgot", EmailBody(email), EmailBody.serializer(), null)

    suspend fun reset(token: String, password: String): ApiResult<Unit> =
        http.send("POST", "public/password/reset", ResetBody(token, password), ResetBody.serializer(), null)

    suspend fun myOrgs(): ApiResult<List<MyOrg>> = http.get("app/me/orgs", MyOrgs.serializer()).map { it.orgs }

    suspend fun switchOrg(orgId: String): ApiResult<Account> =
        http.send("POST", "app/me/active-org", SwitchOrgBody(orgId), SwitchOrgBody.serializer(), AccountResponse.serializer()).map { it.account }

    suspend fun setPreferences(locale: String? = null, theme: String? = null): ApiResult<Unit> =
        http.send("PUT", "app/me/preferences", PreferencesBody(locale, theme), PreferencesBody.serializer(), null)

    suspend fun androidSettings(): ApiResult<AndroidSettings> = http.get("public/app/android", AndroidSettings.serializer())

    suspend fun registerPush(body: PushDeviceBody): ApiResult<Unit> =
        http.send("PUT", "app/me/push-device", body, PushDeviceBody.serializer(), null)

    suspend fun unregisterPush(token: String): ApiResult<Unit> =
        http.send("DELETE", "app/me/push-device", TokenBody(token), TokenBody.serializer(), null)

    /** Tells the server this account has the app (PUT /app/me/app-installed): the web stops offering it. */
    suspend fun setAppInstalled(): ApiResult<Account> =
        http.send("PUT", "app/me/app-installed", AppInstalledBody(true), AppInstalledBody.serializer(), AccountResponse.serializer()).map { it.account }

    suspend fun lookupInvite(token: String): ApiResult<InviteLink> =
        http.send("POST", "public/invites/lookup", TokenBody(token), TokenBody.serializer(), InviteLookup.serializer()).map { it.invite }
}

/** Maps a success value; failures pass through. */
inline fun <T, R> ApiResult<T>.map(f: (T) -> R): ApiResult<R> = when (this) {
    is ApiResult.Ok -> ApiResult.Ok(f(value))
    is ApiResult.HttpError -> this
    is ApiResult.NetworkError -> this
}
