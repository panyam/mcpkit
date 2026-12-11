import { defineConfig } from "@playwright/test";

// scripts/ci.sh sets E2E_PORT to a free port, so two runs can sit side by side.
const PORT = Number(process.env.E2E_PORT) || 18790;

export default defineConfig({
  testDir: "tests",
  timeout: 60_000,
  use: { baseURL: `http://localhost:${PORT}` },
  webServer: {
    // The Go example itself, which serves /mcp and the /host page.
    command: `go run . -addr :${PORT}`,
    cwd: "..",
    url: `http://localhost:${PORT}/host`,
    reuseExistingServer: !process.env.CI && !process.env.E2E_PORT,
    timeout: 180_000,
  },
  // CI sets CHROME_PATH to the runner's Chrome (#1742). Unset, Playwright
  // uses its own Chromium.
  projects: [
    {
      name: "chromium",
      use: {
        browserName: "chromium",
        launchOptions: { executablePath: process.env.CHROME_PATH || undefined },
      },
    },
  ],
});
