import jakarta.ws.rs.GET
import jakarta.ws.rs.Path
import jakarta.ws.rs.Produces
import jakarta.ws.rs.core.MediaType

@Path("/")
class HealthResource {
    @GET
    @Path("healthz")
    @Produces(MediaType.TEXT_PLAIN)
    fun healthz(): String = "ok"

    @GET
    @Produces(MediaType.TEXT_PLAIN)
    fun root(): String = "kotlin-quarkus-example"
}
