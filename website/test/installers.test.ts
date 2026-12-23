import { afterEach, expect, test } from 'bun:test';
import { createHash, generateKeyPairSync, sign } from 'node:crypto';
import { chmodSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { spawnSync } from 'node:child_process';

const script = new URL('../public/install.sh', import.meta.url).pathname;
const directories: string[] = [];

// The tests sign with a key of their own, which the script they run knows in place of the real one.
const releaseKey = generateKeyPairSync('ed25519');
const publicKey = releaseKey.publicKey.export({ type: 'spki', format: 'der' }).subarray(-32).toString('base64');
const testScript = readFileSync(script, 'utf8').replace(/^KEYS=.*$/m, `KEYS="${publicKey}"`);

// The fake nexul records its arguments (joined, and one per line in argv), who it installs for and the first line it reads, then exits
// with installerExit.
const fakeNexul = (installerExit: number) =>
  `#!/bin/sh\nprintf '%s\\n' "$*" > "$NEXUL_TEST_DIR/args"\nprintf '%s\\n' "$@" > "$NEXUL_TEST_DIR/argv"\nprintf '%s' "${'${SUDO_USER:-}'}" > "$NEXUL_TEST_DIR/user"\nread -r answer || true\nprintf '%s' "$answer" > "$NEXUL_TEST_DIR/installed"\nexit ${installerExit}\n`;

interface Options {
  os?: string;
  machine?: string;
  uid?: number;
  checksum?: string;
  installerExit?: number;
  latest?: string;
  releases?: string;
  // api 'refuses' answers both release lookups the way a rate limit does.
  api?: 'refuses';
  // signed is the tag the release is signed for; unset, it has no signature, like one from before signing.
  signed?: string;
  openssl?: 'cannot';
}

// setup serves a fake release through a fake curl: /releases/<tag>/<file> reads from the release directory, and
// the two GitHub API paths answer with the given JSON.
function setup(options: Options = {}) {
  const directory = mkdtempSync(join(process.cwd(), '.installer-test-'));
  directories.push(directory);
  const bin = join(directory, 'fake-bin');
  const release = join(directory, 'release');
  mkdirSync(bin);
  mkdirSync(release);
  const binary = fakeNexul(options.installerExit ?? 0);
  const assets = ['nexul-linux-amd64', 'nexul-linux-arm64', 'nexul-darwin-arm64'];
  for (const asset of assets) writeFileSync(join(release, asset), binary);
  const sha256 = (data: string) => createHash('sha256').update(data).digest('hex');
  const sum = options.checksum ?? sha256(binary);
  const checksums = `${sha256(`${options.signed}\n`)}  version.txt\n${assets.map((asset) => `${sum}  ${asset}\n`).join('')}`;
  writeFileSync(join(release, 'checksums.txt'), checksums);
  if (options.signed) writeFileSync(join(release, 'checksums.txt.sig'), sign(null, Buffer.from(checksums), releaseKey.privateKey));
  writeFileSync(join(directory, 'install.sh'), testScript);
  writeFileSync(join(directory, 'latest.json'), options.latest ?? '{"message":"Not Found"}');
  writeFileSync(join(directory, 'releases.json'), options.releases ?? '[{"tag_name": "v0.3.124-beta"}]');
  const executables: Record<string, string> = {
    uname: `#!/bin/sh\n[ "$1" = -s ] && echo ${options.os ?? 'Linux'} || echo ${options.machine ?? 'x86_64'}\n`,
    // Named, id knows alice, and toor, a second name for root.
    id: `#!/bin/sh\ncase "$2" in '') echo ${options.uid ?? 0} ;; alice) echo 1000 ;; root | toor) echo 0 ;; *) exit 1 ;; esac\n`,
    sudo: '#!/bin/sh\nprintf \'%s\\n\' "$*" >> "$NEXUL_TEST_DIR/sudo"\nexec "$@"\n',
    getent: '#!/bin/sh\n[ "$2" = alice ] && printf \'alice:x:1000:1000::%s:/bin/sh\\n\' "$NEXUL_TEST_DIR/home"\n',
    curl: `#!/bin/sh
out=""; url=""
while [ $# -gt 0 ]; do
  case "$1" in -o) out="$2"; shift ;; -*) ;; *) url="$1" ;; esac
  shift
done
printf '%s\\n' "$url" >> "$NEXUL_TEST_DIR/urls"
case "$url" in
  https://api.example.test/*) [ -z "${options.api ?? ''}" ] || { echo 'curl: (22) The requested URL returned error: 403' >&2; exit 22; } ;;
esac
case "$url" in
  */releases/latest) [ -n "$(sed -n '/tag_name/p' "$NEXUL_TEST_DIR/latest.json")" ] || exit 22; src="$NEXUL_TEST_DIR/latest.json" ;;
  *'/releases?per_page=30') src="$NEXUL_TEST_DIR/releases.json" ;;
  */install.sh) src="$NEXUL_TEST_INSTALL_SH" ;;
  */releases/*) src="$NEXUL_TEST_DIR/release/\${url##*/}"; printf '%s\\n' "$url" > "$NEXUL_TEST_DIR/download-url" ;;
  *) exit 22 ;;
esac
[ -f "$src" ] || exit 22
if [ -n "$out" ]; then cp "$src" "$out"; else cat "$src"; fi
`,
  };
  if (options.openssl === 'cannot') executables.openssl = '#!/bin/sh\nexit 1\n';
  for (const [name, body] of Object.entries(executables)) {
    writeFileSync(join(bin, name), body);
    chmodSync(join(bin, name), 0o755);
  }
  const env = {
    ...process.env,
    PATH: `${bin}:/usr/bin:/bin`,
    NEXUL_TEST_DIR: directory,
    NEXUL_BIN_DIR: join(directory, 'installed-bin'),
    // computer.sh asks whether systemd runs; the tests answer that it does, wherever they run.
    NEXUL_SYSTEMD_DIR: directory,
    NEXUL_RELEASE_URL: 'https://example.test/releases',
    NEXUL_API_URL: 'https://api.example.test',
    NEXUL_INSTALL_URL: 'https://nexul.example.test/install.sh',
    NEXUL_TEST_INSTALL_SH: join(directory, 'install.sh'),
  };
  return { directory, env };
}

const read = (directory: string, name: string) => Bun.file(join(directory, name)).text();
const exists = (directory: string, name: string) => Bun.file(join(directory, name)).exists();

function run(env: Record<string, string | undefined>, args: string[] = []) {
  return spawnSync('/bin/sh', [env.NEXUL_TEST_INSTALL_SH!, ...args], { env, input: 'interactive input\n', encoding: 'utf8' });
}

afterEach(() => {
  for (const directory of directories.splice(0)) rmSync(directory, { recursive: true, force: true });
});

test('an unsupported OS stops before downloading anything and points Windows at its script', async () => {
  const { directory, env } = setup({ os: 'FreeBSD' });
  const result = run(env);
  expect(result.status).not.toBe(0);
  expect(result.stderr).toContain('install.ps1');
  expect(await exists(directory, 'urls')).toBe(false);
});

test('a Mac installs the darwin build with sudo but runs the installer as the user', async () => {
  const { directory, env } = setup({ os: 'Darwin', machine: 'arm64', uid: 501 });
  expect(run(env).status).toBe(0);
  expect(await read(directory, 'urls')).toContain('/nexul-darwin-arm64');
  const sudo = await read(directory, 'sudo');
  expect(sudo).toContain('install -m 0755');
  expect(sudo).not.toContain('nexul install');
  expect(await read(directory, 'args')).toBe('install\n');
});

test('an unsupported CPU stops before downloading anything', async () => {
  const { directory, env } = setup({ machine: 'riscv64' });
  expect(run(env).status).not.toBe(0);
  expect(await exists(directory, 'urls')).toBe(false);
});

test('a checksum mismatch never installs or runs the binary', async () => {
  const { directory, env } = setup({ checksum: '0'.repeat(64) });
  const result = run(env);
  expect(result.status).not.toBe(0);
  expect(result.stderr).toContain('checksum mismatch');
  expect(await exists(directory, 'installed-bin/nexul')).toBe(false);
  expect(await exists(directory, 'args')).toBe(false);
});

const named = (env: Record<string, string | undefined>) => ({ ...env, NEXUL_VERSION: 'v0.4.0' });

test('a signed release is checked with the key in the script and installed', async () => {
  const { directory, env } = setup({ signed: 'v0.4.0' });
  const result = run(named(env));
  expect(result.status, result.stderr).toBe(0);
  expect(result.stdout).toContain('The signature of nexul v0.4.0 is good.');
  expect(await exists(directory, 'args')).toBe(true);
});

test('while the key changes, the signature the script knows may come second', async () => {
  const { directory, env } = setup({ signed: 'v0.4.0' });
  const sig = release(directory, 'checksums.txt.sig');
  writeFileSync(sig, Buffer.concat([Buffer.alloc(64, 1), readFileSync(sig)]));
  const result = run(named(env));
  expect(result.status, result.stderr).toBe(0);
  expect(result.stdout).toContain('The signature of nexul v0.4.0 is good.');
});

const release = (directory: string, name: string) => join(directory, 'release', name);
for (const [name, tamper, says] of [
  ['changed checksums', (d: string) => writeFileSync(release(d, 'checksums.txt'), `${readFileSync(release(d, 'checksums.txt'), 'utf8')}\n`), 'does not match'],
  ['a changed signature', (d: string) => writeFileSync(release(d, 'checksums.txt.sig'), Buffer.alloc(64, 1)), 'does not match'],
  ['no signature', (d: string) => rmSync(release(d, 'checksums.txt.sig')), 'could not download checksums.txt.sig'],
] as const) {
  test(`a release with ${name} is never installed`, async () => {
    const { directory, env } = setup({ signed: 'v0.4.0' });
    tamper(directory);
    const result = run(named(env));
    expect(result.status).not.toBe(0);
    expect(result.stderr).toContain(says);
    expect(await exists(directory, 'installed-bin/nexul')).toBe(false);
  });
}

test('a signed release offered under another tag is never installed', async () => {
  const { directory, env } = setup({ signed: 'v0.3.126-beta' });
  const result = run(named(env));
  expect(result.status).not.toBe(0);
  expect(result.stderr).toContain('belongs to another release');
  expect(await exists(directory, 'installed-bin/nexul')).toBe(false);
});

test('without an openssl that checks signatures it installs on the checksum and says so', async () => {
  const { env } = setup({ signed: 'v0.4.0', openssl: 'cannot' });
  const result = run(named(env));
  expect(result.status, result.stderr).toBe(0);
  expect(result.stdout).toContain('no openssl that can check a signature');
});

test('an unsigned release from before signing installs when named, with a note, and never as the newest', async () => {
  const { directory, env } = setup({ releases: '[{"tag_name": "v0.3.99-beta"}]' });
  const result = run(env);
  expect(result.status).not.toBe(0);
  expect(result.stderr).toContain('env NEXUL_VERSION=v0.3.99-beta');
  expect(await exists(directory, 'installed-bin/nexul')).toBe(false);
  const byName = run({ ...env, NEXUL_VERSION: 'v0.3.99-beta' });
  expect(byName.status, byName.stderr).toBe(0);
  expect(byName.stdout).toContain('from before releases were signed');
  // The stable v0.3.124 comes after its beta, so it must be signed.
  expect(run({ ...env, NEXUL_VERSION: 'v0.3.124' }).status).not.toBe(0);
});

test('without a stable release it installs the newest beta and passes the flags through', async () => {
  const { directory, env } = setup();
  expect(run(env, ['--dir', '/srv/nexul', '--yes']).status).toBe(0);
  expect(await read(directory, 'download-url')).toBe('https://example.test/releases/v0.3.124-beta/checksums.txt\n');
  expect(await read(directory, 'args')).toBe('install --dir /srv/nexul --yes\n');
  expect(await read(directory, 'installed')).toBe('interactive input');
});

test('the newest beta is the latest published, not the first in GitHub\'s tag-ordered list', async () => {
  const releases = JSON.stringify([
    { tag_name: 'v0.4.0-beta.9', draft: false, published_at: '2026-09-28T10:45:25Z' },
    { tag_name: 'v0.4.0-beta.12', draft: true, published_at: null },
    { tag_name: 'v0.4.0-beta.11', draft: false, published_at: '2026-09-28T14:55:27Z' },
    { tag_name: 'v0.4.0-beta.10', draft: false, published_at: '2026-09-28T11:25:26Z' },
  ]);
  const { directory, env } = setup({ releases, signed: 'v0.4.0-beta.11' });
  expect(run(env, ['--yes']).status).toBe(0);
  expect(await read(directory, 'download-url')).toBe('https://example.test/releases/v0.4.0-beta.11/checksums.txt.sig\n');
});

test('a newer phone app release never wins over the server beta', async () => {
  const releases = JSON.stringify([
    { tag_name: 'phone-v0.1.4-beta', draft: false, published_at: '2026-09-28T17:00:00Z' },
    { tag_name: 'android-v0.1.0', draft: false, published_at: '2026-09-28T16:00:00Z' },
    { tag_name: 'v0.4.0-beta.9', draft: false, published_at: '2026-09-28T10:45:25Z' },
  ]);
  const { directory, env } = setup({ releases, signed: 'v0.4.0-beta.9' });
  expect(run(env, ['--yes']).status).toBe(0);
  expect(await read(directory, 'download-url')).toBe('https://example.test/releases/v0.4.0-beta.9/checksums.txt.sig\n');
});

test('piped with sh -s, a runner install reaches nexul install with every argument intact', async () => {
  const { directory, env } = setup();
  const args = ['runner', '--server', 'https://nexul.example.test', '--name', 'build-2', '--code', 'nxe_a-b_c'];
  const result = spawnSync('/bin/sh', ['-s', '--', ...args], { env, input: testScript, encoding: 'utf8' });
  expect(result.status).toBe(0);
  expect(await read(directory, 'args')).toBe(`install ${args.join(' ')}\n`);
  expect(await read(directory, 'argv')).toBe(['install', ...args].map((arg) => `${arg}\n`).join(''));
});

test('a refused release lookup says so and names NEXUL_VERSION, and installs nothing', async () => {
  const { directory, env } = setup({ api: 'refuses' });
  const result = run(env, ['--yes']);
  expect(result.status).not.toBe(0);
  expect(result.stderr).toContain('GitHub did not say which Nexul release is the newest');
  expect(result.stderr).toContain('env NEXUL_VERSION=vX.Y.Z');
  expect(await exists(directory, 'installed-bin/nexul')).toBe(false);
  expect(run({ ...env, NEXUL_VERSION: 'v0.1.9' }, ['--yes']).status).toBe(0);
});

test('the newest stable release wins when one exists', async () => {
  const { directory, env } = setup({ latest: '{"tag_name": "v0.4.1", "name": "Nexul v0.4.1"}', signed: 'v0.4.1' });
  expect(run(env).status).toBe(0);
  expect(await read(directory, 'urls')).toContain('https://example.test/releases/v0.4.1/nexul-linux-amd64');
});

test('NEXUL_VERSION pins a release without asking the API, with or without the v', async () => {
  const { directory, env } = setup();
  expect(run({ ...env, NEXUL_VERSION: '0.1.9' }).status).toBe(0);
  const urls = await read(directory, 'urls');
  expect(urls).toContain('https://example.test/releases/v0.1.9/nexul-linux-amd64');
  expect(urls).not.toContain('api.example.test');
});

test('an arm64 machine downloads the arm64 build', async () => {
  const { directory, env } = setup({ machine: 'aarch64' });
  expect(run(env).status).toBe(0);
  expect(await read(directory, 'urls')).toContain('/nexul-linux-arm64');
});

test('piped installation reads interactive input from the controlling terminal', async () => {
  const { directory, env } = setup();
  const result = spawnSync('/usr/bin/script', ['-qefc', '/bin/cat "$NEXUL_BOOTSTRAP_TEST_SCRIPT" | /bin/sh', '/dev/null'], {
    env: { ...env, NEXUL_BOOTSTRAP_TEST_SCRIPT: env.NEXUL_TEST_INSTALL_SH },
    input: 'interactive input\n',
    encoding: 'utf8',
  });
  expect(result.status).toBe(0);
  expect(await read(directory, 'installed')).toBe('interactive input');
});

for (const kind of ['runner', 'automations']) {
  test(`${kind}.sh installs through install.sh as \`nexul install ${kind}\` with every argument intact`, async () => {
    const { directory, env } = setup();
    const kindScript = new URL(`../public/${kind}.sh`, import.meta.url).pathname;
    const args = ['--server', 'https://nexul.example.com', '--name', 'build 1', '--code', 'nxe_abc'];
    const result = spawnSync('/bin/sh', [kindScript, ...args], { env, input: '', encoding: 'utf8' });
    expect(result.status).toBe(0);
    expect(await read(directory, 'urls')).toContain('https://nexul.example.test/install.sh');
    expect(await read(directory, 'argv')).toBe(['install', kind, ...args].join('\n') + '\n');
  });
}

// computerToken is a token as Add a computer signs it; the script reads it but cannot check the signature.
const computerToken = (claims: object) =>
  ['{"alg":"HS256","typ":"JWT"}', JSON.stringify(claims)].map((part) => Buffer.from(part).toString('base64url')).join('.') + '.c2lnbmF0dXJl';
const computerScript = new URL('../public/computer.sh', import.meta.url).pathname;

// asAlice is computer.sh run as `curl … | sudo sh -s -- <token>` from alice's account.
const asAlice = (env: Record<string, string | undefined>) => ({ ...env, SUDO_USER: 'alice', NEXUL_BIN_DIR: undefined });

test('computer.sh under sudo installs into the home of the person who typed it, as `nexul install computer --token`', async () => {
  const { directory, env } = setup({ uid: 0 });
  // Each length leaves the payload needing a different padding, which the script must restore before decoding.
  for (const server of ['https://nexul.example.com', 'https://nexul.example.co', 'https://nexul.example.c']) {
    const token = computerToken({ server, code: 'nxe_a-b_c', computer: 'c-laptop', exp: 4102444800 });
    const result = spawnSync('/bin/sh', [computerScript, token], { env: asAlice(env), input: '', encoding: 'utf8' });
    expect(result.status).toBe(0);
    expect(result.stdout).toContain(`Adding this computer to ${server}`);
    expect(await read(directory, 'argv')).toBe(['install', 'computer', '--token', token].join('\n') + '\n');
  }
  expect(await exists(directory, 'home/.local/bin/nexul')).toBe(true);
  expect(await exists(directory, 'sudo')).toBe(false);
});

test('computer.sh hands the options after the token to `nexul install computer`', async () => {
  const { directory, env } = setup({ uid: 0 });
  const token = computerToken({ server: 'https://nexul.example.com' });
  const result = spawnSync('/bin/sh', [computerScript, token, '--no-t3'], { env: asAlice(env), input: '', encoding: 'utf8' });
  expect(result.status).toBe(0);
  expect(await read(directory, 'argv')).toBe(['install', 'computer', '--token', token, '--no-t3'].join('\n') + '\n');
});

for (const [name, args] of [
  ['no token', []],
  ['an old two-flag command', ['--server', 'https://nexul.example.com', '--code', 'nxe_abc']],
  ['a token naming no server', [computerToken({ code: 'nxe_abc' })]],
  ['a code where the token goes', ['nxe_abc']],
] as const) {
  test(`computer.sh stops before downloading anything given ${name}`, async () => {
    const { directory, env } = setup({ uid: 0 });
    const result = spawnSync('/bin/sh', [computerScript, ...args], { env: asAlice(env), input: '', encoding: 'utf8' });
    expect(result.status).not.toBe(0);
    expect(result.stderr).toContain('Add a computer');
    expect(await exists(directory, 'urls')).toBe(false);
  });
}

const token = computerToken({ server: 'https://nexul.example.com' });

for (const [name, sudoUser] of [['a root login, with no SUDO_USER', undefined], ['sudo from root', 'root']] as const) {
  test(`computer.sh refuses ${name} before downloading anything`, async () => {
    const { directory, env } = setup({ uid: 0 });
    const result = spawnSync('/bin/sh', [computerScript, token], { env: { ...env, SUDO_USER: sudoUser }, input: '', encoding: 'utf8' });
    expect(result.status).not.toBe(0);
    expect(result.stderr).toContain('from your own account with sudo, not logged in as root');
    expect(await exists(directory, 'urls')).toBe(false);
  });
}

for (const [name, sudoUser] of [['a root login', undefined], ['someone else with sudo', 'bob']] as const) {
  test(`computer.sh --user installs for the account it names, run from ${name}`, async () => {
    const { directory, env } = setup({ uid: 0 });
    const result = spawnSync('/bin/sh', [computerScript, token, '--no-t3', '--user', 'alice', '--no-shell'], {
      env: { ...env, SUDO_USER: sudoUser, NEXUL_BIN_DIR: undefined },
      input: '',
      encoding: 'utf8',
    });
    expect(result.status, result.stderr).toBe(0);
    expect(await exists(directory, 'home/.local/bin/nexul')).toBe(true);
    expect(await read(directory, 'user')).toBe('alice');
    // The installer reads SUDO_USER, so one from before --user takes the same command.
    expect(await read(directory, 'argv')).toBe(['install', 'computer', '--token', token, '--no-t3', '--no-shell'].join('\n') + '\n');
  });
}

for (const [name, args, uid, says] of [
  ['no name', ['--user'], 0, '--user takes the name'],
  ['an empty name', ['--user', ''], 0, 'is not a user name'],
  ['another option for a name', ['--user', '--no-t3'], 0, 'is not a user name'],
  ['a name that would run a command', ['--user', 'alice;id'], 0, 'is not a user name'],
  ['a name of two lines', ['--user', 'alice\nbob'], 0, 'is not a user name'],
  ['a path', ['--user', '../alice'], 0, 'is not a user name'],
  ['a user id', ['--user', '1000'], 0, 'is not a user name'],
  ['a user this computer does not have', ['--user', 'carol'], 0, 'has no user carol'],
  ['root', ['--user', 'root'], 0, 'never as root'],
  ['another name for root', ['--user', 'toor'], 0, 'never as root'],
  ['no sudo', ['--user', 'alice'], 1000, '| sudo sh -s -- <token>'],
  ['--foreground', ['--user', 'alice', '--foreground'], 0, 'run it as alice'],
] as [string, string[], number, string][]) {
  test(`computer.sh --user stops before downloading anything given ${name}`, async () => {
    const { directory, env } = setup({ uid });
    const result = spawnSync('/bin/sh', [computerScript, token, ...args], { env: asAlice(env), input: '', encoding: 'utf8' });
    expect(result.status).not.toBe(0);
    expect(result.stderr).toContain(says);
    expect(await exists(directory, 'urls')).toBe(false);
  });
}

test('computer.sh without sudo says to put sudo in front of sh', async () => {
  const { directory, env } = setup({ uid: 1000 });
  const result = spawnSync('/bin/sh', [computerScript, token], { env, input: '', encoding: 'utf8' });
  expect(result.status).not.toBe(0);
  expect(result.stderr).toContain('| sudo sh -s -- <token>');
  expect(await exists(directory, 'urls')).toBe(false);
});

for (const [name, uid] of [['a plain account', 1000], ['a root login', 0]] as const) {
  test(`computer.sh --foreground installs for ${name} with no sudo, into its own ~/.local/bin`, async () => {
    const { directory, env } = setup({ uid });
    const home = join(directory, 'home');
    const result = spawnSync('/bin/sh', [computerScript, token, '--foreground'], {
      env: { ...env, HOME: home, SUDO_USER: undefined, NEXUL_BIN_DIR: undefined },
      input: '',
      encoding: 'utf8',
    });
    expect(result.status).toBe(0);
    expect(await read(directory, 'argv')).toBe(['install', 'computer', '--token', token, '--foreground'].join('\n') + '\n');
    expect(await exists(directory, 'home/.local/bin/nexul')).toBe(true);
    expect(await exists(directory, 'sudo')).toBe(false);
  });
}

test('computer.sh on a Linux host with no systemd picks --foreground itself: no sudo, and the installer is told', async () => {
  const { directory, env } = setup({ uid: 1000 });
  const home = join(directory, 'home');
  const result = spawnSync('/bin/sh', [computerScript, token], {
    env: { ...env, HOME: home, SUDO_USER: undefined, NEXUL_BIN_DIR: undefined, NEXUL_SYSTEMD_DIR: join(directory, 'no-systemd') },
    input: '',
    encoding: 'utf8',
  });
  expect(result.status).toBe(0);
  expect(await read(directory, 'argv')).toBe(['install', 'computer', '--token', token, '--foreground'].join('\n') + '\n');
  expect(await exists(directory, 'home/.local/bin/nexul')).toBe(true);
  expect(await exists(directory, 'sudo')).toBe(false);
});

test('computer.sh on a machine with no sudo says how to get it', async () => {
  const { directory, env } = setup({ uid: 1000 });
  rmSync(join(directory, 'fake-bin', 'sudo'));
  const result = spawnSync('/bin/sh', [computerScript, token], { env: { ...env, PATH: join(directory, 'fake-bin') }, input: '', encoding: 'utf8' });
  expect(result.status).not.toBe(0);
  expect(result.stderr).toContain('has no sudo');
  expect(result.stderr).toContain('add your account to the sudo group');
  expect(await exists(directory, 'urls')).toBe(false);
});

test('computer.sh on a Mac installs the darwin build into the home Directory Services names, with no sudo inside', async () => {
  const { directory, env } = setup({ os: 'Darwin', machine: 'arm64', uid: 0 });
  const dscl = join(directory, 'fake-bin', 'dscl');
  writeFileSync(dscl, '#!/bin/sh\n[ "$3" = /Users/alice ] && printf \'NFSHomeDirectory: %s\\n\' "$NEXUL_TEST_DIR/mac home"\n');
  chmodSync(dscl, 0o755);
  rmSync(join(directory, 'fake-bin', 'getent'));
  const result = spawnSync('/bin/sh', [computerScript, token], { env: asAlice(env), input: '', encoding: 'utf8' });
  expect(result.status).toBe(0);
  expect(await read(directory, 'urls')).toContain('/nexul-darwin-arm64');
  expect(await exists(directory, 'mac home/.local/bin/nexul')).toBe(true);
  expect(await read(directory, 'argv')).toBe(['install', 'computer', '--token', token].join('\n') + '\n');
  expect(await exists(directory, 'sudo')).toBe(false);
});

test('computer.sh on neither Linux nor a Mac points Windows at its own command and downloads nothing', async () => {
  const { directory, env } = setup({ os: 'MINGW64_NT-10.0', uid: 0 });
  const result = spawnSync('/bin/sh', [computerScript, token], { env: asAlice(env), input: '', encoding: 'utf8' });
  expect(result.status).not.toBe(0);
  expect(result.stderr).toContain("on Windows, run Add a computer's Windows command in PowerShell");
  expect(await exists(directory, 'urls')).toBe(false);
});

test('a computer install as root with no person behind sudo stops before downloading or installing anything', async () => {
  const { directory, env } = setup({ uid: 0 });
  const result = run({ ...env, SUDO_USER: undefined }, ['computer', '--token', 'eyJ.x.y']);
  expect(result.status).not.toBe(0);
  expect(result.stderr).toContain('not logged in as root');
  expect(await exists(directory, 'urls')).toBe(false);
  expect(await exists(directory, 'installed-bin/nexul')).toBe(false);
  expect(await exists(directory, 'args')).toBe(false);
});

test('runner.sh stops when install.sh cannot be downloaded', async () => {
  const { directory, env } = setup();
  const runnerScript = new URL('../public/runner.sh', import.meta.url).pathname;
  const result = spawnSync('/bin/sh', [runnerScript], {
    env: { ...env, NEXUL_TEST_INSTALL_SH: join(directory, 'missing.sh') },
    encoding: 'utf8',
  });
  expect(result.status).not.toBe(0);
  expect(result.stderr).toContain('could not download install.sh');
  expect(await exists(directory, 'args')).toBe(false);
});

// curl | sh runs what arrived, so a connection that drops must leave sh with nothing it can start. Every prefix of the
// short scripts is tried, and of install.sh the end, which is the only part outside a function.
test('a script cut off while it downloads fetches, installs and runs nothing', async () => {
  const cases: [name: string, from: number, args: string[]][] = [
    ['runner.sh', 0, ['--name', 'box']],
    ['automations.sh', 0, ['--name', 'box']],
    ['computer.sh', 0, [computerToken({ server: 'https://nexul.example.com' })]],
    ['install.sh', -400, ['--yes']],
  ];
  const made = setup();
  const directory = made.directory;
  const env = { ...made.env, SUDO_USER: 'alice' };
  for (const [name, from, args] of cases) {
    const whole = await Bun.file(new URL(`../public/${name}`, import.meta.url)).text();
    const end = whole.trimEnd().length;
    for (let cut = from < 0 ? end + from : 0; cut < end; cut++) {
      spawnSync('/bin/sh', ['-s', '--', ...args], { env, input: whole.slice(0, cut), encoding: 'utf8', timeout: 2_000 }); // one that did start an install would wait for a key
      for (const left of ['urls', 'args', 'sudo']) {
        expect(await exists(directory, left), `${name} cut to ${cut} of ${end} bytes left ${left}`).toBe(false);
      }
    }
    const ran = spawnSync('/bin/sh', ['-s', '--', ...args], { env, input: whole, encoding: 'utf8' });
    expect(await exists(directory, 'args'), `${name} whole: ${ran.stderr}`).toBe(true);
    for (const left of ['urls', 'args', 'argv', 'sudo', 'installed']) rmSync(join(directory, left), { force: true });
  }
}, 60_000);

// Each script ends in a bare exit, which must hand on what the install answered: a script that says 0 over a failed
// install has the person, or whatever ran it, believe in a runner that isn't there.
for (const [name, args] of [
  ['install.sh', ['--yes']],
  ['runner.sh', ['--name', 'box']],
  ['automations.sh', ['--name', 'box']],
  ['computer.sh', [computerToken({ server: 'https://nexul.example.com' })]],
] as [string, string[]][]) {
  test(`${name} piped into sh ends with the failed install's own status`, async () => {
    const { directory, env } = setup({ installerExit: 31 });
    const whole = await Bun.file(new URL(`../public/${name}`, import.meta.url)).text();
    const result = spawnSync('/bin/sh', ['-s', '--', ...args], { env: { ...env, SUDO_USER: 'alice' }, input: whole, encoding: 'utf8' });
    expect(await exists(directory, 'args'), result.stderr).toBe(true);
    expect(result.status).toBe(31);
  });
}
