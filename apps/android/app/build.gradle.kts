plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

// Build settings come from -P properties or the environment, never from the repo:
//   nodo.server   / NODO_SERVER     server written at the factory into the operator's boxes ("10.0.0.1:8080"); empty asks
//   nodo.siteKeys / NODO_SITE_KEYS  the operator's public site keys (base64, comma separated), from the panel
//   nodo.techPin  / NODO_TECH_PIN   PIN of the hidden technician menu
//   NODO_KEYSTORE, NODO_KEYSTORE_PASS, NODO_KEY_ALIAS, NODO_KEY_PASS: release signing key, kept out of the repo
fun setting(prop: String, env: String): String =
    (project.findProperty(prop) as String?) ?: System.getenv(env) ?: ""

fun quoted(s: String) = "\"" + s.replace("\\", "\\\\").replace("\"", "\\\"") + "\""

android {
    namespace = "com.nodo.tv"
    compileSdk = 35

    defaultConfig {
        applicationId = "com.nodo.tv"
        minSdk = 21
        targetSdk = 35
        versionCode = 17
        versionName = "0.10.7"
        buildConfigField("String", "DEFAULT_SERVER", quoted(setting("nodo.server", "NODO_SERVER")))
        buildConfigField("String", "SITE_KEYS", quoted(setting("nodo.siteKeys", "NODO_SITE_KEYS")))
        buildConfigField("String", "TECH_PIN", quoted(setting("nodo.techPin", "NODO_TECH_PIN")))
    }

    signingConfigs {
        val store = System.getenv("NODO_KEYSTORE")
        if (!store.isNullOrEmpty()) {
            create("release") {
                storeFile = file(store)
                storePassword = System.getenv("NODO_KEYSTORE_PASS")
                keyAlias = System.getenv("NODO_KEY_ALIAS")
                keyPassword = System.getenv("NODO_KEY_PASS")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            signingConfig = signingConfigs.findByName("release")
        }
        debug {
            applicationIdSuffix = ".debug"
            versionNameSuffix = "-debug"
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions { jvmTarget = "17" }
    buildFeatures {
        compose = true
        buildConfig = true
    }
    packaging { resources.excludes += "META-INF/versions/9/OSGI-INF/MANIFEST.MF" }
    testOptions { unitTests.isReturnDefaultValues = true }
    lint {
        // Media3's @UnstableApi is opted into class by class; the check cannot see that through Compose lambdas.
        disable += "UnsafeOptInUsageError"
    }
}

dependencies {
    val media3 = "1.5.1"
    implementation(platform("androidx.compose:compose-bom:2024.12.01"))
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.activity:activity-compose:1.9.3")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:2.8.7")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.8.7")
    implementation("androidx.media3:media3-exoplayer:$media3")
    implementation("androidx.media3:media3-exoplayer-hls:$media3")
    implementation("androidx.media3:media3-ui:$media3")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.9.0")
    // Ed25519 for the signed site descriptor (Android has it only from API 33). MIT licence.
    implementation("org.bouncycastle:bcprov-jdk18on:1.79")
    // QR of the payment screen. Apache 2.0.
    implementation("com.google.zxing:core:3.5.3")
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20240303")
}
