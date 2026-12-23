import { createServer, type Server } from "node:http";

import { E2E_PORT } from "./rp";

/** Where kipitid keeps people's pictures (KIPITID_S3_*). */
export const BUCKET = { url: `http://127.0.0.1:${E2E_PORT + 6}`, name: "pictures", key: "e2e", secret: "e2e-secret" };

/** S3 just enough for kipitid's pictures: PUT, GET and DELETE of an object, kept in memory. */
export function startBucket(): Promise<Server> {
  const objects = new Map<string, Buffer>();
  const server = createServer((req, res) => {
    const chunks: Buffer[] = [];
    req.on("data", (c: Buffer) => chunks.push(c));
    req.on("end", () => {
      const path = req.url!.split("?")[0];
      const object = objects.get(path);
      if (!path.startsWith(`/${BUCKET.name}/`) || !req.headers.authorization?.includes(`Credential=${BUCKET.key}/`)) res.writeHead(403).end();
      else if (req.method === "PUT") {
        let body = Buffer.concat(chunks);
        if (String(req.headers["x-amz-content-sha256"]).startsWith("STREAMING")) {
          // One signed chunk: "<size in hex>;chunk-signature=…\r\n<bytes>\r\n0;…"
          const start = body.indexOf("\r\n") + 2;
          body = body.subarray(start, start + parseInt(body.toString("latin1", 0, start), 16));
        }
        objects.set(path, body);
        res.writeHead(200, { ETag: '"e2e"' }).end();
      } else if (req.method === "DELETE") {
        objects.delete(path);
        res.writeHead(204).end();
      } else if (object) res.writeHead(200, { ETag: '"e2e"', "Last-Modified": "Wed, 23 Dec 2026 10:00:00 GMT", "Content-Length": object.length }).end(object);
      else res.writeHead(404).end("<Error><Code>NoSuchKey</Code></Error>");
    });
  });
  return new Promise((resolve) => server.listen(E2E_PORT + 6, "127.0.0.1", () => resolve(server)));
}
