const { expect, test } = require('@playwright/test')
const { randomUUID } = require('node:crypto')

const dayMs = 24 * 60 * 60 * 1000
// Comfortably longer than one run, which takes seconds.
const midnightMargin = 2 * 60 * 1000

// The Dashboard filter form only renders from the md breakpoint up, so its styles can only be compared on a desktop viewport.
test.use({ viewport: { width: 1280, height: 720 } })

// Runs in the page, so it cannot use anything from this file.
function filterStyle(element) {
    const style = getComputedStyle(element)
    return {
        appearance: style.appearance,
        height: style.height,
        width: style.width,
        paddingTop: style.paddingTop,
        paddingRight: style.paddingRight,
        paddingBottom: style.paddingBottom,
        paddingLeft: style.paddingLeft,
        backgroundColor: style.backgroundColor,
        backgroundImage: style.backgroundImage,
    }
}

// The search box grows and has no dropdown arrow, so it shares every filter style except these with the selects.
function sharedFilterStyle({ width, paddingRight, backgroundImage, ...shared }) {
    return shared
}

// The test computes its dates up front, but the server resolves Today and Yesterday on every page load. A run
// that crosses midnight UTC would compare different days, so one that starts just before midnight waits for it.
async function waitOutMidnight() {
    const untilMidnight = dayMs - (Date.now() % dayMs)
    if (untilMidnight > midnightMargin) return
    test.setTimeout(test.info().timeout + untilMidnight + 1000)
    await new Promise(resolve => setTimeout(resolve, untilMidnight + 1000))
}

test('Projects restores the list and report navigation preserves dates and supported filters', async ({ page }) => {
    await waitOutMidnight()
    // Every page this test visits must load without uncaught script errors.
    const pageErrors = []
    page.on('pageerror', error => pageErrors.push(`${page.url()}: ${error.message}\n${error.stack}`))
    // A retry reuses the same server and database, so a fixed name would fail its signup and hide the real failure.
    const username = `browser-test-${randomUUID()}`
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

    const projectsSearch = page.getByRole('search')
    const projectsSearchStyle = await projectsSearch.getByLabel('Search projects').evaluate(filterStyle)
    const projectsSelectStyles = [
        await projectsSearch.getByLabel('Sort by').evaluate(filterStyle),
        await projectsSearch.locator('select[name="view"]').evaluate(filterStyle),
    ]
    expect(await projectsSearch.locator('label').evaluateAll(labels => labels.map(label => label.innerText)))
        .toEqual(['Search projects', 'Sort by', 'View'])
    expect(projectsSelectStyles[0].backgroundImage).toMatch(/^url\(/)
    expect(parseFloat(projectsSearchStyle.width)).toBeGreaterThan(parseFloat(projectsSelectStyles[0].width))

    await page.getByLabel('Search projects').fill('project')
    await page.getByLabel('Sort by').selectOption('time')
    await page.getByRole('search').locator('select[name="view"]').selectOption('list')
    await page.getByRole('search').getByRole('button', { name: 'Apply filters', exact: true }).click()
    await expect(page.locator('.projects-list h2')).toHaveText(['boreal-project', 'atlas-project'])
    await page.getByRole('link', { name: 'boreal-project', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'Project "boreal-project"' })).toBeVisible()
    const mainMenu = page.locator('#main-menu')
    await expect(mainMenu.getByRole('link', { name: 'Projects', exact: true })).toHaveAttribute('aria-current', 'page')
    await expect(mainMenu.getByRole('link', { name: 'Dashboard', exact: true })).not.toHaveAttribute('aria-current', 'page')
    await page.getByRole('link', { name: 'Back to Projects' }).click()
    await expect(page.getByLabel('Search projects')).toHaveValue('project')
    await expect(page.getByLabel('Sort by')).toHaveValue('time')
    await expect(page.getByRole('search').locator('select[name="view"]')).toHaveValue('list')
    await expect(page.locator('#current-time-selection + span')).toHaveText(caption)
    await expect(page.locator('.projects-list h2')).toHaveText(['boreal-project', 'atlas-project'])

    const day = yesterday.toISOString().slice(0, 10)
    const tomorrowInRange = new Date(yesterday)
    tomorrowInRange.setUTCDate(yesterday.getUTCDate() + 1)
    const through = tomorrowInRange.toISOString().slice(0, 10)
    await page.goto(`/summary?from=${day}&to=${through}`)
    const filters = page.getByRole('form', { name: 'Dashboard filters' })
    const dashboardSelectStyle = await filters.getByLabel('Project').evaluate(filterStyle)
    expect(projectsSelectStyles).toEqual([dashboardSelectStyle, dashboardSelectStyle])
    expect(sharedFilterStyle(projectsSearchStyle)).toEqual(sharedFilterStyle(dashboardSelectStyle))
    await filters.getByLabel('Project').selectOption('boreal-project')
    await filters.getByLabel('Language').selectOption('Go')
    await filters.getByRole('button', { name: 'Apply filters' }).click()
    await expect(page.getByRole('link', { name: 'Remove Project: boreal-project' })).toBeVisible()
    await page.getByRole('link', { name: 'Remove Language: Go' }).click()
    await expect(page.getByRole('heading', { name: 'Project "boreal-project"' })).toBeVisible()

    await page.getByRole('link', { name: 'AI activity', exact: true }).click()
    await expect(page).toHaveURL(new RegExp(`/ai\\?end=${day}&project=boreal-project&range=custom&start=${day}$`))
    await expect(page.locator('#current-time-selection + span')).toHaveText(caption)
    await page.getByRole('link', { name: 'Dashboard', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'Project "boreal-project"' })).toBeVisible()
    await page.getByRole('link', { name: 'Insights', exact: true }).click()
    await expect(page).toHaveURL(new RegExp(`/insights\\?end=${day}&range=custom&start=${day}$`))
    await expect(page.locator('#current-time-selection + span')).toHaveText(caption)
    const daily = page.getByRole('region', { name: 'Daily activity' })
    const weekdays = page.getByRole('region', { name: 'Weekday averages' })
    await expect(daily.locator('time')).toHaveAttribute('datetime', day)
    await expect(weekdays).toHaveCount(0)

    await page.goto('/insights?range=7')
    const bars = daily.getByRole('button')
    await expect(bars).toHaveCount(7)
    await bars.nth(5).locator('.insights-bar').click()
    const selectedDay = daily.getByRole('status')
    await expect(selectedDay).toHaveText(await bars.nth(5).getAttribute('title'))
    await bars.nth(5).press('ArrowRight')
    await expect(bars.nth(6)).toBeFocused()
    await expect(selectedDay).toHaveText(/No activity$/)
    await expect(daily.getByRole('group', { name: 'Daily activity' })).toBeVisible()
    await expect(bars.nth(6)).toHaveAttribute('aria-current', 'true')
    await expect(bars.nth(5)).not.toHaveAttribute('aria-current')
    await expect(daily.locator('[aria-pressed]')).toHaveCount(0)
    await expect(weekdays.getByText('· 1 day', { exact: true })).toHaveCount(7)

    await page.goto(`/insights?range=custom&start=${day}&end=${through}`)
    await expect(daily.getByRole('button')).toHaveCount(2)
    await expect(weekdays.getByText('Not in range', { exact: true })).toHaveCount(5)
    await expect(weekdays.getByText('· 1 day', { exact: true })).toHaveCount(2)

    await page.goto('/insights?range=30')
    await expect(daily.getByRole('button')).toHaveCount(30)
    await expect(daily.getByRole('button').last().locator('.insights-bar-date')).toBeVisible()
    await page.goto('/insights?range=90')
    await expect(daily.getByRole('button')).toHaveCount(90)
    const calendarDay = daily.getByRole('button').first()
    await expect(calendarDay).toHaveClass('insights-day')
    await calendarDay.focus()
    await calendarDay.press('ArrowDown')
    await expect(daily.getByRole('button').nth(1)).toBeFocused()

    // Opening the Dashboard from All time must not save All time as the Dashboard's default range.
    await page.goto('/insights?range=all')
    await page.getByRole('link', { name: 'Dashboard', exact: true }).click()
    await expect(page).toHaveURL(/\/summary\?from=\d{4}-\d{2}-\d{2}&to=\d{4}-\d{2}-\d{2}$/)
    const saved = (await page.context().cookies()).find(c => c.name === 'wakapi_summary_interval')
    expect(saved?.value).not.toBe('any')

    // All time starts at the first recorded day, not the Unix epoch, and project links leave the saved range alone.
    const allTimeCaption = new Intl.DateTimeFormat('en-US', { dateStyle: 'medium', timeZone: 'UTC' }).formatRange(yesterday, new Date())
    await page.goto('/projects?range=all')
    await page.getByRole('link', { name: 'boreal-project', exact: true }).click()
    await expect(page).toHaveURL(new RegExp(`/summary\\?from=${day}&project=boreal-project&projects_query=[^&]+&to=\\d{4}-\\d{2}-\\d{2}$`))
    await expect(page.locator('#current-time-selection + span')).toHaveText(allTimeCaption)
    const afterProject = (await page.context().cookies()).find(c => c.name === 'wakapi_summary_interval')
    expect(afterProject?.value).not.toBe('any')
    await page.goto('/summary?interval=any')
    await expect(page.locator('#current-time-selection')).toHaveText('All Time')
    await expect(page.locator('#current-time-selection + span')).toHaveText(allTimeCaption)

    expect(pageErrors).toEqual([])
})
