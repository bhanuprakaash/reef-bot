import { defineConfig } from "@playwright/test";

const out = process.env.VERIFY_OUT ?? "verify-out";
export default defineConfig({
  testMatch: "*.verify.ts",
  outputDir: `${out}/pw`,
  workers: 1,
  retries: 0,
  timeout: 90_000,
  expect: { timeout: 6_000 },
  reporter: [["list"], ["json", { outputFile: `${out}/report.json` }]],
  use: {
    browserName: "chromium",
    timezoneId: "Asia/Kolkata",
    locale: "en-US",
    screenshot: "only-on-failure",
    trace: "off",
    // CHROME is the browser on a machine without Playwright's own.
    launchOptions: { executablePath: process.env.CHROME },
  },
});
