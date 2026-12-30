pluginManagement { repositories { google(); mavenCentral(); gradlePluginPortal() } }
dependencyResolutionManagement {
    repositoriesMode = RepositoriesMode.FAIL_ON_PROJECT_REPOS
    repositories { google(); mavenCentral() }
}
rootProject.name = "ActaViva"
include(":core", ":load", ":app")
// Everything built stays in the ignored output tree.
gradle.beforeProject { layout.buildDirectory = rootDir.resolve("../build/mobile/gradle/$name") }
