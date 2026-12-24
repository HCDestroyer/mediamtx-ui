plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

android {
    namespace = "com.nodo.radio"
    compileSdk = 35

    defaultConfig {
        applicationId = "com.nodo.radio"
        minSdk = 24
        targetSdk = 35
        versionCode = 2
        versionName = "0.2.0"
    }

    // The release signing key stays out of the repo, as in apps/android: NODO_KEYSTORE, NODO_KEYSTORE_PASS,
    // NODO_KEY_ALIAS, NODO_KEY_PASS.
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
    buildFeatures { compose = true; buildConfig = true }
    testOptions { unitTests.isReturnDefaultValues = true }
}

dependencies {
    implementation(platform("androidx.compose:compose-bom:2024.12.01"))
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.activity:activity-compose:1.9.3")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.9.0")
    // The return: the station as its listeners hear it. Apache 2.0.
    implementation("androidx.media3:media3-exoplayer:1.9.4")
    // The camera that reads the booth's QR. Apache 2.0.
    implementation("com.journeyapps:zxing-android-embedded:4.3.0")
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20240303")
}
