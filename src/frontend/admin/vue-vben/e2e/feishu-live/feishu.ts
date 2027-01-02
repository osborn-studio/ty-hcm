// 本机模拟飞书：授权页、换令牌和本人信息。核对规则与后端测试用的 feishutest 一致。
// 只能证明双方按约定的格式往来，不能证明真实飞书一定这样应答。
import type { IncomingMessage, Server, ServerResponse } from 'node:http';

import { Buffer } from 'node:buffer';
import { createHash, randomUUID } from 'node:crypto';
import { createServer } from 'node:http';

// 虚构的应用和企业，不对应任何真实配置。
export const appId = 'cli_example';
export const tenantKey = 'tenant-example-a';
export const authorizeUrl =
  'https://accounts.feishu.cn/open-apis/authen/v1/authorize';

// 飞书里的一名成员。
export interface Person {
  name: string; // 飞书姓名，与 HR 姓名无关
  openId: string; // 应用内编号
  tenant?: string; // 所属企业，不填就是允许登录的那一家
}

// 一个已经发出的登录码。
interface Grant {
  challenge: string; // 浏览器方式登记的摘要，飞书客户端方式为空
  person: Person;
  redirect: string; // 浏览器方式登记的回调地址
  used: boolean;
}

// 替换某一步的应答，用来模拟故障。
interface Fault {
  body?: object;
  status?: number;
}

/** 飞书出错时也返回 JSON，错误码写在正文里。 */
export function refusal(code: number): Fault {
  return { body: { code, error: 'refused' }, status: 400 };
}

/** 读出换令牌的表单。 */
async function readForm(request: IncomingMessage) {
  const parts: Buffer[] = [];
  for await (const part of request) parts.push(part as Buffer);
  return new URLSearchParams(Buffer.concat(parts).toString('utf8'));
}

/** 虚构成员。编号每次随机，才能在日志和数据库里认出原文。 */
export function person(name: string, tenant?: string): Person {
  return { name, openId: `ou_${randomUUID().replaceAll('-', '')}`, tenant };
}

/** 一条用例用一份，互不影响。 */
export class Feishu {
  private secret: string; // 应用密钥，与后端配置相同
  private server?: Server;
  calls: string[] = []; // 后端发来的请求，写明原主机名
  codes = new Map<string, Grant>(); // 已经发出的登录码
  faults: { person?: Fault; token?: Fault } = {}; // 要模拟的故障
  stale = 0; // 接下来几个登录码发出时就已经用过
  tokens = new Map<string, Person>(); // 已经发出的飞书令牌

  constructor(secret: string) {
    this.secret = secret;
  }

  /** 凭令牌返回本人信息。 */
  private answerPerson(request: IncomingMessage): Fault {
    const token = request.headers.authorization?.replace('Bearer ', '') ?? '';
    const found = this.tokens.get(token);
    if (!found) return refusal(20_005);
    const { name, openId, tenant = tenantKey } = found;
    return {
      body: { code: 0, data: { name, open_id: openId, tenant_key: tenant } },
    };
  }

  /** 核对应用、登录码和校验原文，全部通过才发令牌。 */
  private async answerToken(request: IncomingMessage): Promise<Fault> {
    const form = await readForm(request);
    const pair = [form.get('client_id'), form.get('client_secret')].join(' ');
    if (pair !== `${appId} ${this.secret}`) return refusal(20_002);
    const grant = this.codes.get(form.get('code') ?? '');
    if (!grant) return refusal(20_003);
    if (grant.used) return refusal(20_065);
    // 与真实飞书一样，登录码用过一次就作废。
    grant.used = true;
    if ((form.get('redirect_uri') ?? '') !== grant.redirect)
      return refusal(20_071);
    const verifier = form.get('code_verifier') ?? '';
    const digest = createHash('sha256').update(verifier).digest('base64url');
    if (grant.challenge && digest !== grant.challenge) return refusal(20_049);
    const token = `feishu-token-${randomUUID()}`;
    this.tokens.set(token, grant.person);
    return { body: { access_token: token, code: 0, expires_in: 7200 } };
  }

  /** 路径里带着原主机名，地址不对按找不到处理。 */
  private async serve(request: IncomingMessage, response: ServerResponse) {
    const call = `${request.method} ${request.url?.slice(1)}`;
    this.calls.push(call);
    let answer: Fault = { body: { code: 404 }, status: 404 };
    if (call === 'POST accounts.feishu.cn/oauth/v3/token')
      answer = this.faults.token ?? (await this.answerToken(request));
    else if (call === 'GET open.feishu.cn/open-apis/authen/v1/user_info')
      answer = this.faults.person ?? this.answerPerson(request);
    response.writeHead(answer.status ?? 200, {
      'Content-Type': 'application/json',
    });
    response.end(JSON.stringify(answer.body ?? {}));
  }

  /** 按授权地址的参数发码，与真实飞书一样记住摘要和回调地址。 */
  authorize(url: string, person: Person) {
    const { searchParams: query } = new URL(url);
    const fixed = ['client_id', 'response_type', 'code_challenge_method'];
    const values = fixed.map((key) => query.get(key)).join(' ');
    if (values !== `${appId} code S256`) throw new Error('授权地址参数不对');
    const redirect = query.get('redirect_uri') ?? '';
    const challenge = query.get('code_challenge') ?? '';
    const back = new URL(redirect);
    back.searchParams.set('code', this.issue(person, { challenge, redirect }));
    back.searchParams.set('state', query.get('state') ?? '');
    return back.href;
  }

  /** 发出一个登录码。飞书客户端方式没有摘要和回调地址。 */
  issue(person: Person, bound?: Pick<Grant, 'challenge' | 'redirect'>) {
    const code = `code-${randomUUID()}`;
    const used = this.stale > 0;
    if (used) this.stale -= 1;
    const { challenge = '', redirect = '' } = bound ?? {};
    this.codes.set(code, { challenge, person, redirect, used });
    return code;
  }

  /** 只在本机监听。 */
  async start(port: number) {
    const server = createServer((request, response) => {
      void this.serve(request, response);
    });
    this.server = server;
    await new Promise<void>((resolve, reject) => {
      server.once('error', reject);
      server.listen(port, '127.0.0.1', resolve);
    });
  }

  /** 停止后端口马上空出来。 */
  async stop() {
    const { server } = this;
    if (!server) return;
    server.closeAllConnections();
    await new Promise<void>((resolve) => server.close(() => resolve()));
  }
}
