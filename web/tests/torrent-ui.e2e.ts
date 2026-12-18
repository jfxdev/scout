import { test, expect, type Page } from '@playwright/test'

const magnet = 'magnet:?xt=urn:btih:1111111111111111111111111111111111111111&dn=Teste'
const profile = { id: 1, slug: 'spoongirl', name: 'SpoonGirl', kind: 'game', config: { torrent_category: 'Games', torrent_sources: ['publication'] }, feeds: 1, games: 1 }
const edition = (id: number) => ({ id, platform: id === 1 ? 'Windows' : 'Linux', version: '1.0', size: '4 GB', magnets: id === 1 ? [magnet] : [], torrent_urls: id === 2 ? ['https://example.org/teste.torrent'] : [], missing: [], links: [], sources: [] })
const game = { id: 1, profile_id: 1, title: 'Jogo de teste', cover: '', description: 'Descrição sintética', genres: ['Aventura'], developer: 'Estúdio', year: 2026, images: [], incomplete: false, editions: [edition(1), edition(2)] }
const summary = { id: 1, title: game.title, cover: '', genres: [], platforms: ['Windows'], editions: 2, magnet_editions: 2, torrents: 0, completed_torrents: 0, incomplete: false, updated_at: null }

async function mock(page: Page) {
  await page.route('**/api/**', async (route) => {
    const path = new URL(route.request().url()).pathname
    const values: Record<string, unknown> = {
      '/api/auth/session': { mode: 'password', authenticated: true, csrf: 'synthetic' },
      '/api/profiles': [profile],
      '/api/interpreters': [{ kind: 'game', label: 'Jogos', fields: [] }],
      '/api/profiles/1/games': [summary],
      '/api/games/1': { game, attempts: [] },
      '/api/torrents': { available: true, error: '', workers: [{ id: '1', name: 'Worker sintético', status: 'ACTIVE' }], unavailable_workers: [], torrents: [], links: [] },
      '/api/feeds/1/items': { feed: { id: 1, title: 'Feed sintético', url: '', profile_id: 1 }, items: [{ id: 'item', title: 'Publicação sintética', url: '', thumbnail: '', published: null, parsed: { status: 'complete', missing: [] }, game_id: 1, edition_id: 1, editions: 2, magnet_editions: 2, publication_id: 1 }], continuation: '' },
    }
    await route.fulfill({ status: values[path] ? 200 : 404, contentType: 'application/json', body: JSON.stringify(values[path] ?? { error: 'ausente' }) })
  })
}

test.beforeEach(async ({ page }) => { await mock(page) })

test('editor enforces at least one source and preserves category', async ({ page }) => {
  let saved: { config: { torrent_sources: string[]; torrent_category: string } }
  await page.route('**/api/profiles/1', async (route) => { saved = route.request().postDataJSON(); await route.fulfill({ json: profile }) })
  await page.goto('/perfis')
  await page.getByRole('button', { name: 'Editar SpoonGirl' }).click()
  const modal = page.getByRole('dialog')
  await expect(modal.getByLabel('Categoria no Gardarr')).toHaveValue('Games')
  const pub = modal.getByRole('checkbox', { name: 'Links da publicação' })
  const file = modal.getByRole('checkbox', { name: 'Arquivo .torrent pessoal' })
  await expect(pub).toBeChecked(); await expect(file).not.toBeChecked()
  await pub.uncheck(); await expect(modal.getByRole('button', { name: 'Salvar' })).toBeDisabled()
  await file.check(); await expect(modal.getByRole('button', { name: 'Salvar' })).toBeEnabled()
  await modal.getByRole('button', { name: 'Salvar' }).click()
  await expect(modal).not.toBeVisible()
  expect(saved.config.torrent_sources).toEqual(['file']); expect(saved.config.torrent_category).toBe('Games')
})

for (const path of ['/', '/feeds/1']) {
  test(`shortcut opens shared modal without navigation: ${path}`, async ({ page }) => {
    await page.goto(path)
    await page.getByRole('button', { name: /Adicionar torrent a/ }).click()
    await expect(page).toHaveURL(new RegExp(`${path === '/' ? '/$' : '/feeds/1$'}`))
    const modal = page.getByRole('dialog', { name: 'Adicionar torrent' })
    await expect(modal.getByText('Escolha a edição', { exact: false })).toBeVisible()
    await modal.getByRole('radio', { name: /Linux/ }).check()
    await modal.getByRole('button', { name: 'Continuar' }).click()
    await expect(modal.getByText('https://example.org/teste.torrent')).toBeVisible()
    await expect(modal.getByText('Arquivo .torrent pessoal')).toHaveCount(0)
    await expect(modal.getByLabel('Categoria no Gardarr')).toHaveValue('Games')
    await page.keyboard.press('Escape'); await expect(modal).not.toBeVisible()
  })
}

for (const width of [1200, 390, 320]) {
  test(`editions placement at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 }); await page.goto('/jogos/1')
    const title = await page.getByRole('heading', { name: 'Jogo de teste' }).boundingBox()
    const editions = await page.getByRole('heading', { name: 'Edições (2)' }).boundingBox()
    const desc = await page.getByText('Descrição sintética').boundingBox()
    expect(title && editions && desc).toBeTruthy()
    if (!title || !editions || !desc) return
    if (width >= 1024) { expect(editions.x).toBeGreaterThan(desc.x); expect(editions.y).toBeLessThan(desc.y) }
    else { expect(editions.y).toBeGreaterThan(title.y); expect(editions.y).toBeLessThan(desc.y) }
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  })
}

const longTitle = 'Expedição ao Arquipélago das Nuvens: Edição do Observatório com Mapas, Trilhas e o Atlas Hipermegaultracartográficointerplanetário'
const cardSummaries = [
  { ...summary, title: longTitle, cover: '/fixtures/ceu.svg', platforms: ['WIN64 / OS X, Linux', 'Windows, macOS', 'SteamOS'], incomplete: true, torrents: 2, completed_torrents: 1 },
  { ...summary, id: 2, title: 'Farol de Vidro', platforms: ['Windows'], incomplete: true, editions: 1, magnet_editions: 1, torrents: 1 },
  { ...summary, id: 3, title: 'Órbita Sete', cover: '/fixtures/ceu.svg', platforms: [], torrents: 1, editions: 1, magnet_editions: 1 },
  { ...summary, id: 4, title: 'Maré Alta', platforms: ['BSD', 'bsd'], editions: 1, magnet_editions: 1 },
]

for (const width of [1280, 390, 320]) {
  test(`game cards at ${width}px`, async ({ page }, testInfo) => {
    await page.setViewportSize({ width, height: width === 390 ? 1120 : 850 })
    await page.emulateMedia({ colorScheme: width === 390 ? 'light' : 'dark', reducedMotion: 'reduce' })
    await page.route('**/api/profiles/1/games*', (route) => route.fulfill({ json: cardSummaries }))
    await page.route('**/api/games/1', (route) => route.fulfill({ json: { game: { ...game, title: longTitle }, attempts: [] } }))
    await page.route('**/fixtures/ceu.svg', (route) => route.fulfill({
      contentType: 'image/svg+xml',
      body: '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 300 400"><rect width="300" height="400" fill="#f3d697"/><circle cx="115" cy="123" r="62" fill="#ed8f45"/><path d="M0 280 105 190l78 84 41-36 76 46v116H0Z" fill="#26475a"/><path d="m0 322 120-54 107 64 73-40v108H0Z" fill="#142936"/></svg>',
    }))

    const requests = new Set<string>()
    page.on('request', (request) => {
      const path = new URL(request.url()).pathname
      if (path.startsWith('/api/')) requests.add(path)
    })
    await page.goto('/')
    const titleLink = page.getByRole('link', { name: longTitle, exact: true })
    const card = page.getByRole('listitem').filter({ has: titleLink })
    const single = page.getByRole('listitem').filter({ has: page.getByRole('link', { name: 'Farol de Vidro' }) })
    const absent = page.getByRole('listitem').filter({ has: page.getByRole('link', { name: 'Órbita Sete' }) })
    const other = page.getByRole('listitem').filter({ has: page.getByRole('link', { name: 'Maré Alta' }) })
    await expect(titleLink).toBeVisible()
    await expect(card.locator('img')).toHaveJSProperty('complete', true)
    await expect(card.locator('[data-slot=badge]')).toHaveCount(3)
    await expect(single.locator('[data-slot=badge]')).toHaveCount(3)
    await expect(absent.locator('[data-slot=badge]')).toHaveCount(2)
    await expect(other.locator('[data-slot=badge]')).toHaveCount(1)
    await expect(card.getByText('Incompleta')).toBeVisible()

    const platforms = card.getByRole('group', { name: 'Plataformas' })
    await expect(platforms.getByRole('img')).toHaveCount(3)
    for (const name of ['Windows', 'macOS', 'Linux']) await expect(platforms.getByRole('img', { name })).toBeVisible()
    await expect(single.getByRole('group', { name: 'Plataformas' }).getByRole('img', { name: 'Windows' })).toBeVisible()
    await expect(single.locator('.lucide-image-off')).toBeVisible()
    await expect(absent.getByRole('group', { name: 'Plataformas' })).toHaveCount(0)
    await expect(other.getByRole('group', { name: 'Plataformas' }).getByRole('img', { name: 'BSD' })).toHaveCount(1)

    const complete = card.getByRole('img', { name: '2 torrents vinculados · 1 download concluído na última leitura' })
    const neutral = single.getByRole('img', { name: '1 torrent vinculado · Conclusão pendente de confirmação' })
    await expect(complete.locator('.lucide-download')).toBeVisible()
    await expect(complete.locator('.lucide-check')).toBeVisible()
    await expect(neutral.locator('.lucide-download')).toBeVisible()
    await expect(neutral.locator('.lucide-check')).toHaveCount(0)
    expect(await complete.evaluate((el) => getComputedStyle(el).backgroundColor))
      .not.toBe(await neutral.evaluate((el) => getComputedStyle(el).backgroundColor))

    await page.evaluate(() => document.fonts.ready)
    const lines = await titleLink.evaluate((el) => {
      const style = getComputedStyle(el)
      return { visible: el.clientHeight / parseFloat(style.lineHeight), clamped: el.scrollHeight > el.clientHeight, clamp: style.webkitLineClamp, wrap: style.overflowWrap }
    })
    expect(lines.visible).toBeCloseTo(4, 1)
    expect(lines).toMatchObject({ clamped: true, clamp: '4', wrap: 'anywhere' })
    const firstButton = card.getByRole('button', { name: /Adicionar torrent a/ })
    const secondButton = single.getByRole('button', { name: /Adicionar torrent a/ })
    expect((await firstButton.boundingBox())?.y).toBeCloseTo((await secondButton.boundingBox())?.y ?? 0, 0)
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    expect([...requests].sort()).toEqual(['/api/auth/session', '/api/profiles', '/api/profiles/1/games'])

    if (width !== 320) {
      await testInfo.attach(`fichas-${width}`, { body: await page.screenshot({ fullPage: true }), contentType: 'image/png' })
    }
    const windows = platforms.getByRole('img', { name: 'Windows' })
    await windows.hover()
    await expect(page.getByRole('tooltip')).toHaveText('Windows')
    await page.keyboard.press('Escape')
    await expect(page.getByRole('tooltip')).toHaveCount(0)
    await neutral.hover()
    await expect(page.getByRole('tooltip')).toHaveText('1 torrent vinculado · Conclusão pendente de confirmação')
    await titleLink.focus()
    await page.keyboard.press('Tab')
    await expect(windows).toBeFocused()
    await expect(page.getByRole('tooltip')).toHaveText('Windows')
    await page.keyboard.press('Tab')
    await expect(page.getByRole('tooltip')).toHaveText('macOS')
    if (width === 390) {
      await testInfo.attach('fichas-tooltip-390', { body: await page.screenshot(), contentType: 'image/png' })
    }
    await page.keyboard.press('Tab')
    await expect(page.getByRole('tooltip')).toHaveText('Linux')
    await page.keyboard.press('Tab')
    await expect(complete).toBeFocused()
    await expect(page.getByRole('tooltip')).toHaveText('2 torrents vinculados · 1 download concluído na última leitura')
    if (width === 1280) {
      await testInfo.attach('fichas-tooltip-1280', { body: await page.screenshot(), contentType: 'image/png' })
    }
    await page.keyboard.press('Tab')
    await expect(firstButton).toBeFocused()
    await page.keyboard.press('Enter')
    await expect(page.getByRole('dialog', { name: 'Adicionar torrent' })).toBeVisible()
    await expect(page).toHaveURL(/\/$/)
    await page.keyboard.press('Escape')
    await expect(page.getByRole('dialog')).toHaveCount(0)

    const cover = await card.locator('img').boundingBox()
    if (!cover) throw new Error('Capa sintética ausente')
    await page.mouse.click(cover.x + cover.width / 2, cover.y + cover.height / 2)
    await expect(page).toHaveURL(/\/jogos\/1$/)
    await expect(page.getByRole('heading', { name: longTitle, level: 1 })).toBeVisible()
  })
}

test('one edition offers each permitted source and posts the selected publication URL', async ({ page }) => {
  const both = { ...profile, config: { ...profile.config, torrent_sources: ['publication', 'file'] } }
  await page.route('**/api/profiles', (route) => route.fulfill({ json: [both] }))
  await page.route('**/api/games/1', (route) => route.fulfill({ json: { game: { ...game, editions: [edition(2)] }, attempts: [] } }))
  let sent = ''
  await page.route('**/api/editions/2/torrents', async (route) => { sent = route.request().postData() ?? ''; await route.fulfill({ json: { status: 'confirmed' } }) })
  await page.goto('/'); await page.getByRole('button', { name: /Adicionar torrent a/ }).click()
  const modal = page.getByRole('dialog', { name: 'Adicionar torrent' })
  await expect(modal.getByText('Escolha a edição', { exact: false })).toHaveCount(0)
  await expect(modal.getByRole('radio', { name: /Links da publicação/ })).toBeChecked()
  await modal.getByRole('radio', { name: /Arquivo .torrent pessoal/ }).check()
  await expect(modal.getByLabel('Arquivo .torrent', { exact: true })).toBeVisible()
  await modal.getByRole('radio', { name: /Links da publicação/ }).check()
  await modal.getByLabel('Worker').selectOption('1')
  await modal.getByRole('button', { name: 'Adicionar ao worker' }).click()
  await expect(modal).not.toBeVisible()
  expect(sent).toContain('torrent_url'); expect(sent).toContain('https://example.org/teste.torrent')
})


test('shortcut explains a page without editions', async ({ page }) => {
  await page.route('**/api/profiles/1/games*', (route) => route.fulfill({ json: [{ ...summary, editions: 0, magnet_editions: 0 }] }))
  await page.goto('/')
  const button = page.getByRole('button', { name: /Adicionar torrent a/ })
  await expect(button).toBeDisabled()
  await expect(page.getByText('Ficha sem edição.')).toBeVisible()
})
