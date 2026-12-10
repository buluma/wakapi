const { expect, test } = require('@playwright/test')
const { randomUUID } = require('node:crypto')

test('Projects renders the date and restores the filtered list from project details', async ({ page }) => {
    const username = 'browser-test'
    const password = randomUUID()
    const signup = await page.request.post('/signup', {
        form: { username, password, password_repeat: password, location: 'UTC' },
        maxRedirects: 0,
    })
    expect(signup.status()).toBe(302)

    await page.goto('/login')
    await page.getByPlaceholder('Username').fill(username)
    await page.getByPlaceholder('Password', { exact: true }).fill(password)
    await page.getByRole('button', { name: 'Log in', exact: true }).click()
    await expect(page).toHaveURL(/\/summary/)

    const key = await page.locator('#api-key-container').inputValue()
    const yesterday = new Date()
    yesterday.setUTCHours(12, 0, 0, 0)
    yesterday.setUTCDate(yesterday.getUTCDate() - 1)
    const heartbeats = [
        ['boreal-project', [0, 300, 600, 900, 1200]],
        ['atlas-project', [1800, 2100]],
    ].flatMap(([project, offsets]) => offsets.map(offset => ({
        entity: `/browser-test/${project}/main.go`,
        project,
        language: 'Go',
        type: 'file',
        category: 'coding',
        time: yesterday.getTime() / 1000 + offset,
    })))
    const seeded = await page.request.post('/api/heartbeat', {
        headers: { Authorization: `Bearer ${Buffer.from(key).toString('base64')}` },
        data: heartbeats,
    })
    expect(seeded.status()).toBe(201)
    expect((await seeded.json()).responses.map(([, status]) => status)).toEqual(heartbeats.map(() => 201))

    await page.getByRole('link', { name: 'Projects', exact: true }).click()
    await expect(page).toHaveURL(/\/projects\?range=today$/)
    await page.getByRole('button', { name: /^Today/ }).click()
    await page.locator('#time-picker-dropdown').getByRole('link', { name: /^Yesterday/ }).click()

    const caption = new Intl.DateTimeFormat('en-US', { dateStyle: 'medium', timeZone: 'UTC' }).format(yesterday)
    await expect(page.locator('#current-time-selection')).toHaveText('Yesterday')
    await expect(page.locator('#current-time-selection + span')).toHaveText(caption)

    await page.getByLabel('Search projects').fill('project')
    await page.getByLabel('Sort by').selectOption('time')
    await page.getByRole('search').locator('select[name="view"]').selectOption('list')
    await page.getByRole('search').getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(page.locator('.projects-list h2')).toHaveText(['boreal-project', 'atlas-project'])
    await page.getByRole('link', { name: 'boreal-project', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'Project "boreal-project"' })).toBeVisible()
    await page.getByRole('link', { name: 'Back to Projects' }).click()
    await expect(page.getByLabel('Search projects')).toHaveValue('project')
    await expect(page.getByLabel('Sort by')).toHaveValue('time')
    await expect(page.getByRole('search').locator('select[name="view"]')).toHaveValue('list')
    await expect(page.locator('#current-time-selection + span')).toHaveText(caption)
    await expect(page.locator('.projects-list h2')).toHaveText(['boreal-project', 'atlas-project'])
})
