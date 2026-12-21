package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/** The signed-in account (GET /app/me and every account answer, docs/specs/auth.md). */
@Serializable
data class Account(
    val id: String,
    val kind: String,
    val email: String,
    @SerialName("display_name") val displayName: String = "",
    @SerialName("display_name_ar") val displayNameAr: String? = null,
    @SerialName("first_name") val firstName: String? = null,
    @SerialName("last_name") val lastName: String? = null,
    @SerialName("first_name_ar") val firstNameAr: String? = null,
    @SerialName("last_name_ar") val lastNameAr: String? = null,
    val locale: String = "fr",
    val theme: String = "system",
    @SerialName("active_org_id") val activeOrgId: String? = null,
    @SerialName("impersonator_id") val impersonatorId: String? = null,
    @SerialName("email_verified") val emailVerified: Boolean = true,
    @SerialName("has_password") val hasPassword: Boolean = true,
    @SerialName("google_linked") val googleLinked: Boolean = false,
    @SerialName("active_org_timezone") val activeOrgTimezone: String? = null,
    @SerialName("active_org_logo_url") val activeOrgLogoUrl: String? = null,
    /** The account said it has the app (the web then hides its download card). */
    @SerialName("app_installed") val appInstalled: Boolean = false,
) {
    val isStudent: Boolean get() = kind == KIND_STUDENT
    val isProfessor: Boolean get() = kind == KIND_PROFESSOR
    val isAdmin: Boolean get() = kind == KIND_ADMIN
    val impersonating: Boolean get() = impersonatorId != null

    /** The name in the reader's script: the Arabic one in Arabic when set. */
    fun name(arabic: Boolean): String = if (arabic && !displayNameAr.isNullOrBlank()) displayNameAr else displayName

    companion object {
        const val KIND_STUDENT = "student"
        const val KIND_PROFESSOR = "professor"
        const val KIND_ADMIN = "platform_admin"
    }
}

@Serializable
data class AccountResponse(val account: Account)

@Serializable
data class LoginBody(val email: String, val password: String)

@Serializable
data class Providers(val google: Boolean = false, @SerialName("google_native") val googleNative: Boolean = false)

@Serializable
data class NonceResponse(val nonce: String)

@Serializable
data class NativeGoogleBody(
    @SerialName("id_token") val idToken: String,
    val nonce: String,
    @SerialName("invite_token") val inviteToken: String? = null,
    @SerialName("join_code") val joinCode: String? = null,
    val locale: String? = null,
)

@Serializable
data class CodeBody(val code: String)

@Serializable
data class EmailBody(val email: String)

@Serializable
data class TokenBody(val token: String)

@Serializable
data class ResetBody(val token: String, val password: String)

/** A class found by its join code (POST /public/classes/lookup). */
@Serializable
data class JoinClass(
    @SerialName("class_title") val classTitle: String,
    @SerialName("org_name") val orgName: String,
    @SerialName("professor_name") val professorName: String,
    @SerialName("org_logo_url") val orgLogoUrl: String? = null,
)

@Serializable
data class JoinLookup(@SerialName("class") val klass: JoinClass)

@Serializable
data class SignupBody(
    val code: String,
    @SerialName("first_name") val firstName: String,
    @SerialName("last_name") val lastName: String,
    @SerialName("first_name_ar") val firstNameAr: String? = null,
    @SerialName("last_name_ar") val lastNameAr: String? = null,
    val email: String,
    val password: String,
    val locale: String,
)

/** A professor's org (GET /app/me/orgs). */
@Serializable
data class MyOrg(val id: String, val name: String, val slug: String = "", val timezone: String = "", @SerialName("logo_url") val logoUrl: String? = null)

@Serializable
data class MyOrgs(val orgs: List<MyOrg> = emptyList())

@Serializable
data class SwitchOrgBody(@SerialName("org_id") val orgId: String)

@Serializable
data class PreferencesBody(val locale: String? = null, val theme: String? = null)

/** The app's public settings (GET /public/app/android). */
@Serializable
data class AndroidSettings(
    @SerialName("min_version") val minVersion: String = "0.0.0",
    @SerialName("download_url") val downloadUrl: String = "",
    val push: Boolean = false,
    @SerialName("google_native") val googleNative: Boolean = false,
)

@Serializable
data class PushDeviceBody(
    val token: String,
    val platform: String = "android",
    @SerialName("app_version") val appVersion: String = "",
    val locale: String = "fr",
)

/** A professor invitation (POST /public/invites/lookup). */
@Serializable
data class InviteLink(
    @SerialName("org_name") val orgName: String,
    val email: String,
    val locale: String = "fr",
    @SerialName("has_account") val hasAccount: Boolean = false,
)

@Serializable
data class InviteLookup(val invite: InviteLink)

@Serializable
data class AppInstalledBody(val installed: Boolean)
