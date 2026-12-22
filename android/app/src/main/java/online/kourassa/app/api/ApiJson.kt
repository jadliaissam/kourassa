package online.kourassa.app.api

import kotlinx.serialization.json.Json

/** JSON for the API: unknown fields ignored (the server adds fields freely), nulls omitted on write. */
val ApiJson: Json = Json {
    ignoreUnknownKeys = true
    explicitNulls = false
    encodeDefaults = true
    coerceInputValues = true
}
