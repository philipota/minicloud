<script lang="ts">
  import { untrack } from "svelte";
  import SecretReveal from "../SecretReveal.svelte";
  import { BROKER_SERVICE_SECTION_ID, serviceAdminAllowed, serviceAdminTarget } from "../../serviceAccess";
  let { ctrl, service }: { ctrl: any; service: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const selectedId = $derived(service?.id || "");
  const isBroker = $derived(selectedId === "broker");
  const selectedAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === selectedId));
  const brokerMe = $derived(app.brokerMe || null);
  const brokerCredential = $derived(app.brokerCredential || null);
  const brokerError = $derived(app.brokerCredentialError || brokerMe?.error || "");
  const brokerLoading = $derived(!!app.brokerCredentialLoading || !!app.brokerMeLoading);
  const consoleEndpoint = $derived(brokerMe?.endpoint || service?.endpoints?.[0] || "");
  const brokerAdmin = $derived(serviceAdminAllowed(app, "broker"));
  const adminTarget = $derived(serviceAdminTarget(app, "broker"));

  $effect(() => {
    const sid = selectedId;
    const isUser = app.me?.kind === "user";
    const allowed = !!selectedAccess?.canUse;
    if (sid === "broker" && isUser && allowed) untrack(() => { void actions.loadBrokerMe(); });
  });

  function accountStatusClass(status: string) {
    const s = String(status || "").toLowerCase();
    if (s === "active") return "ok";
    if (s === "failed") return "danger";
    if (s === "pending" || s === "disabled") return "warn";
    return "";
  }
  function formatDate(value: string) {
    if (!value) return "—";
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString("fr-FR");
  }
  function formatBrokerCopy(cred: any) {
    return [
      "Service: broker",
      `Instance: ${consoleEndpoint || cred?.instance || ""}`,
      `Nom d'utilisateur: ${cred?.username || brokerMe?.username || ""}`,
      `Mot de passe: ${cred?.password || ""}`,
    ].join("\n");
  }
</script>

{#if isBroker}
  <div id={BROKER_SERVICE_SECTION_ID} class="panel panel-pad broker-service-section" role="region" aria-labelledby="broker-service-title" tabindex="-1" style="margin-top:1rem">
    <div class="section-head">
      <div><p class="eyebrow">MiniCloud Message Broker</p><h3 id="broker-service-title">Console Artemis</h3></div>
      <div class="row" style="align-items:center">
        {#if brokerMe?.status}<span class={`tag ${accountStatusClass(brokerMe.status)}`}>{brokerMe.status}</span>{/if}
        {#if app.me?.kind === "user" && selectedAccess?.canUse}
          <button class="btn btn-sm" disabled={brokerLoading} onclick={() => actions.loadBrokerMe(true)}>Rafraîchir</button>
        {/if}
      </div>
    </div>
    {#if app.me?.kind !== "user"}
      <div class="alert" role="status">
        <strong>Compte de service</strong> — la console Artemis avec login propre est réservée aux comptes utilisateur. Aucun mot de passe n'est accessible depuis ce compte.
      </div>
    {:else if !selectedAccess?.canUse}
      <p class="small muted">L'accès à la console Message Broker requiert la permission <code>shared/broker/use</code> et une ressource <code>messaging/broker</code> active dans ce tenant.</p>
    {:else}
      {#if brokerError}
        <div class="alert alert-error" role="alert" style="margin-bottom:.75rem">{brokerError}</div>
      {/if}
      {#if app.brokerMeLoading && !brokerMe}
        <div class="empty">Chargement de votre accès Message Broker…</div>
      {:else if brokerMe}
        <dl class="kv">
          <dt>Console Artemis</dt><dd class="mono small break">{consoleEndpoint || "—"}</dd>
          <dt>Nom d'utilisateur</dt><dd class="mono small">{brokerMe.username || "—"}</dd>
          <dt>État du compte</dt><dd><span class={`tag ${accountStatusClass(brokerMe.status)}`}>{brokerMe.status || "Inconnu"}</span></dd>
          <dt>Disponibilité</dt>
          <dd><span class={`tag ${brokerMe.available ? "ok" : "warn"}`}>{brokerMe.available ? "Disponible" : "Indisponible"}</span></dd>
        </dl>
        {#if !brokerMe.available}
          <div class="alert" role="alert" style="margin-top:.75rem">
            <strong>MiniCloud Message Broker indisponible</strong> — aucune ressource <code>messaging/broker</code> active n'a été trouvée pour ce tenant. Aucun compte console n'est créé sans cette ressource.
          </div>
        {:else}
          <div class="row" style="margin:.75rem 0">
            {#if brokerAdmin && adminTarget.kind === "link"}
              <a class="btn btn-primary" href={adminTarget.href} target="_blank" rel="noopener noreferrer" title="Ouvrir MiniCloud Message Broker">Administration Artemis</a>
            {/if}
            <button class="btn" disabled={app.busy || brokerLoading} onclick={() => actions.revealBrokerCredential()}>
              {app.busy || app.brokerCredentialLoading ? "Chargement…" : brokerMe.hasPassword ? "Afficher le mot de passe" : "Générer le mot de passe"}
            </button>
            <button class="btn" disabled={app.busy || brokerLoading} onclick={() => actions.rotateBrokerPassword()}>
              {app.busy || app.brokerCredentialLoading ? "Rotation…" : "Rotationner le mot de passe"}
            </button>
          </div>
          {#if !brokerAdmin}
            <p class="small muted">Interface simple MiniCloud : la console d'administration Artemis est réservée aux administrateurs du service.</p>
          {/if}
          <p class="small muted">Le mot de passe est généré aléatoirement, configuré sur votre compte Artemis et chiffré côté MiniCloud. Il n'est affiché que lors de la révélation ou de la rotation ; une rotation invalide immédiatement le précédent.</p>
          {#if brokerCredential}
            <div class="panel panel-pad" style="margin-top:.75rem;border-color:var(--warn)" role="status">
              <div class="section-head">
                <div><strong>{brokerCredential.operation === "rotated" ? "Mot de passe Message Broker rotationné" : "Mot de passe Message Broker"}</strong><div class="small muted">Émis le {formatDate(brokerCredential.issuedAt || "")}</div></div>
                <button class="btn btn-sm" onclick={() => actions.clearBrokerCredential()}>Masquer</button>
              </div>
              <div class="alert" role="alert" style="margin-bottom:.5rem">Mot de passe affiché uniquement à la demande — copiez-le maintenant si nécessaire.</div>
              <dl class="kv">
                <dt>Console Artemis</dt><dd class="mono small break">{consoleEndpoint || brokerCredential.instance || "—"}</dd>
                <dt>Nom d'utilisateur</dt><dd class="mono small">{brokerCredential.username || brokerMe.username || "—"}</dd>
                <dt>Mot de passe</dt><dd><SecretReveal value={brokerCredential.password || ""} label="Mot de passe Message Broker" onhide={() => actions.clearBrokerCredential()} /></dd>
              </dl>
              <div class="row" style="margin-top:.5rem">
                <button class="btn btn-sm btn-primary" onclick={() => actions.copy(formatBrokerCopy(brokerCredential), "Identifiants Message Broker", true)}>Copier les identifiants</button>
              </div>
            </div>
          {/if}
        {/if}
      {:else if !brokerError}
        <div class="empty">Accès Message Broker non chargé.</div>
      {/if}
    {/if}
  </div>
{/if}

<style>
  .broker-service-section { scroll-margin-top: 1rem; }
  .broker-service-section:focus { outline: var(--focus-ring); outline-offset: var(--focus-offset); }
</style>
