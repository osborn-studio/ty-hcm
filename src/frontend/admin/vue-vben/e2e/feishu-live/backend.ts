// 联调用的后端和数据库。每条用例从底库复制一份自己的库，后端由用例启停。
import type { ChildProcess } from 'node:child_process';

import { Buffer } from 'node:buffer';
import { execFile, spawn } from 'node:child_process';
import { once } from 'node:events';
import { appendFileSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import process from 'node:process';
import { promisify } from 'node:util';

import { expect } from '@playwright/test';

import { appId, tenantKey } from './feishu';

const run = promisify(execFile);
const live = 'hrm_feishu_live'; // 当前用例的库
const base = 'hrm_feishu_base'; // 装好虚构企业的底库
const app = 'hrm_feishu_app'; // 后端账号，没有超级权限
const limit = 256 * 1024 * 1024; // 整库导出的最大字节数

/** 启动脚本给出的位置。没有经过 run.sh 准备时直接停下。 */
function setting(name: string) {
  const value = process.env[name];
  if (!value) throw new Error(`请用 e2e/feishu-live/run.sh 启动，缺少 ${name}`);
  return value;
}

/** 环境目录里的单行文件，只取值，不输出。 */
export function secret(name: string) {
  const root = setting('FEISHU_LIVE_ROOT');
  return readFileSync(join(root, name), 'utf8').trim();
}

/** 页面地址。 */
export const origin = `http://127.0.0.1:${setting('FEISHU_WEB_PORT')}`;
export const feishuPort = Number(setting('FEISHU_MOCK_PORT'));

/** 系统沙箱规则：后端只能连本机的数据库和模拟飞书，其他外联由系统拒绝。 */
function fence() {
  const database = setting('FEISHU_TEST_DB').split(':').at(-1);
  const ports = [database, feishuPort]
    .map((port) => `(allow network-outbound (remote ip "localhost:${port}"))`)
    .join('');
  return `(version 1)(allow default)(deny network-outbound)${ports}`;
}

/** 证明沙箱确实拦得住。192.0.2.1 是文档专用地址，没有任何机器。 */
export async function proveFence() {
  const probe = ['-p', fence(), '/usr/bin/nc', '-w', '2', '-v', '-z'];
  const blocked = await run('sandbox-exec', [...probe, '192.0.2.1', '443'])
    .then(() => '连上了')
    .catch((error: { stderr: string }) => error.stderr);
  expect(blocked, '后端的外联没有被系统拦住').toContain('not permitted');
}

/** 造数时导出的人事材料，变量名与文件名相同。 */
function materials(root: string) {
  const names = [
    'PLAT_PER_KEYS_FILE',
    'PLAT_PER_MATERIAL_DIR',
    'PLAT_PER_SOURCE_DIR',
    'PLAT_SCOPE_CATALOG_FILE',
  ];
  return Object.fromEntries(names.map((name) => [name, join(root, name)]));
}

/** 飞书配置是虚构的，密钥每次准备环境时随机生成。 */
function feishuSettings() {
  return {
    PLAT_FEISHU_APP_ID: appId,
    PLAT_FEISHU_APP_SECRET: secret('feishu-secret'),
    PLAT_FEISHU_LOGIN: '1',
    PLAT_FEISHU_TENANT_ID: '1',
    PLAT_FEISHU_TENANT_KEY: tenantKey,
    PLAT_PUBLIC_URL: origin,
  };
}

/** 当前用例的后端和数据库。 */
export class Backend {
  private child?: ChildProcess;
  log = ''; // 本条用例里后端写的全部日志

  /** 测试实例的管理账号，口令只进环境变量。 */
  private access(database: string) {
    const [host = '', port = ''] = setting('FEISHU_TEST_DB').split(':');
    const folder = setting('FEISHU_TEST_HOME');
    const password = readFileSync(join(folder, 'db-password'), 'utf8').trim();
    return {
      env: { ...process.env, PGPASSWORD: password },
      target: ['-h', host, '-p', port, '-U', 'per_test', '-d', database],
    };
  }

  /** 以管理账号执行一条语句。 */
  private async admin(sql: string, database = 'postgres') {
    const { env, target } = this.access(database);
    const options = ['-X', '-q', '-A', '-t', '-v', 'ON_ERROR_STOP=1'];
    const { stdout } = await run('psql', [...options, ...target, '-c', sql], {
      env,
      maxBuffer: limit,
    });
    return stdout;
  }

  /** 日志留在内存里供检查，同时写到环境目录方便排查。 */
  private keep(part: Buffer, root: string) {
    this.log += part.toString('utf8');
    appendFileSync(join(root, 'log/server.log'), part);
  }

  /** 就绪检查会真的查一次数据库。 */
  private async ready() {
    const url = `http://127.0.0.1:${setting('FEISHU_API_PORT')}/readyz`;
    const check = () =>
      fetch(url)
        .then((reply) => reply.status)
        .catch(() => 0);
    await expect
      .poll(check, { message: '后端没有启动', timeout: 30_000 })
      .toBe(200);
  }

  /** 与部署相同的变量。 */
  private settings(root: string): Record<string, string> {
    const database = `${setting('FEISHU_TEST_DB')}/${live}`;
    const login = `${app}:${secret('app-password')}`;
    return {
      PLAT_BOOKS: '1',
      PLAT_DB_MARK: 'trial',
      PLAT_DB_TARGET: database,
      PLAT_DIRECTORY_ONLY: '0',
      PLAT_DSN: `postgres://${login}@${database}?sslmode=disable`,
      // 只听本机。
      PLAT_LISTEN_ADDR: `127.0.0.1:${setting('FEISHU_API_PORT')}`,
      PLAT_PER_LEGACY_DISABLED: '1',
      PLAT_WORKSPACE: '1',
      TZ: 'UTC',
      VITE_AES_KEY: secret('transport'),
      ...materials(root),
      ...feishuSettings(),
    };
  }

  /** 删掉本条用例的库。 */
  async discard() {
    await this.admin(`DROP DATABASE IF EXISTS ${live} WITH (FORCE)`);
  }

  /** 按表导出全部数据，供查找不该出现的内容。 */
  async dump() {
    const { env, target } = this.access(live);
    const options = ['--data-only', '--no-owner', ...target];
    const { stdout } = await run('pg_dump', options, { env, maxBuffer: limit });
    const tables: Record<string, string> = {};
    // 每张表以 COPY 开头，以单独一行的反斜杠加点结束。
    for (const part of stdout.split(/^COPY /m).slice(1)) {
      const name = part.slice(0, part.indexOf(' ')).split('.').at(-1) ?? '';
      tables[name] = part.slice(0, part.indexOf(String.raw`\.`));
    }
    return tables;
  }

  /** 复制底库，并写上部署时要核对的环境标记。 */
  async prepare() {
    const schema = secret('schema');
    await this.discard();
    await this.admin(`CREATE DATABASE ${live} TEMPLATE ${base} OWNER ${app}`);
    await this.admin(`ALTER DATABASE ${live} SET search_path = ${schema}`);
    await this.admin(`ALTER DATABASE ${live} SET plat.mark = 'trial'`);
  }

  /** 重启，可以换掉几项配置。值为空表示不设这一项。 */
  async restart(change: Record<string, string> = {}) {
    await this.stop();
    await this.start(change);
  }

  /** 在当前用例的库里查询，返回一行一条的文字。 */
  async rows(sql: string) {
    const text = await this.admin(sql, live);
    return text.split('\n').filter(Boolean);
  }

  /** 以部署模式启动，等到就绪检查通过。 */
  async start(change: Record<string, string> = {}) {
    const root = setting('FEISHU_LIVE_ROOT');
    const env = { ...this.settings(root), ...change };
    const child = spawn('sandbox-exec', ['-p', fence(), `${root}/bin/server`], {
      env: Object.fromEntries(Object.entries(env).filter(([, value]) => value)),
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    this.child = child;
    // 启动脚本清理时也要能找到这个进程。
    writeFileSync(join(root, 'server.pid'), String(child.pid));
    for (const stream of [child.stdout, child.stderr])
      stream.on('data', (part: Buffer) => this.keep(part, root));
    await this.ready();
  }

  /** 停止后端，内存里的登录、校验值和绑定凭据随之作废。 */
  async stop() {
    const { child } = this;
    this.child = undefined;
    if (!child || child.exitCode !== null) return;
    const done = once(child, 'exit');
    child.kill('SIGTERM');
    // 正常退出有时限，超时才强制结束。
    const timer = setTimeout(() => child.kill('SIGKILL'), 15_000);
    await done;
    clearTimeout(timer);
    rmSync(join(setting('FEISHU_LIVE_ROOT'), 'server.pid'), { force: true });
  }
}
