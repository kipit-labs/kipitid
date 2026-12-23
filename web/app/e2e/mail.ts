import { mkdirSync, writeFileSync } from "node:fs";
import { readFile } from "node:fs/promises";
import { createServer, type Server } from "node:net";
import { expect } from "@playwright/test";

import { E2E_PORT } from "./rp";

/** A second kipitid, sending email (to startMail), for what only happens with a mail server: sign-up by link. */
export const MAIL_APP = `http://localhost:${E2E_PORT + 3}`;
export const SMTP_PORT = E2E_PORT + 4;
/** Where startMail keeps each recipient's last email; test workers read it there. */
const MAILBOX = "e2e-data/mail";

/** A mail server just enough for kipitid on this machine (no TLS, no auth): keeps the last email to each address. */
export function startMail(): Promise<Server> {
  mkdirSync(MAILBOX, { recursive: true });
  const server = createServer((socket) => {
    let rcpt = "";
    let data: string | undefined;
    let buffer = "";
    socket.write("220 e2e\r\n");
    socket.on("data", (chunk) => {
      buffer += chunk.toString("utf8");
      for (let i = buffer.indexOf("\r\n"); i >= 0; i = buffer.indexOf("\r\n")) {
        const line = buffer.slice(0, i);
        buffer = buffer.slice(i + 2);
        if (data !== undefined) {
          if (line !== ".") data += line.replace(/^\./, "") + "\n";
          else {
            writeFileSync(`${MAILBOX}/${rcpt}`, data);
            data = undefined;
            socket.write("250 ok\r\n");
          }
          continue;
        }
        const verb = line.slice(0, 4).toUpperCase();
        if (verb === "RCPT") rcpt = /<([^>]+)>/.exec(line)?.[1] ?? "";
        if (verb === "DATA") {
          data = "";
          socket.write("354 go on\r\n");
        } else if (verb === "QUIT") socket.end("221 bye\r\n");
        else socket.write("250 ok\r\n");
      }
    });
  });
  return new Promise((resolve) => server.listen(SMTP_PORT, "127.0.0.1", () => resolve(server)));
}

/** The link in the last email to address, once one has come. */
export async function linkMailedTo(address: string): Promise<string> {
  // Quoted-printable: a soft line break is "=" at the line's end, "=3D" an equals sign.
  const decode = (mail: string) => mail.replaceAll("=\n", "").replace(/=([0-9A-F]{2})/g, (_, hex: string) => String.fromCharCode(parseInt(hex, 16)));
  const link = () => readFile(`${MAILBOX}/${address}`, "utf8").then((m) => /https?:\/\/\S+/.exec(decode(m))?.[0] ?? "", () => "");
  await expect.poll(link, { message: `an email to ${address}` }).not.toBe("");
  return link();
}
