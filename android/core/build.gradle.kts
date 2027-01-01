plugins {
    id("com.android.library")
    id("org.jetbrains.kotlin.plugin.compose")
    id("org.jetbrains.kotlin.plugin.serialization")
}

// What the phone's and the TV's screens share: talking to Lex, who is signed in, and playing.
android {
    namespace = "io.github.mynamearnav.lex.core"
    compileSdk { version = release(37) { minorApiLevel = 1 } }
    defaultConfig { minSdk = 26 }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

dependencies {
    // Only its state and its marks for data that doesn't change. Nothing here draws with Compose.
    api(platform("androidx.compose:compose-bom:2026.12.00"))
    api("androidx.compose.runtime:runtime")

    api("androidx.core:core-ktx:1.20.0")
    api("com.squareup.okhttp3:okhttp:5.5.1")
    api("org.jetbrains.kotlinx:kotlinx-serialization-json:1.12.0")
    api("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.11.0")

    val media3 = "1.11.2"
    api("androidx.media3:media3-exoplayer:$media3")
    implementation("androidx.media3:media3-exoplayer-hls:$media3")
    implementation("androidx.media3:media3-datasource-okhttp:$media3")
    implementation("io.github.peerless2012:ass-kt:0.5.1") // styled subtitles

    testImplementation("junit:junit:4.13.2")
}
