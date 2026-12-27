plugins {
    id("com.android.library") version "8.13.2"
    id("org.jetbrains.kotlin.android") version "2.3.10"
}
android {
    namespace = "games.friendlyfire.phara.voiceexperiment"
    compileSdk = 36
    buildToolsVersion = "36.0.0"
    defaultConfig { minSdk = 28; targetSdk = 36 }
    compileOptions { sourceCompatibility = JavaVersion.VERSION_17; targetCompatibility = JavaVersion.VERSION_17 }
    sourceSets.getByName("main").java.apply {
        srcDir("../app/src/main/java")
        include("games/friendlyfire/phara/ServerAddress.java", "games/friendlyfire/phara/NativeProtocol.java", "games/friendlyfire/phara/VoiceMediaAdmission.java", "games/friendlyfire/phara/VoiceMediaConsent.java", "games/friendlyfire/phara/VoiceNativeAuthorization.java", "games/friendlyfire/phara/VoiceNativeSignalPolicy.java", "games/friendlyfire/phara/VoiceSdk*.java")
    }
}
kotlin { jvmToolchain(17) }
dependencies {
    implementation("io.livekit:livekit-android:2.32.0") { version { strictly("2.32.0") } }
    implementation("com.squareup.okhttp3:okhttp:4.12.0") { version { strictly("4.12.0") } }
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.6.0")
    testImplementation("junit:junit:4.13.2")
    testImplementation("com.squareup.okhttp3:mockwebserver:4.12.0")
    testImplementation("com.squareup.okhttp3:okhttp-tls:4.12.0")
}
// SDK and all artifacts still require independently reviewed verification metadata before actual build.
dependencyLocking {
    lockAllConfigurations()
    if (providers.gradleProperty("pharaVoiceDependencyReviewOnly").orNull != "true") lockMode.set(org.gradle.api.artifacts.dsl.LockMode.STRICT)
}

// Resolve metadata AND real artifact files for independently reviewed locks/checksums.
// This does not assemble, install, execute SDK code, or access any device.
tasks.register("pharaDependencyInventory") {
    doLast {
        fun resolveConfigurations(configurations: org.gradle.api.artifacts.ConfigurationContainer) {
            configurations.filter { it.isCanBeResolved }.sortedBy { it.name }.forEach { configuration ->
                configuration.resolve()
            }
        }
        resolveConfigurations(buildscript.configurations)
        resolveConfigurations(configurations)
    }
}
