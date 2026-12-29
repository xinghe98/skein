import org.jetbrains.kotlin.gradle.dsl.JvmTarget
import org.jetbrains.kotlin.gradle.plugin.mpp.apple.XCFramework

plugins {
    id("org.jetbrains.kotlin.multiplatform")
    id("com.android.library")
    id("org.jetbrains.compose")
    id("org.jetbrains.kotlin.plugin.compose")
    id("org.jetbrains.kotlin.plugin.serialization")
}

val gomobileAar = rootProject.file("libs/skein-mobile.aar")
val hasGomobileAar = gomobileAar.exists()

fun resolveGradleOrEnv(propName: String, envName: String): String? =
    providers.gradleProperty(propName).orNull?.trim()?.takeIf { it.isNotEmpty() }
        ?: providers.environmentVariable(envName).orNull?.trim()?.takeIf { it.isNotEmpty() }

val resolvedVersionCode: Long =
    resolveGradleOrEnv("skein.versionCode", "SKEIN_ANDROID_VERSION_CODE")
        ?.toIntOrNull()
        ?.takeIf { it > 0 }
        ?.toLong()
        ?: 1L

val resolvedVersionName: String =
    resolveGradleOrEnv("skein.versionName", "SKEIN_ANDROID_VERSION_NAME")
        ?: "0.1.39"

val escapedVersionName: String = resolvedVersionName
    .replace("\\", "\\\\")
    .replace("\"", "\\\"")

kotlin {
    applyDefaultHierarchyTemplate()

    compilerOptions {
        freeCompilerArgs.add("-Xexpect-actual-classes")
    }

    androidTarget {
        compilerOptions {
            jvmTarget.set(JvmTarget.JVM_17)
        }
    }

    val xcf = XCFramework("SkeinShared")
    listOf(
        iosArm64(),
        iosSimulatorArm64(),
    ).forEach { iosTarget ->
        iosTarget.binaries.framework {
            baseName = "SkeinShared"
            isStatic = true
            xcf.add(this)
        }
    }

    sourceSets {
        commonMain.dependencies {
            implementation(compose.runtime)
            implementation(compose.foundation)
            implementation(compose.material3)
            implementation(compose.ui)
            implementation(compose.components.resources)
            implementation(compose.components.uiToolingPreview)
            implementation("org.jetbrains.compose.material:material-icons-extended:1.7.3")
            implementation("org.jetbrains.kotlinx:kotlinx-coroutines-core:1.11.0")
            implementation("org.jetbrains.kotlinx:kotlinx-serialization-json:1.11.0")
            implementation("dev.chrisbanes.haze:haze:1.7.2")
        }

        commonTest.dependencies {
            implementation(kotlin("test"))
            implementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.11.0")
        }

        androidMain {
            if (!hasGomobileAar) {
                kotlin.srcDir("src/androidGomobileStub/kotlin")
            }
            dependencies {
                implementation("androidx.core:core-ktx:1.18.0")
                implementation("androidx.appcompat:appcompat:1.8.0")
                implementation("androidx.activity:activity-compose:1.13.1")
                implementation("androidx.camera:camera-core:1.7.0")
                implementation("androidx.camera:camera-camera2:1.7.0")
                implementation("androidx.camera:camera-lifecycle:1.7.0")
                implementation("androidx.camera:camera-view:1.7.0")
                implementation("com.google.zxing:core:3.6.0")
                implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.11.0")
                if (hasGomobileAar) {
                    api(files(gomobileAar))
                }
            }
        }

        val androidUnitTest by getting {
            if (!hasGomobileAar) {
                kotlin.srcDir("src/androidTestGomobileStub/kotlin")
            }
            dependencies {
                implementation("junit:junit:4.13.2")
                implementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.11.0")
            }
        }
    }
}

android {
    namespace = "io.github.xinghe98.skein.shared"
    compileSdk = 36

    sourceSets["main"].assets.srcDir(rootProject.file("../../design/fonts/ttf"))

    defaultConfig {
        minSdk = 26
        buildConfigField("boolean", "HAS_GOMOBILE_AAR", hasGomobileAar.toString())
        buildConfigField("long", "APP_VERSION_CODE", "${resolvedVersionCode}L")
        buildConfigField("String", "APP_VERSION_NAME", "\"${escapedVersionName}\"")
    }

    buildFeatures {
        buildConfig = true
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    testOptions {
        unitTests.isReturnDefaultValues = true
    }
}

compose.resources {
    packageOfResClass = "io.github.xinghe98.skein.resources"
    publicResClass = false
}

val syncIosComposeResources by tasks.registering(Sync::class) {
    from(layout.projectDirectory.dir("src/commonMain/composeResources"))
    into(layout.buildDirectory.dir("XCFrameworks/compose-resources/composeResources/io.github.xinghe98.skein.resources"))
}

tasks.matching { it.name.startsWith("assembleSkeinShared") }.configureEach {
    finalizedBy(syncIosComposeResources)
}
