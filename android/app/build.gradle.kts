import java.util.Properties

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.kotlin.serialization)
    alias(libs.plugins.ksp)
    alias(libs.plugins.androidx.baselineprofile)
}

// google-services.json (Firebase, for push notifications) is private and never
// committed. With it, the Google services plugin is applied and FCM works;
// without it the app builds and runs with push off.
val hasFirebaseConfig = file("google-services.json").exists()
if (hasFirebaseConfig) {
    apply(plugin = libs.plugins.google.services.get().pluginId)
} else {
    logger.warn("Kourassa: android/app/google-services.json is missing; push notifications are off in this build.")
}

// The app's semantic version (android/version.properties, D14). versionCode is
// derived from it, so it only grows with the version.
val versionProps = Properties().apply { rootProject.file("version.properties").inputStream().use { load(it) } }
val appVersion: String = versionProps.getProperty("versionName")
val versionParts = Regex("""^(\d+)\.(\d+)\.(\d+)$""").matchEntire(appVersion)?.destructured?.toList()?.map { it.toInt() }
    ?: throw GradleException("android/version.properties: versionName must be MAJOR.MINOR.PATCH, got $appVersion")
val appVersionCode = versionParts[0] * 1_000_000 + versionParts[1] * 1_000 + versionParts[2]

// Release signing: android/keystore.properties (storeFile, storePassword, keyAlias,
// keyPassword) or the env vars ANDROID_KEYSTORE_FILE, ANDROID_KEYSTORE_PASSWORD,
// ANDROID_KEY_ALIAS, ANDROID_KEY_PASSWORD. All four or none: none → the release
// APK is signed with the debug key (fine to try, not to publish).
val keystoreProps = Properties().apply {
    val f = rootProject.file("keystore.properties")
    if (f.exists()) f.inputStream().use { load(it) }
}
fun signingValue(prop: String, env: String): String? =
    keystoreProps.getProperty(prop)?.takeIf { it.isNotBlank() } ?: System.getenv(env)?.takeIf { it.isNotBlank() }
val releaseSigning = linkedMapOf(
    "storeFile/ANDROID_KEYSTORE_FILE" to signingValue("storeFile", "ANDROID_KEYSTORE_FILE"),
    "storePassword/ANDROID_KEYSTORE_PASSWORD" to signingValue("storePassword", "ANDROID_KEYSTORE_PASSWORD"),
    "keyAlias/ANDROID_KEY_ALIAS" to signingValue("keyAlias", "ANDROID_KEY_ALIAS"),
    "keyPassword/ANDROID_KEY_PASSWORD" to signingValue("keyPassword", "ANDROID_KEY_PASSWORD"),
)
val missingSigning = releaseSigning.filterValues { it == null }.keys
if (missingSigning.isNotEmpty() && missingSigning.size < releaseSigning.size) {
    throw GradleException("Release signing is partially configured; missing: ${missingSigning.joinToString()}. Set all four or none.")
}
val hasReleaseSigning = missingSigning.isEmpty()

val defaultServerUrl = providers.gradleProperty("kourassa.serverUrl").orNull ?: "https://kourassa.online"
// App Links are declared for this host (the manifest's ${serverHost}).
val serverHost: String = defaultServerUrl.substringAfter("://").substringBefore("/").substringBefore(":")
// The web OAuth client id that native Google sign-in asks tokens for (not a
// secret). Empty: the Google button asks the server and hides itself.
val googleServerClientId = providers.gradleProperty("kourassa.googleServerClientId").orNull
    ?: System.getenv("KOURASSA_GOOGLE_SERVER_CLIENT_ID") ?: ""

android {
    namespace = "online.kourassa.app"
    compileSdk = 37

    defaultConfig {
        applicationId = "online.kourassa.app"
        minSdk = 24
        targetSdk = 37
        versionCode = appVersionCode
        versionName = appVersion
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        buildConfigField("String", "SERVER_URL", "\"$defaultServerUrl\"")
        manifestPlaceholders["serverHost"] = serverHost
        buildConfigField("String", "GOOGLE_SERVER_CLIENT_ID", "\"$googleServerClientId\"")
        buildConfigField("boolean", "FIREBASE", "$hasFirebaseConfig")
    }

    androidResources {
        // French (default) and Arabic only: drop libraries' other languages.
        localeFilters += listOf("fr", "ar")
        generateLocaleConfig = true
    }

    signingConfigs {
        if (hasReleaseSigning) {
            create("release") {
                val v = releaseSigning.values.map { it!! }
                storeFile = rootProject.file(v[0])
                storePassword = v[1]
                keyAlias = v[2]
                keyPassword = v[3]
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            signingConfig = if (hasReleaseSigning) signingConfigs.getByName("release") else signingConfigs.getByName("debug")
        }
    }

    if (!hasReleaseSigning) {
        buildTypes.configureEach {
            if (name.startsWith("benchmark") || name.startsWith("nonMinified")) {
                signingConfig = signingConfigs.getByName("debug")
            }
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    packaging {
        resources.excludes += setOf("/META-INF/{AL2.0,LGPL2.1}", "/META-INF/*.version", "DebugProbesKt.bin")
    }

    testOptions {
        unitTests.isIncludeAndroidResources = true
    }

    lint {
        abortOnError = true
        checkReleaseBuilds = false
        // Versions are pinned in libs.versions.toml and updated deliberately.
        disable += setOf("GradleDependency", "AndroidGradlePluginVersion", "NewerVersionAvailable")
    }
}

ksp {
    arg("room.schemaLocation", "$projectDir/schemas")
    arg("room.generateKotlin", "true")
}

dependencies {
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.activity.compose)
    implementation(libs.androidx.lifecycle.runtime.compose)
    implementation(libs.androidx.lifecycle.viewmodel.compose)
    implementation(platform(libs.compose.bom))
    implementation(libs.compose.ui)
    implementation(libs.compose.material3)
    implementation(libs.compose.ui.tooling.preview)
    debugImplementation(libs.compose.ui.tooling)
    debugImplementation(libs.compose.ui.test.manifest)

    implementation(libs.kotlinx.coroutines.android)
    implementation(libs.kotlinx.serialization.json)
    implementation(libs.okhttp)
    implementation(libs.room.runtime)
    implementation(libs.room.ktx)
    ksp(libs.room.compiler)
    implementation(libs.work.runtime)
    implementation(libs.datastore.preferences)
    implementation(platform(libs.firebase.bom))
    implementation(libs.firebase.messaging)
    implementation(libs.firebase.config)
    implementation(libs.play.services.code.scanner)
    implementation(libs.play.services.base)
    implementation(libs.androidx.credentials)
    implementation(libs.androidx.credentials.play)
    implementation(libs.googleid)
    implementation(libs.commonmark)
    implementation(libs.commonmark.tables)
    implementation(libs.commonmark.strikethrough)
    implementation(libs.commonmark.tasklist)
    implementation(libs.zxing.core)
    implementation(libs.profileinstaller)
    baselineProfile(project(":baselineprofile"))

    testImplementation(libs.junit)
    testImplementation(libs.kotlinx.coroutines.test)
    testImplementation(libs.okhttp.mockwebserver)
    testImplementation(libs.robolectric)
    testImplementation(libs.room.testing)
    testImplementation(libs.work.testing)
    testImplementation(libs.compose.ui.test.junit4)
}
