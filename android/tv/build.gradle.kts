plugins { id("com.android.library") }

// The screens and the player for a TV. It is Plonk's player, which keeps its own package.
android {
    namespace = "app.plonk.tv"
    compileSdk { version = release(37) { minorApiLevel = 1 } }
    defaultConfig { minSdk = 26 }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

dependencies {
    implementation(project(":core"))

    val media3 = "1.11.2"
    implementation("androidx.media3:media3-exoplayer:$media3")
    implementation("androidx.media3:media3-exoplayer-hls:$media3")
    implementation("androidx.media3:media3-ui:$media3")
    implementation("androidx.leanback:leanback-grid:1.0.0") // rows and grids that remember their place
    implementation("androidx.recyclerview:recyclerview:1.3.2")
    implementation("io.github.peerless2012:ass-kt:0.5.1") // styled subtitles
}
