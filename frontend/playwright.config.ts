// A few journeys through the real binary with the web app in it, on a temporary database: what sits between the API and the
// screens, each tested on its own elsewhere. Run with `make test-e2e`. Nothing leaves the machine.
import { defineConfig, devices } from '@playwright/test';

const port = 18090;

export default defineConfig({
	testDir: 'e2e',
	workers: 1,
	fullyParallel: false,
	forbidOnly: Boolean(process.env.CI),
	retries: process.env.CI ? 1 : 0,
	reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
	use: {
		...devices['Pixel 7'], // how the app is used most
		channel: 'chrome', // the browser of the machine: nothing to download
		baseURL: `http://localhost:${port}`,
		locale: 'en-CA',
		timezoneId: 'America/Toronto',
		serviceWorkers: 'block',
		trace: 'retain-on-failure'
	},
	webServer: {
		command: 'sh e2e/serve.sh',
		url: `http://localhost:${port}/api/v1/health`,
		env: { PORT: String(port) },
		timeout: 180_000,
		reuseExistingServer: false
	}
});
