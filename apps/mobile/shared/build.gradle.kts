import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
    id("org.jetbrains.kotlin.multiplatform")
    id("com.android.library")
    id("org.jetbrains.compose")
    id("org.jetbrains.kotlin.plugin.compose")
    id("org.jetbrains.kotlin.plugin.serialization")
}

val gomobileAar = rootProject.file("libs/skein-mobile.aar")
val hasGomobileAar = gomobileAar.exists()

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

    listOf(
        iosArm64(),
        iosSimulatorArm64(),
    ).forEach { iosTarget ->
        iosTarget.binaries.framework {
            baseName = "SkeinShared"
            isStatic = true
        }
    }

    sourceSets {
        commonMain.dependencies {
            implementation(compose.runtime)
            implementation(compose.foundation)
            implementation(compose.material3)
            implementation(compose.ui)
            implementation(compose.components.uiToolingPreview)
            implementation("org.jetbrains.compose.material:material-icons-extended:1.7.3")
            implementation("org.jetbrains.kotlinx:kotlinx-coroutines-core:1.10.2")
            implementation("org.jetbrains.kotlinx:kotlinx-serialization-json:1.7.3")
        }

        commonTest.dependencies {
            implementation(kotlin("test"))
            implementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.10.2")
        }

        androidMain {
            if (!hasGomobileAar) {
                kotlin.srcDir("src/androidGomobileStub/kotlin")
            }
            dependencies {
                implementation("androidx.core:core-ktx:1.15.0")
                implementation("androidx.appcompat:appcompat:1.7.0")
                implementation("androidx.activity:activity-compose:1.10.1")
                implementation("androidx.camera:camera-core:1.5.3")
                implementation("androidx.camera:camera-camera2:1.5.3")
                implementation("androidx.camera:camera-lifecycle:1.5.3")
                implementation("androidx.camera:camera-view:1.5.3")
                implementation("com.google.zxing:core:3.5.3")
                implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.10.2")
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
                implementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.10.2")
            }
        }
    }
}

android {
    namespace = "io.github.xinghe98.skein.shared"
    compileSdk = 35

    sourceSets["main"].assets.srcDir(rootProject.file("../../design/fonts/ttf"))

    defaultConfig {
        minSdk = 26
        buildConfigField("boolean", "HAS_GOMOBILE_AAR", hasGomobileAar.toString())
        buildConfigField("String", "APP_VERSION_NAME", "\"0.1.0\"")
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
