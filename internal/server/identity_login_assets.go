package server

import (
	"net/http"
)

const identityAuthScript = `(function () {
  "use strict";

  function b64url(value) {
    var normalized = String(value || "").replace(/-/g, "+").replace(/_/g, "/");
    var padded = normalized + "=".repeat((4 - (normalized.length % 4)) % 4);
    var raw = atob(padded);
    var bytes = new Uint8Array(raw.length);
    for (var i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i);
    return bytes.buffer;
  }

  function encode(value) {
    if (value === undefined || value === null) return undefined;
    if (ArrayBuffer.isView(value) || value instanceof ArrayBuffer) {
      var bytes = ArrayBuffer.isView(value)
        ? new Uint8Array(value.buffer, value.byteOffset, value.byteLength)
        : new Uint8Array(value);
      var binary = "";
      for (var i = 0; i < bytes.length; i++) binary += String.fromCharCode(bytes[i]);
      return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
    }
    return value;
  }

  function credentialJSON(credential) {
    if (typeof credential.toJSON === "function") return credential.toJSON();
    var response = credential.response || {};
    var payload = {};
    ["clientDataJSON", "attestationObject", "authenticatorData", "signature", "userHandle", "publicKey", "publicKeyAlgorithm", "transports"].forEach(function (key) {
      if (response[key] !== undefined && response[key] !== null) payload[key] = encode(response[key]);
    });
    return {
      id: credential.id,
      rawId: encode(credential.rawId),
      type: credential.type,
      authenticatorAttachment: credential.authenticatorAttachment || undefined,
      clientExtensionResults: typeof credential.getClientExtensionResults === "function" ? credential.getClientExtensionResults() : {},
      response: payload
    };
  }

  function requestOptions(publicKey) {
    var options = Object.assign({}, publicKey || {});
    options.challenge = b64url(options.challenge);
    if (Array.isArray(options.allowCredentials)) {
      options.allowCredentials = options.allowCredentials.map(function (item) {
        return Object.assign({}, item, { id: b64url(item.id) });
      });
    }
    return options;
  }

  async function jsonRequest(url, body) {
    var response = await fetch(url, {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json", "Accept": "application/json" },
      body: JSON.stringify(body || {})
    });
    var data = {};
    try { data = await response.json(); } catch (error) { data = {}; }
    if (!response.ok) {
      var message = data && data.error && data.error.message;
      throw new Error(message || ("Erreur HTTP " + response.status));
    }
    return data;
  }

  var button = document.getElementById("passkey-login");
  var errorBox = document.getElementById("passkey-error");
  if (!button) return;

  button.addEventListener("click", async function () {
    if (errorBox) { errorBox.hidden = true; errorBox.textContent = ""; }
    if (!window.PublicKeyCredential || !navigator.credentials) {
      if (errorBox) { errorBox.textContent = "WebAuthn/passkeys n'est pas pris en charge par ce navigateur."; errorBox.hidden = false; }
      return;
    }
    button.disabled = true;
    try {
      var returnTo = window.location.pathname + window.location.search;
      var begin = await jsonRequest("/api/v1/auth/passkey/begin", { returnTo: returnTo });
      var credential = await navigator.credentials.get({ publicKey: requestOptions(begin.publicKey) });
      if (!credential) throw new Error("Aucune passkey sélectionnée");
      var finish = await jsonRequest("/api/v1/auth/passkey/finish", {
        flowToken: begin.flowToken,
        credential: credentialJSON(credential)
      });
      window.location.assign(finish.redirect || returnTo || "/");
    } catch (error) {
      button.disabled = false;
      if (errorBox) {
        errorBox.textContent = (error && error.message) ? error.message : String(error);
        errorBox.hidden = false;
      }
    }
  });
})();
`

func (s *Server) handleIdentityAuthScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(identityAuthScript))
}
