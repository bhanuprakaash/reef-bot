import { defineConfig } from "@playwright/test";

// TestUI sets REEF_PW_DIR per run, inside the run's .test-results folder.
const dir = process.env.REEF_PW_DIR ?? "test-results";

export default defineConfig({
  testMatch: "*.spec.ts",
  outputDir: `${dir}/output`,
  fullyParallel: true,
  captureGitInfo: { commit: false, diff: false },
  retries: 0,
  timeout: 30_000,
  expect: { timeout: 10_000 },
  reporter: [
    ["list"],
    ["json", { outputFile: `${dir}/report.json` }],
    ["junit", { outputFile: `${dir}/junit.xml` }],
  ],
  use: {
    // make e2e-app runs the flows in WebKit, the engine family of the app's window.
    browserName: process.env.REEF_BROWSER === "webkit" ? "webkit" : "chromium",
    video: process.env.PW_VIDEO ? "on" : "off",
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
  },
});
