const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";

/** The code an authenticator app shows for a base32 secret at a time (RFC 6238, SHA-1). */
export async function totp(secret: string, at: number): Promise<string> {
  const bits = Array.from(secret, (c) => alphabet.indexOf(c).toString(2).padStart(5, "0")).join("");
  const key = await crypto.subtle.importKey("raw", Uint8Array.from(bits.match(/.{8}/g)!, (b) => parseInt(b, 2)), { name: "HMAC", hash: "SHA-1" }, false, ["sign"]);
  const counter = new DataView(new ArrayBuffer(8));
  counter.setBigUint64(0, BigInt(Math.floor(at / 30_000)));
  const mac = new DataView(await crypto.subtle.sign("HMAC", key, counter));
  return String((mac.getUint32(mac.getUint8(19) & 0x0f) & 0x7fffffff) % 1_000_000).padStart(6, "0");
}
