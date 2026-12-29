import { test } from "node:test";
import assert from "node:assert/strict";
import { AsyncCache } from "./portalCache.ts";

test("AsyncCache caches within TTL, dedupes inflight calls and invalidates by prefix", async () => {
  let now = 1000;
  let loads = 0;
  const cache = new AsyncCache(() => now);
  const loader = async () => {
    loads += 1;
    return { items: [1, 2] };
  };
  const [a, b] = await Promise.all([
    cache.get("/resources", loader, 1000),
    cache.get("/resources", loader, 1000),
  ]);
  assert.deepEqual(a, { items: [1, 2] });
  assert.equal(a, b);
  assert.equal(loads, 1);
  await cache.get("/resources", loader, 1000);
  assert.equal(loads, 1);
  now += 2000;
  await cache.get("/resources", loader, 1000);
  assert.equal(loads, 2);
  cache.invalidate("/resources");
  await cache.get("/resources", loader, 1000);
  assert.equal(loads, 3);
  cache.invalidate();
  await cache.get("/other", loader, 1000);
  assert.equal(loads, 4);
});

test("AsyncCache invalidation drops in-flight loaders and starts a fresh load", async () => {
  let now = 1000;
  const cache = new AsyncCache(() => now);
  /** @type {any} */ let resolveStale;
  let staleLoads = 0;
  const staleLoader = () => {
    staleLoads += 1;
    return new Promise((resolve) => { resolveStale = resolve; });
  };
  const stalePromise = cache.get("/api/v1/tenants/acme/groups?limit=10", staleLoader, 10000);
  await Promise.resolve();
  assert.equal(staleLoads, 1);

  cache.invalidate("/api/v1/tenants/acme/groups");

  let freshLoads = 0;
  const freshPromise = cache.get("/api/v1/tenants/acme/groups?limit=10", async () => {
    freshLoads += 1;
    return { items: ["fresh"] };
  }, 10000);
  await Promise.resolve();
  assert.equal(freshLoads, 1, "invalidation must not reuse the stale in-flight promise");

  if (!resolveStale) throw new Error("stale loader did not start");
  resolveStale({ items: ["stale"] });
  const [stale, fresh] = await Promise.all([stalePromise, freshPromise]);
  assert.deepEqual(stale, { items: ["stale"] });
  assert.deepEqual(fresh, { items: ["fresh"] });
  assert.deepEqual(cache.peek("/api/v1/tenants/acme/groups?limit=10"), { items: ["fresh"] },
    "stale loader completion must not overwrite the fresh cache entry");

  cache.invalidate("/api/v1/tenants/acme/groups");
  let afterInvalidation = 0;
  const value = await cache.get("/api/v1/tenants/acme/groups?limit=10", async () => {
    afterInvalidation += 1;
    return { items: ["after"] };
  }, 10000);
  assert.equal(afterInvalidation, 1);
  assert.deepEqual(value, { items: ["after"] });
});

test("AsyncCache stale in-flight completion alone never repopulates cache after invalidation", async () => {
  const cache = new AsyncCache(() => 1000);
  /** @type {any} */ let resolveStale;
  const pending = cache.get("/items", () => new Promise((resolve) => { resolveStale = resolve; }), 10000);
  await Promise.resolve();
  cache.invalidate("/items");
  if (!resolveStale) throw new Error("stale loader did not start");
  resolveStale(["stale"]);
  await pending;
  assert.equal(cache.peek("/items"), undefined);
  let loads = 0;
  const result = await cache.get("/items", async () => {
    loads += 1;
    return ["fresh"];
  }, 10000);
  assert.equal(loads, 1);
  assert.deepEqual(result, ["fresh"]);
  assert.deepEqual(cache.peek("/items"), ["fresh"]);
});
