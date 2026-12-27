plugins { id("com.android.application") }

android {
    namespace = "lex.prototype.tv"
    compileSdk = 36
    defaultConfig {
        applicationId = "lex.prototype.tv"
        minSdk = 23
        targetSdk = 35
        versionCode = 1
        versionName = "prototype"
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

dependencies {
    implementation("androidx.media3:media3-exoplayer:1.11.2")
    implementation("androidx.media3:media3-exoplayer-hls:1.11.2")
    implementation("androidx.media3:media3-ui:1.11.2")
}
