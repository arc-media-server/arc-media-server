// Test-only supervisor. Runs the real embedded app against fresh temporary stores and a local
// metadata service. It never opens the owner's data, config, keys or media.
import { createServer } from 'node:http';
import { mkdtemp, mkdir, copyFile, rm, readdir, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, basename, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { spawn, spawnSync } from 'node:child_process';
import { once } from 'node:events';

const repo = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const root = await mkdtemp(join(tmpdir(), 'arc-e2e-'));
const binary = join(root, process.platform === 'win32' ? 'ams.exe' : 'ams');
const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.toUpperCase().startsWith('AMS_')));
let child;
let generation = 0;
let fixtures;
let stopped = false;
let resetting = false;
const linkRequests = new Map();
let metadataDelayMS = 0;
let releaseMetadata;
let metadataGate = Promise.resolve();
// Fix Match journeys hold or fail only a show's episode lists ("episodes"), or only the quick
// lookup of a chosen show's own record ("summary").
let releaseEpisodes;
let episodesGate = Promise.resolve();
let failing = '';
let holdTMDBOnly = false;
function holdEpisodes(hold) {
  if (hold && !releaseEpisodes) episodesGate = new Promise(resolve => { releaseEpisodes = resolve; });
  if (!hold) { releaseEpisodes?.(); releaseEpisodes = undefined; episodesGate = Promise.resolve(); }
}
function metadataPart(url) {
  const append = url.searchParams.get('append_to_response') ?? '';
  if (append.startsWith('season/') || url.pathname.includes('/episode_group/') || url.pathname.includes('/episodes/')) return 'episodes';
  if (append === 'external_ids' && url.pathname.startsWith('/tmdb/tv/')) return 'summary';
  return '';
}
function holdMetadata(hold) {
  if (hold && !releaseMetadata) metadataGate = new Promise(resolve => { releaseMetadata = resolve; });
  if (!hold) { releaseMetadata?.(); releaseMetadata = undefined; metadataGate = Promise.resolve(); }
}

function run(command, args, options = {}) {
  const result = spawnSync(command, args, { cwd: repo, env, encoding: 'utf8', ...options });
  if (result.error || result.status !== 0) throw new Error(`${command} failed: ${result.error ?? result.stderr}`);
  return result.stdout;
}

async function ffmpegPath() {
  if (!spawnSync('ffmpeg', ['-version'], { env, stdio: 'ignore' }).error) return 'ffmpeg';
  if (process.platform === 'win32' && env.LOCALAPPDATA) {
    const packages = join(env.LOCALAPPDATA, 'Microsoft', 'WinGet', 'Packages');
    const search = async (folder) => {
      for (const e of await readdir(folder, { withFileTypes: true })) {
        const path = join(folder, e.name);
        if (e.name.toLowerCase() === 'ffmpeg.exe') return path;
        if (e.isDirectory()) { const found = await search(path); if (found) return found; }
      }
    };
    for (const e of await readdir(packages, { withFileTypes: true }).catch(() => [])) {
      if (e.isDirectory() && e.name.startsWith('Gyan.FFmpeg')) {
        const found = await search(join(packages, e.name));
        if (found) return found;
      }
    }
  }
  throw new Error('Browser tests require FFmpeg on PATH (or a Windows winget installation).');
}

async function stopApp() {
  const previous = child;
  child = undefined;
  if (previous && previous.exitCode === null) {
    const exited = once(previous, 'exit');
    previous.kill();
    await exited;
  }
}

async function reset(restart = false) {
  metadataDelayMS = 0;
  holdMetadata(false);
  holdEpisodes(false);
  failing = '';
  linkRequests.clear();
  await stopApp();
  const data = join(root, `data-${restart ? generation : ++generation}`);
  child = spawn(binary, ['-data', data, '-config', 'none'], {
    cwd: root, env: { ...env, AMS_LISTEN: '127.0.0.1:18199', AMS_TMDB_URL: 'http://127.0.0.1:18200/tmdb', AMS_TVDB_URL: 'http://127.0.0.1:18200/tvdb',
      AMS_LINK_SERVICE_URL: 'http://127.0.0.1:18200', AMS_LINK_NUMERIC_PILOT: 'true', AMS_PUBLIC_IP_URL: 'http://127.0.0.1:18200/public-ip', AMS_UPNP_URL: 'http://127.0.0.1:18200/no-upnp',
      AMS_IMDB_RATINGS_URL: 'http://127.0.0.1:18200/no-ratings', AMS_OMDB_URL: 'http://127.0.0.1:18200/no-scores',
      AMS_INTRODB_URL: 'http://127.0.0.1:18200/no-markers', AMS_THEINTRODB_URL: 'http://127.0.0.1:18200/no-markers' },
    stdio: ['ignore', 'ignore', 'pipe'], windowsHide: true,
  });
  let log = '';
  child.stderr.on('data', chunk => { log = (log + chunk).slice(-16_000); });
  const deadline = Date.now() + 20_000;
  while (Date.now() < deadline) {
    if (child.exitCode !== null) throw new Error(`Arc exited: ${log}`);
    try { if ((await fetch('http://127.0.0.1:18199/api/health')).ok) return; } catch {}
    await new Promise(resolve => setTimeout(resolve, 100));
  }
  throw new Error(`Arc did not become ready: ${log}`);
}

const movie = (id, title) => ({ id, title, original_title: title, original_language: 'en', release_date: '2020-01-01',
  overview: 'A locally generated movie for browser regression tests.', runtime: 2, genres: [],
  release_dates: { results: [{ iso_3166_1: 'GB', release_dates: [{ certification: 'PG', type: 3 }] }, { iso_3166_1: 'US', release_dates: [{ certification: 'PG-13', type: 3 }] }] } });
const episodes = [1, 2].map(n => ({ id: 3000 + n, name: n === 1 ? 'First Chapter' : 'Second Chapter',
  overview: `Chapter ${n} of the regression fixture.`, season_number: 1, episode_number: n, runtime: 2,
  air_date: `2020-01-0${n}` }));
const show = { id: 303, name: 'Arc Show', original_name: 'Arc Show', original_language: 'en',
  overview: 'A local series with an alternative display order.', first_air_date: '2020-01-01',
  seasons: [{ season_number: 1, name: 'Season 1' }], episode_groups: { results: [{ id: 'reverse', name: 'Story Order', type: 5 }] },
  'season/1': { overview: 'Fixture season.', episodes }, content_ratings: { results: [{ iso_3166_1: 'GB', rating: 'PG' }] } };

const specialEpisodes = [
  { id: 5011, name: 'Opening', season_number: 1, episode_number: 1, air_date: '2020-01-01' },
  { id: 5012, name: 'Return', season_number: 1, episode_number: 2, air_date: '2020-01-03' },
  { id: 5013, name: 'Interlude', season_number: 0, episode_number: 1, air_date: '2020-01-02' },
  { id: 5014, name: 'Unplaced Extra', season_number: 0, episode_number: 2, air_date: '2020-02-01' },
].map(e => ({ ...e, runtime: 2, overview: `Details of ${e.name}.`, guest_stars: [{ id: 8001, name: 'Fixture Guest', character: 'Visitor' }],
  crew: [{ id: 8002, name: 'Fixture Director', job: 'Director' }, { id: 8003, name: 'Fixture Writer', job: 'Writer' }] }));
const specialShow = { id: 501, name: 'Fixture Show', original_name: 'Fixture Show', first_air_date: '2020-01-01',
  external_ids: { tvdb_id: 601 }, seasons: [{ season_number: 0, name: 'Specials' }, { season_number: 1, name: 'Season 1' }],
  'season/0': { episodes: specialEpisodes.filter(e => e.season_number === 0) },
  'season/1': { episodes: specialEpisodes.filter(e => e.season_number === 1) },
  aggregate_credits: { cast: [{ id: 8001, name: 'Fixture Guest', roles: [{ character: 'Visitor' }], total_episode_count: 14 }] } };

function tvdbMetadata(path) {
  if (path === '/tvdb/login') return { data: { token: 'local-fixture-token' } };
  if (path === '/tvdb/search') return { data: [{ tvdb_id: '601', name: 'Fixture Show', year: '2020' }] };
  if (path === '/tvdb/series/601/extended') return { data: { id: 601, name: 'Fixture Show', firstAired: '2020-01-01',
    seasonTypes: [{ type: 'official' }], remoteIds: [{ type: 12, id: '501' }] } };
  if (path === '/tvdb/series/601/translations/eng') return { data: {} };
  if (path === '/tvdb/series/601/episodes/official/eng') return { data: { episodes: specialEpisodes.map(e => ({
    id: e.id + 1000, name: e.name, seasonNumber: e.season_number, number: e.episode_number, aired: e.air_date,
    overview: `TVDB ${e.name}.`, ...(e.id === 5013 ? { airsBeforeSeason: 1, airsBeforeEpisode: 2 } : {}),
  })) }, links: { next: null } };
  return null;
}

function metadata(url) {
  if (url.pathname.startsWith('/tvdb/')) return tvdbMetadata(url.pathname);
  const p = url.pathname.slice('/tmdb'.length);
  const query = (url.searchParams.get('query') ?? '').toLowerCase();
  if (p === '/configuration') return { images: {} };
  if (p === '/search/movie') return { results: query === 'arc movie' ? [movie(101, 'Arc Movie')] : query === 'resolved movie' ? [movie(202, 'Resolved Movie')] : [] };
  if (p === '/movie/909') return movie(909, 'Rolling Movie');
  if (p === '/movie/404') return movie(404, 'Remux Movie');
  if (p === '/movie/707') return movie(707, 'Budget Movie');
  if (p === '/movie/808') return movie(808, 'Adaptive Movie');
  if (p === '/movie/606') return movie(606, 'Audio Movie');
  if (p === '/movie/505') return movie(505, 'Transcode Movie');
  if (p === '/movie/101') return movie(101, 'Arc Movie');
  if (p === '/movie/202') return movie(202, 'Resolved Movie');
  if (p === '/search/tv') return { results: query === 'arc show' ? [show] : query === 'fixture show' ? [specialShow] : [] };
  if (p === '/tv/501') return specialShow;
  if (p === '/tv/303') return show;
  if (p === '/tv/episode_group/reverse') return { id: 'reverse', name: 'Story Order', type: 5,
    groups: [{ order: 1, name: 'Story Season', episodes: [...episodes].reverse().map((e, order) => ({ ...e, order })) }] };
  if (p.startsWith('/find/')) return { movie_results: [], tv_results: [] };
  return null;
}

const server = createServer(async (req, res) => {
  const url = new URL(req.url, 'http://127.0.0.1');
  const json = (status, body) => { res.writeHead(status, { 'Content-Type': 'application/json' }); res.end(JSON.stringify(body)); };
  try {
    if (url.pathname === '/health') return json(200, { ready: true });
    if (url.pathname === '/public-ip') { res.writeHead(200, { 'Content-Type': 'text/plain' }); return res.end('203.0.113.8'); }
    if (url.pathname === '/fixtures') return json(200, fixtures);
    if (url.pathname.startsWith('/v1/pairings/') && req.method === 'POST') {
      const chunks = [];
      for await (const chunk of req) chunks.push(chunk);
      const data = JSON.parse(Buffer.concat(chunks).toString());
      const operation = url.pathname.split('/').at(-1);
      if (operation === 'fixture') {
        linkRequests.set(data.code, { request_id: data.request_id, device: data.device, public_key: data.public_key });
        return json(201, { created: true });
      }
      const pairing = linkRequests.get(data.code);
      if (!pairing) return json(404, { error: 'pairing unavailable' });
      if (operation === 'lookup' && !pairing.offer) return json(200, pairing);
      if (operation === 'offer' && !pairing.offer && pairing.request_id === data.request_id) {
        pairing.offer = { origin: data.origin, offer_id: data.offer_id };
        return json(200, { status: 'offered' });
      }
      if (operation === 'fixture-offer' && pairing.offer) return json(200, pairing.offer);
      return json(404, { error: 'pairing unavailable' });
    }
    if (url.pathname === '/adaptive-media' && req.method === 'POST') {
      const folder = join(root, 'adaptive-media');
      await mkdir(folder, { recursive: true });
      if (!(await readdir(folder)).some(name => name.endsWith('.mkv'))) {
        run(ffmpegForAdaptive, ['-v','error','-y','-f','lavfi','-i','testsrc2=duration=90:size=320x180:rate=24',
          '-i',join(fixtures.audio,'Audio Movie (2020) {tmdb-606}.mkv'),'-map','0:v:0','-map','1:a:0','-map','1:a:1',
          '-vf','noise=alls=100:allf=t+u','-c:v','libx264','-threads','2','-preset','ultrafast','-crf','23','-c:a','copy','-t','90',
          join(folder,'Adaptive Movie (2020) {tmdb-808}.mkv')]);
        await writeFile(join(folder,'Adaptive Movie (2020) {tmdb-808}.fre.srt'),'1\n00:00:00,000 --> 00:01:30,000\nAdaptive French subtitle\n');
      }
      return json(200, { path: folder });
    }
    if (url.pathname === '/metadata-hold' && req.method === 'POST') { holdMetadata(url.searchParams.get('hold') === '1'); return json(200, { held: !!releaseMetadata }); }
    if (url.pathname === '/metadata-hold-episodes' && req.method === 'POST') { holdTMDBOnly = url.searchParams.get('provider') === 'tmdb'; holdEpisodes(url.searchParams.get('hold') === '1'); return json(200, { held: !!releaseEpisodes }); }
    if (url.pathname === '/metadata-fail' && req.method === 'POST') {
      const part = url.searchParams.get('part') ?? '';
      if (!['', 'episodes', 'summary'].includes(part)) return json(400, { error: 'Invalid fixture part' });
      failing = part;
      return json(200, { failing });
    }
    if (url.pathname === '/metadata-delay' && req.method === 'POST') {
      const ms = Number(url.searchParams.get('ms'));
      if (!Number.isFinite(ms) || ms < 0 || ms > 3000) return json(400, { error: 'Invalid fixture delay' });
      metadataDelayMS = ms;
      return json(200, { ms });
    }
    if (url.pathname === '/shutdown' && req.method === 'POST') { await cleanup(); return json(200, { stopped: true }); }
    if (url.pathname === '/restart' && req.method === 'POST') {
      if (resetting) return json(409, { error: 'reset already running' });
      resetting = true;
      try { await reset(true); return json(200, fixtures); } finally { resetting = false; }
    }
    if (url.pathname === '/add-unwatched-file' && req.method === 'POST') {
      const files = await readdir(fixtures.movies, { recursive: true });
      const source = files.find(f => f.endsWith('.mp4'));
      if (!source) throw new Error('No generated clip');
      await copyFile(join(fixtures.movies, source), join(fixtures.empty, 'Unwatched fixture (2020).mp4'));
      return json(200, { added: true });
    }
    if (url.pathname === '/reset' && req.method === 'POST') {
      if (resetting) return json(409, { error: 'reset already running' });
      resetting = true;
      try { await reset(); return json(200, fixtures); } finally { resetting = false; }
    }
    const body = metadata(url);
    if (body) await metadataGate;
    const part = body ? metadataPart(url) : '';
    if (part === 'episodes' && (!holdTMDBOnly || url.pathname.startsWith('/tmdb/'))) await episodesGate;
    if (part && part === failing) return json(400, { error: `Fixture ${part} failure` });
    if (body && metadataDelayMS) await new Promise(resolve => setTimeout(resolve, metadataDelayMS));
    json(body ? 200 : 404, body ?? { error: `No test fixture for ${url.pathname}` });
  } catch (err) { console.error(err); json(500, { error: String(err) }); }
});

async function cleanup() {
  if (stopped) return;
  stopped = true;
  await stopApp();
  server.close();
  // Only remove the exact directory this process created, never a configurable data/media path.
  if (dirname(root) === tmpdir() && basename(root).startsWith('arc-e2e-')) await rm(root, { recursive: true, force: true });
}
for (const signal of ['SIGINT', 'SIGTERM']) process.on(signal, () => { void cleanup().then(() => process.exit(0)); });

let ffmpegForAdaptive;
try {
  const ffmpeg = await ffmpegPath();
  ffmpegForAdaptive = ffmpeg;
  if (ffmpeg !== 'ffmpeg') env.PATH = dirname(ffmpeg) + ';' + (env.PATH ?? env.Path ?? '');
  run('go', ['build', '-o', binary, './cmd/ams']);
  const media = join(root, 'media');
  fixtures = { movies: join(media, 'Movies'), shows: join(media, 'TV'), specials: join(media, 'Specials'), empty: join(media, 'Empty'), playback: join(media, 'Playback'), audio: join(media, 'Audio'), budget: join(media, 'Budget'), preplay: join(media, 'Preplay'), rolling: join(media, 'Rolling') };
  for (const p of Object.values(fixtures)) await mkdir(p, { recursive: true });
  const sample = join(root, 'sample.mp4');
  run(ffmpeg, ['-v', 'error', '-y', '-f', 'lavfi', '-i', 'testsrc2=duration=120:size=160x90:rate=10',
    '-f', 'lavfi', '-i', 'sine=duration=120', '-c:v', 'libx264', '-preset', 'ultrafast', '-pix_fmt', 'yuv420p',
    '-c:a', 'aac', '-movflags', '+faststart', '-shortest', sample]);
  run(ffmpeg, ['-v','error','-y','-f','lavfi','-i','testsrc2=duration=360:size=320x180:rate=24',
    '-c:v','mpeg2video','-q:v','4',join(fixtures.rolling,'Rolling Movie (2020) {tmdb-909}.mkv')]);
  for (const name of ['Arc Movie (2020).mp4', 'Unmatched Mystery (2020).mp4']) await copyFile(sample, join(fixtures.movies, name));
  for (const [language, text] of [['eng', 'English fixture subtitle'], ['fre', 'French fixture subtitle']]) {
    await writeFile(join(fixtures.movies, `Arc Movie (2020).${language}.srt`), `1\n00:00:00,000 --> 00:02:00,000\n${text}\n`);
  }
  run(ffmpeg, ['-v', 'error', '-y', '-i', sample, '-c:v', 'copy', '-c:a', 'ac3',
    join(fixtures.playback, 'Remux Movie (2020) {tmdb-404}.mkv')]);
  run(ffmpeg, ['-v', 'error', '-y', '-i', sample, '-c:v', 'mpeg2video', '-q:v', '4', '-c:a', 'ac3',
    join(fixtures.playback, 'Transcode Movie (2020) {tmdb-505}.mkv')]);
  run(ffmpeg, ['-v', 'error', '-y', '-i', sample, '-f', 'lavfi', '-i', 'sine=duration=120:frequency=880',
    '-map', '0:v:0', '-map', '0:a:0', '-map', '1:a:0', '-c:v', 'copy', '-c:a', 'aac',
    '-metadata:s:a:0', 'language=eng', '-metadata:s:a:1', 'language=fra',
    '-disposition:a:0', 'default', '-disposition:a:1', '0', join(fixtures.audio, 'Audio Movie (2020) {tmdb-606}.mkv')]);
  await writeFile(join(fixtures.audio, 'Audio Movie (2020) {tmdb-606}.fre.srt'), '1\n00:00:00,000 --> 00:02:00,000\nPreplay French subtitle\n');
  const theatrical = 'Audio Movie (2020) {tmdb-606} {edition-Theatrical Cut}';
  const directors = "Audio Movie (2020) {tmdb-606} {edition-Director's Cut}";
  await copyFile(join(fixtures.audio, 'Audio Movie (2020) {tmdb-606}.mkv'), join(fixtures.preplay, theatrical + '.mkv'));
  run(ffmpeg, ['-v', 'error', '-y', '-i', join(fixtures.audio, 'Audio Movie (2020) {tmdb-606}.mkv'),
    '-map', '0:v:0', '-map', '0:a:1', '-map', '0:a:0', '-c', 'copy',
    '-disposition:a:0', 'default', '-disposition:a:1', '0', join(fixtures.preplay, directors + '.mkv')]);
  const theatricalAlternate = theatrical + ' - alternate';
  await copyFile(join(fixtures.preplay, directors + '.mkv'), join(fixtures.preplay, theatricalAlternate + '.mkv'));
  for (const name of [theatrical, theatricalAlternate, directors]) {
    await writeFile(join(fixtures.preplay, name + '.fre.srt'), '1\n00:00:00,000 --> 00:02:00,000\nPreplay French subtitle\n');
  }
  run(ffmpeg, ['-v', 'error', '-y', '-f', 'lavfi', '-i', 'testsrc2=duration=6:size=960x540:rate=24',
    '-f', 'lavfi', '-i', 'sine=duration=6', '-vf', 'noise=alls=100:allf=t+u',
    '-c:v', 'libx264', '-threads', '2', '-preset', 'ultrafast', '-crf', '18', '-c:a', 'aac',
    join(fixtures.budget, 'Budget Movie (2020) {tmdb-707}.mkv')]);
  const season = join(fixtures.shows, 'Arc Show (2020)', 'Season 01');
  await mkdir(season, { recursive: true });
  for (const n of ['01', '02', '99']) await copyFile(sample, join(season, `Arc Show - S01E${n}.mp4`));
  await writeFile(join(season, 'Arc Show - S01E01.fre.srt'), '1\n00:00:00,000 --> 00:02:00,000\nEpisode French subtitle\n');
  const specialFolder = join(fixtures.specials, 'Fixture Show (2020) {tmdb-501}');
  await mkdir(specialFolder, { recursive: true });
  for (const code of ['S01E01','S01E02','S00E01','S00E02']) await copyFile(sample, join(specialFolder, `Fixture Show ${code}.mp4`));
  await new Promise((resolve, reject) => { server.once('error', reject); server.listen(18200, '127.0.0.1', resolve); });
  console.log('Isolated browser fixture server ready.');
} catch (err) { console.error(err); await cleanup(); process.exit(1); }
