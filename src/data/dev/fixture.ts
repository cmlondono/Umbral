/* SOLO PARA DESARROLLO. Servidor simulado en memoria para revisar el panel
 * sin el servidor real. Se activa con VITE_UMBRAL_PRUEBAS=1 en `npm run dev`
 * y nunca entra en la compilación que se instala.
 * Parámetros de la URL para probar estados: ?mantenimiento, ?sinservidor. */
import { ApiError, type Adapter } from '../adapters';
import type { CatalogApp, Container, History, Job, Range, Snapshot, ExtDisk } from '../types';

const q = new URLSearchParams(location.search);
const now = () => new Date().toISOString();
const minsAgo = (m: number) => new Date(Date.now() - m * 60000).toISOString();
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));
let logged = sessionStorage.getItem('umbral.pruebas.sesion') === '1';
// Doble factor activo salvo con ?sin2fa. En el simulador vale cualquier código de 6 cifras.
let totpOn = !new URLSearchParams(location.search).has('sin2fa');
const need2fa = (code: string) => { if (!totpOn) throw new ApiError('Esta acción exige la verificación en dos pasos. Actívala en Ajustes › Seguridad.', 403); if (!/^\d{6}$/.test(code.trim())) throw new ApiError('El código no es correcto.', 403); };
let calls = 0;

const ctr = (o: Partial<Container> & Pick<Container, 'name' | 'image'>): Container => ({ id: o.name + '0'.repeat(12), state: 'running', status: 'Up 6 days', health: 'none', ports: [], cpuPct: 0.5, memMB: 40, startedAt: null, url: null, compose: null, ...o });

const snap: Snapshot = {
  at: now(),
  server: { hostname: 'servidor-casa', os: 'Debian GNU/Linux 12 (bookworm)', kernel: '6.1.0-26-amd64', cpuModel: 'AMD Ryzen 5 3400G', cores: 8, uptimeSec: 23 * 86400 + 4 * 3600, load: [0.42, 0.51, 0.48], ip: '192.168.1.10' },
  metrics: { cpuPct: 9.4, mem: { totalMB: 7790, usedMB: 2310, cacheMB: 3420, freeMB: 2060 }, disks: [{ mount: '/', label: 'Sistema', device: 'nvme0n1p2 · SSD', totalGB: 234, usedGB: 41.3 }, { mount: '/srv', label: 'Datos', device: 'sda1 · HDD', totalGB: 931, usedGB: 512.4 }], net: { rxMbps: 2.4, txMbps: 0.6, iface: 'enp3s0' }, tempC: 47.5, tempOf: 'k10temp' },
  metricsError: null,
  docker: {
    available: true, error: null, version: '27.3.1',
    containers: [
      ctr({ name: 'nextcloud', image: 'nextcloud:30-apache', ports: ['8080→80/tcp'], cpuPct: 1.8, memMB: 312, url: 'http://192.168.1.10:8080', compose: 'nextcloud' }),
      ctr({ name: 'nextcloud-cron', image: 'nextcloud:30-apache', cpuPct: 0.1, memMB: 38, compose: 'nextcloud' }),
      ctr({ name: 'nextcloud-respaldo', image: 'mariadb:11.4', cpuPct: 0, memMB: 12, compose: 'nextcloud' }),
      ctr({ name: 'nextcloud-db', image: 'mariadb:11.4', status: 'Up 6 days (healthy)', health: 'healthy', cpuPct: 0.7, memMB: 168, compose: 'nextcloud' }),
      ctr({ name: 'netdata', image: 'netdata/netdata:stable', ports: ['19999→19999/tcp'], status: 'Up 23 days (healthy)', health: 'healthy', cpuPct: 3.1, memMB: 214, url: 'http://192.168.1.10:19999' }),
    ],
    images: [
      { id: '3f1c9a2b7d4e', repo: 'nextcloud', tag: '30-apache', sizeMB: 1270, created: minsAgo(15 * 1440), usedBy: ['nextcloud', 'nextcloud-cron'], exposedPort: 80, volumes: ['/var/www/html'], arch: 'amd64' },
      { id: '9b2e0c41a7f3', repo: 'mariadb', tag: '11.4', sizeMB: 405, created: minsAgo(30 * 1440), usedBy: ['nextcloud-db'], exposedPort: 3306, volumes: ['/var/lib/mysql'], arch: 'amd64' },
      { id: 'a4c39e8d1f27', repo: 'netdata/netdata', tag: 'stable', sizeMB: 640, created: minsAgo(40 * 1440), usedBy: ['netdata'], exposedPort: 19999, volumes: [], arch: 'amd64' },
      { id: '1e8d4c7b2a95', repo: '<none>', tag: '<none>', sizeMB: 1260, created: minsAgo(45 * 1440), usedBy: [], exposedPort: 80, volumes: ['/var/www/html'], arch: 'amd64' },
    ],
  },
  nextcloud: { configured: true, url: 'http://192.168.1.10:8080', container: 'nextcloud', reachable: true, httpStatus: 200, version: '30.0.2', maintenance: false, error: null },
  pc: { configured: false, name: '', ip: '', mac: '', state: 'unknown', lastSeen: null, lastWake: null },
  tailscale: { installed: true, running: true, error: null, self: { name: 'servidor-casa', ip: '100.101.12.4', dnsName: 'servidor-casa.tail3f2a1.ts.net' },
    peers: [{ name: 'iphone', ip: '100.88.40.2', os: 'iOS', online: true, lastSeen: null }, { name: 'portatil', ip: '100.77.3.9', os: 'windows', online: false, lastSeen: minsAgo(300) }], serve: [] },
  network: { subnet: '192.168.1.0/24', gateway: '192.168.1.1', iface: 'enp3s0', lastScan: minsAgo(2), devices: [
    { ip: '192.168.1.1', mac: '74:DA:88:10:3E:01', name: 'router', custom: '', pinned: false, vendor: '', online: true, firstSeen: minsAgo(9000), lastSeen: now(), registered: null },
    { ip: '192.168.1.10', mac: 'B8:AE:ED:4C:21:9F', name: 'servidor-casa', custom: '', pinned: false, vendor: '', online: true, firstSeen: minsAgo(9000), lastSeen: now(), registered: 'server' },
    { ip: '192.168.1.20', mac: '3C:7C:3F:A1:52:0E', name: 'ESCRITORIO-PC', custom: '', pinned: false, vendor: '', online: false, firstSeen: minsAgo(9000), lastSeen: minsAgo(1028), registered: null },
    { ip: '192.168.1.34', mac: 'DA:A1:19:5E:22:B0', name: 'iPhone', custom: '', pinned: false, vendor: 'MAC privada (aleatoria)', online: true, firstSeen: minsAgo(9000), lastSeen: now(), registered: null },
    { ip: '192.168.1.52', mac: '8C:79:F5:20:AA:61', name: 'LGwebOSTV', custom: '', pinned: false, vendor: '', online: true, firstSeen: minsAgo(9000), lastSeen: now(), registered: null },
    { ip: '192.168.1.57', mac: '44:00:49:9B:31:C7', name: 'echo-dot', custom: '', pinned: false, vendor: '', online: true, firstSeen: minsAgo(9000), lastSeen: now(), registered: null },
    { ip: '192.168.1.73', mac: '5E:22:B0:DA:A1:19', name: '', custom: '', pinned: false, vendor: 'MAC privada (aleatoria)', online: true, firstSeen: minsAgo(47), lastSeen: now(), registered: null },
  ] },
  updates: { lastCheck: minsAgo(300), checking: false, items: [{ container: 'nextcloud', image: 'nextcloud:30-apache', state: 'available', checkedAt: minsAgo(300), previousImageId: null, error: null, nextMajor: 'nextcloud:31-apache', siblings: [{ name: 'nextcloud-cron', role: 'aux', project: 'nextcloud' }] },
    { container: 'nextcloud-db', image: 'mariadb:11.4', state: 'behind', checkedAt: minsAgo(300), previousImageId: null, error: null, siblings: [{ name: 'nextcloud-respaldo', role: 'aux', project: 'nextcloud', behind: true }] }] },
  history: [{ at: minsAgo(6 * 1440), target: 'nextcloud', action: 'Reinicio', result: 'ok', detail: '', user: 'usuario' }],
  automations: [
    { id: 'r1', name: 'Encender el PC los días laborables', enabled: false, trigger: { kind: 'schedule', days: [1, 2, 3, 4, 5], time: '07:30' }, conditions: [], steps: [{ kind: 'wake', waitOn: true }], cooldownMin: 0, lastRun: null, hasHook: false, armed: 'waiting' },
  ],
  runs: [],
  config: { serverName: 'servidor-casa', pc: { name: '', ip: '', mac: '', broadcast: '', checkPort: 3389 }, nextcloud: { url: '', container: 'nextcloud' }, remoteTool: null, sshUser: '', dataRoot: '/srv/umbral', scanMinutes: 5, router: { kind: '', url: '', user: '', insecure: false }, backupCopyDir: '', ncBackupKeep: 7, ncBackupMaint: false },
  jobs: [], internet: true,
  cpu: {
    threshold: 70, error: '',
    now: { at: now(), total: 9.4, split: { user: 6.1, system: 2.9, iowait: 0.6, steal: 0 }, tasks: 214, procs: [
      { name: 'apache2', group: 'nextcloud', kind: 'container', cpu: 3.2, memMB: 412, count: 9 },
      { name: 'mariadbd', group: 'nextcloud-db', kind: 'container', cpu: 1.9, memMB: 168, count: 1 },
      { name: 'dockerd', group: 'docker', kind: 'service', cpu: 1.1, memMB: 96, count: 1 },
      { name: 'netdata', group: 'netdata', kind: 'container', cpu: 0.9, memMB: 214, count: 6 },
      { name: 'kworker', group: '', kind: 'kernel', cpu: 0.6, memMB: 0, count: 14 },
      { name: 'umbral', group: 'umbral', kind: 'service', cpu: 0.3, memMB: 15, count: 1 },
      { name: 'tailscaled', group: 'tailscaled', kind: 'service', cpu: 0.2, memMB: 38, count: 1 },
      { name: 'redis-server', group: 'nextcloud-redis', kind: 'container', cpu: 0.1, memMB: 9, count: 1 },
      { name: 'sshd', group: '', kind: 'user', cpu: 0, memMB: 7, count: 2 },
      { name: 'systemd', group: '', kind: 'system', cpu: 0, memMB: 12, count: 1 },
      { name: 'containerd', group: 'containerd', kind: 'service', cpu: 0, memMB: 44, count: 1 },
    ] },
    peaks: [
      { from: minsAgo(38), to: minsAgo(31), open: false, max: 97.4, avg: 88.2, n: 28, split: { user: 79.1, system: 8.4, iowait: 3.2, steal: 0 }, top: [
        { name: 'php', group: 'nextcloud', kind: 'container', cpu: 71.3, memMB: 380, count: 4 },
        { name: 'mariadbd', group: 'nextcloud-db', kind: 'container', cpu: 11.8, memMB: 172, count: 1 },
        { name: 'apache2', group: 'nextcloud', kind: 'container', cpu: 2.4, memMB: 410, count: 9 },
      ] },
      { from: minsAgo(9 * 60), to: minsAgo(9 * 60 - 2), open: false, max: 76.0, avg: 74.1, n: 8, split: { user: 22.5, system: 51.6, iowait: 18.0, steal: 0 }, top: [
        { name: 'unattended-upgr', group: 'unattended-upgrades', kind: 'service', cpu: 38.2, memMB: 95, count: 1 },
        { name: 'dpkg', group: 'unattended-upgrades', kind: 'service', cpu: 21.0, memMB: 20, count: 2 },
        { name: 'kworker', group: '', kind: 'kernel', cpu: 9.7, memMB: 0, count: 18 },
      ] },
      { from: minsAgo(26 * 60), to: minsAgo(26 * 60 - 14), open: false, max: 91.2, avg: 80.5, n: 56, split: { user: 40.1, system: 38.3, iowait: 12.6, steal: 0 }, top: [
        { name: 'kswapd0', group: '', kind: 'kernel', cpu: 34.0, memMB: 0, count: 1 },
        { name: 'rsync', group: 'umbral-copia', kind: 'container', cpu: 29.5, memMB: 60, count: 2 },
        { name: 'mariadbd', group: 'nextcloud-db', kind: 'container', cpu: 8.1, memMB: 170, count: 1 },
      ] },
    ],
  },
  router: { configured: false, kind: '', connected: false, error: '', info: null, blocked: [], leases: 0, wifi: false, wifiClients: 0, caps: { block: false, reboot: false }, networks: [], schedules: {}, schedRead: false, schedApplied: [], schedDiffer: [], checkedAt: null, hasPassword: false },
  system: {
    helperInstalled: true, requested: null,
    smart: { at: minsAgo(80), available: true, disks: [
      { name: 'nvme0n1', model: 'Samsung SSD 970 EVO Plus 250GB', serial: 'S4EUNX0R000000', sizeGB: 250, kind: 'nvme', supported: true, passed: true, tempC: 41, hours: 9120, reallocated: null, pending: null, uncorrectable: null, percentUsed: 4, mediaErrors: 0, health: 'ok', note: '' },
      { name: 'sda', model: 'WDC WD10EZEX-08WN4A0', serial: 'WD-WCC6Y0000000', sizeGB: 1000, kind: 'hdd', supported: true, passed: true, tempC: 36, hours: 31800, reallocated: 0, pending: 0, uncorrectable: 0, percentUsed: null, mediaErrors: null, health: 'ok', note: '' },
    ] },
    aptAvailable: true, aptCheckedAt: minsAgo(40), aptError: '', listsAt: minsAgo(300), listsUpdate: { at: minsAgo(80), ok: true, error: '' },
    packages: [
      { name: 'libssl3', from: '3.0.15-1~deb12u1', to: '3.0.17-1~deb12u2', security: true },
      { name: 'openssl', from: '3.0.15-1~deb12u1', to: '3.0.17-1~deb12u2', security: true },
      { name: 'tzdata', from: '2025a-0+deb12u1', to: '2025b-0+deb12u1', security: false },
    ],
    security: 2, reboot: false, rebootPkgs: null, unattended: false,
  },
  notify: { configured: false, server: 'https://ntfy.sh', topic: '', hasToken: false },
  avail: [
    { target: 'app:nextcloud', pct24h: 100, pct7d: 99.82, hours: 168, down: null },
    { target: 'nextcloud', pct24h: 100, pct7d: 99.86, hours: 168, down: null },
    { target: 'nextcloud-db', pct24h: 100, pct7d: 100, hours: 168, down: null },
    { target: 'netdata', pct24h: 97.9, pct7d: 99.7, hours: 168, down: null },
  ],
  incidents: [
    { target: 'netdata', from: minsAgo(400), to: minsAgo(370) },
    { target: 'app:nextcloud', from: minsAgo(3 * 1440 + 200), to: minsAgo(3 * 1440 + 182) },
    { target: 'nextcloud', from: minsAgo(3 * 1440 + 199), to: minsAgo(3 * 1440 + 185) },
  ],
  panel: { version: '1.2.0', memMB: 14, uptimeSec: 3600 * 5, dataDir: '/var/lib/umbral', port: 8420, allowNets: ['127.0.0.0/8', '::1/128', '10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16', '100.64.0.0/10', 'fd7a:115c:a1e0::/48'], lan: '192.168.1.0/24' },
};
if (q.has('mantenimiento')) Object.assign(snap.nextcloud, { httpStatus: 503, maintenance: true });

const jobs = new Map<string, Job>();
function startJob(kind: Job['kind'], target: string, labels: string[], onDone: () => void, msg: string): Job {
  const j: Job = { id: Math.random().toString(36).slice(2, 10), kind, target, state: 'running', progress: 0, steps: labels.map((label, i) => ({ label, state: i ? 'pending' : 'running' })), message: '', result: null };
  jobs.set(j.id, j);
  let i = 0;
  const t = setInterval(() => {
    j.progress = Math.min(100, j.progress + 17);
    if (j.progress >= ((i + 1) / labels.length) * 100) { j.steps[i].state = 'done'; i++; if (j.steps[i]) j.steps[i].state = 'running'; }
    if (i >= labels.length) { clearInterval(t); j.state = 'done'; j.progress = 100; j.message = msg; onDone(); }
  }, 450);
  return j;
}

async function guard<T>(fn: () => T): Promise<T> {
  await wait(220);
  calls++;
  if (q.has('sinservidor') && calls > 2) throw new ApiError('El servidor no responde.', 0);
  if (!logged) throw new ApiError('La sesión ha caducado.', 401);
  snap.at = now();
  return structuredClone(fn());
}
const S = () => snap;
const memLimits = [0];
// Disco USB recién conectado, con NTFS de fábrica (?sindisco: ninguno).
const disks: ExtDisk[] = new URLSearchParams(location.search).has('sindisco') ? [] : [{ name: 'sdb', model: 'WD Elements 25A2', serial: 'WX12A3456789', sizeBytes: 500107862016, parts: [{ name: 'sdb1', sizeBytes: 500105216000, fsType: 'ntfs', label: 'Elements', uuid: '', mount: '' }], state: 'other', mount: '', known: false, canFormat: true, problem: '' }];
const ncSnaps = [1, 2, 3].map((i) => ({ name: '2026102' + (8 - i) + '-030000', at: minsAgo(i * 1440 - 200), ok: true, error: '', files: 40 + i * 7, transferredMB: 180 + i * 30, totalMB: 212000, seconds: 300 + i * 20, maintenance: false, exists: true }));
const backupFiles = [0, 1, 2].map((i) => ({ name: 'nextcloud-db-2026102' + (7 - i) + '-030000.sql.gz', db: 'nextcloud-db', sizeKB: 13200 - i * 40, at: minsAgo(i * 1440 + 300), copied: i > 0 }));
let volumes = [
  { name: 'b3c1f07e9a2d4c8e6f1a0b9c8d7e6f5a4b3c2d1e0f9a8b7c6d5e4f3a2b1c0d9e', sizeMB: 412, createdAt: minsAgo(40 * 1440), stack: '', anonymous: true },
  { name: 'pruebas_datos', sizeMB: 18, createdAt: minsAgo(90 * 1440), stack: 'pruebas', anonymous: false },
];

const series = (r: Range): History => {
  const n = { '1h': 60, '24h': 96, '7d': 84 }[r], step = { '1h': 60, '24h': 900, '7d': 7200 }[r];
  const times: string[] = [], cpu: number[] = [], rx: number[] = [], tx: number[] = [], mem: number[] = [], temp: number[] = [];
  let a = 7;
  const rnd = () => { a = (a * 9301 + 49297) % 233280; return a / 233280; };
  for (let i = 0; i < n; i++) {
    const t = new Date(Date.now() - (n - 1 - i) * step * 1000), h = t.getHours();
    times.push(t.toISOString());
    cpu.push(5 + rnd() * 8 + (h === 3 ? 35 : 0));
    rx.push(0.8 + rnd() * 2.6 + (h >= 19 && h < 23 ? 8 + rnd() * 10 : 0));
    tx.push(0.2 + rnd() * 0.8);
    mem.push(28 + rnd() * 4 + (h >= 19 && h < 23 ? 3 : 0));
    temp.push(42 + rnd() * 4 + (h === 3 ? 14 : 0));
  }
  return { range: r, stepSec: step, times, cpu, rx, tx, mem, temp };
};

const catalog: CatalogApp[] = [
  { id: 'vaultwarden', label: 'Vaultwarden', desc: 'Gestor de contraseñas compatible con Bitwarden', image: 'vaultwarden/server:latest', port: 8081, cport: 80, extraPorts: [], memMB: 40, icon: 'lock', env: [{ k: 'ADMIN_TOKEN', secret: true }, { k: 'SIGNUPS_ALLOWED', v: 'false' }], dirs: [{ name: 'data', path: '/data' }], note: 'Las apps de Bitwarden exigen HTTPS: publícalo con Tailscale.' },
  { id: 'adguard', label: 'AdGuard Home', desc: 'Bloquea anuncios y rastreadores en toda la red', image: 'adguard/adguardhome:latest', port: 3000, cport: 3000, extraPorts: ['53→53/udp', '53→53/tcp'], memMB: 60, icon: 'shield', env: [], dirs: [{ name: 'work', path: '/opt/adguardhome/work' }, { name: 'conf', path: '/opt/adguardhome/conf' }], note: 'Para filtrar toda la red, el router tiene que usar este servidor como DNS. Ese cambio se hace en el router.' },
  { id: 'ntfy', label: 'ntfy', desc: 'Notificaciones en el iPhone desde tu servidor', image: 'binwiederhier/ntfy:latest', port: 8082, cport: 80, extraPorts: [], memMB: 20, icon: 'bell', env: [{ k: 'TZ', v: 'UTC' }], dirs: [{ name: 'cache', path: '/var/cache/ntfy' }] },
  { id: 'jellyfin', label: 'Jellyfin', desc: 'Películas, series y música en tus dispositivos', image: 'jellyfin/jellyfin:latest', port: 8096, cport: 8096, extraPorts: [], memMB: 350, icon: 'tv', env: [{ k: 'TZ', v: 'UTC' }], dirs: [{ name: 'config', path: '/config' }, { name: 'cache', path: '/cache' }] },
  { id: 'homeassistant', label: 'Home Assistant', desc: 'Domótica: controla y automatiza los dispositivos del hogar', image: 'ghcr.io/home-assistant/home-assistant:stable', port: 8123, cport: 8123, extraPorts: [], memMB: 420, icon: 'home', env: [{ k: 'TZ', v: 'UTC' }], dirs: [{ name: 'config', path: '/config' }], heavy: true },
];

export const fixtureAdapter: Adapter = {
  authStatus: async () => ({ configured: true }),
  session: async () => { await wait(150); if (!logged) throw new ApiError('Sin sesión', 401); return { user: 'usuario', totp: totpOn, recoveryLeft: totpOn ? 8 : 0 }; },
  login: async (user, password) => {
    await wait(500);
    if (!user || password.length < 4) throw new ApiError('Usuario o contraseña incorrectos.', 401);
    logged = true; sessionStorage.setItem('umbral.pruebas.sesion', '1');
    return { user: user.toLowerCase() };
  },
  changePassword: async (current, next) => {
    await wait(400);
    if (current.length < 4) throw new ApiError('La contraseña actual no es correcta.', 400);
    if (next.length < 10) throw new ApiError('La contraseña nueva debe tener al menos 10 caracteres.', 400);
    return { user: 'usuario' };
  },
  totpBegin: async (p) => { await wait(300); if (p.length < 4) throw new ApiError('La contraseña no es correcta.', 400); return { secret: 'JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP', uri: 'otpauth://totp/Umbral%20(servidor-casa):usuario?secret=JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP&issuer=Umbral' }; },
  totpConfirm: async (c) => { await wait(300); if (c.length !== 6) throw new ApiError('El código no coincide.', 400); totpOn = true; return { recovery: ['abcd-efgh', 'jkmn-pqrs', 'tuvw-xyz2', '3456-789a', 'bcde-fghj', 'kmnp-qrst', 'uvwx-yz23', '4567-89ab'] }; },
  totpDisable: async () => { await wait(300); totpOn = false; return { ok: true }; },
  logout: async () => { logged = false; sessionStorage.removeItem('umbral.pruebas.sesion'); },
  state: () => guard(S),
  refresh: () => guard(S),
  history: (r) => guard(() => series(r)),
  logs: (name, lines) => guard(() => ({ at: now(), lines: Array.from({ length: Math.min(lines, 60) }, (_, i) => ({ at: minsAgo(60 - i), err: i % 17 === 5, text: i % 17 === 5 ? '[warn] ' + name + ': conexión lenta con la base de datos' : '[info] ' + name + ': petición GET /status.php 200 ' + (12 + i) + ' ms' })) })),
  details: () => guard(() => ({ memLimitMB: memLimits[0], restart: 'unless-stopped', createdAt: minsAgo(6 * 1440), mounts: [{ type: 'volume', name: 'nextcloud_html', source: '/var/lib/docker/volumes/nextcloud_html/_data', destination: '/var/www/html' }] })),
  setMemory: (_n, mb) => guard(() => { memLimits[0] = mb; return S(); }),
  applyMajor: (name) => guard(() => { throw new ApiError('En el servidor simulado no se actualiza ' + name + '.', 409); }),
  backupNextcloud: (code) => guard(() => { need2fa(code); const id = 'nc' + Date.now(); const j: Job = { id, kind: 'ncfiles', target: 'nextcloud', state: 'running', progress: 0, message: '', steps: ['Comprobando el disco externo', 'Copia de la base de datos', 'Copiando la base de datos al disco externo', 'Copiando los archivos de Nextcloud', 'Guardando la instantánea'].map((label) => ({ label, state: 'pending' })), result: null } as unknown as Job; jobs.set(id, j);
    let k = 0; const tick = () => { if (k > 0) j.steps[k - 1].state = 'done'; if (k < j.steps.length) { j.steps[k].state = 'running'; k++; setTimeout(tick, 700); } else { j.state = 'done'; j.message = 'Copia completa en el disco externo.'; ncSnaps.unshift({ name: '20261028-120000', at: now(), ok: true, error: '', files: 12, transferredMB: 64, totalMB: 212064, seconds: 4, maintenance: false, exists: true }); } }; tick(); return j; }),
  detectRouter: () => guard(() => ({ gateway: snap.network.gateway, kind: 'openwrt' as const, url: 'https://' + snap.network.gateway, insecure: true })),
  testRouter: (c, password) => guard(() => { if (!password && !snap.router.hasPassword) throw new ApiError('Falta la contraseña del router.', 502); if (!c.url.startsWith('http')) throw new ApiError('El router no responde en ' + c.url + '.', 502); const full = c.user === 'root' || c.user === 'admin'; return { model: !full && c.kind === 'openwrt' ? '' : c.kind === 'mikrotik' ? 'hAP ax2' : 'GL.iNet GL-MT6000', firmware: !full && c.kind === 'openwrt' ? '' : c.kind === 'mikrotik' ? 'RouterOS 7.16.1' : 'OpenWrt 24.10.0', uptimeSec: full ? 86400 * 3 : 0, hostname: 'router', leases: 7, wifi: 3, caps: { block: full, reboot: full } }; }),
  saveRouter: (c, password) => guard(() => {
    snap.config.router = c;
    const full = c.user === 'root' || c.user === 'admin';
    const wifi: Record<string, { band: string; signal: number }> = { 'DA:A1:19:5E:22:B0': { band: '5 GHz', signal: -52 }, '44:00:49:9B:31:C7': { band: '2,4 GHz', signal: -67 }, '5E:22:B0:DA:A1:19': { band: '5 GHz', signal: -58 } };
    snap.router = c.kind ? { configured: true, kind: c.kind, connected: true, error: '', info: { model: !full && c.kind === 'openwrt' ? '' : c.kind === 'mikrotik' ? 'hAP ax2' : 'GL.iNet GL-MT6000', firmware: !full && c.kind === 'openwrt' ? '' : c.kind === 'mikrotik' ? 'RouterOS 7.16.1' : 'OpenWrt 24.10.0', uptimeSec: full ? 86400 * 3 : 0, hostname: 'router' }, blocked: [], leases: 10, wifi: true, wifiClients: 5, caps: { block: full, reboot: full },
      networks: [{ name: 'invitados', vlan: 30, subnet: '192.168.30.0/24', up: true }, { name: 'iot', vlan: 20, subnet: '192.168.20.0/24', up: true }, { name: 'lan', vlan: 0, subnet: '192.168.1.0/24', up: true }],
      schedules: snap.router.schedules, schedRead: full, schedApplied: full ? Object.keys(snap.router.schedules) : [], schedDiffer: [], checkedAt: now(), hasPassword: password !== undefined ? !!password : snap.router.hasPassword }
      : { configured: false, kind: '', connected: false, error: '', info: null, blocked: [], leases: 0, wifi: false, wifiClients: 0, caps: { block: false, reboot: false }, networks: [], schedules: snap.router.schedules, schedRead: false, schedApplied: [], schedDiffer: [], checkedAt: null, hasPassword: false };
    if (snap.router.info) snap.router.info.clock = new Date().toTimeString().slice(0, 5);
    const extra = ['AC:84:C6:11:20:31', 'B0:A7:32:5C:20:40', '62:9E:11:7D:30:12'];
    snap.network.devices = snap.network.devices.filter((d) => !extra.includes(d.mac)).map((d) => { const w = c.kind ? wifi[d.mac] : undefined; const { link: _l, band: _b, signal: _s, net: _n, ...rest } = d; return { ...rest, ...(c.kind ? { net: 'lan' } : {}), ...(w ? { link: 'wifi' as const, band: w.band, signal: w.signal, online: true } : {}) }; });
    if (c.kind) snap.network.devices.push(
      { ip: '192.168.20.31', mac: 'AC:84:C6:11:20:31', name: 'enchufe-cocina', custom: '', pinned: false, vendor: 'TP-Link', online: true, firstSeen: minsAgo(4000), lastSeen: now(), registered: null, net: 'iot', link: 'wifi', band: '2,4 GHz', signal: -71 },
      { ip: '192.168.20.40', mac: 'B0:A7:32:5C:20:40', name: 'camara-entrada', custom: '', pinned: false, vendor: '', online: false, firstSeen: minsAgo(9000), lastSeen: minsAgo(9000), registered: null, net: 'iot', unverified: true },
      { ip: '192.168.30.12', mac: '62:9E:11:7D:30:12', name: 'Galaxy-S24', custom: '', pinned: false, vendor: 'MAC privada (aleatoria)', online: true, firstSeen: minsAgo(30), lastSeen: now(), registered: null, net: 'invitados', link: 'wifi', band: '5 GHz', signal: -63 },
    );
    return S();
  }),
  setAllowNets: (nets, code) => guard(() => {
    need2fa(code);
    snap.panel = { ...snap.panel, allowNets: nets };
    return S();
  }),
  setSchedule: (mac, windows) => guard(() => {
    if (!snap.router.caps.block) throw new ApiError('El usuario del router no tiene permiso para cambiar el cortafuegos.', 502);
    const sc = { ...snap.router.schedules };
    if (windows.length) sc[mac] = windows; else delete sc[mac];
    snap.router = { ...snap.router, schedules: sc, schedApplied: Object.keys(sc), schedDiffer: [] };
    return S();
  }),
  routerOp: (op, mac) => guard(() => { if (op === 'block' && mac) snap.router.blocked = [...snap.router.blocked, mac]; if (op === 'unblock') snap.router.blocked = snap.router.blocked.filter((m) => m !== mac); snap.network.devices = snap.network.devices.map((d) => ({ ...d, blocked: snap.router.blocked.includes(d.mac) })); return S(); }),
  publish: (port, local) => guard(() => { snap.tailscale.serve = [...snap.tailscale.serve.filter((e) => e.port !== port), { port, local, target: 'http://127.0.0.1:' + local, url: 'https://' + snap.tailscale.self!.dnsName + (port === 443 ? '' : ':' + port) }]; return S(); }),
  unpublish: (port) => guard(() => { snap.tailscale.serve = snap.tailscale.serve.filter((e) => e.port !== port); return S(); }),
  setPeakThreshold: (pct) => guard(() => { snap.cpu.threshold = pct; return S(); }),
  systemCheck: () => guard(() => { snap.system.requested = now(); setTimeout(() => { snap.system.requested = null; if (snap.system.smart) snap.system.smart.at = now(); }, 4000); return S(); }),
  prepareDisk: (p) => guard(() => {
    need2fa(p.code);
    const d = disks.find((x) => x.name === p.disk);
    if (!d) throw new ApiError('Ese disco ya no está conectado o ha cambiado. Vuelve a comprobarlo.', 409);
    const labels = ['Comprobando el disco', ...(p.action === 'formatear' ? ['Borrando el disco y formateándolo en ext4'] : []), 'Montándolo y haciendo que se monte en cada arranque', 'Creando la carpeta de Umbral', 'Guardando la carpeta para las copias'];
    return startJob('disk', d.name, labels, () => {
      d.parts = [{ name: d.name + '1', sizeBytes: d.sizeBytes, fsType: 'ext4', label: 'umbral-copias', uuid: '9f2c1d0e-0000', mount: '/mnt/copias' }];
      d.state = 'ready'; d.mount = '/mnt/copias'; d.known = true; d.canFormat = false; d.problem = '';
      snap.config.backupCopyDir = '/mnt/copias/umbral';
    }, 'Listo: las copias se guardarán en /mnt/copias/umbral.');
  }),
  backups: () => guard(() => ({ disks, diskHelper: true, ncFiles: ncSnaps, files: backupFiles, copyDir: snap.config.backupCopyDir ? { path: snap.config.backupCopyDir, ok: true, problem: '', freeGB: 412, sameDisk: false, files: backupFiles.filter((b) => b.copied).length, lastCopy: minsAgo(1440) } : null })),
  copyBackups: () => guard(() => { const n = backupFiles.filter((b) => !b.copied).length; backupFiles.forEach((b) => { b.copied = true; }); return { copied: n, files: backupFiles, copyDir: { path: snap.config.backupCopyDir, ok: true, problem: '', freeGB: 411, sameDisk: false, files: backupFiles.length, lastCopy: now() } }; }),
  accessLog: () => guard(() => [
    { at: minsAgo(3), user: 'admin', ip: '192.168.1.34', kind: 'login' as const, agent: 'Safari en iPhone', new: false },
    { at: minsAgo(95), user: 'admin', ip: '100.88.12.4', kind: 'login' as const, agent: 'Chrome en Windows', new: true },
    { at: minsAgo(97), user: 'admin', ip: '100.88.12.4', kind: 'fail' as const, agent: 'Chrome en Windows', new: false },
    { at: minsAgo(1440), user: 'admin', ip: '192.168.1.20', kind: 'totp-on' as const, agent: 'Edge en Windows', new: false },
    { at: minsAgo(1445), user: 'admin', ip: '192.168.1.20', kind: 'login' as const, agent: 'Edge en Windows', new: false },
  ]),
  saveNotify: (server, topic, token) => guard(() => { snap.notify = { configured: !!topic, server, topic, hasToken: token !== undefined ? !!token : snap.notify.hasToken }; return S(); }),
  newTopic: () => guard(() => ({ topic: 'umbral-' + Math.random().toString(16).slice(2, 18).padEnd(16, '0') })),
  testNotify: () => guard(() => { if (!snap.notify.configured) throw new ApiError('No se pudo enviar: los avisos no están configurados.', 502); return { ok: true }; }),
  dockerDisk: () => guard(() => ({ buildCacheMB: 840, imagesMB: 3100, volumesMB: 2600, unused: volumes })),
  pruneBuildCache: () => guard(() => ({ freedMB: 840 })),
  removeVolume: (name) => guard(() => { volumes = volumes.filter((v) => v.name !== name); return { ok: true }; }),
  live: () => guard(() => ({ at: new Date().toISOString(), cpu: 6 + Math.random() * 14, rx: 0.5 + Math.random() * 6, tx: 0.2 + Math.random(), mem: 30 + Math.random() * 2, temp: 44 + Math.random() * 5,
    top: snap.cpu.now!.procs.slice(0, 8).map((p, i) => ({ ...p, cpu: Math.max(0, p.cpu + (Math.random() - 0.5) * (8 - i)) })).sort((a, b) => b.cpu - a.cpu) })),
  catalog: () => guard(() => catalog),
  job: (id) => guard(() => { const j = jobs.get(id); if (!j) throw new ApiError('Esa tarea ya no existe.', 404); return j; }),
  containerAction: (name, action) => guard(() => {
    const c = snap.docker.containers.find((k) => k.name === name)!;
    if (action === 'remove') { snap.docker.containers = snap.docker.containers.filter((k) => k !== c); snap.docker.images.forEach((i) => { i.usedBy = i.usedBy.filter((u) => u !== name); }); }
    else { c.state = action === 'stop' ? 'stopped' : 'running'; c.status = action === 'stop' ? 'Exited (0) hace un momento' : 'Up 1 second'; }
    snap.history.unshift({ at: now(), target: name, action: { start: 'Inicio', stop: 'Detención', restart: 'Reinicio', remove: 'Contenedor eliminado' }[action], result: 'ok', detail: '', user: 'usuario' });
    return snap;
  }),
  pullImage: (ref) => guard(() => startJob('pull', ref.includes(':') ? ref : ref + ':latest', ['Descargando ' + ref], () => {
    const [repo, tag = 'latest'] = ref.split(':');
    if (!snap.docker.images.some((i) => i.repo === repo && i.tag === tag)) snap.docker.images.push({ id: Math.random().toString(16).slice(2, 14), repo, tag, sizeMB: 120, created: now(), usedBy: [], exposedPort: 80, volumes: ['/data'], arch: 'amd64' });
  }, 'Descargada.')),
  backupDatabase: (container) => guard(() => ({ path: '/srv/umbral/copias/' + container + '-db-20261027-120000.sql.gz', sizeKB: 2310, database: container + '-db' })),
  removeImages: (items) => guard(() => { snap.docker.images = snap.docker.images.filter((i) => !items.some((x) => x.id === i.id)); return snap; }),
  deploy: (spec) => guard(() => { if (spec.source === 'compose') need2fa(spec.code || ''); return startJob('deploy', spec.name, ['Descargando ' + (spec.image || spec.app), 'Creando /srv/umbral/' + spec.name, 'Creando el contenedor ' + spec.name, 'Comprobando que responde'], () => {
    snap.docker.containers.push(ctr({ name: spec.name, image: spec.image || catalog.find((a) => a.id === spec.app)?.image || 'imagen', ports: [spec.port + '→' + spec.cport + '/tcp'], url: 'http://192.168.1.10:' + spec.port }));
  }, spec.name + ' está en marcha y responde en http://192.168.1.10:' + spec.port + '.'); }),
  checkUpdates: () => guard(S),
  applyUpdate: (name) => guard(() => { const u = snap.updates.items.find((i) => i.container === name)!; u.state = 'updating'; return startJob('update', name, ['Descargando', 'Deteniendo los auxiliares', 'Recreando', 'Comprobando', 'Recreando los auxiliares'], () => { u.state = 'updated'; u.previousImageId = 'sha256:abc'; u.siblings?.forEach((s) => { s.behind = false; }); }, name + ' ya usa la versión nueva.'); }),
  alignUpdate: (name) => guard(() => { const u = snap.updates.items.find((i) => i.container === name)!; u.state = 'updating'; return startJob('align', name, ['Comprobando la versión local', 'Recreando los auxiliares'], () => { snap.updates.items = snap.updates.items.filter((i) => i !== u); }, 'Todo el grupo de ' + name + ' usa ya la misma versión.'); }),
  startAux: (name) => guard(() => { const u = snap.updates.items.find((i) => i.container === name)!; return startJob('aux', name, ['Arrancando los auxiliares'], () => { u.waiting = []; u.siblings?.forEach((s) => { s.state = undefined; s.note = undefined; }); }, 'Los auxiliares vuelven a funcionar.'); }),
  revertUpdate: (name) => guard(() => { const u = snap.updates.items.find((i) => i.container === name)!; u.state = 'reverting'; return startJob('revert', name, ['Volviendo', 'Comprobando'], () => { u.state = 'available'; u.previousImageId = null; }, name + ' vuelve a usar la versión anterior.'); }),
  wakePc: () => guard(() => { snap.pc.state = 'waking'; snap.pc.lastWake = now(); setTimeout(() => { snap.pc.state = 'on'; snap.pc.lastSeen = now(); }, 5000); return snap; }),
  checkPc: () => guard(S),
  updateDevice: (mac, name, pinned) => guard(() => { const v = snap.network.devices.find((x) => x.mac === mac)!; v.custom = name; v.pinned = pinned; v.name = name || v.name; return snap; }),
  scanNetwork: () => guard(() => { snap.network.lastScan = now(); return snap; }),
  saveConfig: (c, code) => guard(() => {
    if (c.dataRoot !== snap.config.dataRoot) need2fa(code || '');
    if (c.pc.mac && !/^([0-9A-F]{2}:){5}[0-9A-F]{2}$/i.test(c.pc.mac)) throw new ApiError('La dirección MAC del PC no es válida. Usa el formato 3C:7C:3F:A1:52:0E.', 400);
    snap.config = { ...c, pc: { ...c.pc, mac: c.pc.mac.toUpperCase() } };
    Object.assign(snap.pc, { configured: !!(c.pc.ip && c.pc.mac), name: c.pc.name, ip: c.pc.ip, mac: c.pc.mac.toUpperCase(), state: c.pc.ip ? 'off' : 'unknown', lastSeen: minsAgo(1028) });
    snap.network.devices.forEach((v) => { if (v.registered !== 'server') v.registered = v.mac === snap.pc.mac ? 'pc' : null; });
    return snap;
  }),
  saveRule: (rule) => guard(() => {
    const isNew = !rule.id;
    const r = { ...rule, id: rule.id || Math.random().toString(36).slice(2, 8), hasHook: rule.trigger.kind === 'hook', armed: 'waiting' as const };
    snap.automations = isNew ? [...snap.automations, r] : snap.automations.map((x) => (x.id === r.id ? { ...x, ...r } : x));
    return { id: r.id, hook: isNew && r.trigger.kind === 'hook' ? { local: 'http://192.168.1.10:8420/api/hooks/' + 'x'.repeat(32), tailscale: 'http://servidor-casa.tail3f2a1.ts.net:8420/api/hooks/' + 'x'.repeat(32) } : null, state: snap };
  }),
  setRuleEnabled: (id, enabled) => guard(() => { snap.automations.forEach((r) => { if (r.id === id) r.enabled = enabled; }); return snap; }),
  deleteRule: (id) => guard(() => { snap.automations = snap.automations.filter((r) => r.id !== id); return snap; }),
  runRule: (id) => guard(() => {
    const r = snap.automations.find((x) => x.id === id)!;
    const run = { id: Math.random().toString(36).slice(2, 8), ruleId: id, name: r.name, at: now(), cause: 'Ejecutada a mano', result: 'ok' as const, detail: 'Todas las acciones se completaron.', steps: r.steps.map((s) => ({ label: s.kind, result: 'ok' as const, detail: 'Hecho.', ms: 1200 })) };
    snap.runs = [run, ...snap.runs];
    r.lastRun = { at: run.at, result: 'ok', detail: run.detail };
    return snap;
  }),
  newHook: () => guard(() => ({ hook: { local: 'http://192.168.1.10:8420/api/hooks/' + 'y'.repeat(32) } })),
};
