<script lang="ts">
  let { title, description = "Écran en cours de migration." }: { title: string; description?: string } = $props();
</script>
<div class="panel panel-pad"><h2>{title}</h2><p class="muted">{description}</p></div>
