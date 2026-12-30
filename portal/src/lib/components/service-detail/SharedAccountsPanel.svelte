<script lang="ts">
  import Pagination from "../Pagination.svelte";
  let { ctrl, service }: { ctrl: any; service: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const selectedId = $derived(service?.id || "");
  const selectedAccounts = $derived((app.sharedAccounts && selectedId ? app.sharedAccounts[selectedId] : []) || []);
  const selectedAccountsPage = $derived(app.sharedAccountsPages?.[selectedId] || null);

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
</script>

{#if selectedId}
  <div class="panel panel-pad" style="margin-top:1rem">
    <div class="section-head">
      <div><p class="eyebrow">Registre automatique</p><h3>Comptes {service?.name || selectedId}</h3></div>
      <span class="tag">{selectedAccounts.length}</span>
    </div>
    {#if !selectedAccounts.length}
      <div class="empty">Aucun compte visible pour ce service.</div>
    {:else}
      <div class="table-wrap"><table class="table">
        <thead><tr><th>Principal</th><th>Identifiant externe</th><th>État</th><th>Dernière synchro</th></tr></thead>
        <tbody>
          {#each selectedAccounts as account}
            <tr>
              <td class="mono small">{account.principalUid || "—"}</td>
              <td class="mono small break">{account.externalId || "—"}</td>
              <td><span class={`tag ${accountStatusClass(account.status)}`}>{account.status || "Inconnu"}</span>{#if account.lastError}<div class="small muted">{account.lastError}</div>{/if}</td>
              <td class="small muted">{formatDate(account.lastSyncedAt)}</td>
            </tr>
          {/each}
        </tbody>
      </table></div>
      <Pagination page={1} pageSize={selectedAccountsPage?.limit ?? 10} loaded={selectedAccounts.length} total={selectedAccountsPage?.total ?? selectedAccounts.length} hasMore={!!selectedAccountsPage?.hasMore} loading={!!app.sectionLoading?.platform} label="comptes" onloadmore={() => actions.loadMoreSharedAccounts(selectedId)} />
    {/if}
  </div>
{/if}
