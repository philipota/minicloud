<script lang="ts">
  import { page } from "$app/state";
  import Icon from "#lib/components/Icon.svelte";
</script>

<svelte:head>
  <title>Erreur · ARP Cloud</title>
</svelte:head>

<section class="panel panel-pad mx-auto my-12 max-w-xl text-center">
  <div class="mx-auto mb-3 grid h-12 w-12 place-items-center rounded-full border border-line bg-raised text-danger">
    <Icon name="alert-triangle" size={22} />
  </div>
  <p class="eyebrow mb-1">Erreur {page.status || 404}</p>
  <h1 class="m-0 text-2xl tracking-tight">Page introuvable</h1>
  <p class="muted mx-auto mt-2 mb-5 max-w-md text-sm">
    {page.error?.message || "La ressource demandée n'existe pas ou n'est plus disponible."}
  </p>
  <div class="flex flex-wrap justify-center gap-2">
    <a class="btn btn-primary" href="/">Retour à la vue d'ensemble</a>
    <a class="btn btn-secondary" href="/services">Voir les services</a>
  </div>
</section>
