package dev.minicloud.example;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ArrayNode;
import com.fasterxml.jackson.databind.node.ObjectNode;

import java.net.URI;
import java.net.URLEncoder;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.time.Duration;

/**
 * MiniCloud API client example (Java 17+ with java.net.http and Jackson).
 *
 * Required environment variables:
 *   MINICLOUD_CLIENT_ID, MINICLOUD_CLIENT_SECRET
 * Optional:
 *   MINICLOUD_URL (default http://127.0.0.1:8443), MINICLOUD_TENANT (default acme)
 */
public final class MiniCloudClient {
    private static final ObjectMapper MAPPER = new ObjectMapper();

    private MiniCloudClient() {
    }

    public static void main(String[] args) throws Exception {
        var baseUrl = env("MINICLOUD_URL", "http://127.0.0.1:8443").replaceAll("/+$", "");
        var tenant = env("MINICLOUD_TENANT", "acme");
        var clientId = env("MINICLOUD_CLIENT_ID", "");
        var clientSecret = env("MINICLOUD_CLIENT_SECRET", "");
        if (clientId.isBlank() || clientSecret.isBlank()) {
            System.err.println("MINICLOUD_CLIENT_ID et MINICLOUD_CLIENT_SECRET sont requis");
            System.exit(2);
        }

        var client = HttpClient.newBuilder()
                .connectTimeout(Duration.ofSeconds(10))
                .build();

        var authBody = MAPPER.createObjectNode();
        authBody.put("clientId", clientId);
        authBody.put("clientSecret", clientSecret);
        var authRequest = HttpRequest.newBuilder(URI.create(baseUrl + "/api/v1/auth/token"))
                .timeout(Duration.ofSeconds(15))
                .header("Content-Type", "application/json")
                .header("Accept", "application/json")
                .POST(HttpRequest.BodyPublishers.ofString(MAPPER.writeValueAsString(authBody)))
                .build();
        var authJson = sendJson(client, authRequest);
        var accessToken = authJson.path("access_token").asText("");
        if (accessToken.isBlank()) {
            throw new IllegalStateException("réponse d'authentification sans access_token");
        }

        var me = getJson(client, baseUrl + "/api/v1/me", accessToken);
        var tenantPath = URLEncoder.encode(tenant, StandardCharsets.UTF_8);
        var projects = getJson(client, baseUrl + "/api/v1/tenants/" + tenantPath + "/projects", accessToken);
        var catalog = getJson(client, baseUrl + "/api/v1/catalog", accessToken);

        var summary = MAPPER.createObjectNode();
        var principal = summary.putObject("principal");
        principal.put("uid", me.path("uid").asText(""));
        principal.put("kind", me.path("kind").asText(""));
        principal.put("tenantUid", me.path("tenantUid").asText(""));
        principal.put("name", me.path("name").asText(""));
        ArrayNode projectNames = summary.putArray("projects");
        for (JsonNode item : projects.path("items")) {
            projectNames.add(item.path("name").asText(""));
        }
        summary.put("catalogCount", catalog.path("items").size());

        System.out.println(MAPPER.writerWithDefaultPrettyPrinter().writeValueAsString(summary));
    }

    private static JsonNode getJson(HttpClient client, String url, String accessToken) throws Exception {
        var request = HttpRequest.newBuilder(URI.create(url))
                .timeout(Duration.ofSeconds(15))
                .header("Accept", "application/json")
                .header("Authorization", "Bearer " + accessToken)
                .GET()
                .build();
        return sendJson(client, request);
    }

    private static JsonNode sendJson(HttpClient client, HttpRequest request) throws Exception {
        HttpResponse<String> response = client.send(request, HttpResponse.BodyHandlers.ofString());
        if (response.statusCode() < 200 || response.statusCode() >= 300) {
            throw new IllegalStateException("HTTP " + response.statusCode() + ": " + response.body().trim());
        }
        return MAPPER.readTree(response.body());
    }

    private static String env(String key, String fallback) {
        var value = System.getenv(key);
        return value == null || value.isBlank() ? fallback : value.trim();
    }
}
