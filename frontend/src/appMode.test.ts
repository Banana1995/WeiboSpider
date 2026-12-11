// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { detectAppMode } from "./appMode";

function stubStorage() {
  const data = new Map<string, string>();
  const storage = {
    getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => {
      data.set(key, String(value));
    },
    removeItem: (key: string) => {
      data.delete(key);
    },
  };
  vi.stubGlobal("localStorage", storage);
  return storage;
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("detectAppMode", () => {
  it("defaults to web view in normal browsers and clears legacy localStorage flag", () => {
    const storage = stubStorage();
    storage.setItem("ledger.mobile-app", "1");
    expect(detectAppMode("", "Mozilla/5.0 Chrome/158.0.0.0")).toBe(false);
    expect(storage.getItem("ledger.mobile-app")).toBeNull();
  });

  it("enables app mode for LedgerApp User-Agent without requiring query param", () => {
    stubStorage();
    expect(
      detectAppMode(
        "",
        "Mozilla/5.0 (Linux; Android 16) Mobile Safari/537.36 LedgerApp/1",
      ),
    ).toBe(true);
  });

  it("supports ?app=1 transiently without writing localStorage, and ?app=0 overrides UA", () => {
    const storage = stubStorage();
    expect(detectAppMode("?app=1", "Mozilla/5.0 Chrome/158.0.0.0")).toBe(true);
    expect(storage.getItem("ledger.mobile-app")).toBeNull();
    expect(detectAppMode("", "Mozilla/5.0 Chrome/158.0.0.0")).toBe(false);
    expect(detectAppMode("?app=0", "Mozilla/5.0 Android LedgerApp/1")).toBe(
      false,
    );
  });
});
