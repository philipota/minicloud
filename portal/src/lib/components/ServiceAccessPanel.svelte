<script lang="ts">
  import { untrack } from "svelte";
  import StatusTag from "./StatusTag.svelte";
  import LoadingState from "./LoadingState.svelte";
  import { SHARED_SERVICE_ORDER, SHARED_SERVICE_SHORT_LABELS, navigateServiceTarget, serviceAccessAllowed, serviceAccessTarget, serviceAdminAllowed, serviceAdminTarget } from "../serviceAccess";
  let { ctrl, service = "", resource = undefined }: { ctrl: any; service?: string; resource?: any } = $props();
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
          target: svc.id === "broker" && !serviceAdminAllowed(app, "broker")
            ? { kind: "route" as const, route: "/platform/services?service=broker", label: "Gérer mon accès" }
            : serviceAccessTarget(svc, app, resource),
          adminTarget: serviceAdminTarget(app, svc.id),
        };
      });
  });
  function shortName(svc: any) {
    return SHARED_SERVICE_SHORT_LABELS[svc.id] || svc.name || svc.id;
  }
</script>

{#if app.me?.kind === "user"}
  <section class="panel panel-pad service-access-panel mb-2">
    <div class="section-head">
      <div>
        <p class="eyebrow">Accès direct</p>
        <h2>{service ? `Accès à ${shortName(services[0]?.svc || { id: service })}` : "Accès aux services"}</h2>
      </div>
      <button class="btn btn-sm" onclick={() => actions.navigate("/platform/services")}>Tous les services</button>
    </div>
    {#if !services.length}
      <LoadingState label="Chargement des services…" compact />
    {:else}
      <div class="service-access-grid">
        {#each services as item (item.svc.id)}
          <article class="service-access-card">
            <div class="service-access-head">
              <strong>{item.svc.name || item.svc.id}</strong>
              <StatusTag status={item.allowed ? "active" : "required"} label={item.allowed ? "Accès autorisé" : "Permission requise"} />
            </div>
            <p class="small muted">{item.svc.description || ""}</p>
            {#if item.allowed && item.target.kind === "link"}
              <a class="btn btn-primary btn-sm" href={item.target.href} target="_blank" rel="noopener noreferrer">{item.target.label}</a>
            {:else if item.allowed && item.target.kind === "route"}
              <button class="btn btn-primary btn-sm" onclick={() => navigateServiceTarget(actions, item.target)}>{item.target.label}</button>
            {:else if item.allowed}
              <span class="small muted">{item.target.label}</span>
            {:else}
              <span class="small muted">Droits requis pour ce service.</span>
            {/if}
            {#if item.adminTarget?.kind === "link"}
              <a class="btn btn-sm" href={item.adminTarget.href} target="_blank" rel="noopener noreferrer">{item.adminTarget.label}</a>
            {/if}
          </article>
        {/each}
      </div>
    {/if}
  </section>
{/if}
