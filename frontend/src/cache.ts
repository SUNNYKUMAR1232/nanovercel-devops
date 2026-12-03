type CacheEntry<T> = { data: T; ts: number };

const memCache = new Map<string, CacheEntry<unknown>>();
const inflight = new Map<string, Promise<unknown>>();
const PREFIX = 'nv_cache_';

export function getCached<T>(key: string): T | null {
  const mem = memCache.get(key);
  if (mem) return mem.data as T;
  try {
    const raw = localStorage.getItem(PREFIX + key);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as CacheEntry<T>;
    memCache.set(key, parsed);
    return parsed.data;
  } catch {
    return null;
  }
}

export async function fetchWithCache<T>(key: string, url: string, ttlMs = 15000): Promise<T> {
  const mem = memCache.get(key);
  if (mem && Date.now() - mem.ts < ttlMs) {
    return mem.data as T;
  }
  const existing = inflight.get(key);
  if (existing) return existing as Promise<T>;

  const p = fetch(url)
    .then(async (res) => {
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = (await res.json()) as T;
      const entry: CacheEntry<T> = { data, ts: Date.now() };
      memCache.set(key, entry);
      try {
        localStorage.setItem(PREFIX + key, JSON.stringify(entry));
      } catch {
        // ignore quota errors
      }
      return data;
    })
    .finally(() => {
      inflight.delete(key);
    });

  inflight.set(key, p);
  return p;
}

export function invalidateCache(keyPrefix?: string): void {
  for (const k of Array.from(memCache.keys())) {
    if (!keyPrefix || k.startsWith(keyPrefix)) memCache.delete(k);
  }
  try {
    for (let i = localStorage.length - 1; i >= 0; i--) {
      const k = localStorage.key(i);
      if (k && k.startsWith(PREFIX + (keyPrefix || ''))) {
        localStorage.removeItem(k);
      }
    }
  } catch {
    // ignore
  }
}
