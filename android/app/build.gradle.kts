plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
    id("org.jetbrains.kotlin.plugin.serialization")
}

// The app has the version of the server release it was built for.
val version = rootDir.resolve("../internal/version/VERSION").readText().trim()
val (major, minor, patch) = version.split('.').map(String::toInt)

android {
    namespace = "io.github.mynamearnav.lex"
    compileSdk { version = release(37) { minorApiLevel = 1 } }
    defaultConfig {
        applicationId = "io.github.mynamearnav.lex"
        // Lets several builds live side by side: ./gradlew assembleDebug -PidSuffix=.mine
        providers.gradleProperty("idSuffix").orNull?.let { applicationIdSuffix = it }
        minSdk = 26
        // 37 needs the local network permission. The flow for it is there (LocalNetwork.kt in core).
        targetSdk = 36
        versionCode = major * 10_000 + minor * 100 + patch
        versionName = version
    }
    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            // Phones are 64-bit, and many TVs are 32-bit only. The x86 libraries were 44% of the
            // download, for emulators; debug builds still have them.
            ndk { abiFilters += listOf("arm64-v8a", "armeabi-v7a") }
            // Signed with this computer's own key, so that it installs. Releases are built
            // with -Punsigned, and container.yml signs them with Lex's key afterwards.
            if (!providers.gradleProperty("unsigned").isPresent) signingConfig = signingConfigs.getByName("debug")
        }
    }
    buildFeatures { compose = true; buildConfig = true }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    packaging { resources.excludes += "/META-INF/{AL2.0,LGPL2.1}" }
}

dependencies {
    implementation(project(":core"))
    implementation(project(":tv"))

    implementation(platform("androidx.compose:compose-bom:2026.12.00"))
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.compose.animation:animation")
    implementation("androidx.compose.material3:material3")

    implementation("androidx.core:core-splashscreen:1.2.0")
    implementation("androidx.activity:activity-compose:1.13.1")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:2.11.1")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.11.1")
    implementation("androidx.navigation:navigation-compose:2.10.2")
    implementation("androidx.work:work-runtime:2.12.0") // downloads go on without the app open

    val media3 = "1.11.2"
    implementation("androidx.media3:media3-session:$media3")
    implementation("androidx.media3:media3-ui:$media3")

    implementation("io.coil-kt.coil3:coil-compose:3.7.0")
    implementation("io.coil-kt.coil3:coil-network-okhttp:3.7.0")

    testImplementation("junit:junit:4.13.2")
}
