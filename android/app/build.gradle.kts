import java.io.File
import java.util.Properties

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.android)
    alias(libs.plugins.kotlin.serialization)
    alias(libs.plugins.compose.compiler)
}

// T08: release signing is driven by local, never-committed keystore material.
// Precedence: GAZEDROP_KEYSTORE_* environment variables (CI / Vibe Lab) then
// android/keystore.properties (copy from android/keystore.properties.example).
// When no complete signing material is present, release builds fall back to the
// debug signing config so `assembleRelease` stays buildable; such APKs are not
// store-ready and scripts/verify-release-signature.sh flags the debug certificate.
val keystorePropertiesFile = rootProject.file("keystore.properties")
val keystoreProperties = Properties()
if (keystorePropertiesFile.exists()) {
    keystorePropertiesFile.inputStream().use { keystoreProperties.load(it) }
}

fun releaseSigningValue(envName: String, propertyName: String): String? =
    System.getenv(envName)?.takeIf { it.isNotBlank() }
        ?: keystoreProperties.getProperty(propertyName)?.takeIf { it.isNotBlank() }

val releaseStorePath = releaseSigningValue("GAZEDROP_KEYSTORE_PATH", "storeFile")
val releaseStorePassword = releaseSigningValue("GAZEDROP_KEYSTORE_PASSWORD", "storePassword")
val releaseKeyAlias = releaseSigningValue("GAZEDROP_KEY_ALIAS", "keyAlias")
val releaseKeyPassword = releaseSigningValue("GAZEDROP_KEY_PASSWORD", "keyPassword")

val releaseSigningConfigured: Boolean =
    releaseStorePath != null &&
        releaseStorePassword != null &&
        releaseKeyAlias != null &&
        releaseKeyPassword != null

fun resolveReleaseKeystoreFile(path: String): File {
    val file = File(path)
    return if (file.isAbsolute) file else rootProject.file(path)
}

android {
    namespace = "dev.gazedrop.xr"
    compileSdk = 35

    defaultConfig {
        applicationId = "dev.gazedrop.xr"
        minSdk = 32
        targetSdk = 35
        versionCode = 1
        versionName = "0.1.0"

        ndk {
            abiFilters.add("arm64-v8a")
        }
        androidResources {
            noCompress += listOf(".bundle", ".glb", ".ktx", ".usdz")
        }
    }

    signingConfigs {
        create("release") {
            if (releaseSigningConfigured) {
                storeFile = resolveReleaseKeystoreFile(releaseStorePath!!)
                storePassword = releaseStorePassword
                keyAlias = releaseKeyAlias
                keyPassword = releaseKeyPassword
            }
        }
    }

    buildTypes {
        debug {
            isMinifyEnabled = false
        }
        release {
            isMinifyEnabled = false
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro",
            )
            signingConfig = if (releaseSigningConfigured) {
                signingConfigs.getByName("release")
            } else {
                // No production keystore configured (U3 generates it separately).
                // Keep assembleRelease working for CI checks and Vibe Lab dry runs;
                // the resulting APK is debug-signed and must be re-signed for store.
                signingConfigs.getByName("debug")
            }
        }
    }

    packaging {
        jniLibs {
            useLegacyPackaging = false
        }
        resources {
            excludes += "/META-INF/{AL2.0,LGPL2.1}"
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_11
        targetCompatibility = JavaVersion.VERSION_11
    }

    kotlinOptions {
        jvmTarget = "11"
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    testOptions {
        unitTests.isReturnDefaultValues = true
    }

    lint {
        abortOnError = true
        warningsAsErrors = false
        checkReleaseBuilds = false
    }
}

// Prints which signing path release builds will use. Never prints passwords.
tasks.register("releaseSigningStatus") {
    group = "verification"
    description = "Report whether release uses the production keystore or the debug fallback."
    doLast {
        if (releaseSigningConfigured) {
            println(
                "GazeDrop release signing: PRODUCTION keystore " +
                    "(alias=$releaseKeyAlias, store=${resolveReleaseKeystoreFile(releaseStorePath!!).path})",
            )
        } else {
            println(
                "GazeDrop release signing: DEBUG FALLBACK " +
                    "(set android/keystore.properties or GAZEDROP_KEYSTORE_* env; " +
                    "release APK will be debug-signed and is not store-ready)",
            )
        }
    }
}

dependencies {
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.annotation)
    implementation(libs.androidx.appcompat)

    implementation(platform(libs.spatial.bom))
    implementation(libs.spatial.core)
    implementation(libs.spatial.foundation)
    implementation(libs.spatial.ui.platform)
    implementation(libs.spatial.ui.foundation)
    implementation(libs.spatial.ui.design)
    implementation(libs.spatial.ui.sense)
    implementation(libs.spatial.ui.tracking)

    implementation(libs.kotlinx.coroutines.core)
    implementation(libs.kotlinx.coroutines.android)
    implementation(libs.kotlinx.serialization.json)
    implementation(libs.okhttp)

    testImplementation(libs.junit)
    testImplementation(libs.kotlinx.coroutines.test)
}

// Required by PICO Spatial BOM 6.3.4 so upstream Compose UI artifacts do not collide with Spatial UI.
configurations.all {
    resolutionStrategy {
        exclude("androidx.compose.ui", "ui")
        exclude("androidx.compose.ui", "ui-graphics")
        exclude("androidx.compose.ui", "ui-text")
        exclude("androidx.compose.foundation", "foundation")
    }
}
