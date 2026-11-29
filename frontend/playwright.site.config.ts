import { defineConfig } from "@playwright/test";
import options from "./playwright.options.config";
export default defineConfig({
  ...options,
  testMatch: ["**/site.e2e.ts", "**/ledger-record.e2e.ts"],
  webServer: Array.isArray(options.webServer)
    ? options.webServer
        .filter((server) => server.name !== "Quote SDK fixture")
        .map((server) => ({
          ...server,
          env: {
            ...server.env,
            E2E_LEDGER_ENABLED: "true",
            LEDGER_DEV_PROXY: "true",
          },
        }))
    : options.webServer,
});
