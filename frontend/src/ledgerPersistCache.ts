import { onSessionChange, siteUser } from "./siteAccount";

const DB_NAME = "guanjia.ledger.cache.v1";
const STORE_NAME = "entries";
const CACHE_SCHEMA = 1;
const MAX_AGE_MS = 7 * 24 * 60 * 60 * 1000;
const MAX_ENTRIES = 64;

export interface PersistedCacheEntry<T = unknown> {
  key: string;
  scope: string;
  logicalKey: string;
  value: T;
  etag: string;
  savedAt: number;
  schema: number;
}

const mirror = new Map<string, PersistedCacheEntry>();
let hydratedScope = "";
let hydratingPromise: Promise<void> | null = null;
let hydratingTarget = "";
let dbPromise: Promise<IDBDatabase | null> | null = null;

export function currentCacheScope(): string {
  return siteUser.value?.id || "local";
}

function hasIDB(): boolean {
  return typeof indexedDB !== "undefined";
}

function openDB(): Promise<IDBDatabase | null> {
  if (!hasIDB()) return Promise.resolve(null);
  if (dbPromise) return dbPromise;
  dbPromise = new Promise<IDBDatabase | null>((resolve) => {
    try {
      const req = indexedDB.open(DB_NAME, 1);
      req.onupgradeneeded = () => {
        const db = req.result;
        if (!db.objectStoreNames.contains(STORE_NAME)) {
          db.createObjectStore(STORE_NAME, { keyPath: "key" });
        }
      };
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => {
        dbPromise = null;
        resolve(null);
      };
      req.onblocked = () => resolve(null);
    } catch {
      dbPromise = null;
      resolve(null);
    }
  });
  return dbPromise;
}

function scopedKey(scope: string, logicalKey: string): string {
  return `${scope}|${logicalKey}`;
}

function evictMirrorOverflow() {
  if (mirror.size <= MAX_ENTRIES) return;
  const entries = [...mirror.values()].sort((a, b) => a.savedAt - b.savedAt);
  const toDrop = entries.slice(0, mirror.size - MAX_ENTRIES);
  for (const item of toDrop) {
    mirror.delete(item.logicalKey);
    void deleteFromDB(item.key);
  }
}

async function writeToDB(entry: PersistedCacheEntry): Promise<void> {
  const db = await openDB();
  if (!db) return;
  await new Promise<void>((resolve) => {
    try {
      const tx = db.transaction(STORE_NAME, "readwrite");
      tx.objectStore(STORE_NAME).put(entry);
      tx.oncomplete = () => resolve();
      tx.onerror = () => resolve();
      tx.onabort = () => resolve();
    } catch {
      resolve();
    }
  });
}

async function deleteFromDB(fullKey: string): Promise<void> {
  const db = await openDB();
  if (!db) return;
  await new Promise<void>((resolve) => {
    try {
      const tx = db.transaction(STORE_NAME, "readwrite");
      tx.objectStore(STORE_NAME).delete(fullKey);
      tx.oncomplete = () => resolve();
      tx.onerror = () => resolve();
      tx.onabort = () => resolve();
    } catch {
      resolve();
    }
  });
}

export async function hydrateLedgerPersist(
  scope = currentCacheScope(),
): Promise<void> {
  if (!hasIDB()) {
    hydratedScope = scope;
    return;
  }
  if (hydratedScope === scope && !hydratingPromise) return;
  if (hydratingPromise && hydratingTarget === scope) return hydratingPromise;
  if (hydratedScope && hydratedScope !== scope) {
    mirror.clear();
  }
  hydratingTarget = scope;
  const task = (async () => {
    const db = await openDB();
    if (!db) {
      hydratedScope = scope;
      return;
    }
    const rows = await new Promise<PersistedCacheEntry[]>((resolve) => {
      try {
        const tx = db.transaction(STORE_NAME, "readonly");
        const req = tx.objectStore(STORE_NAME).getAll();
        req.onsuccess = () =>
          resolve(Array.isArray(req.result) ? req.result : []);
        req.onerror = () => resolve([]);
      } catch {
        resolve([]);
      }
    });
    if (hydratingTarget !== scope) return;
    mirror.clear();
    const now = Date.now();
    for (const row of rows) {
      if (
        !row ||
        row.scope !== scope ||
        row.schema !== CACHE_SCHEMA ||
        typeof row.logicalKey !== "string" ||
        typeof row.savedAt !== "number" ||
        now - row.savedAt > MAX_AGE_MS
      ) {
        if (
          row &&
          (row.schema !== CACHE_SCHEMA || now - row.savedAt > MAX_AGE_MS)
        )
          void deleteFromDB(row.key);
        continue;
      }
      mirror.set(row.logicalKey, row);
    }
    evictMirrorOverflow();
    hydratedScope = scope;
  })();
  hydratingPromise = task;
  try {
    await task;
  } finally {
    if (hydratingPromise === task) hydratingPromise = null;
  }
}

export function peekPersisted<T>(
  logicalKey: string,
): { value: T; etag: string; savedAt: number } | undefined {
  const scope = currentCacheScope();
  if (hydratedScope !== scope) return;
  const entry = mirror.get(logicalKey);
  if (!entry || entry.scope !== scope) return;
  if (Date.now() - entry.savedAt > MAX_AGE_MS) {
    mirror.delete(logicalKey);
    void deleteFromDB(entry.key);
    return;
  }
  return {
    value: entry.value as T,
    etag: entry.etag,
    savedAt: entry.savedAt,
  };
}

export function peekPersistedMatch<T>(
  matches: (logicalKey: string) => boolean,
): { logicalKey: string; value: T; etag: string; savedAt: number } | undefined {
  const scope = currentCacheScope();
  if (hydratedScope !== scope) return;
  const now = Date.now();
  for (const entry of mirror.values()) {
    if (entry.scope !== scope || !matches(entry.logicalKey)) continue;
    if (now - entry.savedAt > MAX_AGE_MS) {
      mirror.delete(entry.logicalKey);
      void deleteFromDB(entry.key);
      continue;
    }
    return {
      logicalKey: entry.logicalKey,
      value: entry.value as T,
      etag: entry.etag,
      savedAt: entry.savedAt,
    };
  }
}

export function putPersisted<T>(logicalKey: string, value: T, etag = ""): void {
  const scope = currentCacheScope();
  if (!hasIDB()) return;
  if (hydratedScope && hydratedScope !== scope) {
    mirror.clear();
  }
  hydratedScope = scope;
  const entry: PersistedCacheEntry<T> = {
    key: scopedKey(scope, logicalKey),
    scope,
    logicalKey,
    value,
    etag,
    savedAt: Date.now(),
    schema: CACHE_SCHEMA,
  };
  mirror.set(logicalKey, entry);
  evictMirrorOverflow();
  void writeToDB(entry);
}

export function dropPersisted(logicalKey: string): void {
  const scope = currentCacheScope();
  mirror.delete(logicalKey);
  if (!hasIDB()) return;
  void deleteFromDB(scopedKey(scope, logicalKey));
}

export function clearPersistedEtags(): void {
  for (const [key, entry] of mirror) {
    if (!entry.etag) continue;
    const updated: PersistedCacheEntry = { ...entry, etag: "" };
    mirror.set(key, updated);
    if (hasIDB()) void writeToDB(updated);
  }
}

export async function clearAllPersisted(): Promise<void> {
  mirror.clear();
  hydratedScope = "";
  hydratingTarget = "";
  const db = await openDB();
  if (!db) return;
  await new Promise<void>((resolve) => {
    try {
      const tx = db.transaction(STORE_NAME, "readwrite");
      tx.objectStore(STORE_NAME).clear();
      tx.oncomplete = () => resolve();
      tx.onerror = () => resolve();
      tx.onabort = () => resolve();
    } catch {
      resolve();
    }
  });
}

// Test helper: resets module state cleanly between tests.
export function __resetPersistMirrorForTest(): void {
  mirror.clear();
  hydratedScope = "";
  hydratingTarget = "";
  hydratingPromise = null;
  dbPromise = null;
}

onSessionChange(() => {
  void clearAllPersisted();
});
