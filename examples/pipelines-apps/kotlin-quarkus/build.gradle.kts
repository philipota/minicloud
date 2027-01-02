plugins {
    kotlin("jvm") version "2.1.0"
    kotlin("plugin.allopen") version "2.1.0"
    id("io.quarkus") version "3.17.0"
}
repositories { mavenCentral() }
dependencies {
    implementation(enforcedPlatform("io.quarkus.platform:quarkus-bom:3.17.0"))
    implementation("io.quarkus:quarkus-kotlin")
    implementation("io.quarkus:quarkus-rest")
    implementation("io.quarkus:quarkus-arc")
}
kotlin { jvmToolchain(21) }
