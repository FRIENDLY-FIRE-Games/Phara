pluginManagement { repositories { google(); mavenCentral(); gradlePluginPortal() } }
// Deliberately separate project. The ordinary clients/android build never includes this library.
if (providers.gradleProperty("pharaVoiceExperiment").orNull != "true") error("Explicit -PpharaVoiceExperiment=true required")
val reviewOnly = providers.gradleProperty("pharaVoiceDependencyReviewOnly").orNull == "true"
if (reviewOnly) {
    require(gradle.startParameter.taskNames.isNotEmpty() && gradle.startParameter.taskNames.all { it.removePrefix(":") in setOf("dependencies", "help", "pharaDependencyInventory") }) { "Dependency review may not build or execute the SDK" }
} else {
    require(file("gradle/verification-metadata.xml").isFile && file("gradle.lockfile").isFile) { "Reviewed SHA-256 verification metadata and dependency lock required" }
    require(gradle.startParameter.dependencyVerificationMode.name == "STRICT" && gradle.startParameter.writeDependencyVerifications.isEmpty() && gradle.startParameter.lockedDependenciesToUpdate.isEmpty()) { "Strict verification without auto-updating reviewed dependencies required" }
}
val audioRepo = providers.gradleProperty("verifiedAudioswitchRepo").orNull ?: error("Provide reviewed local Maven repository for exact audioswitch commit")
val localAudioRepo = file(audioRepo).canonicalFile
require(localAudioRepo.isDirectory) { "Verified local audioswitch repository missing" }
dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google(); mavenCentral()
        exclusiveContent {
            forRepository { maven { url = localAudioRepo.toURI() } }
            filter { includeVersion("com.github.davidliu", "audioswitch", "039a35aefab7747c557242fa216c9ea11743b604") }
        }
    }
}
rootProject.name = "PharaVoiceExperimental"
