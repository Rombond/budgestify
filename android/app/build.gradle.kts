import groovy.json.JsonSlurper
import java.util.Properties

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.kotlin.serialization)
    alias(libs.plugins.google.services) apply false
}

// Push needs a Firebase project of one's own; without its file everything else builds and works.
val hasFirebase = file("google-services.json").exists()
if (hasFirebase) apply(plugin = libs.plugins.google.services.get().pluginId)

// Release signing, not committed; without it the release build is left unsigned.
val signing = Properties().apply {
    val file = rootProject.file("keystore.properties")
    if (file.exists()) file.inputStream().use { load(it) }
}

android {
    namespace = "com.brebond.budgestify"
    compileSdk = 37
    compileSdkMinor = 2

    defaultConfig {
        applicationId = "com.brebond.budgestify"
        minSdk = 31
        targetSdk = 37
        versionCode = 1
        versionName = "0.1.0"
    }
    signingConfigs {
        if (signing.getProperty("storeFile") != null) {
            create("release") {
                storeFile = file(signing.getProperty("storeFile"))
                storePassword = signing.getProperty("storePassword")
                keyAlias = signing.getProperty("keyAlias")
                keyPassword = signing.getProperty("keyPassword")
            }
        }
    }
    buildTypes {
        debug { applicationIdSuffix = ".debug" }
        release {
            signingConfig = signingConfigs.findByName("release")
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    buildFeatures {
        compose = true
        buildConfig = true
    }
    androidResources { generateLocaleConfig = true }
    lint {
        // A language may leave a text out: English is shown, as on the web. The web's texts are there too, unused here.
        disable += setOf("MissingTranslation", "UnusedResources")
        warningsAsErrors = false
    }
}

/**
 * Turns the languages of ../locales/languages.json into strings.xml, from their web.json and mobile.json. The texts stay ICU
 * messages, see `text()`. A new language needs nothing here: Android then offers it in its settings too.
 */
@CacheableTask
abstract class GenerateTexts : DefaultTask() {
    @get:InputDirectory @get:PathSensitive(PathSensitivity.RELATIVE) abstract val locales: DirectoryProperty
    @get:OutputDirectory abstract val output: DirectoryProperty

    @TaskAction fun generate() {
        val out = output.get().asFile.apply { deleteRecursively() }
        val folder = locales.get().asFile
        @Suppress("UNCHECKED_CAST")
        for (language in read(folder.resolve("languages.json")) as List<Map<String, String>>) {
            val code = language.getValue("code")
            val names = mutableMapOf<String, String>()
            val xml = StringBuilder("<resources>\n")
            for (file in listOf("web.json", "mobile.json").map { folder.resolve("$code/$it") }.filter { it.exists() }) {
                for ((key, text) in read(file) as Map<String, String>) {
                    val name = key.replace(Regex("[^A-Za-z0-9]"), "_")
                    names.put(name, key)?.let { throw GradleException("$file: $key and $it are the same resource") }
                    xml.append("    <string name=\"$name\" formatted=\"false\">\"${escape(text)}\"</string>\n")
                }
            }
            // "pt-BR" is "b+pt+BR" for Android; a language alone keeps its usual folder.
            val qualifier = if (code == "en") "" else if ('-' in code) "-b+" + code.replace('-', '+') else "-$code"
            out.resolve("values$qualifier").apply { mkdirs() }.resolve("strings.xml").writeText(xml.append("</resources>\n").toString())
        }
    }

    private fun read(file: File): Any = try {
        JsonSlurper().parse(file)
    } catch (e: Exception) {
        throw GradleException("$file is not valid JSON: ${e.message}", e)
    }

    private fun escape(text: String) = text.replace("\\", "\\\\").replace("\"", "\\\"").replace("'", "\\'").replace("\n", "\\n")
        .replace("&", "&amp;").replace("<", "&lt;")
}

val generateTexts by tasks.registering(GenerateTexts::class) { locales = rootProject.file("../locales") }
androidComponents.onVariants {
    it.sources.res?.addGeneratedSourceDirectory(generateTexts, GenerateTexts::output)
    // Firebase is proprietary: a build without its file has neither the library nor the code that calls it.
    it.sources.kotlin?.addStaticSourceDirectory(if (hasFirebase) "src/push/kotlin" else "src/nopush/kotlin")
    if (hasFirebase) it.sources.manifests.addStaticManifestFile("src/push/AndroidManifest.xml")
}

dependencies {
    implementation(project(":client"))
    implementation(platform(libs.androidx.compose.bom))
    implementation(libs.androidx.activity.compose)
    implementation(libs.androidx.adaptive)
    implementation(libs.androidx.adaptive.navigation3)
    implementation(libs.androidx.browser)
    implementation(libs.androidx.compose.material3)
    implementation(libs.androidx.compose.material3.navigation.suite)
    implementation(libs.androidx.compose.ui)
    implementation(libs.androidx.compose.ui.tooling.preview)
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.glance.appwidget)
    implementation(libs.androidx.glance.material3)
    implementation(libs.androidx.lifecycle.runtime.compose)
    implementation(libs.androidx.lifecycle.viewmodel.compose)
    implementation(libs.androidx.lifecycle.viewmodel.navigation3)
    implementation(libs.androidx.navigation3.runtime)
    implementation(libs.androidx.navigation3.ui)
    implementation(libs.androidx.work.runtime)
    implementation(libs.kotlinx.coroutines.android)
    if (hasFirebase) {
        implementation(platform(libs.firebase.bom))
        implementation(libs.firebase.messaging)
    }
    debugImplementation(libs.androidx.compose.ui.tooling)
}
