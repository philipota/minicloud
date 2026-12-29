// Helpers WebAuthn compatibles navigateurs modernes et extensions comme Bitwarden.

export function base64urlToBuffer(value: string): ArrayBuffer {
  const normalized = value.replace(/-/g, "+").replace(/_/g, "/");
  const padded = normalized + "=".repeat((4 - (normalized.length % 4)) % 4);
  const raw = atob(padded);
  const bytes = new Uint8Array(raw.length);
  for (let i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i);
  return bytes.buffer;
}

export function bufferToBase64url(value: ArrayBuffer | ArrayBufferView | null | undefined): string {
  if (!value) return "";
  const bytes = ArrayBuffer.isView(value)
    ? new Uint8Array(value.buffer, value.byteOffset, value.byteLength)
    : new Uint8Array(value);
  let binary = "";
  for (let i = 0; i < bytes.length; i++) binary += String.fromCharCode(bytes[i]);
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/g, "");
}

export function passkeysSupported(): boolean {
  return typeof window !== "undefined" && typeof navigator !== "undefined" && !!navigator.credentials && typeof window.PublicKeyCredential !== "undefined";
}

export function prepareCreationOptions(publicKey: any): PublicKeyCredentialCreationOptions {
  const options: any = { ...publicKey };
  options.challenge = base64urlToBuffer(publicKey.challenge);
  options.user = { ...publicKey.user, id: base64urlToBuffer(publicKey.user.id) };
  if (Array.isArray(publicKey.excludeCredentials)) {
    options.excludeCredentials = publicKey.excludeCredentials.map((item: any) => ({
      ...item,
      id: base64urlToBuffer(item.id),
    }));
  }
  return options as PublicKeyCredentialCreationOptions;
}

export function prepareRequestOptions(publicKey: any): PublicKeyCredentialRequestOptions {
  const options: any = { ...publicKey };
  options.challenge = base64urlToBuffer(publicKey.challenge);
  if (Array.isArray(publicKey.allowCredentials)) {
    options.allowCredentials = publicKey.allowCredentials.map((item: any) => ({
      ...item,
      id: base64urlToBuffer(item.id),
    }));
  }
  return options as PublicKeyCredentialRequestOptions;
}

function responseToJSON(response: any): Record<string, any> {
  const out: Record<string, any> = {};
  for (const key of ["clientDataJSON", "attestationObject", "authenticatorData", "signature", "userHandle", "publicKey", "publicKeyAlgorithm", "transports"]) {
    const value = response?.[key];
    if (value !== undefined && value !== null) {
      out[key] = ArrayBuffer.isView(value) || value instanceof ArrayBuffer
        ? bufferToBase64url(value as any)
        : value;
    }
  }
  return out;
}

export function credentialToJSON(credential: PublicKeyCredential): Record<string, any> {
  const anyCred: any = credential;
  if (typeof anyCred.toJSON === "function") return anyCred.toJSON();
  return {
    id: credential.id,
    rawId: bufferToBase64url(credential.rawId),
    type: credential.type,
    authenticatorAttachment: anyCred.authenticatorAttachment || undefined,
    clientExtensionResults: typeof anyCred.getClientExtensionResults === "function" ? anyCred.getClientExtensionResults() : {},
    response: responseToJSON(anyCred.response),
  };
}
