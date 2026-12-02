import "server-only";

import { createHash, randomBytes } from "node:crypto";
import { EncryptJWT, jwtDecrypt } from "jose";
import { cookies } from "next/headers";
import { config } from "./config";

// The approver signs in with their approver key. The console server keeps it in an encrypted,
// httpOnly cookie (JWE, A256GCM) and sends it to the gateway on their behalf; browser JavaScript
// never sees it. The gateway re-checks the key on every request, so a revoked key stops working
// even inside a live session.

export const SESSION_COOKIE = "kg_session";

export type Session = { key: string; approver: string };

let devKey: Uint8Array | undefined;

function encryptionKey(): Uint8Array {
  const secret = process.env.SESSION_SECRET;
  if (secret) {
    if (secret.length < 32) throw new Error("SESSION_SECRET must be at least 32 characters");
    return new Uint8Array(createHash("sha256").update(secret).digest());
  }
  if (process.env.NODE_ENV === "production") {
    throw new Error("SESSION_SECRET is required in production");
  }
  // Development: a key per process (sessions end when the dev server restarts).
  devKey ??= new Uint8Array(randomBytes(32));
  return devKey;
}

export async function sealSession(s: Session): Promise<string> {
  return new EncryptJWT({ key: s.key, approver: s.approver })
    .setProtectedHeader({ alg: "dir", enc: "A256GCM" })
    .setIssuedAt()
    .setExpirationTime(`${config.sessionHours}h`)
    .encrypt(encryptionKey());
}

export async function openSession(token: string | undefined): Promise<Session | null> {
  if (!token) return null;
  try {
    const { payload } = await jwtDecrypt(token, encryptionKey());
    if (typeof payload.key !== "string" || typeof payload.approver !== "string") return null;
    return { key: payload.key, approver: payload.approver };
  } catch {
    return null; // expired, tampered with, or sealed with another secret
  }
}

export async function getSession(): Promise<Session | null> {
  return openSession((await cookies()).get(SESSION_COOKIE)?.value);
}

export async function setSession(s: Session): Promise<void> {
  (await cookies()).set(SESSION_COOKIE, await sealSession(s), {
    httpOnly: true,
    sameSite: "strict",
    secure: config.cookieSecure,
    path: "/",
    maxAge: config.sessionHours * 3600,
  });
}

export async function clearSession(): Promise<void> {
  (await cookies()).delete(SESSION_COOKIE);
}
