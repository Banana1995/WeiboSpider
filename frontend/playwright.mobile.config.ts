import { defineConfig } from "@playwright/test";
import site from "./playwright.site.config";

// 手机视口的账本回归，复用隔离后端与 Vite 开发代理。
export default defineConfig({
  ...site,
  testMatch: ["**/mobile-layout.e2e.ts"],
});
