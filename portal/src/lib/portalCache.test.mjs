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
