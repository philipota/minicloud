<script lang="ts">
  import CopyValue from "./CopyValue.svelte";
  import QrButton from "./QrButton.svelte";
  import { serviceGuide, type ServiceGuideContext } from "../serviceGuides";
  import { isAbsoluteResolvedUrl } from "../urlSafety";

  let {
    serviceId,
    context = {},
  }: {
    serviceId: string;
    context?: ServiceGuideContext;
  } = $props();

  const uid = $props.id();
  const headingId = `service-guide-title-${uid}`;
  const guide = $derived(serviceGuide(serviceId, context));
</script>

<section class="service-guide panel panel-pad" aria-labelledby={headingId} style="margin-top:1rem">
  <div class="section-head">
    <div>
      <p class="eyebrow">Guide d'utilisation</p>
      <h3 id={headingId}>{guide.title}</h3>
    </div>
  </div>
  <p class="small muted">{guide.intro}</p>

  {#if guide.prerequisites.length}
    <div class="guide-block">
      <h4>Prérequis</h4>
      <ul class="guide-list small">
        {#each guide.prerequisites as item (item)}<li>{item}</li>{/each}
      </ul>
    </div>
  {/if}

  {#if guide.connections.length}
    <div class="guide-block">
      <h4>Points de connexion</h4>
      <dl class="kv">
        {#each guide.connections as item (item.label)}
          <dt>{item.label}</dt>
          <dd>
            <div class="guide-connection">
              <CopyValue value={item.value} label={item.label} />
              {#if item.qr !== false && isAbsoluteResolvedUrl(item.value)}<QrButton value={item.value} label={item.label} />{/if}
            </div>
            {#if item.hint}<div class="small muted">{item.hint}</div>{/if}
          </dd>
        {/each}
      </dl>
    </div>
  {/if}

  {#if guide.clients.length}
    <div class="guide-block">
      <h4>Applications clientes</h4>
      <div class="guide-clients">
        {#each guide.clients as client (client.name)}
          <article class="guide-client">
            <div class="row justify-between items-center">
              <strong>{client.name}</strong>
              <span class="tag">{client.platform}</span>
            </div>
            <ol class="guide-list small">
              {#each client.steps as step (step)}<li>{step}</li>{/each}
            </ol>
          </article>
        {/each}
      </div>
    </div>
  {/if}

  {#if guide.commands.length}
    <div class="guide-block">
      <h4>Exemples de commandes</h4>
      <div class="stack" style="gap:8px">
        {#each guide.commands as command (command.label)}
          <div class="guide-command">
            <div class="row justify-between items-center">
              <strong class="small">{command.label}</strong>
              <CopyValue value={command.command} label={command.label} showValue={false} />
            </div>
            <pre class="log mono small" style="margin:.4rem 0 0;white-space:pre-wrap">{command.command}</pre>
            {#if command.note}<div class="small muted">{command.note}</div>{/if}
          </div>
        {/each}
      </div>
    </div>
  {/if}

  {#if guide.security.length}
    <div class="guide-block">
      <h4>Rappels de sécurité</h4>
      <div class="alert" role="note">
        <ul class="guide-list small" style="margin:0">
          {#each guide.security as item (item)}<li>{item}</li>{/each}
        </ul>
      </div>
    </div>
  {/if}

  <p class="small muted" style="margin-top:.75rem">{guide.rights}</p>
</section>
