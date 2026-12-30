<script lang="ts">
  import { untrack } from "svelte";
  import { SHARED_SERVICE_ORDER, SHARED_SERVICE_SHORT_LABELS, serviceAccessAllowed, serviceAccessTarget } from "../serviceAccess";
  let { ctrl, service = "" }: { ctrl: any; service?: string } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);

  $effect(() => {
    const sid = service;
    untrack(() => { void actions.ensureServiceAccess?.(sid); });
  });

  function accessFor(id: string) {
    return (app.sharedAccess || []).find((access: any) => access.serviceId === id);
  }
  const services = $derived.by(() => {
    const ids = service ? [service] : SHARED_SERVICE_ORDER;
    return ids
      .map((id) => (app.platformServices || []).find((svc: any) => svc.id === id))
      .filter(Boolean)
      .map((svc: any) => {
        const access = accessFor(svc.id);
        return {
          svc,
          access,
          allowed: serviceAccessAllowed(access),
          target: serviceAccessTarget(svc, app),
        };
      });
  });
  function shortName(svc: any) {
    return SHARED_SERVICE_SHORT_LABELS[svc.id] || svc.name || svc.id;
  }
</script>

{#if app.me?.kind === "user"}
  <section class="panel panel-pad service-access-panel" style="margin-bottom:1rem">
    <div class="section-head">
      <div>
        <p class="eyebrow">Accès direct</p>
        <h2>{service ? `Accès à ${shortName(services[0]?.svc || { id: service })}` : "Accès aux services"}</h2>
      </div>
      <button class="btn btn-sm" onclick={() => actions.navigate("/platform/services")}>Tous les services</button>
    </div>
    {#if !services.length}
      <p class="small muted">Chargement des services…</p>
    {:else}
      <div class="service-access-grid">
        {#each services as item}
          <article class="service-access-card">
            <div class="service-access-head">
              <strong>{item.svc.name || item.svc.id}</strong>
              <span class={`tag ${item.allowed ? "ok" : "warn"}`}>{item.allowed ? "Accès autorisé" : "Permission requise"}</span>
            </div>
            <p class="small muted">{item.svc.description || ""}</p>
            {#if item.allowed && item.target.kind === "link"}
              <a class="btn btn-primary btn-sm" href={item.target.href} target="_blank" rel="noopener noreferrer">{item.target.label}</a>
            {:else if item.allowed && item.target.kind === "route"}
              <button class="btn btn-primary btn-sm" onclick={() => actions.navigate(item.target.route)}>{item.target.label}</button>
            {:else if item.allowed}
              <span class="small muted">{item.target.label}</span>
            {:else}
              <span class="small muted">Droits requis pour ce service.</span>
            {/if}
          </article>
        {/each}
      </div>
    {/if}
  </section>
{/if}
