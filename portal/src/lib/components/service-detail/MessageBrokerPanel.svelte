<script lang="ts">
  import { untrack } from "svelte";
  import CopyValue from "../CopyValue.svelte";
  import QrButton from "../QrButton.svelte";
  import SecretReveal from "../SecretReveal.svelte";
  import ServiceGuide from "../ServiceGuide.svelte";
  import { BROKER_SERVICE_SECTION_ID, brokerConnectionEndpoints, serviceAdminAllowed, serviceAdminTarget } from "../../serviceAccess";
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
  const endpoints = $derived(brokerConnectionEndpoints(service || {}, brokerMe, app.publicOrigin || ""));
  const consoleEndpoint = $derived(endpoints.consoleUrl || "");
  const brokerAdmin = $derived(serviceAdminAllowed(app, "broker"));
  const adminTarget = $derived(serviceAdminTarget(app, "broker"));
  const brokerSummary = $derived(brokerMe?.summary || {});
  const brokerQueues = $derived(Array.isArray(brokerSummary.queues) ? brokerSummary.queues : []);
  const brokerTopics = $derived(Array.isArray(brokerSummary.topics) ? brokerSummary.topics : []);
  const brokerAddresses = $derived(Array.isArray(brokerSummary.addresses) ? brokerSummary.addresses : []);
  const brokerGuideContext = $derived({
    username: brokerCredential?.username || brokerMe?.username || "",
    consoleUrl: endpoints.consoleUrl || consoleEndpoint,
    mqttUrl: endpoints.mqttUrl,
    mqttWebSocketUrl: endpoints.mqttWebSocketUrl,
    amqpUrl: endpoints.amqpUrl,
    serviceEndpoint: endpoints.consoleUrl,
    publicOrigin: app.publicOrigin || "",
    canAdmin: brokerAdmin,
  });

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
        {#if brokerAdmin && adminTarget.kind === "link"}
          <a class="btn btn-sm" href={adminTarget.href} target="_blank" rel="noopener noreferrer" title="Ouvrir MiniCloud Message Broker">Administration Artemis</a>
        {/if}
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
      <p class="small muted">L'accès à la console Message Broker requiert la permission <code>shared/broker/use</code> et une ressource <code>messaging/broker</code> active dans ce tenant.{brokerAdmin ? " Le lien Administration Artemis reste disponible pour votre rôle administrateur." : ""}</p>
    {:else}
      {#if brokerError}
        <div class="alert alert-error" role="alert" style="margin-bottom:.75rem">{brokerError}</div>
      {/if}
      {#if app.brokerMeLoading && !brokerMe}
        <div class="empty">Chargement de votre accès Message Broker…</div>
      {:else if brokerMe}
        <dl class="kv">
          <dt>Console Artemis</dt>
          <dd>
            {#if consoleEndpoint}
              <div class="guide-connection">
                <CopyValue value={consoleEndpoint} label="Console Artemis" />
                <QrButton value={consoleEndpoint} label="Console Artemis" />
              </div>
            {:else}
              <span class="small muted">—</span>
            {/if}
          </dd>
          <dt>Nom d'utilisateur</dt><dd><CopyValue value={brokerMe.username || ""} label="Nom d'utilisateur" /></dd>
          <dt>État du compte</dt><dd><span class={`tag ${accountStatusClass(brokerMe.status)}`}>{brokerMe.status || "Inconnu"}</span></dd>
          <dt>Disponibilité</dt>
          <dd><span class={`tag ${brokerMe.available ? "ok" : "warn"}`}>{brokerMe.available ? "Disponible" : "Indisponible"}</span></dd>
        </dl>
        {#if !brokerMe.available}
          <div class="alert" role="alert" style="margin-top:.75rem">
            <strong>MiniCloud Message Broker indisponible</strong> — aucune ressource <code>messaging/broker</code> active n'a été trouvée pour ce tenant. Aucun compte console n'est créé sans cette ressource.
          </div>
        {:else}
          <div class="guide-block" style="margin-top:.75rem">
            <h4>Points de connexion</h4>
            <dl class="kv">
              <dt>MQTT TLS (mqtts)</dt>
              <dd>
                {#if endpoints.mqttUrl}
                  <div class="guide-connection">
                    <CopyValue value={endpoints.mqttUrl} label="MQTT TLS" />
                    <QrButton value={endpoints.mqttUrl} label="MQTT TLS" />
                  </div>
                {:else}
                  <span class="small muted">Adresse MQTT non publiée par l'API portail — utilisez les sorties de la ressource <code>messaging/broker</code>.</span>
                {/if}
              </dd>
              <dt>MQTT over WebSocket TLS (wss)</dt>
              <dd>
                {#if endpoints.mqttWebSocketUrl}
                  <div class="guide-connection">
                    <CopyValue value={endpoints.mqttWebSocketUrl} label="MQTT over WebSocket TLS" />
                    <QrButton value={endpoints.mqttWebSocketUrl} label="MQTT over WebSocket TLS" />
                  </div>
                {:else}
                  <span class="small muted">Adresse WebSocket non publiée par l'API portail.</span>
                {/if}
              </dd>
              <dt>AMQP 1.0</dt>
              <dd>
                {#if endpoints.amqpUrl}
                  <div class="guide-connection">
                    <CopyValue value={endpoints.amqpUrl} label="AMQP 1.0" />
                    <QrButton value={endpoints.amqpUrl} label="AMQP 1.0" />
                  </div>
                {:else}
                  <span class="small muted">Adresse AMQP non publiée par l'API portail.</span>
                {/if}
              </dd>
            </dl>
          </div>
          <div class="row" style="margin:.75rem 0">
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
                <dt>Console Artemis</dt>
                <dd>
                  <div class="guide-connection">
                    <CopyValue value={consoleEndpoint || brokerCredential.instance || ""} label="Console Artemis" />
                    {#if consoleEndpoint || brokerCredential.instance}<QrButton value={consoleEndpoint || brokerCredential.instance} label="Console Artemis" />{/if}
                  </div>
                </dd>
                <dt>Nom d'utilisateur</dt><dd><CopyValue value={brokerCredential.username || brokerMe.username || ""} label="Nom d'utilisateur" /></dd>
                <dt>Mot de passe</dt><dd><SecretReveal value={brokerCredential.password || ""} label="Mot de passe Message Broker" onhide={() => actions.clearBrokerCredential()} /></dd>
              </dl>
              <div class="row" style="margin-top:.5rem">
                <button class="btn btn-sm btn-primary" onclick={() => actions.copy(formatBrokerCopy(brokerCredential), "Identifiants Message Broker", true)}>Copier les identifiants</button>
              </div>
            </div>
          {/if}
          <div class="guide-block" style="margin-top:.75rem">
            <h4>Résumé des files et topics</h4>
            {#if brokerQueues.length || brokerTopics.length || brokerAddresses.length}
              <div class="grid cols-3">
                {#if brokerQueues.length}
                  <div>
                    <div class="small muted">Files</div>
                    <div class="stack" style="gap:4px">
                      {#each brokerQueues as queue (queue)}
                        <CopyValue value={String(queue)} label="File" />
                      {/each}
                    </div>
                  </div>
                {/if}
                {#if brokerTopics.length}
                  <div>
                    <div class="small muted">Topics</div>
                    <div class="stack" style="gap:4px">
                      {#each brokerTopics as topic (topic)}
                        <CopyValue value={String(topic)} label="Topic" />
                      {/each}
                    </div>
                  </div>
                {/if}
                {#if brokerAddresses.length}
                  <div>
                    <div class="small muted">Adresses</div>
                    <div class="stack" style="gap:4px">
                      {#each brokerAddresses as address (address)}
                        <CopyValue value={String(address)} label="Adresse" />
                      {/each}
                    </div>
                  </div>
                {/if}
              </div>
            {:else}
              <p class="small muted">Les files, topics et adresses utiles dépendent de la ressource <code>messaging/broker</code> du tenant et de vos ACL. La console d'administration brute n'est pas nécessaire pour un usage standard.</p>
            {/if}
          </div>
        {/if}
      {:else if !brokerError}
        <div class="empty">Accès Message Broker non chargé.</div>
      {/if}
    {/if}
    <ServiceGuide serviceId="broker" context={brokerGuideContext} />
  </div>
{/if}

<style>
  .broker-service-section { scroll-margin-top: 1rem; }
  .broker-service-section:focus { outline: var(--focus-ring); outline-offset: var(--focus-offset); }
</style>
