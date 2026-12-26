import java.net.URI

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

android {
    namespace = "com.visor.app"
    compileSdk = 36

    defaultConfig {
        applicationId = "com.visor.app"
        minSdk = 26
        targetSdk = 35
        val relay = providers.environmentVariable("VISOR_DEFAULT_SERVER_URL").orElse("").get().trim().trimEnd('/')
        require(relay.isEmpty() || URI(relay).let {
            it.scheme in listOf("http", "https") && it.host != null && it.userInfo == null && it.query == null && it.fragment == null
        })
        buildConfigField("String", "DEFAULT_SERVER_URL", "\"$relay\"")
        versionCode = 2
        versionName = "1.1.0"
    }

    val signingStore = System.getenv("VISOR_SIGN_STORE")
    if (!signingStore.isNullOrBlank()) {
        signingConfigs.create("distribution") {
            storeFile = file(signingStore)
            storePassword = requireNotNull(System.getenv("STORE_PASSWORD"))
            keyAlias = requireNotNull(System.getenv("KEY_ALIAS"))
            keyPassword = requireNotNull(System.getenv("KEY_PASSWORD"))
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            ndk {
                abiFilters += "arm64-v8a"
            }
            signingConfig = signingConfigs.getByName(if (signingStore.isNullOrBlank()) "debug" else "distribution")
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro"
            )
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    kotlinOptions {
        jvmTarget = "17"
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }
}

dependencies {
    val composeBom = platform("androidx.compose:compose-bom:2024.12.01")
    implementation(composeBom)

    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.lifecycle:lifecycle-runtime-ktx:2.8.7")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:2.8.7")
    implementation("androidx.activity:activity-compose:1.9.3")

    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.ui:ui-graphics")
    implementation("androidx.compose.ui:ui-tooling-preview")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.material:material-icons-extended")

    implementation("com.squareup.okhttp3:okhttp:4.12.0")
    implementation("com.google.code.gson:gson:2.11.0")
    implementation("io.coil-kt:coil-compose:2.7.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.9.0")
    implementation("com.journeyapps:zxing-android-embedded:4.3.0")

    debugImplementation("androidx.compose.ui:ui-tooling")

    testImplementation("junit:junit:4.13.2")
    testImplementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.9.0")
}
