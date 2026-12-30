<script lang="ts">
  import ScreenHeader from "../components/ScreenHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  let queueName = $state("");
  let topicName = $state("");
  let subTopic = $state("");
  let subName = $state("");
  let zoneName = $state("");
  let recordZone = $state("");
  let recordName = $state("");
  let recordType = $state("A");
  let recordTtl = $state(300);
  let recordValue = $state("");
  const queues = $derived(app.messagingBrokerQueues || []);
  const topics = $derived(app.messagingBrokerTopics || []);
  const zones = $derived(app.dnsZones || []);
  const records = $derived(app.dnsRecords || []);
  function errorClass(status: string) {
    const s = String(status || "").toLowerCase();
    if (s === "active" || s === "ok") return "ok";
    if (s === "failed" || s === "disabled") return "danger";
    return "warn";
  }
</script>

<ScreenHeader eyebrow="Plateforme" title="Messagerie & DNS" description="Surfaces de management HTTP de messagerie et DNS adossées aux adaptateurs injectables du serveur." actionLabel="Retour aux services MiniCloud" onaction={() => actions.navigate("/platform/services")} />

<SectionTabs items={[{"id": "platformServices", "label": "Services MiniCloud", "path": "/platform/services"}, {"id": "vpn", "label": "VPN", "path": "/vpn"}, {"id": "vault", "label": "Coffre", "path": "/vault"}, {"id": "platformMessagingDNS", "label": "Messagerie & DNS", "path": "/platform/messaging-dns"}, {"id": "platformActivity", "label": "Activité", "path": "/platform/activity"}, {"id": "platformSettings", "label": "Réglages", "path": "/platform/settings"}]} active="platformMessagingDNS" onselect={(path) => actions.navigate(path)} />

<details class="info-disclosure" style="margin-bottom:1rem">
  <summary>Limites et prérequis techniques (messagerie / DNS)</summary>
  <div class="alert" role="note" style="margin-top:.5rem">
    La messagerie expose ici le management HTTP (files, topics, subscriptions) et la messagerie HTTP via un broker/administrateur injecté côté serveur ; la passerelle AMQP 1.0/CBS wire n'est pas exposée par cette page et aucun backend par défaut n'est configuré par variable d'environnement. DNS expose un sous-ensemble zones/records via un backend injecté ; il n'est pas relié automatiquement aux ressources DNS MiniCloud. Sans adaptateur, les appels répondent 503.
  </div>
</details>

<div class="grid cols-2">
  <section class="panel panel-pad">
    <div class="section-head">
      <div><p class="eyebrow">Messagerie HTTP</p><h2>Files et topics</h2></div>
      <span class="tag">{queues.length} file(s) · {topics.length} topic(s)</span>
    </div>
    <div class="field">
      <label for="sb-namespace">Namespace</label>
      <input id="sb-namespace" class="input mono" bind:value={app.messagingBrokerNamespace} placeholder="default" />
    </div>
    <div class="row" style="margin-bottom:.75rem">
      <button class="btn" onclick={() => actions.loadMessaging("queues")}>Lister les files</button>
      <button class="btn" onclick={() => actions.loadMessaging("topics")}>Lister les topics</button>
    </div>
    <div class="panel panel-pad" style="margin-bottom:1rem">
      <p class="eyebrow">Créer une file</p>
      <div class="row">
        <input class="input" bind:value={queueName} placeholder="Nom de la file" aria-label="Nom de la file" />
        <button class="btn btn-primary" disabled={app.busy || !queueName.trim()} onclick={async () => { if (await actions.createMessagingQueue(queueName.trim())) queueName = ""; }}>Créer la file</button>
      </div>
    </div>
    {#if !queues.length}
      <div class="empty">Aucune file chargée (ou backend de messagerie non configuré → 503).</div>
    {:else}
      <div class="table-wrap"><table class="table">
        <thead><tr><th>File</th><th>Statut</th><th>Messages</th><th></th></tr></thead>
        <tbody>
          {#each queues as queue}
            <tr>
              <td class="mono small">{queue.name}</td>
              <td><span class={`tag ${errorClass(queue.status)}`}>{queue.status || "—"}</span></td>
              <td>{queue.messageCount ?? 0}</td>
              <td><button class="btn btn-danger btn-sm" onclick={() => actions.askConfirm("Supprimer la file", `Supprimer la file ${queue.name} ?`, () => actions.deleteMessagingQueue(queue.name))}>Supprimer</button></td>
            </tr>
          {/each}
        </tbody>
      </table></div>
    {/if}
    <div class="panel panel-pad" style="margin-top:1rem">
      <p class="eyebrow">Créer un topic</p>
      <div class="row">
        <input class="input" bind:value={topicName} placeholder="Nom du topic" aria-label="Nom du topic" />
        <button class="btn btn-primary" disabled={app.busy || !topicName.trim()} onclick={async () => { if (await actions.createMessagingTopic(topicName.trim())) topicName = ""; }}>Créer le topic</button>
      </div>
    </div>
    {#if topics.length}
      <div class="table-wrap" style="margin-top:.75rem"><table class="table">
        <thead><tr><th>Topic</th><th>Statut</th><th>Messages</th><th></th></tr></thead>
        <tbody>
          {#each topics as topic}
            <tr>
              <td class="mono small">{topic.name}</td>
              <td><span class={`tag ${errorClass(topic.status)}`}>{topic.status || "—"}</span></td>
              <td>{topic.messageCount ?? 0}</td>
              <td class="actions-row">
                <button class="btn btn-sm" onclick={() => { subTopic = topic.name; actions.loadMessagingSubscriptions(topic.name); }}>Subscriptions</button>
                <button class="btn btn-danger btn-sm" onclick={() => actions.askConfirm("Supprimer le topic", `Supprimer le topic ${topic.name} ?`, () => actions.deleteMessagingTopic(topic.name))}>Supprimer</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table></div>
    {/if}
    <div class="panel panel-pad" style="margin-top:1rem">
      <p class="eyebrow">Subscriptions par topic</p>
      <div class="row" style="margin-bottom:.5rem">
        <input class="input" bind:value={subTopic} placeholder="Topic" aria-label="Topic de la subscription" />
        <input class="input" bind:value={subName} placeholder="Subscription" aria-label="Nom de la subscription" />
        <button class="btn btn-primary" disabled={app.busy || !subTopic.trim() || !subName.trim()} onclick={async () => { if (await actions.createMessagingSubscription(subTopic.trim(), subName.trim())) subName = ""; }}>Créer</button>
      </div>
      {#if !app.messagingBrokerSubscriptions?.length}
        <div class="empty">Aucune subscription chargée.</div>
      {:else}
        <div class="stack" style="gap:4px">
          {#each app.messagingBrokerSubscriptions as sub}
            <div class="row" style="justify-content:space-between"><span class="mono small">{sub.name}</span><span class="tag">{sub.status || "—"}</span></div>
          {/each}
        </div>
      {/if}
    </div>
  </section>

  <section class="panel panel-pad">
    <div class="section-head">
      <div><p class="eyebrow">Gestion DNS</p><h2>Zones et enregistrements</h2></div>
      <span class="tag">{zones.length} zone(s)</span>
    </div>
    <div class="grid cols-2">
      <div class="field"><label for="dns-sub">Subscription</label><input id="dns-sub" class="input mono" bind:value={app.dnsSubscription} placeholder="default" /></div>
      <div class="field"><label for="dns-group">Resource group</label><input id="dns-group" class="input mono" bind:value={app.dnsGroup} placeholder="default" /></div>
    </div>
    <div class="row" style="margin-bottom:.75rem">
      <button class="btn" onclick={() => actions.loadDNSZones()}>Lister les zones</button>
      <span class="small muted">api-version 2023-07-01</span>
    </div>
    <div class="panel panel-pad" style="margin-bottom:1rem">
      <p class="eyebrow">Créer une zone</p>
      <div class="row">
        <input class="input" bind:value={zoneName} placeholder="example.com" aria-label="Nom de la zone DNS" />
        <button class="btn btn-primary" disabled={app.busy || !zoneName.trim()} onclick={async () => { if (await actions.createDNSZone(zoneName.trim())) zoneName = ""; }}>Créer la zone</button>
      </div>
    </div>
    {#if !zones.length}
      <div class="empty">Aucune zone chargée (ou backend DNS non configuré → 503).</div>
    {:else}
      <div class="table-wrap"><table class="table">
        <thead><tr><th>Zone</th><th>Location</th><th>ETag</th><th></th></tr></thead>
        <tbody>
          {#each zones as zone}
            <tr>
              <td class="mono small">{zone.name}</td>
              <td class="small">{zone.location || "—"}</td>
              <td class="mono small break">{zone.etag || "—"}</td>
              <td class="actions-row">
                <button class="btn btn-sm" onclick={() => { recordZone = zone.name; actions.loadDNSRecords(zone.name); }}>Records</button>
                <button class="btn btn-danger btn-sm" onclick={() => actions.askConfirm("Supprimer la zone", `Supprimer la zone ${zone.name} ?`, () => actions.deleteDNSZone(zone.name))}>Supprimer</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table></div>
    {/if}
    <div class="panel panel-pad" style="margin-top:1rem">
      <p class="eyebrow">Enregistrement DNS</p>
      <div class="grid cols-2">
        <div class="field"><label for="dns-zone">Zone</label><input id="dns-zone" class="input mono" bind:value={recordZone} placeholder="example.com" /></div>
        <div class="field"><label for="dns-name">Nom</label><input id="dns-name" class="input mono" bind:value={recordName} placeholder="www" /></div>
        <div class="field"><label for="dns-type">Type</label><select id="dns-type" class="input" bind:value={recordType}><option>A</option><option>AAAA</option><option>CNAME</option><option>TXT</option></select></div>
        <div class="field"><label for="dns-ttl">TTL</label><input id="dns-ttl" class="input" type="number" bind:value={recordTtl} /></div>
      </div>
      <div class="field"><label for="dns-value">Valeur</label><input id="dns-value" class="input mono" bind:value={recordValue} placeholder="192.0.2.10" /></div>
      <div class="row">
        <button class="btn btn-primary" disabled={app.busy || !recordZone.trim() || !recordName.trim() || !recordValue.trim()} onclick={() => actions.putDNSRecord(recordZone.trim(), recordName.trim(), recordType, Number(recordTtl) || 300, recordValue.trim())}>Enregistrer</button>
        <button class="btn" onclick={() => recordZone.trim() && actions.loadDNSRecords(recordZone.trim())}>Lister les records</button>
      </div>
    </div>
    {#if records.length}
      <div class="table-wrap" style="margin-top:.75rem"><table class="table">
        <thead><tr><th>Nom</th><th>Type</th><th>TTL</th><th></th></tr></thead>
        <tbody>
          {#each records as rec}
            <tr>
              <td class="mono small">{rec.name}</td>
              <td class="mono small">{rec.type}</td>
              <td>{rec.properties?.TTL ?? "—"}</td>
              <td><button class="btn btn-danger btn-sm" onclick={() => actions.askConfirm("Supprimer l'enregistrement", `Supprimer ${rec.name} de la zone ${app.dnsZone} ?`, () => actions.deleteDNSRecord(app.dnsZone, rec.name, String(rec.type || "").split("/").pop() || "A"))}>Supprimer</button></td>
            </tr>
          {/each}
        </tbody>
      </table></div>
    {/if}
  </section>
</div>
