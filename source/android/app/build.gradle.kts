import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

// Release signing: the keystore lives outside the source tree. Point AT_KEYSTORE_PROPS at
// its properties file (storeFile, storePassword, keyAlias, keyPassword); without it a
// debug-signed build is made.
val ksProps = Properties().apply {
    val f = System.getenv("AT_KEYSTORE_PROPS")?.let { file(it) } ?: rootProject.file("keystore.properties")
    if (f.exists()) f.inputStream().use { load(it) }
}

android {
    namespace = "app.actiontunnel"
    compileSdk = 35

    defaultConfig {
        applicationId = "app.actiontunnel"
        minSdk = 29
        targetSdk = 35
        versionCode = 106
        versionName = "1.0.7"
    }

    signingConfigs {
        if (ksProps.isNotEmpty()) {
            create("release") {
                storeFile = file(ksProps.getProperty("storeFile"))
                storePassword = ksProps.getProperty("storePassword")
                keyAlias = ksProps.getProperty("keyAlias")
                keyPassword = ksProps.getProperty("keyPassword")
            }
        }
    }

    buildTypes {
        // -PatTest: a test build that installs beside the released app (app.actiontunnel.test)
        debug {
            if (project.hasProperty("atTest")) {
                applicationIdSuffix = ".test"
                versionNameSuffix = "-test"
                ndk { abiFilters += "arm64-v8a" } // phones only: a smaller file
            }
        }
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            // phones and tablets (ARM): the WebRTC library is ~12 MB per ABI, so x86 is left out
            ndk { abiFilters += listOf("arm64-v8a", "armeabi-v7a") }
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            if (ksProps.isNotEmpty()) signingConfig = signingConfigs.getByName("release")
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions { jvmTarget = "17" }
    buildFeatures { compose = true; buildConfig = true }
    packaging { resources.excludes += "/META-INF/{AL2.0,LGPL2.1}" }
}

dependencies {
    val bom = platform("androidx.compose:compose-bom:2025.05.00")
    implementation(bom)
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.material:material-icons-extended")
    implementation("androidx.compose.ui:ui-tooling-preview")
    implementation("androidx.activity:activity-compose:1.10.1")
    implementation("androidx.core:core-ktx:1.16.0")
    implementation("androidx.fragment:fragment-ktx:1.8.6")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.9.0")
    implementation("androidx.biometric:biometric:1.1.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.10.2")
    implementation("com.squareup.okhttp3:okhttp:4.12.0")
    implementation("com.journeyapps:zxing-android-embedded:4.3.0")
    // WireGuard tunnel library (Apache 2.0), the VPN to the relay holder
    implementation("com.wireguard.android:tunnel:1.0.20230706")
    implementation("androidx.documentfile:documentfile:1.0.1")
    // 0.7.6: videos and music from Files play inside the app
    implementation("io.github.kdroidfilter:composemediaplayer:0.7.10")
    // 0.8.2: a PC's remote screen natively over WebRTC (Stream's build of libwebrtc, BSD/Apache 2.0)
    implementation("io.getstream:stream-webrtc-android:1.3.10")
    implementation("io.getstream:stream-webrtc-android-ui:1.3.10")
    // 0.8.2: the media player rooms natively (Media3 ExoPlayer, already in the app through ComposeMediaPlayer)
    implementation("androidx.media3:media3-exoplayer:1.8.0")
    implementation("androidx.media3:media3-ui:1.8.0")
    // Dolby (AC-3/E-AC-3), DTS and TrueHD sound, which most phones cannot decode (the picture
    // played with no sound): Jellyfin's build of the Media3 FFmpeg audio decoder (LGPL), same Media3 version (1.8.0: ComposeMediaPlayer already pulled 1.7.1)
    implementation("org.jellyfin.media3:media3-ffmpeg-decoder:1.8.0+1")
}
