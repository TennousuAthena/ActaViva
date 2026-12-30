plugins { id("com.android.library") }

android {
    namespace = "moe.kiwi.actaviva.core"
    compileSdk = 36
    ndkVersion = "28.2.13676358"
    defaultConfig {
        minSdk = 29
        ndk { abiFilters += "arm64-v8a" }
    }
    // The Go library comes from `scripts/mobile.sh android`.
    sourceSets["main"].jniLibs.directories.add("../../build/mobile/android")
    externalNativeBuild { cmake { path = file("src/main/cpp/CMakeLists.txt") } }
}

dependencies { api("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.10.2") }
