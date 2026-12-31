/** A request handed to the demo's server, and its answer. at is when it is made, for the past of the made-up people:
 * now, without. */
export type Ask = { method: string; url: string; headers: [string, string][]; body: ArrayBuffer; at?: number };
export type Answer = { status: number; headers: [string, string][]; body: Uint8Array<ArrayBuffer> };
