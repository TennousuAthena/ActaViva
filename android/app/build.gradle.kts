plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
}

val simulator = providers.gradleProperty("simulator").isPresent

android {
    namespace = "moe.kiwi.actaviva"
    compileSdk = 36
    ndkVersion = "28.2.13676358"
    defaultConfig {
        applicationId = "moe.kiwi.actaviva"
        if (simulator) applicationIdSuffix = ".simulation"
        manifestPlaceholders["serviceType"] = if (simulator) "shortService" else "microphone"
        minSdk = 29
        targetSdk = 36
        versionCode = 1
        versionName = rootDir.resolve("../internal/core/about.go").readLines()
            .first { it.startsWith("const Version = ") }.substringAfter('"').substringBefore('"')
        ndk { abiFilters += "arm64-v8a" }
    }
    if (simulator) {
        layout.buildDirectory = rootDir.resolve("../build/mobile/gradle/simulation")
        sourceSets["debug"].manifest.srcFile("src/simulation/AndroidManifest.xml")
    }
    sourceSets["main"].kotlin.directories.add(if (simulator) "src/simulation/kotlin" else "src/device/kotlin")
    buildFeatures { compose = true }
    sourceSets["main"].res.directories.add("../../build/mobile/android-res")
}

androidComponents.beforeVariants { if (simulator && it.buildType != "debug") it.enable = false }

dependencies {
    testImplementation("junit:junit:4.13.2")
    implementation(project(":core"))
    implementation("androidx.activity:activity-compose:1.11.0")
    implementation("androidx.compose.material3:material3:1.4.0")
}
