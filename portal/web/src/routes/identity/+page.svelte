<script lang="ts">
  import { onMount } from "svelte";
  import {
    apiFetch,
    errorMessage,
    type DirectoryGroup,
    type DirectoryListResponse,
    type DirectoryUser,
    type IdentityResponse,
  } from "#lib/api";
  import EmptyState from "#lib/components/EmptyState.svelte";
  import ErrorPanel from "#lib/components/ErrorPanel.svelte";
  import Icon from "#lib/components/Icon.svelte";
  import Skeleton from "#lib/components/Skeleton.svelte";
  import StatusBadge from "#lib/components/StatusBadge.svelte";

  let loading = $state(true);
  let refreshing = $state(false);
  let error = $state("");
  let identity = $state<IdentityResponse | null>(null);
  let users = $state<DirectoryUser[]>([]);
  let groups = $state<DirectoryGroup[]>([]);
  let directoryLoading = $state(false);
  let directoryError = $state("");
  let query = $state("");

  const isAdmin = $derived(identity?.role === "admin");
  const initials = $derived((identity?.user.name || identity?.user.username || "?").slice(0, 2).toUpperCase());
  const search = $derived(query.trim().toLowerCase());

  const filteredGroups = $derived.by(() => {
    if (!search) return groups;
    return groups.filter((group) =>
      [group.display_name, String(group.id), ...group.members.map((member) => `${member.id} ${member.display_name} ${member.email ?? ""}`)]
        .join(" ")
        .toLowerCase()
        .includes(search),
    );
  });

  const filteredUsers = $derived.by(() => {
    if (!search) return users;
    return users.filter((user) =>
      [user.id, user.display_name, user.email ?? "", ...user.groups.map((group) => group.display_name)]
        .join(" ")
        .toLowerCase()
        .includes(search),
    );
  });

  async function load() {
    if (refreshing) return;
    refreshing = true;
    directoryError = "";
    try {
      const result = await apiFetch<IdentityResponse>("/api/v1/identity");
      identity = result;
      error = "";
      if (result.role === "admin" && result.directory.configured) {
        directoryLoading = true;
        const [usersRes, groupsRes] = await Promise.allSettled([
          apiFetch<DirectoryListResponse<DirectoryUser>>("/api/v1/directory/users"),
          apiFetch<DirectoryListResponse<DirectoryGroup>>("/api/v1/directory/groups"),
        ]);
        if (usersRes.status === "fulfilled") users = usersRes.value.items ?? [];
        else directoryError = errorMessage(usersRes.reason, "Utilisateurs LLDAP indisponibles.");
        if (groupsRes.status === "fulfilled") groups = groupsRes.value.items ?? [];
        else directoryError = directoryError || errorMessage(groupsRes.reason, "Groupes LLDAP indisponibles.");
        directoryLoading = false;
      } else {
        users = [];
        groups = [];
      }
    } catch (err) {
      error = errorMessage(err, "Identité indisponible.");
    } finally {
      loading = false;
      refreshing = false;
    }
  }

  onMount(() => {
    void load();
  });
</script>

<div class="page-head">
  <div>
    <p class="eyebrow">Identité &amp; annuaire</p>
    <h1>Identité &amp; groupes</h1>
    <p class="muted">
      Équivalents identité centralisée et groupes du mini-cloud : <strong>Authelia</strong> pour l'identité, le SSO, les passkeys et le MFA,
      <strong>LLDAP</strong> pour l'annuaire LDAP et les groupes. Exposés en lecture seule via l'API Huma standardisée.
    </p>
  </div>
  <div class="head-actions">
    <a class="btn btn-secondary" href="/api/docs"><Icon name="code" /> API Swagger</a>
    <button type="button" class="btn btn-secondary" onclick={() => load()} disabled={refreshing} aria-busy={refreshing}>
      {#if refreshing}<span class="spinner" aria-hidden="true"></span>{:else}<Icon name="refresh" />{/if}
      Rafraîchir
    </button>
  </div>
</div>

{#if loading}
  <div class="detail-grid">
    <div class="panel panel-pad"><Skeleton className="h-5 w-48" /><div class="mt-4 space-y-3"><Skeleton className="h-14 w-full" /><Skeleton className="h-4 w-full" /><Skeleton className="h-4 w-2/3" /></div></div>
    <div class="panel panel-pad"><Skeleton className="h-5 w-40" /><div class="mt-4 space-y-3"><Skeleton className="h-4 w-full" /><Skeleton className="h-4 w-3/4" /></div></div>
  </div>
{:else if error}
  <ErrorPanel title="Identité indisponible" message={error} onretry={() => load()} />
{:else if identity}
  <div class="detail-grid">
    <section class="panel">
      <div class="panel-header">
        <div class="flex flex-wrap items-center gap-2">
          <h2>Fournisseur d'identité</h2>
          <span class="badge badge-accent">Identité centralisée</span>
        </div>
        <span class="meta mono">{identity.provider.name}</span>
      </div>
      <div class="panel-pad">
        <div class="flex flex-wrap items-center gap-3">
          <span class="avatar avatar-lg" aria-hidden="true">{initials}</span>
          <div class="min-w-0 flex-1">
            <h3 class="m-0 text-lg tracking-tight">{identity.user.name || identity.user.username}</h3>
            <p class="muted m-0 text-sm">{identity.user.username}{#if identity.user.email} · {identity.user.email}{/if}</p>
          </div>
          <StatusBadge
            tone={isAdmin ? "info" : "muted"}
            label={isAdmin ? "Administrateur" : "Utilisateur"}
            icon={isAdmin ? "shield" : "account"}
          />
        </div>
        <dl class="kv mt-4">
          <dt>Fournisseur</dt>
          <dd>{identity.provider.name} · OIDC PKCE</dd>
          <dt>Issuer OIDC</dt>
          <dd><code class="mono text-xs">{identity.provider.issuer}</code></dd>
          <dt>Méthodes</dt>
          <dd>
            {#if identity.provider.auth_methods?.length}
              <div class="flex flex-wrap gap-1.5">
                {#each identity.provider.auth_methods as method}<span class="tag">{method}</span>{/each}
              </div>
            {:else}
              <span class="muted">Non renseignées</span>
            {/if}
          </dd>
          <dt>Groupe admin</dt>
          <dd><span class="tag badge-accent">{identity.provider.admin_group}</span></dd>
          <dt>Mes groupes</dt>
          <dd>
            {#if identity.groups?.length}
              <div class="flex flex-wrap gap-1.5">
                {#each identity.groups as group}<span class="tag">{group}</span>{/each}
              </div>
            {:else}
              <span class="muted">Aucun groupe retourné</span>
            {/if}
          </dd>
        </dl>
        <div class="mt-4 flex flex-wrap gap-2">
          {#if identity.provider.passkeys_url}
            <a class="btn btn-primary btn-sm" href={identity.provider.passkeys_url} target="_blank" rel="noopener noreferrer">
              <Icon name="shield" /> Passkeys &amp; MFA <Icon name="external" size={13} />
            </a>
          {/if}
          {#if isAdmin && identity.directory.url}
            <a class="btn btn-secondary btn-sm" href={identity.directory.url} target="_blank" rel="noopener noreferrer">
              <Icon name="users" /> Ouvrir LLDAP <Icon name="external" size={13} />
            </a>
          {/if}
          <a class="btn btn-secondary btn-sm" href="/api/v1/identity" target="_blank" rel="noopener noreferrer">
            API identité <Icon name="external" size={13} />
          </a>
        </div>
      </div>
    </section>

    <section class="panel">
      <div class="panel-header">
        <div class="flex flex-wrap items-center gap-2">
          <h2>Annuaire &amp; groupes</h2>
          <span class="badge badge-accent">Équivalent AD group</span>
        </div>
        <Icon name="users" />
      </div>
      <div class="panel-pad">
        <dl class="kv">
          <dt>Annuaire</dt>
          <dd>{identity.directory.provider} · LDAP/LDAPS</dd>
          <dt>État API</dt>
          <dd>
            <StatusBadge
              tone={identity.directory.configured ? "ok" : "warn"}
              label={identity.directory.configured ? "Configuré" : "Non configuré"}
              icon={identity.directory.configured ? "check" : "alert-triangle"}
            />
          </dd>
          <dt>Mon rôle</dt>
          <dd>
            {#if isAdmin}
              Administrateur : accès en lecture à l'annuaire, aux logs et aux opérations.
            {:else}
              Utilisateur : lecture seule du portail, logs et opérations réservés aux admins.
            {/if}
          </dd>
          <dt>Gouvernance</dt>
          <dd>Les utilisateurs et groupes sont gérés dans LLDAP ; Authelia consomme l'annuaire en LDAPS et émet les groupes dans les jetons OIDC.</dd>
        </dl>
        {#if isAdmin && identity.directory.configured}
          <div class="mt-4 flex flex-wrap gap-2">
            <a class="btn btn-secondary btn-sm" href="/api/v1/directory/groups" target="_blank" rel="noopener noreferrer">
              API groupes <Icon name="external" size={13} />
            </a>
            <a class="btn btn-secondary btn-sm" href="/api/v1/directory/users" target="_blank" rel="noopener noreferrer">
              API utilisateurs <Icon name="external" size={13} />
            </a>
          </div>
        {/if}
      </div>
    </section>
  </div>

  {#if !isAdmin}
    <div class="alert alert-info mt-4">
      <Icon name="lock" />
      <span>L'annuaire détaillé des utilisateurs et groupes est réservé aux administrateurs. Vous pouvez consulter vos propres groupes ci-dessus et gérer vos passkeys/MFA dans Authelia.</span>
    </div>
  {:else}
    <section class="section mt-5" aria-label="Annuaire LLDAP">
      <div class="section-head">
        <div>
          <p class="eyebrow">Équivalent AD / groupes AD</p>
          <h2>Annuaire LLDAP</h2>
        </div>
        <span class="meta">{filteredUsers.length} utilisateur{filteredUsers.length > 1 ? "s" : ""} · {filteredGroups.length} groupe{filteredGroups.length > 1 ? "s" : ""}</span>
      </div>

      <div class="panel panel-pad mb-4">
        <div class="search-field">
          <Icon name="search" />
          <input
            class="input"
            type="search"
            bind:value={query}
            placeholder="Rechercher un utilisateur, un groupe, un email…"
            aria-label="Rechercher dans l'annuaire"
          />
        </div>
      </div>

      {#if directoryError}
        <ErrorPanel title="Annuaire LLDAP indisponible" message={directoryError} onretry={() => load()} />
      {:else if !identity.directory.configured}
        <div class="alert alert-warn">
          <Icon name="alert-triangle" />
          <span>Annuaire LLDAP non configuré côté portail (PORTAL_LLDAP_UPSTREAM_URL et secret admin requis).</span>
        </div>
      {:else if directoryLoading && users.length === 0 && groups.length === 0}
        <div class="service-grid">
          {#each Array(4) as _}
            <div class="service-card"><Skeleton className="h-5 w-32" /><Skeleton className="h-3 w-full" /><Skeleton className="h-3 w-2/3" /></div>
          {/each}
        </div>
      {:else}
        {#if filteredGroups.length === 0}
          <EmptyState icon="users" title="Aucun groupe trouvé" message="Aucun groupe LLDAP ne correspond à cette recherche." actionLabel={query ? "Effacer la recherche" : undefined} onaction={query ? () => (query = "") : undefined} />
        {:else}
          <div class="service-grid">
            {#each filteredGroups as group (group.id)}
              <article class="service-card">
                <header class="service-head">
                  <div>
                    <p class="eyebrow mb-1">Groupe LLDAP · #{group.id}</p>
                    <h3 class="m-0 text-base tracking-tight">{group.display_name}</h3>
                  </div>
                  {#if group.is_admin_group}
                    <StatusBadge tone="warn" label="Groupe admin portail" icon="lock" />
                  {/if}
                </header>
                <p class="meta m-0">{group.members.length} membre{group.members.length > 1 ? "s" : ""}</p>
                {#if group.members.length > 0}
                  <div class="flex flex-wrap gap-1.5">
                    {#each group.members as member (member.id)}
                      <span class="tag" title={member.email || member.id}>{member.display_name || member.id}</span>
                    {/each}
                  </div>
                {:else}
                  <span class="meta">Aucun membre</span>
                {/if}
              </article>
            {/each}
          </div>
        {/if}

        <div class="panel mt-4">
          <div class="panel-header">
            <h2>Utilisateurs</h2>
            <span class="meta">LDAP · lecture seule</span>
          </div>
          {#if filteredUsers.length === 0}
            <div class="panel-pad">
              <EmptyState icon="search" title="Aucun utilisateur trouvé" message="Aucun utilisateur LLDAP ne correspond à cette recherche." />
            </div>
          {:else}
            <div class="table-wrap rounded-none border-0">
              <table class="data-table">
                <thead>
                  <tr>
                    <th scope="col">Utilisateur</th>
                    <th scope="col">Email</th>
                    <th scope="col">Groupes</th>
                    <th scope="col">Rôle portail</th>
                  </tr>
                </thead>
                <tbody>
                  {#each filteredUsers as user (user.id)}
                    <tr>
                      <td>
                        <span class="font-semibold text-ink">{user.display_name || user.id}</span>
                        <div class="meta mono">{user.id}</div>
                      </td>
                      <td class="text-muted">{user.email || "—"}</td>
                      <td>
                        {#if user.groups?.length}
                          <div class="flex flex-wrap gap-1">
                            {#each user.groups as group}<span class="tag">{group.display_name}</span>{/each}
                          </div>
                        {:else}
                          <span class="meta">—</span>
                        {/if}
                      </td>
                      <td>
                        <StatusBadge tone={user.is_admin ? "info" : "muted"} label={user.is_admin ? "Administrateur" : "Utilisateur"} icon={user.is_admin ? "shield" : "account"} />
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {/if}
        </div>
      {/if}
    </section>
  {/if}
{/if}
