package online.kourassa.app.auth

import android.content.Context
import androidx.credentials.CredentialManager
import androidx.credentials.CustomCredential
import androidx.credentials.GetCredentialRequest
import androidx.credentials.exceptions.GetCredentialCancellationException
import androidx.credentials.exceptions.GetCredentialException
import androidx.credentials.exceptions.NoCredentialException
import com.google.android.libraries.identity.googleid.GetGoogleIdOption
import com.google.android.libraries.identity.googleid.GoogleIdTokenCredential
import com.google.android.libraries.identity.googleid.GoogleIdTokenParsingException

/** What the system's "Sign in with Google" sheet gave. */
sealed interface GoogleToken {
    data class Ok(val idToken: String) : GoogleToken

    data object Cancelled : GoogleToken

    /** No Google account on the phone, or Google Play services missing. */
    data object Unavailable : GoogleToken

    data object Failed : GoogleToken
}

/**
 * Native Google sign-in (docs/specs/mobile.md): Credential Manager asks the
 * user to pick a Google account and returns an ID token for the server's web
 * client id, carrying the server-issued [nonce].
 */
object GoogleSignIn {
    suspend fun idToken(activity: Context, serverClientId: String, nonce: String): GoogleToken {
        val option = GetGoogleIdOption.Builder()
            .setServerClientId(serverClientId)
            .setFilterByAuthorizedAccounts(false)
            .setAutoSelectEnabled(false)
            .setNonce(nonce)
            .build()
        val request = GetCredentialRequest.Builder().addCredentialOption(option).build()
        return try {
            val credential = CredentialManager.create(activity).getCredential(activity, request).credential
            if (credential is CustomCredential && credential.type == GoogleIdTokenCredential.TYPE_GOOGLE_ID_TOKEN_CREDENTIAL) {
                GoogleToken.Ok(GoogleIdTokenCredential.createFrom(credential.data).idToken)
            } else {
                GoogleToken.Failed
            }
        } catch (_: GetCredentialCancellationException) {
            GoogleToken.Cancelled
        } catch (_: NoCredentialException) {
            GoogleToken.Unavailable
        } catch (_: GetCredentialException) {
            GoogleToken.Failed
        } catch (_: GoogleIdTokenParsingException) {
            GoogleToken.Failed
        }
    }
}
