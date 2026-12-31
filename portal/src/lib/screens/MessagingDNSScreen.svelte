<script lang="ts">
  import PageHeader from "../components/PageHeader.svelte";
  import SectionTabs from "../components/SectionTabs.svelte";
  import Tabs from "../components/Tabs.svelte";
  import StatusTag from "../components/StatusTag.svelte";
  import LoadingState from "../components/LoadingState.svelte";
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
  const activeTab = $derived(app.messagingTab === "dns" ? "dns" : "messaging");
  const tabs = [
    { id: "messaging", label: "Messagerie" },
    { id: "dns", label: "DNS" },
  ];
  function setTab(id: string) {
    if (actions.setMessagingTab) actions.setMessagingTab(id);
    else app.messagingTab = id;
  }
</script>

<PageHeader eyebrow="Plateforme" title="Messagerie & DNS" description="Surfaces de management HTTP de messagerie et DNS adossées aux adaptateurs injectables du serveur." actionLabel="Retour aux services MiniCloud" onaction={() => actions.navigate("/platform/services")} />

<SectionTabs items={[{"id": "platformServices", "label": "Services MiniCloud", "path": "/platform/services"}, {"id": "vpn", "label": "VPN", "path": "/vpn"}, {"id": "vault", "label": "Coffres & clés", "path": "/vault"}, {"id": "platformMessagingDNS", "label": "Messagerie & DNS", "path": "/platform/messaging-dns"}, {"id": "platformActivity", "label": "Activité", "path": "/platform/activity"}, {"id": "platformSettings", "label": "Réglages", "path": "/platform/settings"}]} active="platformMessagingDNS" onselect={(path) => actions.navigate(path)} />

<details class="info-disclosure mb-2">
  <summary>Limites et prérequis techniques (messagerie / DNS)</summary>
  <div class="alert mt-1" role="note">
    La messagerie expose ici le management HTTP (files, topics, subscriptions) et la messagerie HTTP via un broker/administrateur injecté côté serveur ; la passerelle AMQP 1.0/CBS wire n'est pas exposée par cette page et aucun backend par défaut n'est configuré par variable d'environnement. DNS expose un sous-ensemble zones/records via un backend injecté ; il n'est pas relié automatiquement aux ressources DNS MiniCloud. Sans adaptateur, les appels répondent 503.
  </div>
</details>

<Tabs {tabs} active={activeTab} onselect={setTab} />

{#if activeTab === "messaging"}
  <section class="panel panel-pad" aria-labelledby="messaging-title">
    <div class="section-head">
      <div><p class="eyebrow">Messagerie HTTP</p><h2 id="messaging-title">Files et topics</h2></div>
      <StatusTag status={queues.length || topics.length ? "active" : "pending"} label={`${queues.length} file(s) · ${topics.length} topic(s)`} />
    </div>
    <div class="field">
      <label for="sb-namespace">Namespace</label>
      <input id="sb-namespace" class="input mono" bind:value={app.messagingBrokerNamespace} placeholder="default" />
    </div>
    <div class="row mb-1 mt-1">
      <button class="btn" onclick={() => actions.loadMessaging("queues")}>Lister les files</button>
      <button class="btn" onclick={() => actions.loadMessaging("topics")}>Lister les topics</button>
    </div>
    <div class="panel panel-pad mb-2 mt-1">
      <p class="eyebrow">Créer une file</p>
      <div class="row">
        <input class="input flex-1" bind:value={queueName} placeholder="Nom de la file" aria-label="Nom de la file" />
        <button class="btn btn-primary" disabled={app.busy || !queueName.trim()} onclick={async () => { if (await actions.createMessagingQueue(queueName.trim())) queueName = ""; }}>Créer la file</button>
      </div>
    </div>
    {#if !queues.length}
      <div class="empty">Aucune file chargée (ou backend de messagerie non configuré → 503).</div>
    {:else}
      <div class="table-wrap"><table class="table table-cards">
        <thead><tr><th>File</th><th>Statut</th><th>Messages</th><th></th></tr></thead>
        <tbody>
          {#each queues as queue}
            <tr>
              <td data-label="File" class="mono small break">{queue.name}</td>
              <td data-label="Statut"><StatusTag status={queue.status || ""} label={queue.status || "—"} /></td>
              <td data-label="Messages">{queue.messageCount ?? 0}</td>
              <td data-label=""><div class="row justify-end"><button class="btn btn-danger btn-sm" onclick={() => actions.askConfirm("Supprimer la file", `Supprimer la file ${queue.name} ?`, () => actions.deleteMessagingQueue(queue.name))}>Supprimer</button></div></td>
            </tr>
          {/each}
        </tbody>
      </table></div>
    {/if}
    <div class="panel panel-pad mt-2">
      <p class="eyebrow">Créer un topic</p>
      <div class="row">
        <input class="input flex-1" bind:value={topicName} placeholder="Nom du topic" aria-label="Nom du topic" />
        <button class="btn btn-primary" disabled={app.busy || !topicName.trim()} onclick={async () => { if (await actions.createMessagingTopic(topicName.trim())) topicName = ""; }}>Créer le topic</button>
      </div>
    </div>
    {#if topics.length}
      <div class="table-wrap mt-1"><table class="table table-cards">
        <thead><tr><th>Topic</th><th>Statut</th><th>Messages</th><th></th></tr></thead>
        <tbody>
          {#each topics as topic}
            <tr>
              <td data-label="Topic" class="mono small break">{topic.name}</td>
              <td data-label="Statut"><StatusTag status={topic.status || ""} label={topic.status || "—"} /></td>
              <td data-label="Messages">{topic.messageCount ?? 0}</td>
              <td data-label=""><div class="actions-row justify-end">
                <button class="btn btn-sm" onclick={() => { subTopic = topic.name; actions.loadMessagingSubscriptions(topic.name); }}>Subscriptions</button>
                <button class="btn btn-danger btn-sm" onclick={() => actions.askConfirm("Supprimer le topic", `Supprimer le topic ${topic.name} ?`, () => actions.deleteMessagingTopic(topic.name))}>Supprimer</button>
              </div></td>
            </tr>
          {/each}
        </tbody>
      </table></div>
    {/if}
    <div class="panel panel-pad mt-2">
      <p class="eyebrow">Subscriptions par topic</p>
      <div class="row mb-1">
        <input class="input flex-1" bind:value={subTopic} placeholder="Topic" aria-label="Topic de la subscription" />
        <input class="input flex-1" bind:value={subName} placeholder="Subscription" aria-label="Nom de la subscription" />
        <button class="btn btn-primary" disabled={app.busy || !subTopic.trim() || !subName.trim()} onclick={async () => { if (await actions.createMessagingSubscription(subTopic.trim(), subName.trim())) subName = ""; }}>Créer</button>
      </div>
      {#if !app.messagingBrokerSubscriptions?.length}
        <div class="empty">Aucune subscription chargée.</div>
      {:else}
        <div class="stack gap-0">
          {#each app.messagingBrokerSubscriptions as sub}
            <div class="row justify-between"><span class="mono small break">{sub.name}</span><StatusTag status={sub.status || ""} label={sub.status || "—"} /></div>
          {/each}
        </div>
      {/if}
    </div>
  </section>
{:else}
  <section class="panel panel-pad" aria-labelledby="dns-title">
    <div class="section-head">
      <div><p class="eyebrow">Gestion DNS</p><h2 id="dns-title">Zones et enregistrements</h2></div>
      <StatusTag status={zones.length ? "active" : "pending"} label={`${zones.length} zone(s)`} />
    </div>
    <div class="grid cols-2">
      <div class="field"><label for="dns-sub">Subscription</label><input id="dns-sub" class="input mono" bind:value={app.dnsSubscription} placeholder="default" /></div>
      <div class="field"><label for="dns-group">Resource group</label><input id="dns-group" class="input mono" bind:value={app.dnsGroup} placeholder="default" /></div>
    </div>
    <div class="row mb-1 mt-1">
      <button class="btn" onclick={() => actions.loadDNSZones()}>Lister les zones</button>
      <span class="small muted">api-version 2023-07-01</span>
    </div>
    <div class="panel panel-pad mb-2 mt-1">
      <p class="eyebrow">Créer une zone</p>
      <div class="row">
        <input class="input flex-1" bind:value={zoneName} placeholder="example.com" aria-label="Nom de la zone DNS" />
        <button class="btn btn-primary" disabled={app.busy || !zoneName.trim()} onclick={async () => { if (await actions.createDNSZone(zoneName.trim())) zoneName = ""; }}>Créer la zone</button>
      </div>
    </div>
    {#if !zones.length}
      <div class="empty">Aucune zone chargée (ou backend DNS non configuré → 503).</div>
    {:else}
      <div class="table-wrap"><table class="table table-cards">
        <thead><tr><th>Zone</th><th>Location</th><th>ETag</th><th></th></tr></thead>
        <tbody>
          {#each zones as zone}
            <tr>
              <td data-label="Zone" class="mono small break">{zone.name}</td>
              <td data-label="Location" class="small">{zone.location || "—"}</td>
              <td data-label="ETag" class="mono small break">{zone.etag || "—"}</td>
              <td data-label=""><div class="actions-row justify-end">
                <button class="btn btn-sm" onclick={() => { recordZone = zone.name; actions.loadDNSRecords(zone.name); }}>Records</button>
                <button class="btn btn-danger btn-sm" onclick={() => actions.askConfirm("Supprimer la zone", `Supprimer la zone ${zone.name} ?`, () => actions.deleteDNSZone(zone.name))}>Supprimer</button>
              </div></td>
            </tr>
          {/each}
        </tbody>
      </table></div>
    {/if}
    <div class="panel panel-pad mt-2">
      <p class="eyebrow">Enregistrement DNS</p>
      <div class="grid cols-2">
        <div class="field"><label for="dns-zone">Zone</label><input id="dns-zone" class="input mono" bind:value={recordZone} placeholder="example.com" /></div>
        <div class="field"><label for="dns-name">Nom</label><input id="dns-name" class="input mono" bind:value={recordName} placeholder="www" /></div>
        <div class="field"><label for="dns-type">Type</label><select id="dns-type" class="input" bind:value={recordType}><option>A</option><option>AAAA</option><option>CNAME</option><option>TXT</option></select></div>
        <div class="field"><label for="dns-ttl">TTL</label><input id="dns-ttl" class="input" type="number" bind:value={recordTtl} /></div>
      </div>
      <div class="field"><label for="dns-value">Valeur</label><input id="dns-value" class="input mono" bind:value={recordValue} placeholder="192.0.2.10" /></div>
      <div class="row mt-1">
        <button class="btn btn-primary" disabled={app.busy || !recordZone.trim() || !recordName.trim() || !recordValue.trim()} onclick={() => actions.putDNSRecord(recordZone.trim(), recordName.trim(), recordType, Number(recordTtl) || 300, recordValue.trim())}>Enregistrer</button>
        <button class="btn" onclick={() => recordZone.trim() && actions.loadDNSRecords(recordZone.trim())}>Lister les records</button>
      </div>
    </div>
    {#if records.length}
      <div class="table-wrap mt-1"><table class="table table-cards">
        <thead><tr><th>Nom</th><th>Type</th><th>TTL</th><th></th></tr></thead>
        <tbody>
          {#each records as rec}
            <tr>
              <td data-label="Nom" class="mono small break">{rec.name}</td>
              <td data-label="Type" class="mono small">{rec.type}</td>
              <td data-label="TTL">{rec.properties?.TTL ?? "—"}</td>
              <td data-label=""><div class="row justify-end"><button class="btn btn-danger btn-sm" onclick={() => actions.askConfirm("Supprimer l'enregistrement", `Supprimer ${rec.name} de la zone ${app.dnsZone} ?`, () => actions.deleteDNSRecord(app.dnsZone, rec.name, String(rec.type || "").split("/").pop() || "A"))}>Supprimer</button></div></td>
            </tr>
          {/each}
        </tbody>
      </table></div>
    {/if}
  </section>
{/if}
{#if app.sectionLoading?.messaging || app.sectionLoading?.dns}
  <LoadingState label="Chargement…" compact />
{/if}
