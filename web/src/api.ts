// The one JSON client for the API. Each feature module keeps its own error
// class (so pages can tell a scouting refusal from a profile one) and passes
// its constructor in; the request, CSRF header and error body parsing live here.

export const CSRF_HEADER = "X-CSRF-Token";

/** The server's refusal body: {"error": code, "message"?: plain-English reason}. */
export type Refusal = { code: string; message?: string };

/** Reads a refusal from any JSON body (or none). Unknown shapes give code "unknown". */
export function refusalOf(body: unknown): Refusal {
  const b = (typeof body === "object" && body) || {};
  return {
    code: "error" in b ? String(b.error) : "unknown",
    message: "message" in b ? String(b.message) : undefined,
  };
}

export type ErrorFactory = new (status: number, code: string, reason?: string) => Error;

/** Reads the refusal from a failed response and throws it as the module's error class. */
export async function fail(res: Response, Err: ErrorFactory): Promise<never> {
  const { code, message } = refusalOf(await res.json().catch(() => null));
  throw new Err(res.status, code, message);
}

/** Sends a JSON request; resolves to the parsed body, or throws Err on a non-2xx answer. */
export async function sendJSON<T>(Err: ErrorFactory, method: string, path: string, csrf?: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json" };
  if (csrf) headers[CSRF_HEADER] = csrf;
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const res = await fetch(path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
  const parsed: unknown = await res.json().catch(() => null);
  if (!res.ok) {
    const { code, message } = refusalOf(parsed);
    throw new Err(res.status, code, message);
  }
  return parsed as T;
}
