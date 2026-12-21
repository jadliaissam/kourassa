package online.kourassa.app.ui.common

import androidx.annotation.StringRes
import androidx.compose.runtime.Composable
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.i18n.tr

/**
 * The message for a failed call, in the web's words (its fr/ar keys). Codes
 * are mapped explicitly (no lookup by name: R8 shrinks unused resources).
 * [specific] gives screen-specific codes first.
 */
object ErrorText {
    private val common = mapOf(
        ApiResult.CODE_NETWORK to R.string.errors_network,
        "rate_limited" to R.string.errors_rateLimited,
        "read_only_impersonation" to R.string.errors_readOnlyImpersonation,
        "invalid_credentials" to R.string.login_invalidCredentials,
        "invalid_email" to R.string.student_error_email,
        "weak_password" to R.string.student_error_password,
        "email_taken" to R.string.student_error_emailTaken,
        "account_prepared" to R.string.student_error_accountPrepared,
        "wrong_code" to R.string.student_error_wrongCode,
        "verify_expired" to R.string.student_error_codeExpired,
        "verify_not_found" to R.string.student_error_linkInvalid,
        "verify_locked" to R.string.student_error_locked,
        "invalid_code" to R.string.student_invalidCode,
        "google_failed" to R.string.google_error_failed,
        "google_cancelled" to R.string.google_error_cancelled,
        "google_rate_limited" to R.string.errors_rateLimited,
        "google_unverified_email" to R.string.google_error_unverified,
        "google_no_account" to R.string.google_error_noAccount,
        "google_need_class_link" to R.string.google_error_needClassLink,
        "google_invalid_code" to R.string.student_invalidCode,
        "google_invite_pending" to R.string.google_error_invitePending,
        "google_password_only" to R.string.google_error_passwordOnly,
        "google_email_not_authoritative" to R.string.google_error_notAuthoritative,
        "google_account_mismatch" to R.string.google_error_mismatch,
        "google_email_mismatch" to R.string.google_error_emailMismatch,
        "first_name_ar_not_arabic" to R.string.names_error_first_name_ar_not_arabic,
        "first_name_not_latin" to R.string.names_error_first_name_not_latin,
        "invalid_first_name" to R.string.names_error_invalid_first_name,
        "invalid_first_name_ar" to R.string.names_error_invalid_first_name_ar,
        "invalid_last_name" to R.string.names_error_invalid_last_name,
        "invalid_last_name_ar" to R.string.names_error_invalid_last_name_ar,
        "invalid_name" to R.string.names_error_invalid_name,
        "invalid_name_ar" to R.string.names_error_invalid_name_ar,
        "last_name_ar_not_arabic" to R.string.names_error_last_name_ar_not_arabic,
        "last_name_not_latin" to R.string.names_error_last_name_not_latin,
        "name_ar_not_arabic" to R.string.names_error_name_ar_not_arabic,
        "name_not_latin" to R.string.names_error_name_not_latin,
    )

    @StringRes
    fun of(code: String?, specific: Map<String, Int> = emptyMap()): Int =
        code?.let { specific[it] ?: common[it] } ?: R.string.errors_generic

    /** The text for [result]'s failure, null on success; a rate limit with a delay names it. */
    @Composable
    fun text(result: ApiResult<*>?, specific: Map<String, Int> = emptyMap()): String? {
        if (result == null || result is ApiResult.Ok) return null
        val wait = (result as? ApiResult.HttpError)?.retryAfterSeconds
        if (result is ApiResult.HttpError && result.code == "rate_limited" && wait != null && wait > 0) {
            return tr(R.string.errors_rateLimitedIn, "seconds" to wait)
        }
        val code = when (result) {
            is ApiResult.HttpError -> result.code
            is ApiResult.NetworkError -> ApiResult.CODE_NETWORK
            else -> null
        }
        return tr(of(code, specific))
    }
}
