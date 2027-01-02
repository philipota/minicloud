plugins {
    kotlin("jvm") version "2.1.0"
    application
}
repositories { mavenCentral() }
dependencies {
    implementation("io.ktor:ktor-server-core-jvm:3.0.3")
    implementation("io.ktor:ktor-server-netty-jvm:3.0.3")
    implementation("ch.qos.logback:logback-classic:1.5.15")
}
kotlin { jvmToolchain(21) }
application { mainClass.set("AppKt") }
