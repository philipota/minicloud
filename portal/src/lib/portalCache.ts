export type CacheEntry<T> = { value: T; expiresAt: number };

/**
 * Small in-memory cache with in-flight request de-duplication. Used by the
 * portal to avoid reloading unchanged collections on every route change while
 * keeping a short TTL so mutations/external changes become visible quickly.
 */
type InflightEntry = { promise: Promise<any>; token: object };

export class AsyncCache {
  private entries = new Map<string, CacheEntry<any>>();
  private inflight = new Map<string, InflightEntry>();
  private now: () => number;

  constructor(now: () => number = () => Date.now()) {
    this.now = now;
  }

  get<T>(key: string, loader: () => Promise<T>, ttlMs = 15000): Promise<T> {
    const existing = this.entries.get(key);
    if (existing && existing.expiresAt > this.now()) {
      return Promise.resolve(existing.value as T);
    }
    const pending = this.inflight.get(key);
    if (pending) return pending.promise as Promise<T>;
    const token = {};
    const promise = Promise.resolve()
      .then(loader)
      .then((value) => {
        // Drop results from loaders invalidated while they were in flight, and
        // never let an old completion evict a newer in-flight request.
        if (this.inflight.get(key)?.token === token) {
          this.entries.set(key, { value, expiresAt: this.now() + ttlMs });
          this.inflight.delete(key);
        }
        return value;
      })
      .catch((err) => {
        if (this.inflight.get(key)?.token === token) this.inflight.delete(key);
        throw err;
      });
    this.inflight.set(key, { promise, token });
    return promise;
  }

  peek<T>(key: string): T | undefined {
    const entry = this.entries.get(key);
    if (!entry || entry.expiresAt <= this.now()) return undefined;
    return entry.value as T;
  }

  invalidate(prefix = ""): void {
    for (const key of Array.from(this.entries.keys())) {
      if (!prefix || key.startsWith(prefix)) this.entries.delete(key);
    }
    for (const key of Array.from(this.inflight.keys())) {
      if (!prefix || key.startsWith(prefix)) this.inflight.delete(key);
    }
  }

  clear(): void {
    this.entries.clear();
    this.inflight.clear();
  }
}
