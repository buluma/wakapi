const { defineConfig } = require('@playwright/test')
const path = require('node:path')

const port = '43149'
const baseURL = `http://127.0.0.1:${port}`

module.exports = defineConfig({
    testDir: __dirname,
    outputDir: 'test-results',
    use: { baseURL, browserName: 'chromium', locale: 'en-US', timezoneId: 'UTC' },
    webServer: {
        command: 'bash testing/browser/start-wakapi.sh',
        cwd: path.resolve(__dirname, '../..'),
        env: { WAKAPI_PORT: port, WAKAPI_PUBLIC_URL: baseURL },
        url: `${baseURL}/api/health`,
        timeout: 120_000,
        reuseExistingServer: false,
        gracefulShutdown: { signal: 'SIGTERM', timeout: 5000 },
    },
})
