import java.io.File
import java.util.Properties
import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

val gomobileAar = rootProject.file("libs/skein-mobile.aar")
val hasGomobileAar = gomobileAar.exists()

fun resolveGradleOrEnv(propName: String, envName: String): String? =
    providers.gradleProperty(propName).orNull?.trim()?.takeIf { it.isNotEmpty() }
        ?: providers.environmentVariable(envName).orNull?.trim()?.takeIf { it.isNotEmpty() }

val resolvedVersionCode: Int =
    resolveGradleOrEnv("skein.versionCode", "SKEIN_ANDROID_VERSION_CODE")
        ?.toIntOrNull()
        ?.takeIf { it > 0 }
        ?: 1

val resolvedVersionName: String =
    resolveGradleOrEnv("skein.versionName", "SKEIN_ANDROID_VERSION_NAME")
        ?: "0.1.20"

val userHomePath = System.getProperty("user.home")?.trim().orEmpty()
val localSigningPropsFile: File? =
    if (userHomePath.isNotEmpty()) File(userHomePath, ".skein/signing/android-release.properties") else null
val localSigningProps = Properties().apply {
    if (localSigningPropsFile != null && localSigningPropsFile.isFile) {
        localSigningPropsFile.inputStream().use { load(it) }
    }
}

fun resolveSigningProp(propName: String, envName: String, fileKey: String): String? =
    resolveGradleOrEnv(propName, envName)
        ?: localSigningProps.getProperty(fileKey)?.trim()?.takeIf { it.isNotEmpty() }

val explicitSigningStoreFile = resolveGradleOrEnv("skein.signing.storeFile", "SKEIN_ANDROID_KEYSTORE_PATH")
val fileSigningStoreFile = localSigningProps.getProperty("storeFile")?.trim()?.takeIf { it.isNotEmpty() }
val resolvedReleaseStoreFile: File? = when {
    explicitSigningStoreFile != null -> {
        val candidate = File(explicitSigningStoreFile)
        if (candidate.isAbsolute) candidate else rootProject.file(explicitSigningStoreFile)
    }
    fileSigningStoreFile != null && localSigningPropsFile != null -> {
        val candidate = File(fileSigningStoreFile)
        if (candidate.isAbsolute) candidate else File(localSigningPropsFile.parentFile, fileSigningStoreFile)
    }
    else -> null
}

val resolvedReleaseStorePassword = resolveSigningProp(
    "skein.signing.storePassword",
    "SKEIN_ANDROID_KEYSTORE_PASSWORD",
    "storePassword",
)
val resolvedReleaseKeyAlias = resolveSigningProp(
    "skein.signing.keyAlias",
    "SKEIN_ANDROID_KEY_ALIAS",
    "keyAlias",
)
val resolvedReleaseKeyPassword = resolveSigningProp(
    "skein.signing.keyPassword",
    "SKEIN_ANDROID_KEY_PASSWORD",
    "keyPassword",
) ?: resolvedReleaseStorePassword

val hasReleaseSigning = resolvedReleaseStoreFile != null &&
    resolvedReleaseStoreFile.isFile &&
    !resolvedReleaseStorePassword.isNullOrEmpty() &&
    !resolvedReleaseKeyAlias.isNullOrEmpty() &&
    !resolvedReleaseKeyPassword.isNullOrEmpty()

android {
    namespace = "io.github.xinghe98.skein"
    compileSdk = 36

    defaultConfig {
        applicationId = "io.github.xinghe98.skein"
        minSdk = 26
        targetSdk = 36
        versionCode = resolvedVersionCode
        versionName = resolvedVersionName
        buildConfigField("boolean", "HAS_GOMOBILE_AAR", hasGomobileAar.toString())
        buildConfigField("long", "APP_VERSION_CODE", "${resolvedVersionCode}L")
    }

    if (hasReleaseSigning) {
        signingConfigs {
            create("release") {
                storeFile = resolvedReleaseStoreFile
                storePassword = resolvedReleaseStorePassword
                keyAlias = resolvedReleaseKeyAlias
                keyPassword = resolvedReleaseKeyPassword
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            if (hasReleaseSigning) {
                signingConfig = signingConfigs.getByName("release")
            }
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro",
            )
        }
        debug {
            isMinifyEnabled = false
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
        resources {
            excludes += "/META-INF/{AL2.0,LGPL2.1}"
        }
    }
}

kotlin {
    compilerOptions {
        jvmTarget.set(JvmTarget.JVM_17)
    }
}

dependencies {
    implementation(project(":shared"))
    implementation("androidx.core:core-ktx:1.17.0")
    implementation("androidx.appcompat:appcompat:1.7.0")
    implementation("androidx.activity:activity-compose:1.10.1")
    if (hasGomobileAar) {
        implementation(files(gomobileAar))
    }
}
