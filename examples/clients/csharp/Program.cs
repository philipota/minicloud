using System.Net.Http.Headers;
using System.Text;
using System.Text.Json;
using System.Text.Json.Nodes;

// MiniCloud API client example (.NET 8+).
// Required: MINICLOUD_CLIENT_ID, MINICLOUD_CLIENT_SECRET
// Optional: MINICLOUD_URL (default http://127.0.0.1:8443), MINICLOUD_TENANT (default acme)

static string Env(string key, string fallback)
{
    var value = Environment.GetEnvironmentVariable(key);
    return string.IsNullOrWhiteSpace(value) ? fallback : value.Trim();
}

var baseUrl = Env("MINICLOUD_URL", "http://127.0.0.1:8443").TrimEnd('/');
var tenant = Env("MINICLOUD_TENANT", "acme");
var clientId = Env("MINICLOUD_CLIENT_ID", "");
var clientSecret = Env("MINICLOUD_CLIENT_SECRET", "");
if (clientId.Length == 0 || clientSecret.Length == 0)
{
    Console.Error.WriteLine("MINICLOUD_CLIENT_ID et MINICLOUD_CLIENT_SECRET sont requis");
    return 2;
}

using var http = new HttpClient { Timeout = TimeSpan.FromSeconds(15) };

var authBody = JsonSerializer.Serialize(new Dictionary<string, string>
{
    ["clientId"] = clientId,
    ["clientSecret"] = clientSecret,
});
using var authRequest = new HttpRequestMessage(HttpMethod.Post, $"{baseUrl}/api/v1/auth/token")
{
    Content = new StringContent(authBody, Encoding.UTF8, "application/json"),
};
authRequest.Headers.Accept.ParseAdd("application/json");
var tokenJson = await SendJsonAsync(http, authRequest);
var accessToken = tokenJson["access_token"]?.GetValue<string>() ?? "";
if (accessToken.Length == 0)
{
    Console.Error.WriteLine("réponse d'authentification sans access_token");
    return 1;
}

var me = await GetJsonAsync(http, $"{baseUrl}/api/v1/me", accessToken);
var tenantPath = Uri.EscapeDataString(tenant);
var projects = await GetJsonAsync(http, $"{baseUrl}/api/v1/tenants/{tenantPath}/projects", accessToken);
var catalog = await GetJsonAsync(http, $"{baseUrl}/api/v1/catalog", accessToken);

var projectNames = new List<string>();
foreach (var item in projects["items"]?.AsArray() ?? new JsonArray())
{
    projectNames.Add(item?["name"]?.GetValue<string>() ?? "");
}
var summary = new
{
    principal = new
    {
        uid = me["uid"]?.GetValue<string>() ?? "",
        kind = me["kind"]?.GetValue<string>() ?? "",
        tenantUid = me["tenantUid"]?.GetValue<string>() ?? "",
        name = me["name"]?.GetValue<string>() ?? "",
    },
    projects = projectNames,
    catalogCount = catalog["items"]?.AsArray()?.Count ?? 0,
};
Console.WriteLine(JsonSerializer.Serialize(summary, new JsonSerializerOptions { WriteIndented = true }));
return 0;

static async Task<JsonNode> GetJsonAsync(HttpClient http, string url, string accessToken)
{
    using var request = new HttpRequestMessage(HttpMethod.Get, url);
    request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", accessToken);
    request.Headers.Accept.ParseAdd("application/json");
    return await SendJsonAsync(http, request);
}

static async Task<JsonNode> SendJsonAsync(HttpClient http, HttpRequestMessage request)
{
    using var response = await http.SendAsync(request);
    var body = await response.Content.ReadAsStringAsync();
    if (!response.IsSuccessStatusCode)
    {
        throw new InvalidOperationException($"HTTP {(int)response.StatusCode}: {body.Trim()}");
    }
    return JsonNode.Parse(body) ?? throw new InvalidOperationException("réponse JSON vide");
}
