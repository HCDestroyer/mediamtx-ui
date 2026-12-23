// FFmpeg audio decoders for the player: Media3's decoder_ffmpeg (Apache 2.0, src/main/java) with libffmpegJNI.so
// prebuilt by build.sh (FFmpeg 6.0, LGPL 2.1). Media3 does not publish this module on Maven.
plugins {
    id("com.android.library")
}

android {
    namespace = "androidx.media3.decoder.ffmpeg"
    compileSdk = 35
    defaultConfig {
        minSdk = 23
        consumerProguardFiles("proguard-rules.pro")
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    lint { disable += "UnsafeOptInUsageError" }
}

dependencies {
    val media3: String by rootProject.extra
    api("androidx.media3:media3-decoder:$media3")
    implementation("androidx.media3:media3-exoplayer:$media3")
    implementation("androidx.annotation:annotation:1.9.1")
    compileOnly("org.checkerframework:checker-qual:3.48.3")
}
