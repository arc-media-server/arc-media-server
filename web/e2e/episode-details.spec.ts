import { test as base, expect, type Page } from '@playwright/test';

async function chooseDisplay(page: Page, label: RegExp) {
 const select=page.getByRole('combobox',{name:'Display order',exact:true});
 const value=await select.locator('option').filter({hasText:label}).first().getAttribute('value');
 if(!value)throw new Error('Display option missing');
 await select.selectOption(value);
}

/** Episode ordering is the server owner's, in Edit, Metadata & ordering. */
async function openOrdering(page: Page) {
 await page.getByRole('button',{name:'More',exact:true}).click();
 await page.getByRole('menuitem',{name:'Edit…',exact:true}).click();
 await page.getByRole('tab',{name:'Metadata & ordering',exact:true}).click();
}
import type { Item, SeasonsResponse, OrderingsResponse } from '../src/lib/api';

const test = base.extend<{ media: { specials: string; movies: string } }>({
  media: async ({ page }, use) => {
    const reset = await fetch('http://127.0.0.1:18200/reset', { method: 'POST' });
    expect(reset.ok).toBe(true);
    const errors: string[] = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.context().route('**/*', route => {
      const url = new URL(route.request().url());
      return url.hostname === '127.0.0.1' || url.protocol === 'data:' ? route.continue() : route.abort();
    });
    expect((await page.request.post('/api/auth/setup', { data: { name: 'Owner', password: 'Episodes-fixture-123', local_bypass: false,
      tmdb_api_key: 'local-fixture-key', tvdb_api_key: 'local-fixture-key', region: 'GB' } })).ok()).toBeTruthy();
    expect((await page.request.patch('/api/settings', { data: { scan_automatic: false, scan_on_start: false, scan_interval_minutes: 0,
      preview_mode: 'off', detection_mode: 'off', analysis_enabled: false, metadata_refresh_enabled: false, auto_backups_enabled: false } })).ok()).toBeTruthy();
    await use(await reset.json());
    expect(errors, 'uncaught browser errors').toEqual([]);
  },
});

async function importShow(page: Page, path: string, detailsProvider?: 'tvdb') {
  const r = await page.request.post('/api/libraries', { data: { name: 'Episode fixtures', kind: 'shows', source_ordering: 'tmdb_aired', details_provider: detailsProvider, paths: [path] } });
  expect(r.ok()).toBeTruthy(); const lib = await r.json();
  await expect.poll(async () => (await (await page.request.get(`/api/libraries/${lib.id}/scan`)).json()).running).toBe(false);
  const series: Item = (await (await page.request.get(`/api/items?library_id=${lib.id}&kind=series`)).json()).items[0];
  expect(series.title).toBe('Fixture Show');
  const refresh = await page.request.post(`/api/series/${series.id}/refresh?deep=1`);
  expect(refresh.ok(), await refresh.text()).toBeTruthy();
  await expect.poll(async () => (await (await page.request.get(`/api/libraries/${lib.id}/scan`)).json()).running).toBe(false);
  const seasons: SeasonsResponse = await (await page.request.get(`/api/series/${series.id}/seasons`)).json();
  const episodes = seasons.seasons.flatMap(s => s.episodes);
  expect(episodes).toHaveLength(4);
  return { series, episodes };
}

test('metadata info shows and copies stored IDs with admin access and a manual fallback', async ({ page, media }) => {
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
  const { series, episodes } = await importShow(page, media.specials, 'tvdb');
  const movies = await page.request.post('/api/libraries', { data: { name: 'Movie fixtures', kind: 'movies', paths: [media.movies] } });
  expect(movies.ok()).toBeTruthy();
  const library = await movies.json();
  await expect.poll(async () => (await (await page.request.get(`/api/libraries/${library.id}/scan`)).json()).running).toBe(false);
  const items: Item[] = (await (await page.request.get(`/api/items?library_id=${library.id}&kind=movie`)).json()).items;
  const movie = items.find(item => item.title === 'Arc Movie')!;
  const unmatched = items.find(item => item.title === 'Unmatched Mystery')!;
  const opening = episodes.find(ep => ep.title === 'Opening')!;
  const panel = page.getByRole('dialog', { name: 'Metadata info', exact: true });
  const open = async (trigger = 'More') => {
    await page.getByRole('button', { name: trigger, exact: true }).click();
    await page.getByRole('menuitem', { name: 'Metadata info…', exact: true }).click();
    await expect(panel).toBeVisible();
  };
  const expectField = async (label: string, value: string) => {
    const row = panel.getByText(label, { exact: true }).locator('..');
    await expect(row.locator('dd')).toHaveText(value);
  };
  const close = () => page.keyboard.press('Escape');

  await page.goto(`/movie/${movie.id}`);
  await open();
  await expectField('Title', 'Arc Movie');
  await expectField('Year', '2020');
  await expectField('Configured metadata source', 'TMDB');
  await expectField('TMDB ID', '101');
  await panel.getByRole('button', { name: 'Copy JSON' }).click();
  await expect(panel.getByRole('status')).toHaveText('Metadata JSON copied.');
  expect(JSON.parse(await page.evaluate(() => navigator.clipboard.readText()))).toEqual({
    title: 'Arc Movie', year: 2020, metadata_source: 'tmdb', tmdb_id: 101, tvdb_id: null, imdb_id: null,
  });
  await close();

  await page.goto(`/movie/${unmatched.id}`);
  await open();
  await expectField('Configured metadata source', 'Unavailable');
  await expectField('TMDB ID', 'Not set');
  await close();

  await page.goto(`/series/${series.id}`);
  await open();
  await expectField('Configured metadata source', 'TheTVDB');
  await expectField('TheTVDB ID', '601');
  await close();

  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`/series/${series.id}/season/1`);
  await open('More for Opening');
  await expectField('Show', 'Fixture Show');
  await expectField('Episode', 'S1 · E1');
  await expectField('Configured metadata source', 'TMDB');
  await expectField('TMDB ID', String(opening.tmdb_id));
  await expectField('TheTVDB ID', String(opening.tvdb_id));
  await expectField('IMDb ID', 'Not set');
  // Match LAN HTTP in browsers that do not expose the asynchronous clipboard.
  await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', { value: undefined }));
  await panel.getByRole('button', { name: 'Copy JSON' }).click();
  const fallback = panel.getByRole('textbox', { name: 'Metadata JSON' });
  await expect(fallback).toBeFocused();
  const text = await fallback.inputValue();
  expect(JSON.parse(text)).toEqual({
    title: 'Opening', series_title: 'Fixture Show', season_number: 1, episode_number: 1,
    metadata_source: 'tmdb', tmdb_id: opening.tmdb_id, tvdb_id: opening.tvdb_id, imdb_id: null,
  });
  expect(await fallback.evaluate((area: HTMLTextAreaElement) => [area.selectionStart, area.selectionEnd])).toEqual([0, text.length]);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await close();

  const viewer = await (await page.request.post('/api/profiles', { data: { name: 'Viewer' } })).json();
  expect((await page.request.post('/api/auth/profile', { data: { id: viewer.id } })).ok()).toBeTruthy();
  await page.reload();
  await page.getByRole('button', { name: 'More for Opening', exact: true }).click();
  await expect(page.getByRole('menuitem', { name: 'Metadata info…', exact: true })).toHaveCount(0);
});

test('show refresh displays poster progress and adds timestamped Activity history', async ({ page, media }) => {
  const { series } = await importShow(page, media.specials);
  const path = `/series/${series.id}`;
  const gate = (hold: boolean) => fetch(`http://127.0.0.1:18200/metadata-hold-episodes?hold=${Number(hold)}&provider=tmdb`, { method: 'POST' });
  const history = async () => (await (await page.request.get('/api/activity?history=1')).json()).metadata_history;
  const previous = (await history())[0].id;

  await page.goto(path);
  await expect(page.getByRole('link', { name: /^Season 1/ })).toBeVisible();
  await gate(true);
  try {
    await page.getByRole('button', { name: 'More', exact: true }).click();
    await page.getByRole('menuitem', { name: 'Refresh metadata', exact: true }).click();
    await expect(page.getByRole('status').filter({ hasText: 'Updating metadata for Fixture Show' })).toBeVisible();
    const season = page.getByRole('link', { name: /^Season 1/ });
    await expect(season.getByText('Updating metadata', { exact: true })).toBeVisible();
    await expect(page.getByText('Updating metadata', { exact: true }).first()).toBeVisible();
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(page.getByRole('status').filter({ hasText: 'Updating metadata for Fixture Show' })).toBeVisible();
    await expect(season.getByText('Updating metadata', { exact: true })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await page.setViewportSize({ width: 1280, height: 720 });
  } finally {
    await gate(false);
  }
  await expect(page.getByText('Updating metadata', { exact: true })).toHaveCount(0);
  await expect.poll(async () => (await history()).filter((entry: { id: number }) => entry.id > previous).length).toBe(4);
  const milestones: { id: number; outcome: string; season?: number }[] = (await history()).filter((entry: { id: number }) => entry.id > previous);
  expect(milestones[0]).toMatchObject({ outcome: 'finished' });
  expect(milestones[0].season).toBeUndefined();
  expect(milestones.slice(1, 3).map(entry => entry.season).sort()).toEqual([0, 1]);
  expect(milestones[3]).toMatchObject({ outcome: 'started' });

  await page.getByRole('button', { name: /^Activity/ }).click();
  await page.getByRole('link', { name: 'Activity history', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Activity history' })).toBeVisible();
  const timeline = page.getByRole('region', { name: 'Metadata updates' });
  await expect(timeline.getByRole('listitem').first()).toContainText('Updated metadata for Fixture Show');
  await expect(timeline.getByRole('listitem').first().getByRole('link')).toHaveAttribute('href', path);
  await expect(timeline.getByRole('listitem').first().locator('time')).toHaveAttribute('datetime', /^\d{4}-/);
  await expect(timeline.getByRole('listitem').filter({ hasText: /Saved episode metadata for Fixture Show \(2020\) · Season 1/ }).first()).toBeVisible();

  const viewer = await (await page.request.post('/api/profiles', { data: { name: 'Viewer' } })).json();
  expect((await page.request.post('/api/auth/profile', { data: { id: viewer.id } })).ok()).toBeTruthy();
  expect((await page.request.get('/api/activity?history=1')).status()).toBe(403);
  await page.goto('/activity');
  await expect(page).toHaveURL(/\/settings$/);
});

test('fast refresh acknowledges every season in the displayed order', async ({ page, media }) => {
  const { series } = await importShow(page, media.specials);
  const path = `/series/${series.id}`;
  const orders: OrderingsResponse = await (await page.request.get(`/api${path}/orderings`)).json();
  const display = orders.orderings.find(order => order.source === 'tvdb_aired')!;
  expect(orders.source_ordering).toBe('tmdb_aired');
  expect((await page.request.put(`/api${path}/display-ordering`, { data: { ordering_id: display.id } })).ok()).toBe(true);

  await page.goto(path);
  const season = page.getByRole('link', { name: /^Season 1/ });
  const specials = page.getByRole('link', { name: /^Specials/ });
  await expect(season).toBeVisible();
  await expect(specials).toBeVisible();
  const finished = page.waitForResponse(response => response.url().endsWith(`/api${path}/refresh`) && response.request().method() === 'POST');
  await page.getByRole('button', { name: 'More', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Refresh metadata', exact: true }).click();
  const response = await finished;
  expect(response.ok()).toBe(true);
  expect(await response.json()).toMatchObject({
    display_ordering_id: display.id, refreshed_seasons: expect.arrayContaining([0, 1]),
  });
  await expect(season.getByText('Metadata updated', { exact: true })).toBeVisible();
  await expect(specials.getByText('Metadata updated', { exact: true })).toBeVisible();
  await expect(page.getByText('Metadata updated', { exact: true })).toHaveCount(0);
});

test('metadata ordering: staged file order, Retry, scoped refresh and independent display on phone', async ({page,media},info)=>{
  const {series,episodes}=await importShow(page,media.specials);
  const initialOrders: OrderingsResponse = await (await page.request.get(`/api/series/${series.id}/orderings`)).json();
  const tvdb = initialOrders.orderings.find(o => o.source === 'tvdb_aired')!;
  expect(initialOrders.display_choice_id).toBe(0);
  const first=episodes.find(e=>e.title==='Opening')!;
  const before=await (await page.request.get(`/api/items/${first.id}`)).json();
  expect((await page.request.put(`/api/items/${first.id}/progress`,{data:{position_ms:70000,duration_ms:120000,state:'stopped'}})).ok()).toBeTruthy();
  await page.goto(`/series/${series.id}`);
  const open=()=>openOrdering(page);
  const dialog=page.getByRole('dialog',{name:'Edit',exact:true});
  await open();
  await expect(dialog.getByRole('combobox',{name:'Display order',exact:true})).toHaveValue(String(initialOrders.display_ordering_id));
  await expect(dialog.getByRole('combobox',{name:'Display order',exact:true}).locator('option[value="inherit"]')).toHaveCount(0);
  await expect(dialog.getByText('Details From',{exact:true})).toHaveCount(0);
  await expect(dialog.getByText(/come from the library’s metadata provider, TMDB/)).toBeVisible();
  await dialog.getByRole('combobox',{name:'File episode order',exact:true}).selectOption('tvdb_aired');
  await expect(dialog.getByRole('combobox',{name:'Display order',exact:true})).toHaveValue(String(tvdb.id));
  await dialog.getByRole('button',{name:'Cancel',exact:true}).click();
  expect((await (await page.request.get(`/api/items/${series.id}`)).json()).source_ordering??'').toBe('');
  let fail=true;
  await page.route(`**/api/items/${series.id}`,route=>route.request().method()==='PATCH'&&fail?route.fulfill({status:503,json:{error:'File order unavailable'}}):route.continue());
  await open();
  await dialog.getByRole('combobox',{name:'File episode order',exact:true}).selectOption('tvdb_aired');
  await dialog.getByRole('button',{name:'Save',exact:true}).click();
  await expect(dialog.getByRole('alert')).toContainText('File order unavailable');
  fail=false;await dialog.getByRole('button',{name:'Retry',exact:true}).click();
  await expect(dialog).not.toBeVisible();
  expect((await (await page.request.get(`/api/items/${series.id}`)).json()).source_ordering).toBe('tvdb_aired');
  const savedOrders: OrderingsResponse = await (await page.request.get(`/api/series/${series.id}/orderings`)).json();
  expect(savedOrders.display_choice_id).toBe(tvdb.id);
  const status=await (await page.request.get(`/api/libraries/${series.library_id}/scan`)).json();
  expect(status).toMatchObject({operation:'refresh',running:false,files_seen:0,files_probed:0});
  const after=await (await page.request.get(`/api/items/${first.id}`)).json();
  expect(after.user_data.position_ms).toBe(70000);
  expect(after.files.map((f:{id:number})=>f.id)).toEqual(before.files.map((f:{id:number})=>f.id));
  await page.setViewportSize({width:390,height:844});
  await open();
  await expect(dialog.getByRole('combobox',{name:'File episode order',exact:true})).toHaveValue('tvdb_aired');
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
  await dialog.getByRole('button',{name:'Save',exact:true}).click({trial:true});
  const boxes=await dialog.getByRole('combobox').evaluateAll(elements=>elements.map(element=>{
    const box=element.getBoundingClientRect();return {x:box.x,width:box.width};
  }));
  expect(boxes).toHaveLength(3);
  for(const box of boxes.slice(1)){
    expect(box.x).toBeCloseTo(boxes[0].x,0);expect(box.width).toBeCloseTo(boxes[0].width,0);
  }
  await page.screenshot({path:info.outputPath('show-metadata-ordering-phone.png')});
  await chooseDisplay(page,/TMDB.*Aired Order/);
  await dialog.getByRole('button',{name:'Save',exact:true}).click();
  await expect(dialog).not.toBeVisible();
  expect((await (await page.request.get(`/api/items/${series.id}`)).json()).source_ordering).toBe('tvdb_aired');
});

test('episode details: imported credits/counts, keyboard/phone, provider switching and preserved identity', async ({ page, media }, info) => {
  const { series, episodes } = await importShow(page, media.specials);
  const ep = episodes.find(e => e.title === 'Opening')!;
  const before = await (await page.request.get(`/api/items/${ep.id}`)).json();
  expect(before.credits.map((c: { name: string }) => c.name)).toEqual(['Fixture Guest', 'Fixture Director', 'Fixture Writer']);
  expect((await page.request.patch(`/api/items/${ep.id}`, { data: { title: 'My opening', overview: 'The opening episode follows the visitors as they arrive in town and discover an unexpected mystery. Their search brings old friends together and starts a journey with consequences for everyone.' } })).ok()).toBeTruthy();
  expect((await page.request.put(`/api/items/${ep.id}/progress`, { data: { position_ms: 70000, duration_ms: 120000, state: 'stopped' } })).ok()).toBeTruthy();
  await page.goto(`/series/${series.id}`);
  await expect(page.getByText('14 episodes', { exact: true })).toBeVisible();
  // Episodes are on their season's page.
  await page.getByRole('link', { name: /^Season 1\b/ }).click();
  await expect(page).toHaveURL(`/series/${series.id}/season/1`);
  // Only Watched and More sit on an episode row, always visible; the rest is in More.
  const more = page.getByRole('button', { name: 'More for My opening', exact: true });
  const actions = more.locator('../..');
  const openDetails = async () => { await more.click(); await page.getByRole('menuitem', { name: 'Episode details…', exact: true }).click(); };
  for (const width of [1440, 1280, 1100, 1024, 900, 640, 390]) {
    await page.setViewportSize({ width, height: 900 });
    await more.scrollIntoViewIfNeeded();
    const boxes = await actions.getByRole('button').evaluateAll(buttons => buttons.map(button => {
      const r = button.getBoundingClientRect(); return { x: r.x, y: r.y, right: r.right, bottom: r.bottom };
    }));
    expect(boxes).toHaveLength(2);
    expect(await actions.getByRole('button').evaluateAll(buttons => buttons.map(b => b.getAttribute('aria-label')))).toEqual(['Mark as Watched', 'More for My opening']);
    expect(Math.max(...boxes.map(b => b.y)) - Math.min(...boxes.map(b => b.y)), `single action row at ${width}px`).toBeLessThan(6);
    expect((await page.getByRole('heading', { name: 'My opening', exact: true }).locator('..').boundingBox())!.width, `readable episode text at ${width}px`).toBeGreaterThanOrEqual(180);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await page.screenshot({ path: info.outputPath(`episode-actions-${width}.png`) });
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  await more.focus(); await page.keyboard.press('Enter');
  await expect(page.getByRole('menuitem')).toHaveText(['Watch Together', 'Play next', 'Add to queue', 'Add to Playlist…', 'Playback options…', 'Episode details…', 'Media Info…', 'Edit…', 'Metadata info…', 'Optimize…']);
  await page.getByRole('menuitem', { name: 'Episode details…', exact: true }).focus(); await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'My opening', exact: true });
  await expect(dialog.getByText('Fixture Director', { exact: true })).toBeVisible();
  await expect(dialog.getByText('Fixture Writer', { exact: true })).toBeVisible();
  await expect(dialog.getByText('Fixture Guest', { exact: true })).toBeVisible();
  await expect(page.locator('video')).toHaveCount(0);
  await page.screenshot({ path: info.outputPath('episode-details-desktop.png') });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.screenshot({ path: info.outputPath('episode-details-phone.png') });
  await page.keyboard.press('Escape');
  expect((await page.request.patch(`/api/items/${series.id}`, { data: { source_ordering: 'tvdb_aired' } })).ok()).toBeTruthy();
  const changed = await (await page.request.get(`/api/items/${ep.id}`)).json();
  expect(changed.credits ?? []).toEqual([]);
  expect(changed.title).toBe('My opening'); expect(changed.user_data.position_ms).toBe(70000);
  expect(changed.files.map((f: { id: number }) => f.id)).toEqual(before.files.map((f: { id: number }) => f.id));
  await openDetails();
  await expect(dialog).toContainText('No cast or crew supplied by the file episode order provider.');
  await expect(dialog.getByText('Fixture Guest', { exact: true })).toHaveCount(0);
  await page.keyboard.press('Escape');
  expect((await page.request.patch(`/api/items/${series.id}`, { data: { source_ordering: 'tmdb_aired' } })).ok()).toBeTruthy();
  const restored = await (await page.request.get(`/api/items/${ep.id}`)).json();
  expect(restored.credits).toHaveLength(3); expect(restored.title).toBe('My opening');
  await openDetails();
  await expect(dialog.getByText('Fixture Guest', { exact: true })).toBeVisible();
});

test('episode details: unavailable request Retry and spoiler protection do not start playback', async ({ page, media }) => {
  const { series } = await importShow(page, media.specials);
  let fail = true;
  await page.route('**/api/items/*', route => route.request().method() === 'GET' && fail
    ? route.fulfill({ status: 503, json: { error: 'Episode details unavailable' } }) : route.continue());
  await page.goto(`/series/${series.id}/season/1`);
  await page.getByRole('button', { name: 'More for Opening', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Episode details…', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Opening', exact: true });
  await expect(dialog.getByRole('alert')).toContainText('Episode details unavailable');
  fail = false; await dialog.getByRole('button', { name: 'Retry', exact: true }).click();
  await expect(dialog.getByText('Fixture Guest', { exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  expect((await page.request.patch('/api/me/prefs', { data: { hide_spoilers: true } })).ok()).toBeTruthy();
  await page.reload();
  await page.getByRole('button', { name: 'More for Opening', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Episode details…', exact: true }).click();
  await expect(dialog).toContainText('Description and guest appearances hidden until you watch it.');
  await expect(dialog.getByText('Fixture Guest', { exact: true })).toHaveCount(0);
  await expect(page.locator('video')).toHaveCount(0);
});

test('inline specials: imported hints, save Retry, traversal, unknown fallback and the owner’s choice for every profile', async ({ page, media }, info) => {
  const { series, episodes } = await importShow(page, media.specials);
  const first = episodes.find(e => e.title === 'Opening')!;
  const special = episodes.find(e => e.title === 'Interlude')!;
  const last = episodes.find(e => e.title === 'Return')!;
  await page.goto(`/series/${series.id}`);
  let fail = true;
  await page.route('**/api/series/*/specials', route => fail ? route.fulfill({ status: 503, json: { error: 'Specials save unavailable' } }) : route.continue());
  const menu = async () => { await openOrdering(page); };
  await menu(); await page.getByRole('combobox',{name:'Specials in seasons',exact:true}).selectOption('on'); await page.getByRole('button',{name:'Save',exact:true}).click();
  await expect(page.getByRole('alert')).toContainText('Specials save unavailable');
  expect((await (await page.request.get(`/api/series/${series.id}/orderings`)).json()).inline_specials).toBe(false);
  fail = false; await page.getByRole('button', { name: 'Retry', exact: true }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await page.goto(`/series/${series.id}/season/1`);
  await expect(page.getByRole('button', { name: 'More for Interlude', exact: true })).toBeVisible();
  await expect(page.getByText('Special 1', { exact: true })).toBeVisible();
  const next = await (await page.request.get(`/api/items/${first.id}/next`)).json(); expect(next.id).toBe(special.id);
  expect((await (await page.request.get(`/api/items/${special.id}/next`)).json()).id).toBe(last.id);
  const ordered: SeasonsResponse = await (await page.request.get(`/api/series/${series.id}/seasons`)).json();
  expect(ordered.seasons[0].episodes.map(e => e.title)).toEqual(['Opening', 'Interlude', 'Return']);
  expect(ordered.seasons[1].episodes.map(e => e.title)).toEqual(['Unplaced Extra']);
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.screenshot({ path: info.outputPath('inline-specials-phone.png'), fullPage: true });
  const user = await (await page.request.post('/api/profiles', { data: { name: 'Other viewer' } })).json();
  expect((await page.request.post('/api/auth/profile', { data: { id: user.id } })).ok()).toBeTruthy();
  await page.reload();
  // Other profiles follow the owner's choice and can't change it.
  await expect(page.getByRole('button', { name: 'More for Interlude', exact: true })).toBeVisible();
  expect((await page.request.patch(`/api/series/${series.id}/specials`, { data: { inline_specials: false } })).status()).toBe(403);
  expect((await (await page.request.get(`/api/series/${series.id}/orderings`)).json()).inline_specials).toBe(true);
});

test('season posters offer direct editing and season-specific actions', async ({ page, media }) => {
  const { series } = await importShow(page, media.specials);
  await page.goto(`/series/${series.id}`);
  await expect(page.getByRole('button', { name: 'More', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Show Missing', exact: true })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Episode ordering…', exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'More', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Edit…', exact: true }).click();
  const showEditor = page.getByRole('dialog', { name: 'Edit', exact: true });
  await expect(showEditor.getByRole('tab', { name: 'Seasons', exact: true })).toHaveCount(0);
  await showEditor.getByRole('button', { name: 'Cancel', exact: true }).click();
  const more = page.getByRole('button', { name: 'More for Season 1', exact: true });
  await more.click();
  const playSeason = page.getByRole('menuitem', { name: 'Play all episodes', exact: true });
  await expect(playSeason).toBeEnabled();
  await expect(page.getByRole('menu')).toHaveCSS('min-width', '208px');
  await expect(page.getByRole('menu')).toHaveCSS('max-width', '224px');
  await expect(playSeason.locator('svg')).toHaveCSS('width', '16px');
  await expect(page.getByRole('menuitem', { name: 'Shuffle Season', exact: true })).toBeEnabled();
  await expect(page.getByRole('menuitem', { name: /edit/i })).toHaveCount(0);
  const seasonsAPI = async (): Promise<SeasonsResponse> => (await page.request.get(`/api/series/${series.id}/seasons`)).json();
  const watched = async () => (await seasonsAPI()).seasons.map(season => season.episodes.filter(episode => episode.user_data?.played).length);
  const before = await watched();
  const seasonIndex = (await seasonsAPI()).seasons.findIndex(season => season.season_number === 1);
  const marked = [...before];
  marked[seasonIndex] = 2;
  await page.getByRole('menuitem', { name: 'Mark as Watched', exact: true }).click();
  await expect.poll(watched).toEqual(marked);
  await more.click();
  const unwatch = page.getByRole('menuitem', { name: 'Mark as Unwatched', exact: true });
  await expect(unwatch).toBeEnabled();
  await unwatch.click();
  await expect.poll(watched).toEqual(before);

  await page.getByRole('button', { name: 'Edit Season 1', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Edit season', exact: true });
  await dialog.getByRole('textbox', { name: 'Name', exact: true }).fill('');
  await expect(dialog.getByRole('button', { name: 'Save', exact: true })).toBeDisabled();
  await dialog.getByRole('textbox', { name: 'Name', exact: true }).fill('The First Run');
  await dialog.getByRole('textbox', { name: 'Summary', exact: true }).fill('A summary written by hand.');
  let fail = true;
  await page.route(`**/api/series/${series.id}/seasons/1*`, route => route.request().method() === 'PATCH' && fail
    ? route.fulfill({ status: 503, json: { error: 'Season save unavailable' } }) : route.continue());
  await dialog.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dialog.getByRole('alert')).toContainText('Season save unavailable');
  fail = false;
  await dialog.getByRole('button', { name: 'Retry', exact: true }).click();
  await expect(dialog).not.toBeVisible();
  // The show's Seasons row and the season's own page take the new name and summary.
  await page.getByRole('link', { name: /^The First Run\b/ }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'The First Run', exact: true })).toBeVisible();
  await expect(page.getByText('A summary written by hand.', { exact: true })).toBeVisible();
  const editSeason = page.getByRole('button', { name: 'Edit season', exact: true });
  await expect(editSeason).toHaveText('');
  await expect(editSeason).toHaveCSS('width', '48px');
  await editSeason.click();
  await expect(dialog.getByRole('textbox', { name: 'Name', exact: true })).toHaveValue('The First Run');
  await dialog.getByRole('button', { name: 'Cancel', exact: true }).click();
  const saved: SeasonsResponse = await (await page.request.get(`/api/series/${series.id}/seasons`)).json();
  const season = saved.seasons.find(s => s.season_number === 1)!;
  expect(season.name).toBe('The First Run');
  expect([...season.locked_fields].sort()).toEqual(['name', 'overview']);
});

test('named display choices preserve inherited storage and a manual choice after a file-order edit wins', async ({ page, media }) => {
  const { series } = await importShow(page, media.specials);
  const url = `/api/series/${series.id}/orderings`;
  const initial: OrderingsResponse = await (await page.request.get(url)).json();
  const tmdb = initial.orderings.find(o => o.source === 'tmdb_aired')!;
  const tvdb = initial.orderings.find(o => o.source === 'tvdb_aired')!;
  let writes = 0;
  page.on('request', r => { if (r.method() === 'PUT' && r.url().endsWith('/display-ordering')) writes++; });
  await page.goto(`/series/${series.id}`);
  await openOrdering(page);
  const display = page.getByRole('combobox', { name: 'Display order', exact: true });
  await expect(display).toHaveValue(String(tmdb.id));
  await expect(display.locator('option').filter({ hasText: /file episode order|Library default/ })).toHaveCount(0);
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  expect(writes).toBe(0);
  expect((await (await page.request.get(url)).json()).display_choice_id).toBe(0);
  await openOrdering(page);
  await page.getByRole('combobox', { name: 'File episode order', exact: true }).selectOption('tvdb_aired');
  await expect(display).toHaveValue(String(tvdb.id));
  await display.selectOption(String(tmdb.id));
  await page.getByRole('button', { name: 'Compare orders…', exact: true }).click();
  const comparison = page.getByRole('dialog', { name: 'Compare Episode Orders', exact: true });
  await expect(comparison.getByRole('combobox').first()).toHaveValue(String(tmdb.id));
  await comparison.getByRole('button', { name: 'Close', exact: true }).last().click();
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByRole('dialog', { name: 'Edit', exact: true })).not.toBeVisible();
  expect((await (await page.request.get(`/api/items/${series.id}`)).json()).source_ordering).toBe('tvdb_aired');
  expect((await (await page.request.get(url)).json()).display_choice_id).toBe(tmdb.id);
  // Reopening and saving unrelated details must retain the explicitly different display.
  await openOrdering(page);
  await expect(display).toHaveValue(String(tmdb.id));
  await page.getByRole('tab', { name: 'Details', exact: true }).click();
  await page.getByRole('dialog', { name: 'Edit', exact: true }).getByRole('textbox').first().fill('Fixture Show edited');
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByRole('dialog', { name: 'Edit', exact: true })).not.toBeVisible();
  expect((await (await page.request.get(url)).json()).display_choice_id).toBe(tmdb.id);
});

test('a display save failure after a file-order refresh explains partial saves and Cancel preserves the actual saved state', async ({ page, media }) => {
  const { series } = await importShow(page, media.specials);
  const url = `/api/series/${series.id}/orderings`;
  const initial: OrderingsResponse = await (await page.request.get(url)).json();
  const tmdb = initial.orderings.find(o => o.source === 'tmdb_aired')!;
  expect((await page.request.put(`/api/series/${series.id}/display-ordering`, { data: { ordering_id: tmdb.id } })).ok()).toBe(true);
  await page.goto(`/series/${series.id}`);
  await openOrdering(page);
  await page.getByRole('combobox', { name: 'File episode order', exact: true }).selectOption('tvdb_aired');
  await page.route('**/display-ordering', r => r.fulfill({ status: 503, json: { error: 'Display write unavailable' } }));
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  const edit = page.getByRole('dialog', { name: 'Edit', exact: true });
  await expect(edit.getByRole('alert')).toContainText('The file episode order was saved');
  await expect(edit.getByRole('alert')).toContainText('Cancel closes this dialog without undoing changes already saved');
  await edit.getByRole('button', { name: 'Cancel', exact: true }).click();
  expect((await (await page.request.get(`/api/items/${series.id}`)).json()).source_ordering).toBe('tvdb_aired');
  expect((await (await page.request.get(url)).json()).display_choice_id).toBe(tmdb.id);
  await page.unroute('**/display-ordering');
  await openOrdering(page);
  await expect(page.getByRole('combobox', { name: 'File episode order', exact: true })).toHaveValue('tvdb_aired');
  await expect(page.getByRole('combobox', { name: 'Display order', exact: true })).toHaveValue(String(tmdb.id));
  await edit.getByRole('button', { name: 'Cancel', exact: true }).click();
  // Legacy inherited rows also display the new effective named order after a partial save.
  expect((await page.request.put(`/api/series/${series.id}/display-ordering`, { data: { ordering_id: null } })).ok()).toBe(true);
  await page.reload();
  await openOrdering(page);
  await page.getByRole('combobox', { name: 'File episode order', exact: true }).selectOption('tmdb_aired');
  await page.route('**/display-ordering', r => r.fulfill({ status: 503, json: { error: 'Display write unavailable' } }));
  await edit.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(edit.getByRole('alert')).toContainText('The file episode order was saved');
  await edit.getByRole('button', { name: 'Cancel', exact: true }).click();
  expect((await (await page.request.get(url)).json()).display_choice_id).toBe(0);
  await page.unroute('**/display-ordering');
  await openOrdering(page);
  await expect(page.getByRole('combobox', { name: 'File episode order', exact: true })).toHaveValue('tmdb_aired');
  await expect(page.getByRole('combobox', { name: 'Display order', exact: true })).toHaveValue(String(tmdb.id));
});

test('an unavailable named file display reports partial state and can recover to an available display on Retry', async ({ page, media }) => {
  const { series } = await importShow(page, media.specials);
  const url = `/api/series/${series.id}/orderings`;
  const initial: OrderingsResponse = await (await page.request.get(url)).json();
  const tvdb = initial.orderings.find(o => o.source === 'tvdb_aired')!;
  expect(initial.orderings.some(o => o.source === 'tvdb_dvd')).toBe(false);
  await page.goto(`/series/${series.id}`);
  await openOrdering(page);
  await page.getByRole('combobox', { name: 'File episode order', exact: true }).selectOption('tvdb_dvd');
  const display = page.getByRole('combobox', { name: 'Display order', exact: true });
  await expect(display.locator('option:checked')).toHaveText('TheTVDB DVD order');
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  const edit = page.getByRole('dialog', { name: 'Edit', exact: true });
  await expect(edit.getByRole('alert')).toContainText('TheTVDB DVD order is not available as a display order');
  expect((await (await page.request.get(`/api/items/${series.id}`)).json()).source_ordering).toBe('tvdb_dvd');
  await display.selectOption(String(tvdb.id));
  await edit.getByRole('button', { name: 'Retry', exact: true }).click();
  await expect(edit).not.toBeVisible();
  expect((await (await page.request.get(url)).json()).display_choice_id).toBe(tvdb.id);
});
