<script lang="ts">
  import Pagination from "../Pagination.svelte";
  import SecretReveal from "../SecretReveal.svelte";
  import { buildMeetCreatePayload, buildMeetEditDraft, buildMeetPatchPayload } from "../../platformSurfaces";
  import { MEET_MEETINGS_SECTION_ID } from "../../serviceAccess";
  let { ctrl, service }: { ctrl: any; service: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const selectedAccess = $derived((app.sharedAccess || []).find((a: any) => a.serviceId === service?.id));
  const meetings = $derived(app.sharedMeetings || []);
  const PASSWORD_FIELD = "password";
  let meetingTitle = $state("");
  let meetingLobby = $state(true);
  let meetingPassword = $state("");
  let meetingExpiresInMinutes = $state(60);
  let meetingMaxParticipants = $state("");
  let meetingFormError = $state("");
  let meetingEditTitle = $state("");
  let meetingEditLobby = $state(true);
  let meetingEditPassword = $state("");
  let meetingEditClearPassword = $state(false);
  let meetingEditExpiresInMinutes = $state<any>("");
  let meetingEditExpiryEdited = $state(false);
  let meetingEditError = $state("");

  $effect(() => {
    const m = app.selectedMeeting;
    meetingEditTitle = m?.title || "";
    meetingEditLobby = !!m?.lobby;
    meetingEditPassword = "";
    meetingEditClearPassword = false;
    meetingEditExpiresInMinutes = "";
    meetingEditExpiryEdited = false;
    meetingEditError = "";
  });

  async function createMeeting() {
    const draft = {
      title: meetingTitle,
      lobby: meetingLobby,
      [PASSWORD_FIELD]: meetingPassword,
      expiresInMinutes: meetingExpiresInMinutes,
      maxParticipants: meetingMaxParticipants,
    };
    const validation = buildMeetCreatePayload(draft);
    if (validation.error) { meetingFormError = validation.error; return; }
    meetingFormError = "";
    const out = await actions.createSharedMeeting(draft);
    if (!out) { meetingFormError = app.error || "Création de la réunion impossible."; return; }
    meetingTitle = "";
    meetingLobby = true;
    meetingPassword = "";
    meetingExpiresInMinutes = 60;
    meetingMaxParticipants = "";
  }
  async function saveMeetingEdit() {
    const uid = app.selectedMeeting?.uid;
    if (!uid) return;
    const draft = buildMeetEditDraft({
      title: meetingEditTitle,
      lobby: meetingEditLobby,
      [PASSWORD_FIELD]: meetingEditPassword,
      clearPassword: meetingEditClearPassword,
      expiresInMinutes: meetingEditExpiresInMinutes,
      expiryEdited: meetingEditExpiryEdited,
    });
    const validation = buildMeetPatchPayload(draft);
    if (validation.error) { meetingEditError = validation.error; return; }
    meetingEditError = "";
    const out = await actions.updateSharedMeeting(uid, draft);
    if (!out) { meetingEditError = app.error || "Mise à jour de la réunion impossible."; return; }
    meetingEditPassword = "";
    meetingEditClearPassword = false;
    meetingEditExpiresInMinutes = "";
    meetingEditExpiryEdited = false;
  }
  function formatDate(value: string) {
    if (!value) return "—";
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString("fr-FR");
  }
</script>

{#if service?.id === "meet"}
  <div id={MEET_MEETINGS_SECTION_ID} class="panel panel-pad meet-meetings-section" role="region" aria-labelledby="meet-meetings-title" tabindex="-1" style="margin-top:1rem">
    <div class="section-head">
      <div><p class="eyebrow">MiniCloud Meet</p><h3 id="meet-meetings-title">Réunions</h3></div>
      <span class="tag">{meetings.length}</span>
    </div>
    {#if selectedAccess?.canCreate}
      <div class="panel panel-pad" style="margin-bottom:.75rem">
        <p class="eyebrow">Nouvelle réunion</p>
        <div class="grid cols-2">
          <div class="field"><label for="meet-create-title">Titre de la réunion</label><input id="meet-create-title" class="input" bind:value={meetingTitle} placeholder="Titre de la réunion" aria-label="Titre de la réunion" maxlength="255" /></div>
          <div class="field"><label for="meet-create-expires">Durée (minutes, 5 à 480)</label><input id="meet-create-expires" class="input" type="number" min="5" max="480" bind:value={meetingExpiresInMinutes} aria-label="Durée de la réunion en minutes" /></div>
          <div class="field"><label for="meet-create-password">Mot de passe (optionnel)</label><input id="meet-create-password" class="input" type="password" autocomplete="new-password" bind:value={meetingPassword} placeholder="Aucun si vide" aria-label="Mot de passe de la réunion" maxlength="256" /></div>
          <div class="field"><label for="meet-create-max">Participants max (optionnel)</label><input id="meet-create-max" class="input" type="number" min="1" bind:value={meetingMaxParticipants} placeholder="Quota par défaut" aria-label="Nombre maximal de participants" /></div>
          <label class="row" style="gap:6px"><input type="checkbox" bind:checked={meetingLobby} /> Lobby activé (les invités attendent l'acceptation du modérateur)</label>
        </div>
        {#if meetingFormError}<div class="alert alert-error" role="alert" style="margin:.5rem 0">{meetingFormError}</div>{/if}
        <div class="row" style="margin-top:.5rem">
          <button class="btn btn-primary" disabled={app.busy || !meetingTitle.trim()} onclick={createMeeting}>Créer une réunion</button>
        </div>
      </div>
    {:else}
      <p class="small muted">La création de réunion requiert la permission <code>shared/meet/create</code>.</p>
    {/if}
    {#if app.createdMeeting}
      <div class="panel panel-pad" style="margin-bottom:.75rem;border-color:var(--warn)">
        <div class="section-head">
          <div><strong>{app.createdMeeting.title || app.createdMeeting.room}</strong><div class="small muted">Salle <span class="mono">{app.createdMeeting.room}</span></div></div>
          <button class="btn btn-sm" onclick={() => actions.clearCreatedMeeting()}>Masquer</button>
        </div>
        <div class="alert" role="alert" style="margin-bottom:.75rem"><strong>Lien modérateur et JWT affichés une seule fois</strong> — ils ne sont jamais relistés par l'API. Copiez-les maintenant ; seul le lien invité doit être partagé aux participants.</div>
        {#if app.createdMeeting.joinUrl}
          <div class="row" style="justify-content:space-between;align-items:center;margin-bottom:.5rem">
            <div><span class="small muted">Lien invité</span><div class="mono small break">{app.createdMeeting.joinUrl}</div></div>
            <button class="btn btn-sm" onclick={() => actions.copy(app.createdMeeting.joinUrl, "Lien de réunion")}>Copier le lien invité</button>
          </div>
        {/if}
        {#if app.createdMeeting.moderatorUrl}
          <div class="row" style="justify-content:space-between;align-items:center;margin-bottom:.5rem">
            <div><span class="small muted">Lien modérateur (fragment, usage unique d'affichage)</span><div class="mono small break">{app.createdMeeting.moderatorUrl}</div></div>
            <div class="actions-row">
              <button class="btn btn-sm" onclick={() => actions.copy(app.createdMeeting.moderatorUrl, "Lien modérateur", true)}>Copier</button>
              <a class="btn btn-sm" href={app.createdMeeting.moderatorUrl} target="_blank" rel="noopener noreferrer">Ouvrir</a>
            </div>
          </div>
        {/if}
        {#if app.createdMeeting.moderatorJwt}
          <div style="margin-bottom:.5rem">
            <SecretReveal value={app.createdMeeting.moderatorJwt} label="JWT modérateur (affiché une seule fois)" onhide={() => actions.clearCreatedMeeting()} />
          </div>
        {/if}
      </div>
    {/if}
    {#if !meetings.length}
      <div class="empty">Aucune réunion pour ce tenant.</div>
    {:else}
      <div class="stack" style="gap:8px">
        {#each meetings as meeting}
          <div class="panel panel-pad">
            <div class="row" style="justify-content:space-between;align-items:center">
              <strong>{meeting.title || meeting.room}</strong>
              <div class="row">
                {#if meeting.lobby}<span class="tag">Lobby</span>{/if}
                {#if meeting.hasPassword}<span class="tag">Mot de passe</span>{/if}
              </div>
            </div>
            <div class="small muted">Salle <span class="mono">{meeting.room}</span> · expire le {formatDate(meeting.expiresAt)}</div>
            {#if meeting.joinUrl}
              <div class="row" style="margin-top:.5rem;justify-content:space-between;align-items:center">
                <span class="mono small break">{meeting.joinUrl}</span>
                <button class="btn btn-sm" onclick={() => actions.copy(meeting.joinUrl, "Lien de réunion")}>Copier</button>
              </div>
            {/if}
            <div class="actions-row" style="margin-top:.5rem">
              <button class="btn btn-sm" onclick={() => actions.loadSharedMeeting(meeting.uid)}>Détails</button>
              <button class="btn btn-danger btn-sm" onclick={() => actions.confirmRevokeSharedMeeting(meeting)}>Révoquer</button>
            </div>
          </div>
        {/each}
      </div>
      <Pagination page={1} pageSize={app.sharedMeetingsPage?.limit ?? 10} loaded={meetings.length} total={app.sharedMeetingsPage?.total ?? meetings.length} hasMore={!!app.sharedMeetingsPage?.hasMore} loading={!!app.sectionLoading?.platform} label="réunions" onloadmore={() => actions.loadMoreSharedMeetings()} />
    {/if}
    {#if app.selectedMeeting}
      <div class="panel panel-pad" style="margin-top:.75rem">
        <div class="section-head">
          <div><strong>Détail réunion {app.selectedMeeting.title || app.selectedMeeting.room}</strong><div class="small muted">UID <span class="mono">{app.selectedMeeting.uid}</span></div></div>
          <button class="btn btn-sm" onclick={() => actions.clearSelectedMeeting()}>Masquer</button>
        </div>
        <dl class="kv">
          <dt>Salle</dt><dd class="mono">{app.selectedMeeting.room}</dd>
          <dt>Lien invité</dt><dd class="mono small break">{app.selectedMeeting.joinUrl || "—"}</dd>
          <dt>Lobby</dt><dd>{app.selectedMeeting.lobby ? "Activé" : "Désactivé"}</dd>
          <dt>Mot de passe</dt><dd>{app.selectedMeeting.hasPassword ? "Défini (jamais réaffiché)" : "Aucun"}</dd>
          <dt>Expire</dt><dd>{formatDate(app.selectedMeeting.expiresAt)}</dd>
        </dl>
        <div class="section-head" style="margin-top:1rem">
          <div><p class="eyebrow">Politique de salle</p><h4>Modifier la réunion</h4></div>
        </div>
        <div class="grid cols-2">
          <div class="field"><label for="meet-edit-title">Titre</label><input id="meet-edit-title" class="input" bind:value={meetingEditTitle} aria-label="Titre de la réunion" maxlength="255" /></div>
          <div class="field"><label for="meet-edit-expires">Nouvelle durée (minutes, 5 à 480 — laisser inchangé pour conserver l'expiration)</label><input id="meet-edit-expires" class="input" type="number" min="5" max="480" bind:value={meetingEditExpiresInMinutes} oninput={() => (meetingEditExpiryEdited = true)} placeholder="Conserver l'expiration actuelle" aria-label="Nouvelle durée de la réunion en minutes" /></div>
          <div class="field">
            <label for="meet-edit-password">Nouveau mot de passe (laisser vide pour conserver)</label>
            <input id="meet-edit-password" class="input" type="password" autocomplete="new-password" bind:value={meetingEditPassword} disabled={meetingEditClearPassword} placeholder={app.selectedMeeting.hasPassword ? "Mot de passe défini (non réaffiché)" : "Aucun mot de passe"} aria-label="Nouveau mot de passe de la réunion" maxlength="256" />
          </div>
          <label class="row" style="gap:6px"><input type="checkbox" bind:checked={meetingEditLobby} /> Lobby activé</label>
          {#if app.selectedMeeting.hasPassword}
            <label class="row" style="gap:6px"><input type="checkbox" bind:checked={meetingEditClearPassword} /> Effacer le mot de passe</label>
          {/if}
        </div>
        {#if meetingEditError}<div class="alert alert-error" role="alert" style="margin:.5rem 0">{meetingEditError}</div>{/if}
        <div class="actions-row" style="margin-top:.5rem">
          <button class="btn btn-primary" disabled={app.busy} onclick={saveMeetingEdit}>Enregistrer les modifications</button>
        </div>
        <p class="small muted">Modifier la durée relance l'expiration à partir de maintenant (5 à 480 minutes) ; sans modification de ce champ, l'expiration existante est conservée. Le mot de passe n'est jamais réaffiché. La révocation appelle DELETE par uid ; le JWT modérateur n'est renvoyé qu'à la création et n'est jamais listé ici.</p>
      </div>
    {/if}
  </div>
{/if}

<style>
  .meet-meetings-section { scroll-margin-top: 1rem; }
  .meet-meetings-section:focus { outline: var(--focus-ring); outline-offset: var(--focus-offset); }
</style>
