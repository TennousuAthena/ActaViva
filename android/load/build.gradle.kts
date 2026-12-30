plugins { id("com.android.application") }

android {
    namespace = "moe.kiwi.actaviva.load"
    compileSdk = 36
    defaultConfig {
        applicationId = "moe.kiwi.actaviva.load"
        minSdk = 29
        targetSdk = 36
        versionCode = 1
        versionName = "1"
    }
}

dependencies { implementation(project(":core")) }
