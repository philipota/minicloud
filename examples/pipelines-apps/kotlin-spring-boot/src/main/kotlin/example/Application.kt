package example

import org.springframework.boot.SpringApplication
import org.springframework.boot.autoconfigure.SpringBootApplication
import org.springframework.web.bind.annotation.GetMapping
import org.springframework.web.bind.annotation.RestController

@SpringBootApplication
@RestController
class Application {
    @GetMapping("/healthz")
    fun healthz(): String = "ok"

    @GetMapping("/")
    fun root(): String = "kotlin-spring-boot-example"
}

fun main(args: Array<String>) {
    SpringApplication.run(Application::class.java, *args)
}
