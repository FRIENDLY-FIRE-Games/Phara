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
// Explicitly inventory AGP's exact detached Linux AAPT2 tool artifact without
// replacing the compiler chosen by AGP at actual assemble/test execution.
val pharaAapt2Inventory by configurations.creating {
    isCanBeConsumed = false
    isCanBeResolved = true
}
dependencies {
    add(pharaAapt2Inventory.name, "com.android.tools.build:aapt2:8.13.2-14304508:linux")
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

// Inventory actual assembleDebug + testDebugUnitTest target artifacts and
// compiler/toolchain dependencies, not unrelated instrumentation/lint variants.
// A local self-project artifact has no build output in review-only mode. Filter
// only that artifact; keep the external graph and strict verification/locks.
tasks.register("pharaDependencyInventory") {
    doLast {
        val required = listOf("debugCompileClasspath", "debugRuntimeClasspath", "debugUnitTestCompileClasspath", "debugUnitTestRuntimeClasspath", "kotlinCompilerClasspath", "pharaAapt2Inventory")
        val optional = listOf("debugAnnotationProcessorClasspath", "debugUnitTestAnnotationProcessorClasspath", "kotlinCompilerPluginClasspath", "kotlinCompilerPluginClasspathDebug", "kotlinCompilerPluginClasspathDebugUnitTest", "kotlinBuildToolsApiClasspath", "androidJdkImage", "androidApis", "coreLibraryDesugaring")
        fun resolveArtifacts(configuration: org.gradle.api.artifacts.Configuration) {
            check(configuration.isCanBeResolved) { "Inventory configuration not resolvable: ${configuration.name}" }
            configuration.incoming.artifactView {
                componentFilter { id -> id !is org.gradle.api.artifacts.component.ProjectComponentIdentifier || id.projectPath != ":" }
                lenient(false)
            }.files.files
        }
        buildscript.configurations.filter { it.isCanBeResolved }.sortedBy { it.name }.forEach(::resolveArtifacts)
        required.forEach { resolveArtifacts(configurations.getByName(it)) }
        optional.forEach { name -> configurations.findByName(name)?.takeIf { it.isCanBeResolved }?.let(::resolveArtifacts) }
    }
}
