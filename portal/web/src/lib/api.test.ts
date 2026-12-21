import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, apiFetch, apiJSON, logout, setUnauthorizedHandler } from "./api";

function mockResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("api client", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    setUnauthorizedHandler(() => {});
  });

  it("sends same-origin credentials and JSON Accept header", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(mockResponse(200, { ok: true }));
    const result = await apiFetch<{ ok: boolean }>("/api/v1/me");
    expect(result).toEqual({ ok: true });
    const [, init] = fetchMock.mock.calls[0];
    expect(init?.credentials).toBe("same-origin");
    expect(new Headers(init?.headers).get("Accept")).toBe("application/json");
  });

  it("maps API error envelopes to ApiError", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      mockResponse(422, { error: { code: "validation_error", message: "invalide", fields: { action: "requis" } } }),
    );
    await expect(apiFetch("/api/v1/units/test/action")).rejects.toMatchObject({
      status: 422,
      code: "validation_error",
      message: "invalide",
      fields: { action: "requis" },
    });
  });

  it("calls the unauthorized handler and throws ApiError on 401", async () => {
    const onUnauthorized = vi.fn();
    setUnauthorizedHandler(onUnauthorized);
    vi.spyOn(globalThis, "fetch").mockResolvedValue(mockResponse(401, { error: { code: "unauthorized", message: "auth" } }));
    await expect(apiFetch("/api/v1/services")).rejects.toBeInstanceOf(ApiError);
    expect(onUnauthorized).toHaveBeenCalledOnce();
  });

  it("logs out with a manual redirect and accepts an opaque redirect", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue({
      type: "opaqueredirect",
      status: 0,
      ok: false,
    } as Response);
    await expect(logout("csrf-token")).resolves.toBeUndefined();
    const [path, init] = fetchMock.mock.calls[0];
    expect(path).toBe("/auth/logout");
    expect(init?.method).toBe("POST");
    expect(init?.redirect).toBe("manual");
    expect(init?.credentials).toBe("same-origin");
    expect(new Headers(init?.headers).get("Content-Type")).toBe("application/x-www-form-urlencoded");
    expect(init?.body).toBe("csrf=csrf-token");
  });

  it("accepts a 303 logout response without following it", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(null, { status: 303, headers: { Location: "/" } }),
    );
    await expect(logout("csrf-token")).resolves.toBeUndefined();
  });

  it("adds CSRF header and JSON content-type for mutations", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(mockResponse(200, { ok: true }));
    await apiJSON("/api/v1/units/forgejo.service/action", {
      method: "POST",
      body: { action: "restart" },
      csrf: "csrf-token",
    });
    const [, init] = fetchMock.mock.calls[0];
    const headers = new Headers(init?.headers);
    expect(init?.method).toBe("POST");
    expect(headers.get("Content-Type")).toBe("application/json");
    expect(headers.get("X-CSRF-Token")).toBe("csrf-token");
    expect(init?.body).toBe(JSON.stringify({ action: "restart" }));
  });
});
