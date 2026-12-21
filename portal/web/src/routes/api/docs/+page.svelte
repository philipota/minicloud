<script lang="ts">
  import { onMount } from "svelte";
  import { apiFetch, errorMessage, type MeResponse } from "#lib/api";
  import ErrorPanel from "#lib/components/ErrorPanel.svelte";
  import Icon from "#lib/components/Icon.svelte";

  let status = $state<"loading" | "ready" | "error">("loading");
  let error = $state("");
  let csrfToken = "";

  function loadScript(src: string): Promise<void> {
    return new Promise((resolve, reject) => {
      const existing = document.querySelector<HTMLScriptElement>(`script[src="${src}"]`);
      if (existing) {
        resolve();
        return;
      }
      const script = document.createElement("script");
      script.src = src;
      script.async = true;
      script.onload = () => resolve();
      script.onerror = () => reject(new Error("Impossible de charger Swagger UI."));
      document.head.appendChild(script);
    });
  }

  onMount(() => {
    let disposed = false;
    void (async () => {
      try {
        const me = await apiFetch<MeResponse>("/api/v1/me");
        csrfToken = me.csrf_token;
        await loadScript("/swagger-ui/swagger-ui-bundle.js");
        if (disposed) return;
        const SwaggerUIBundle = (window as unknown as { SwaggerUIBundle?: (config: Record<string, unknown>) => unknown }).SwaggerUIBundle;
        if (typeof SwaggerUIBundle !== "function") {
          throw new Error("Swagger UI n'est pas disponible.");
        }
        SwaggerUIBundle({
          url: "/api/v1/openapi.json",
          dom_id: "#swagger-ui",
          deepLinking: true,
          docExpansion: "list",
          defaultModelsExpandDepth: 1,
          tryItOutEnabled: true,
          withCredentials: true,
          persistAuthorization: true,
          displayRequestDuration: true,
          filter: true,
          requestInterceptor: (request: { method?: string; headers?: Record<string, string> }) => {
            if (request.method && request.method.toUpperCase() !== "GET" && csrfToken) {
              request.headers = request.headers || {};
              request.headers["X-CSRF-Token"] = csrfToken;
            }
            return request;
          },
        });
        status = "ready";
      } catch (err) {
        if (!disposed) {
          error = errorMessage(err, "Documentation Swagger indisponible.");
          status = "error";
        }
      }
    })();
    return () => {
      disposed = true;
    };
  });
</script>

<svelte:head>
  <title>Documentation API · ARP Cloud</title>
  <link rel="stylesheet" href="/swagger-ui/swagger-ui.css" />
  <link rel="stylesheet" href="/swagger-ui/swagger-portal.css" />
</svelte:head>

<div class="page-head">
  <div>
    <p class="eyebrow">API &amp; documentation</p>
    <h1>Documentation API</h1>
    <p class="muted">
      Console Swagger UI interactive générée par Huma depuis les opérations typées du backend Go.
      Les requêtes « Try it out » utilisent votre session OIDC et le jeton CSRF du portail.
    </p>
  </div>
  <div class="head-actions">
    <a class="btn btn-secondary" href="/api/v1/openapi.json" target="_blank" rel="noopener noreferrer">
      OpenAPI JSON <Icon name="external" />
    </a>
    <a class="btn btn-secondary" href="/api/v1/openapi.yaml" target="_blank" rel="noopener noreferrer">
      OpenAPI YAML <Icon name="external" />
    </a>
  </div>
</div>

{#if status === "error"}
  <ErrorPanel title="Documentation Swagger indisponible" message={error} />
{/if}

<section class="panel overflow-hidden">
  <div class="panel-header">
    <h2>Swagger UI</h2>
    <span class="meta mono">Huma v2 · OpenAPI 3.1 · /api/v1</span>
  </div>
  {#if status === "loading"}
    <div class="panel-pad flex items-center gap-2 text-sm text-muted" role="status">
      <span class="spinner" aria-hidden="true"></span>
      Chargement de Swagger UI…
    </div>
  {/if}
  <div id="swagger-ui" class={`swagger-portal ${status === "ready" ? "" : "hidden"}`}></div>
</section>

<div class="alert alert-info mt-4">
  <Icon name="code" />
  <div>
    <strong>API GraphQL unifiée</strong>
    <p class="m-0 mt-0.5 text-sm">
      Endpoint <code class="mono">POST /api/v1/graphql</code> : mêmes lectures (identité, annuaire, services, santé,
      métriques, unités, logs, architecture) et même mutation d'action <code class="mono">unitAction</code>
      (START / STOP / RESTART / RELOAD, <code class="mono">force</code>) que l'API REST, avec les mêmes contrôles
      session OIDC, rôle admin et CSRF.
    </p>
  </div>
</div>

<p class="meta mt-3">
  Les cookies de session sont envoyés automatiquement en same-origin. Le jeton CSRF est injecté dans l'en-tête
  <code class="mono">X-CSRF-Token</code> pour les opérations d'administration (démarrer, arrêter, redémarrer, recharger).
</p>
