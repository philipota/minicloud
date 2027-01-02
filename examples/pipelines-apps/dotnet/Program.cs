var builder = WebApplication.CreateBuilder(args);
var app = builder.Build();
app.MapGet("/", () => "dotnet-example");
app.MapGet("/healthz", () => "ok");
app.Run();
