plugins { id("com.android.application") }

android {
    namespace = "app.plonk.tv" // Plonk's player code uses its own R
    compileSdk = 36
    defaultConfig {
        applicationId = "lex.prototype.tv"
        minSdk = 26
        targetSdk = 35
        versionCode = 2
        versionName = "prototype"
        ndk { abiFilters += listOf("armeabi-v7a", "arm64-v8a", "x86", "x86_64") }
    }
    // Signed with the debug key, but built as fast as a released app.
    buildTypes { debug { isDebuggable = false } }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

dependencies {
    implementation("androidx.media3:media3-exoplayer:1.11.2")
    implementation("androidx.media3:media3-exoplayer-hls:1.11.2")
    implementation("androidx.media3:media3-ui:1.11.2")
    implementation("androidx.leanback:leanback-grid:1.0.0") // rows and grids that remember their place
    implementation("androidx.recyclerview:recyclerview:1.3.2")
    implementation("io.github.peerless2012:ass-kt:0.5.1") // styled subtitles
}
