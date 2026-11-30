// Bridges the server's WebAuthn JSON (binary fields as base64url) and the browser's navigator.credentials API
// (ArrayBuffers).

import i18n from "@/i18n";

import { describeUserAgent } from "@/features/account/userAgent";

import { ApiError, api, type Ceremony, type Proof } from "./api";
import { errorMessage } from "./errors";

export const fromB64 = (s: string) => {
  const b64 = s.replace(/-/g, "+").replace(/_/g, "/").padEnd(Math.ceil(s.length / 4) * 4, "=");
  return Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
};

export const toB64 = (buf: ArrayBuffer | null | undefined) =>
  buf
    ? btoa(String.fromCharCode(...new Uint8Array(buf)))
        .replace(/\+/g, "-")
        .replace(/\//g, "_")
        .replace(/=+$/, "")
    : undefined;

type Descriptor = { id: string; type: "public-key"; transports?: AuthenticatorTransport[] };

export type CreationOptions = {
  publicKey: Omit<PublicKeyCredentialCreationOptions, "challenge" | "user" | "excludeCredentials"> & {
    challenge: string;
    user: { id: string; name: string; displayName: string };
    excludeCredentials?: Descriptor[];
  };
};

export type RequestOptions = {
  publicKey: Omit<PublicKeyCredentialRequestOptions, "challenge" | "allowCredentials"> & {
    challenge: string;
    allowCredentials?: Descriptor[];
  };
};

const descriptors = (ds?: Descriptor[]) => ds?.map((d) => ({ ...d, id: fromB64(d.id) }));

/** Passkeys need a secure context (HTTPS or localhost) and browser support. */
export const passkeysSupported = () => window.isSecureContext && !!window.PublicKeyCredential;

/** A cancelled or timed-out browser prompt, which isn't worth an error. */
export const isCancelled = (err: unknown) => err instanceof DOMException && (err.name === "NotAllowedError" || err.name === "AbortError");

export async function createPasskey({ publicKey }: CreationOptions) {
  const cred = (await navigator.credentials.create({
    publicKey: {
      ...publicKey,
      challenge: fromB64(publicKey.challenge),
      user: { ...publicKey.user, id: fromB64(publicKey.user.id) },
      excludeCredentials: descriptors(publicKey.excludeCredentials),
    },
  })) as PublicKeyCredential | null;
  if (!cred) throw new DOMException("No passkey was created", "NotAllowedError");
  const res = cred.response as AuthenticatorAttestationResponse;
  return {
    id: cred.id,
    rawId: toB64(cred.rawId),
    type: cred.type,
    authenticatorAttachment: cred.authenticatorAttachment ?? undefined,
    clientExtensionResults: cred.getClientExtensionResults(),
    response: {
      clientDataJSON: toB64(res.clientDataJSON),
      attestationObject: toB64(res.attestationObject),
      transports: res.getTransports?.(),
    },
  };
}

export async function getPasskey({ publicKey }: RequestOptions) {
  const cred = (await navigator.credentials.get({
    publicKey: { ...publicKey, challenge: fromB64(publicKey.challenge), allowCredentials: descriptors(publicKey.allowCredentials) },
  })) as PublicKeyCredential | null;
  if (!cred) throw new DOMException("No passkey was chosen", "NotAllowedError");
  const res = cred.response as AuthenticatorAssertionResponse;
  return {
    id: cred.id,
    rawId: toB64(cred.rawId),
    type: cred.type,
    authenticatorAttachment: cred.authenticatorAttachment ?? undefined,
    clientExtensionResults: cred.getClientExtensionResults(),
    response: {
      clientDataJSON: toB64(res.clientDataJSON),
      authenticatorData: toB64(res.authenticatorData),
      signature: toB64(res.signature),
      userHandle: toB64(res.userHandle),
    },
  };
}

/** Answers a passkey ceremony the server started with a passkey of this device. */
export async function passkeyProof(c: Ceremony<RequestOptions>): Promise<Proof> {
  return { ceremony: c.ceremony, credential: await getPasskey(c.options) };
}

/** What went wrong with a passkey: the server's error, or the browser's (none when the user cancelled). */
export function passkeyError(err: unknown): string | null {
  if (err == null || isCancelled(err)) return null;
  return err instanceof ApiError ? errorMessage(err) : i18n.t("mfa.passkeyFailed");
}

/** A passkey for the account the request it goes with makes (setup, sign-up, an invite), named after this device;
 * label is how the device lists it. */
export async function newAccountPasskey(label: string, name: string) {
  const c = await api.newAccountOptions({ label, name });
  return { ceremony: c.ceremony, passkeyName: describeUserAgent(navigator.userAgent).label, credential: await createPasskey(c.options) };
}
