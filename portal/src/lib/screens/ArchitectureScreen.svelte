<script lang="ts">
  import Architecture from "../Architecture.svelte";
  import ScreenHeader from "../components/ScreenHeader.svelte";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const selectedNode = $derived((app.architecture?.nodes || []).find((n: any) => n.id === app.architectureSelectedId));
</script>

<ScreenHeader eyebrow="Ressources" title="Architecture" description="Vue logique et cloud des ressources de la souscription active." actionLabel="Ouvrir la ressource sélectionnée" onaction={() => selectedNode?.uid && actions.openResource(selectedNode.uid)} actionDisabled={!selectedNode?.uid} />

<Architecture
  graph={app.architecture}
  loading={app.architectureLoading}
  selectedId={app.architectureSelectedId}
  mode={app.architectureMode}
  onModeChange={(mode) => actions.setArchitectureMode(mode)}
  onSelect={(id) => actions.selectArchitectureNode(id)}
  onOpenResource={(uid) => actions.openResource(uid)}
  onOpenType={(provider, kind) => actions.navigate(`/resources?type=${encodeURIComponent(provider + "/" + kind)}`)}
  onOpenGroup={(project, group) => actions.openResourcesFiltered(project, group)}
  onRefresh={() => actions.loadArchitecture()}
/>
