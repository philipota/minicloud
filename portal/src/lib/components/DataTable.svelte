<script lang="ts">
  let { columns, rows, onrowclick }: {
    columns: string[];
    rows: (string | number | null | undefined)[][];
    onrowclick?: (index: number) => void;
  } = $props();
</script>

<div class="table-wrap">
  <table class="table">
    <thead><tr>{#each columns as column}<th>{column}</th>{/each}</tr></thead>
    <tbody>
      {#each rows as row, i}
        <tr onclick={() => onrowclick?.(i)} class={onrowclick ? "clickable" : ""}>
          {#each row as cell}<td>{cell ?? "—"}</td>{/each}
        </tr>
      {/each}
    </tbody>
  </table>
</div>
