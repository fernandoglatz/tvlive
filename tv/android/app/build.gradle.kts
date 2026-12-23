// The tvlive TV app for Android TV and Fire TV: a WebView running the same shell as the
// Samsung and LG builds. Built by tv/scripts/package-android.sh, which passes the staged
// web files, the version and the server addresses as -Ptvlive* properties.
plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

fun prop(name: String, fallback: String): String = (findProperty(name) as String?)?.takeIf { it.isNotBlank() } ?: fallback

val tvliveServers = prop("tvliveServers", "")

android {
    namespace = "com.fernandoglatz.tvlive"
    compileSdk = 36

    defaultConfig {
        applicationId = "com.fernandoglatz.tvlive"
        minSdk = 23
        targetSdk = 35
        versionName = prop("tvliveVersionName", "0.0.0")
        versionCode = prop("tvliveVersionCode", "1").toInt()
        buildConfigField("String", "TVLIVE_SERVERS", "\"" + tvliveServers.replace("\\", "").replace("\"", "") + "\"")
    }

    signingConfigs {
        create("release") {
            val keystore = System.getenv("TVLIVE_KEYSTORE")
            if (!keystore.isNullOrBlank()) {
                storeFile = file(keystore)
                storePassword = System.getenv("TVLIVE_KEYSTORE_PASSWORD")
                keyAlias = "tvlive"
                keyPassword = System.getenv("TVLIVE_KEYSTORE_PASSWORD")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            signingConfig = signingConfigs.getByName("release")
        }
    }

    sourceSets["main"].assets.srcDirs(prop("tvliveAssets", layout.buildDirectory.dir("tvlive-assets").get().asFile.path))

    buildFeatures {
        buildConfig = true
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions {
        jvmTarget = "17"
    }
}

dependencies {
    implementation("androidx.media3:media3-exoplayer:1.11.2")
    implementation("androidx.media3:media3-exoplayer-rtsp:1.11.2")
    implementation("androidx.media3:media3-exoplayer-hls:1.11.2")
    implementation("com.squareup.okhttp3:okhttp:4.12.0")
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20240303") // Android's org.json is a stub in JVM tests
}
