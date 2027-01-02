// 本人的电脑：真实编译出来的 oshrm，家目录是临时的，不碰本机的钥匙串和登录信息。
import type { Secret } from './sweep';

import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { existsSync, mkdtempSync, readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import process from 'node:process';

import { expect } from '@playwright/test';

import { origin } from './backend';

// 与 run.sh 使用同一个环境目录，收尾时一起删除。
const root = process.env.FEISHU_LIVE_ROOT ?? '';
const program = join(root, 'bin/oshrm');
// 换成不存在的钥匙串工具，登录信息只会写进临时家目录。
const nowhere = ['macTool', 'linuxTool']
  .map((name) => `-X oshrm/internal/vault.${name}=/nonexistent/tool`)
  .join(' ');
// 系统沙箱只放行本机的页面服务，命令行连不到别的地方。
const fence = `(version 1)(allow default)(deny network-outbound)(allow network-outbound (remote ip "localhost:${new URL(origin).port}"))`;

// 命令行的一次返回。
export interface Reply {
  data: any;
  error?: { code: string };
  login?: { userCode: string; verificationUrl: string };
  meta?: { hasMore?: boolean; total?: number };
}

/** 运行一个程序，返回退出码和全部输出。 */
async function execute(command: string[], env: object, input = '') {
  const [file = '', ...rest] = command;
  const child = spawn(file, rest, {
    cwd: resolve('../../../cli/oshrm'),
    env: env as Record<string, string>,
    stdio: ['pipe', 'pipe', 'pipe'],
  });
  let text = '';
  for (const stream of [child.stdout, child.stderr])
    stream.on('data', (part) => (text += part));
  child.stdin.end(input);
  const [code] = await once(child, 'close');
  return { code: Number(code), text };
}

/** 一台电脑。 */
export class Terminal {
  held: Secret[] = []; // 用过的令牌、凭据和短码，收尾时要查没有留下
  readonly home = mkdtempSync(join(root, 'tmp/oshrm-'));
  text = ''; // 到现在为止的全部输出

  /** 编译一次，后面的用例共用。 */
  static async build() {
    if (existsSync(program)) return;
    const command = ['go', 'build', '-trimpath', '-ldflags', nowhere];
    const built = await execute([...command, '-o', program, '.'], process.env);
    expect(built.code, built.text).toBe(0);
  }

  /** 家目录里现在保存的凭据，只用来核对没有外泄。 */
  private keep() {
    const file = join(this.home, '.config/oshrm/credentials.json');
    const text = existsSync(file) ? readFileSync(file, 'utf8') : '';
    for (const value of text.match(/oshrm_(?:pat|dev)_[\w-]+/g) ?? [])
      this.held.push({ label: 'AI 工具凭据', value });
  }

  /** 在沙箱里启动，只给家目录和系统路径，不继承本机环境。 */
  private async start(args: string[], input = '') {
    const env = { HOME: this.home, PATH: '/usr/bin:/bin' };
    const command = ['sandbox-exec', '-p', fence, program, ...args];
    const done = await execute(command, env, input);
    this.text += done.text;
    expect(done.text).not.toMatch(/oshrm_(?:pat|dev)_/);
    this.keep();
    return done;
  }

  /** 按 MCP 的方式问一次，返回工具给的文字。 */
  async ask(tool: string) {
    const lines = [
      {
        id: 1,
        method: 'initialize',
        params: {
          capabilities: {},
          clientInfo: { name: '联调', version: '1' },
          protocolVersion: '2025-11-25',
        },
      },
      { method: 'notifications/initialized' },
      { id: 2, method: 'tools/call', params: { arguments: {}, name: tool } },
    ].map((line) => JSON.stringify({ jsonrpc: '2.0', ...line }));
    const { code, text } = await this.start(['mcp'], `${lines.join('\n')}\n`);
    expect(code).toBe(0);
    const last = text.split('\n').find((line) => line.includes('"id":2'));
    return JSON.parse(last ?? '{}').result as {
      content: { text: string }[];
      isError: boolean;
    };
  }

  /** 发起登录，返回给本人的网址和短码。 */
  async begin() {
    const started = await this.run(
      10,
      'login',
      '--server',
      origin,
      '--no-wait',
    );
    const { userCode = '', verificationUrl = '' } = started.login ?? {};
    expect(verificationUrl).toBe(`${origin}/agent-login?code=${userCode}`);
    this.held.push({ label: '短码', value: userCode });
    return { code: userCode, url: verificationUrl };
  }

  /** 两次查询要隔够时间，太快时后端会请它等一等。 */
  async collect(want = 0) {
    await new Promise((done) => setTimeout(done, 5000));
    return this.run(want, 'login', '--complete');
  }

  /** 运行一次并核对退出码。任何输出里都不能有凭据。 */
  async run(want: number, ...args: string[]): Promise<Reply> {
    const { code, text } = await this.start(args);
    expect(code, `oshrm ${args.join(' ')}：${text}`).toBe(want);
    return JSON.parse(text);
  }
}
