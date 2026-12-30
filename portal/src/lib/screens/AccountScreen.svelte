<script lang="ts">
  import { onMount } from "svelte";
  import PageHeader from "../components/PageHeader.svelte";
  import LoadingState from "../components/LoadingState.svelte";
  import StatusTag from "../components/StatusTag.svelte";
  import SecretReveal from "../components/SecretReveal.svelte";
  import { passkeysSupported, prepareCreationOptions, credentialToJSON } from "../webauthn";
  import { totpQrSvg } from "../totp";
  let { ctrl }: { ctrl: any } = $props();
  const app = $derived(ctrl.app);
  const actions = $derived(ctrl.actions);
  const supported = passkeysSupported();

  let security = $state<any>(null);
  let mfa = $state<any>(null);
  let passkeys = $state<any[]>([]);
  let loading = $state(true);
  let localError = $state("");

  let currentPassword = $state("");
  let newPassword = $state("");
  let confirmPassword = $state("");
  let passwordBusy = $state(false);

  let setup = $state<any>(null);
  const setupQrSvg = $derived(setup?.otpauthUri ? totpQrSvg(setup.otpauthUri) : "");
  let totpCode = $state("");
  let recoveryCodes = $state<string[]>([]);
  let mfaDisableSecret = $state("");
  let regenerateCode = $state("");
  let mfaBusy = $state(false);

  let passkeyName = $state("");
  let passkeyBusy = $state(false);

  async function load() {
    loading = true;
    localError = "";
    try {
      security = await ctrl.api.get("/api/v1/me/security");
      if (security?.hasPassword) {
        mfa = await ctrl.api.get("/api/v1/me/mfa");
      } else {
        mfa = null;
      }
      passkeys = (await ctrl.api.get("/api/v1/me/passkeys")).items || [];
    } catch (e: any) {
      localError = e?.message || String(e);
    } finally {
      loading = false;
    }
  }

  onMount(load);

  async function changePassword() {
    localError = "";
    if (newPassword.length < 8) { localError = "Le nouveau mot de passe doit contenir au moins 8 caractères."; return; }
    if (newPassword !== confirmPassword) { localError = "La confirmation ne correspond pas au nouveau mot de passe."; return; }
    passwordBusy = true;
    try {
      await actions.changePassword(currentPassword, newPassword);
    } catch (e: any) {
      localError = e?.message || String(e);
    } finally {
      passwordBusy = false;
    }
  }

  async function startMFA() {
    localError = ""; mfaBusy = true; recoveryCodes = [];
    try {
      setup = await ctrl.api.post("/api/v1/me/mfa/totp/setup", {});
      totpCode = "";
    } catch (e: any) { localError = e?.message || String(e); }
    finally { mfaBusy = false; }
  }

  async function confirmMFA() {
    localError = ""; mfaBusy = true;
    try {
      const out = await ctrl.api.post("/api/v1/me/mfa/totp/confirm", { code: totpCode.trim() });
      recoveryCodes = out?.recoveryCodes || [];
      setup = null; totpCode = "";
      app.notice = "MFA activée. Conservez vos codes de récupération.";
      await load();
    } catch (e: any) { localError = e?.message || String(e); }
    finally { mfaBusy = false; }
  }

  async function disableMFA() {
    localError = ""; mfaBusy = true;
    try {
      const secret = (mfaDisableSecret || "").trim();
      const body = isMfaCode(secret) ? { code: secret } : { password: secret };
      await ctrl.api.post("/api/v1/me/mfa/totp/disable", body);
      mfaDisableSecret = "";
      await actions.logout("MFA désactivée. Reconnectez-vous.");
    } catch (e: any) { localError = e?.message || String(e); }
    finally { mfaBusy = false; }
  }

  function isMfaCode(value: string): boolean {
    const v = (value || "").trim();
    // A 6-digit TOTP code or a hyphenated recovery code is sent as `code`,
    // anything else (a password) is sent as `password`.
    return /^\d{6}$/.test(v) || /^[A-Za-z2-7]{4}-[A-Za-z2-7]{4}-[A-Za-z2-7]{4}-[A-Za-z2-7]{4}$/.test(v);
  }

  async function regenerateRecovery() {
    localError = ""; mfaBusy = true;
    try {
      const out = await ctrl.api.post("/api/v1/me/mfa/recovery-codes/regenerate", { code: regenerateCode.trim() });
      recoveryCodes = out?.recoveryCodes || [];
      regenerateCode = "";
      app.notice = "Nouveaux codes de récupération générés.";
      await load();
    } catch (e: any) { localError = e?.message || String(e); }
    finally { mfaBusy = false; }
  }

  async function registerPasskey() {
    localError = "";
    if (!supported) { localError = "WebAuthn/passkeys n'est pas pris en charge par ce navigateur."; return; }
    passkeyBusy = true;
    try {
      const name = passkeyName.trim() || "Passkey";
      const begin = await ctrl.api.post("/api/v1/me/passkeys/register/begin", { name });
      const publicKey = prepareCreationOptions(begin.publicKey);
      const credential = await navigator.credentials.create({ publicKey });
      if (!credential) throw new Error("Aucune passkey créée");
      await ctrl.api.post("/api/v1/me/passkeys/register/finish", {
        flowToken: begin.flowToken,
        name,
        credential: credentialToJSON(credential as PublicKeyCredential),
      });
      passkeyName = "";
      app.notice = `Passkey « ${name} » enregistrée.`;
      await load();
    } catch (e: any) {
      localError = e?.message || String(e);
    } finally {
      passkeyBusy = false;
    }
  }

  async function deletePasskey(rec: any) {
    localError = "";
    try {
      await ctrl.api.del(`/api/v1/me/passkeys/${encodeURIComponent(rec.id)}`);
      app.notice = `Passkey « ${rec.name} » supprimée.`;
      await load();
    } catch (e: any) { localError = e?.message || String(e); }
  }
</script>

<PageHeader eyebrow="Compte" title="Sécurité du compte" description="Mot de passe, authentification à deux facteurs et passkeys WebAuthn." />

{#if localError}<div class="alert alert-error mb-2" role="alert">{localError}</div>{/if}
{#if loading}
  <section class="panel panel-pad"><LoadingState label="Chargement de la sécurité du compte…" /></section>
{:else}
  <div class="stack gap-2">
    {#if security?.hasPassword}
      <section class="panel panel-pad">
        <p class="eyebrow">Mot de passe</p>
        <h2>Changer mon mot de passe</h2>
        <p class="muted small">Après modification, toutes les sessions sont invalidées et vous devrez vous reconnecter.</p>
        <div class="field"><label for="account-current-password">Mot de passe actuel</label><input id="account-current-password" class="input" type="password" bind:value={currentPassword} autocomplete="current-password" /></div>
        <div class="field"><label for="account-new-password">Nouveau mot de passe (8 caractères minimum)</label><input id="account-new-password" class="input" type="password" bind:value={newPassword} autocomplete="new-password" /></div>
        <div class="field"><label for="account-confirm-password">Confirmer le nouveau mot de passe</label><input id="account-confirm-password" class="input" type="password" bind:value={confirmPassword} autocomplete="new-password" /></div>
        <div class="row"><button class="btn btn-primary" onclick={changePassword} disabled={passwordBusy || !currentPassword || newPassword.length < 8 || newPassword !== confirmPassword}>{passwordBusy ? "Modification…" : "Modifier le mot de passe"}</button></div>

      </section>

      <section class="panel panel-pad">
        <p class="eyebrow">Authentification multifacteur</p>
        <h2>Application TOTP & codes de récupération</h2>
        {#if recoveryCodes.length}
          <div class="alert alert-ok" role="status">
            <strong>Codes de secours à usage unique à conserver maintenant (affichés une seule fois) :</strong>
            <SecretReveal value={recoveryCodes.join("\n")} label="Codes de secours à usage unique" onhide={() => { recoveryCodes = []; }} />
          </div>
        {/if}
        {#if setup}
          <p class="small">Scannez ce QR code avec votre application TOTP, ou copiez le secret / l'URI otpauth, puis saisissez le code à 6 chiffres. Les codes de secours à usage unique seront affichés juste après l'activation.</p>
          <div class="field">
            <div class="small muted" id="mfa-qr-label">QR code TOTP</div>
            {#if setupQrSvg}
              <div class="qr-image" role="img" aria-labelledby="mfa-qr-label">{@html setupQrSvg}</div>
            {:else}
              <p class="small muted">QR code indisponible : utilisez le secret ou l'URI otpauth ci-dessous.</p>
            {/if}
          </div>
          <div class="field"><label for="mfa-secret">Secret TOTP</label><div class="row"><input id="mfa-secret" class="input mono" readonly value={setup.secret} /><button class="btn btn-sm" onclick={() => actions.copy(setup.secret, "Secret TOTP", true)}>Copier</button></div></div>
          <div class="field"><label for="mfa-uri">URI otpauth</label><div class="row"><input id="mfa-uri" class="input mono" readonly value={setup.otpauthUri} /><button class="btn btn-sm" onclick={() => actions.copy(setup.otpauthUri, "URI otpauth", true)}>Copier</button></div></div>
          <div class="field"><label for="mfa-confirm-code">Code de vérification</label><input id="mfa-confirm-code" class="input mono" inputmode="numeric" autocomplete="one-time-code" bind:value={totpCode} /></div>
          <div class="row"><button class="btn btn-primary" onclick={confirmMFA} disabled={mfaBusy || totpCode.trim().length < 6}>Activer la MFA</button><button class="btn" onclick={() => { setup = null; totpCode = ""; }}>Annuler</button></div>
        {:else if mfa?.enabled}
          <p class="small"><StatusTag status="active" label="MFA activée" /> · <strong>{mfa.recoveryCodesRemaining ?? 0}</strong> code(s) de récupération restant(s).</p>
          <h3>Régénérer les codes de récupération</h3>
          <div class="field"><label for="mfa-regenerate-code">Code TOTP ou code de récupération actuel</label><input id="mfa-regenerate-code" class="input mono" autocomplete="one-time-code" bind:value={regenerateCode} /></div>
          <div class="row"><button class="btn" onclick={regenerateRecovery} disabled={mfaBusy || !regenerateCode.trim()}>Régénérer les codes</button></div>
          <h3>Désactiver la MFA</h3>
          <div class="field"><label for="mfa-disable-password">Mot de passe actuel, code TOTP ou code de récupération</label><input id="mfa-disable-password" class="input" type="password" autocomplete="current-password" bind:value={mfaDisableSecret} /></div>
          <div class="row"><button class="btn btn-danger" onclick={disableMFA} disabled={mfaBusy || !mfaDisableSecret}>Désactiver la MFA</button></div>
        {:else}
          <p class="small muted">Aucune MFA configurée. Ajoutez une application TOTP pour renforcer la connexion.</p>
          <div class="row"><button class="btn btn-primary" onclick={startMFA} disabled={mfaBusy}>Configurer la MFA TOTP</button></div>
        {/if}
      </section>
    {:else}
      <section class="panel panel-pad">
        <p class="eyebrow">Compte fédéré</p>
        <h2>Mot de passe et MFA</h2>
        <p class="muted small">Ce compte est fédéré : le mot de passe et la MFA sont gérés par votre fournisseur d'identité. Vous pouvez néanmoins enregistrer des passkeys pour ce compte.</p>
      </section>
    {/if}

    <section class="panel panel-pad">
      <p class="eyebrow">Passkeys WebAuthn</p>
      <h2>Passkeys du compte</h2>
      <p class="small muted">Compatible Bitwarden, clés de sécurité et biométrie du système. Les passkeys permettent une connexion sans mot de passe.</p>
      {#if !supported}<p class="alert">Ce navigateur ne prend pas en charge WebAuthn/passkeys.</p>{/if}
      {#if passkeys.length}
        <div class="table-wrap"><table class="table table-cards">
          <thead><tr><th>Nom</th><th>Créée</th><th>Dernière utilisation</th><th></th></tr></thead>
          <tbody>
            {#each passkeys as rec}
              <tr>
                <td data-label="Nom"><strong>{rec.name || "Passkey"}</strong><div class="mono small muted break">{rec.id}</div></td>
                <td data-label="Créée" class="small">{new Date(rec.createdAt).toLocaleString()}</td>
                <td data-label="Dernière utilisation" class="small">{new Date(rec.updatedAt).toLocaleString()}</td>
                <td data-label=""><div class="row justify-end"><button class="btn btn-danger btn-sm" onclick={() => deletePasskey(rec)}>Supprimer</button></div></td>
              </tr>
            {/each}
          </tbody>
        </table></div>
      {:else}
        <p class="muted small">Aucune passkey enregistrée.</p>
      {/if}
      {#if supported}
        <h3>Ajouter une passkey</h3>
        <div class="field"><label for="passkey-name">Nom (optionnel)</label><input id="passkey-name" class="input" bind:value={passkeyName} placeholder="Bitwarden" /></div>
        <div class="row"><button class="btn btn-primary" onclick={registerPasskey} disabled={passkeyBusy}>{passkeyBusy ? "Enregistrement…" : "Enregistrer une passkey"}</button></div>
      {/if}
    </section>
  </div>
{/if}
