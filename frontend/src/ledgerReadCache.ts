import type { ConditionalResult } from "./ledger";
import {
  peekPersisted,
  peekPersistedMatch,
  putPersisted,
} from "./ledgerPersistCache";

// A bounded read cache with optional user-scoped IndexedDB persistence.
// Values are validated before being stored and treated as immutable by consumers.
export class LedgerReadCache {
  private entries = new Map<
    string,
    { value: unknown; etag: string; until: number; bytes: number }
  >();
  private flights = new Map<
    string,
    {
      controller: AbortController;
      promise: Promise<unknown>;
      users: number;
      settled: boolean;
    }
  >();
  private bytes = 0;

  constructor(
    private ttl = 5 * 60_000,
    private maxEntries = 24,
    private maxBytes = 8 * 1024 * 1024,
    private now = Date.now,
    private persistPrefix = "",
  ) {}

  peek<T>(key: string): T | undefined {
    const entry = this.entries.get(key);
    if (entry) {
      if (entry.until <= this.now()) {
        this.drop(key);
      } else {
        this.entries.delete(key);
        this.entries.set(key, entry);
        return entry.value as T;
      }
    }
    if (this.persistPrefix) {
      return peekPersisted<T>(this.persistPrefix + key)?.value;
    }
  }

  peekEtag(key: string): string {
    const entry = this.entries.get(key);
    if (entry && entry.until > this.now() && entry.etag) return entry.etag;
    if (this.persistPrefix) {
      return peekPersisted(this.persistPrefix + key)?.etag ?? "";
    }
    return "";
  }

  find<T>(
    matches: (key: string) => boolean,
  ): { key: string; value: T } | undefined {
    for (const key of [...this.entries.keys()].reverse()) {
      if (!matches(key)) continue;
      const value = this.peek<T>(key);
      if (value !== undefined) return { key, value };
    }
    if (this.persistPrefix) {
      const prefix = this.persistPrefix;
      const found = peekPersistedMatch<T>(
        (logicalKey) =>
          logicalKey.startsWith(prefix) &&
          matches(logicalKey.slice(prefix.length)),
      );
      if (found) {
        return {
          key: found.logicalKey.slice(prefix.length),
          value: found.value,
        };
      }
    }
  }

  private drop(key: string) {
    const previous = this.entries.get(key);
    if (previous) this.bytes -= previous.bytes;
    this.entries.delete(key);
  }

  seed<T>(key: string, value: T, etag = "") {
    this.put(key, value, etag);
  }

  private put<T>(key: string, value: T, etag = "") {
    this.drop(key);
    if (this.persistPrefix) {
      putPersisted(this.persistPrefix + key, value, etag);
    }
    const bytes = new TextEncoder().encode(JSON.stringify(value)).length;
    if (bytes > this.maxBytes) return;
    while (
      this.entries.size >= this.maxEntries ||
      this.bytes + bytes > this.maxBytes
    )
      this.drop(this.entries.keys().next().value!);
    this.entries.set(key, { value, etag, bytes, until: this.now() + this.ttl });
    this.bytes += bytes;
  }

  clear() {
    this.entries.clear();
    this.bytes = 0;
    for (const flight of this.flights.values()) flight.controller.abort();
    this.flights.clear();
  }

  async fetch<T>(
    key: string,
    reader: (signal: AbortSignal) => Promise<T>,
    signal: AbortSignal,
    revalidate = true,
  ): Promise<T> {
    return this.fetchConditional(
      key,
      async (sharedSignal) => ({
        notModified: false,
        data: await reader(sharedSignal),
        etag: "",
      }),
      signal,
      revalidate,
    );
  }

  async fetchConditional<T>(
    key: string,
    reader: (
      signal: AbortSignal,
      etag: string,
    ) => Promise<ConditionalResult<T>>,
    signal: AbortSignal,
    revalidate = true,
  ): Promise<T> {
    if (signal.aborted) throw new DOMException("Read canceled", "AbortError");
    if (!revalidate) {
      const value = this.peek<T>(key);
      if (value !== undefined) return value;
    }
    let flight = this.flights.get(key);
    if (!flight) {
      const existing = this.peek<T>(key);
      const etag = existing !== undefined ? this.peekEtag(key) : "";
      const current = {
        controller: new AbortController(),
        promise: Promise.resolve<unknown>(undefined),
        users: 0,
        settled: false,
      };
      flight = current;
      this.flights.set(key, current);
      current.promise = Promise.resolve()
        .then(async () => {
          if (current.controller.signal.aborted)
            throw new DOMException("Read canceled", "AbortError");
          let res = await reader(current.controller.signal, etag);
          if (res.notModified) {
            if (existing !== undefined) {
              return { value: existing, etag: res.etag || etag };
            }
            res = await reader(current.controller.signal, "");
            if (res.notModified)
              throw new Error("Unexpected 304 without cached value");
          }
          return { value: res.data, etag: res.etag };
        })
        .then(({ value, etag: nextEtag }) => {
          // A canceled prefetch or pre-write request cannot repopulate the cache.
          if (
            current.controller.signal.aborted ||
            this.flights.get(key) !== current
          )
            throw new DOMException("Read superseded", "AbortError");
          this.put(key, value, nextEtag);
          return value;
        })
        .catch((error) => {
          // A failed refresh must not make an old snapshot look current later.
          if (this.flights.get(key) === current) this.drop(key);
          throw error;
        })
        .finally(() => {
          current.settled = true;
          if (this.flights.get(key) === current) this.flights.delete(key);
        });
    }
    const shared = flight;
    shared.users++;
    return new Promise<T>((resolve, reject) => {
      let finished = false;
      const finish = () => {
        if (finished) return false;
        finished = true;
        signal.removeEventListener("abort", abort);
        shared.users--;
        if (!shared.users && !shared.settled) {
          shared.controller.abort();
          if (this.flights.get(key) === shared) this.flights.delete(key);
        }
        return true;
      };
      const abort = () => {
        if (finish()) reject(new DOMException("Read canceled", "AbortError"));
      };
      signal.addEventListener("abort", abort, { once: true });
      shared.promise.then(
        (value) => {
          if (finish()) resolve(value as T);
        },
        (error) => {
          if (finish()) reject(error);
        },
      );
      if (signal.aborted) abort();
    });
  }
}
