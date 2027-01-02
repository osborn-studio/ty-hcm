// 每条用例结束时的共同检查：登录凭据没有留在日志、数据库、浏览器存储和地址栏，也没有外部请求。
import type { Page } from '@playwright/test';

import type { Backend } from './backend';
import type { Device } from './device';
import type { Feishu, Person } from './feishu';

import { expect } from '@playwright/test';

import { origin, secret } from './backend';
import { authorizeUrl, tenantKey } from './feishu';

// 一类不能外泄的内容。报告只写类别，不写原文。
export interface Secret {
  label: string;
  value: string;
}

// 一条用例的全部参与方。
export interface Scene {
  backend: Backend;
  devices: Device[];
  extra: Secret[]; // 不经过页面时用到的凭据
  feishu: Feishu;
  people: Person[]; // 出现过的飞书成员
}

const label = (name: string) => (value: unknown) => ({ label: name, value });

/** 收集一台设备经手过的凭据。 */
async function carried(device: Device): Promise<Secret[]> {
  const all = await device.exchanges();
  const found = all.flatMap(({ body, path, sent }) => [
    ...[sent.code].map(label('登录码')),
    // 上传材料的应答也有 state，写的是上传到哪一步，不是校验值。
    ...(path.startsWith('feishu/') ? [sent.state, body.state] : []).map(
      label('校验值'),
    ),
    ...[sent.codeVerifier].map(label('校验原文')),
    ...[sent.ticket, body.bindPage?.ticket].map(label('绑定凭据')),
    ...[sent.password, sent.oldPassword, sent.newPassword].map(
      label('口令密文'),
    ),
    // 页面上四个字一段，本人照着输入的写法也要查。
    ...[sent.credential, body.credential].map(label('重置凭据')),
  ]);
  return found.filter(
    (item): item is Secret => typeof item.value === 'string' && !!item.value,
  );
}

/** 本条用例里出现过的全部凭据。HR 令牌单独列，浏览器要留着它才能保持登录。 */
export async function collect({ devices, extra, feishu, people }: Scene) {
  const lists = await Promise.all(devices.map((device) => carried(device)));
  const issued = await Promise.all(devices.map((device) => device.issued()));
  const secrets: Secret[] = [
    ...lists.flat(),
    ...extra,
    ...[...feishu.codes.keys()].map((value) => ({ label: '登录码', value })),
    ...[...feishu.tokens.keys()].map((value) => ({ label: '飞书令牌', value })),
    // 下面三类不出现在接口往来里，直接取自准备环境时的值。
    ...people.map(({ openId }) => ({ label: '飞书用户编号', value: openId })),
    { label: '应用密钥', value: secret('feishu-secret') },
    { label: '口令', value: secret('password') },
  ];
  const tokens = issued.flat().map((value) => ({ label: 'HR 令牌', value }));
  return { secrets, tokens };
}

/** 列出文字里出现的类别。网址里的写法会编码，两种都查。 */
export function found(text: string, secrets: Secret[]) {
  const hits = secrets.filter(
    ({ value }) =>
      text.includes(value) || text.includes(encodeURIComponent(value)),
  );
  return [...new Set(hits.map((item) => item.label))];
}

/** 读取一个标签页的本地存储和会话存储。 */
export function stored(page: Page) {
  return page.evaluate(() =>
    JSON.stringify([{ ...localStorage }, { ...sessionStorage }]),
  );
}

/** 浏览器：存储里只能有 HR 令牌，日志和当前地址里什么都不能有。 */
async function sweepDevice(device: Device, scene: Scene) {
  const { secrets, tokens } = await collect(scene);
  const pages = device.context.pages().filter((page) => !page.isClosed());
  const local = await Promise.all(pages.map((page) => stored(page)));
  const cookies = JSON.stringify(await device.context.cookies());
  expect(found([...local, cookies].join('\n'), secrets), '存储').toEqual([]);
  const every = [...secrets, ...tokens];
  expect(found(device.logs.join('\n'), every), '浏览器日志').toEqual([]);
  // 授权页要带校验值，飞书送回来的地址有登录码，进入页面后必须马上换掉。
  const landing = `${origin}/feishu/callback?`;
  const passing = [`${authorizeUrl}?`, landing];
  const urls = pages.map((page) => page.url());
  const visited = [...urls, ...device.addresses].filter(
    (url) => !passing.some((start) => url.startsWith(start)),
  );
  expect(found(visited.join('\n'), every), '地址栏').toEqual([]);
  const last = urls.filter((url) => url.startsWith(landing));
  expect(last, '回来的地址没有换掉').toEqual([]);
  expect(device.external, '本机以外的请求').toEqual([]);
}

/** 数据库：飞书用户编号只允许在绑定表，其他凭据哪里都不能有。 */
async function sweepDatabase(scene: Scene) {
  const { secrets, tokens } = await collect(scene);
  const tables = await scene.backend.dump();
  const hits = Object.entries(tables).flatMap(([table, text]) =>
    found(text, [...secrets, ...tokens]).map((name) => `${table} ${name}`),
  );
  const allowed = new Set(['sys_user_credentials 飞书用户编号']);
  expect(hits.filter((hit) => !allowed.has(hit))).toEqual([]);
}

/** 发给页面的内容：不能有应用密钥、飞书令牌和飞书用户编号。 */
async function sweepReplies(scene: Scene) {
  const { secrets } = await collect(scene);
  const hidden = new Set(['应用密钥', '飞书令牌', '飞书用户编号']);
  const inner = secrets.filter((item) => hidden.has(item.label));
  for (const device of scene.devices) {
    const all = await device.exchanges();
    const bodies = all.map(({ body }) => body);
    expect(found(JSON.stringify(bodies), inner), '接口应答').toEqual([]);
  }
}

/** 前后端对得上：没有找不到的接口，没有服务器故障，页面没有漏掉的报错。 */
async function sweepFaults(device: Device) {
  const all = await device.exchanges();
  // 连不上飞书是用例特意准备的情况。
  const bad = all.filter(
    ({ body, status }) =>
      (status === 404 || status >= 500) && body.reason !== 'FEISHU_UNAVAILABLE',
  );
  expect(bad.map(({ path, status }) => `${path} ${status}`)).toEqual([]);
  expect(device.faults, '页面报错').toEqual([]);
}

/** 后端日志：凭据、令牌、姓名和企业编号都不能有。 */
async function sweepLog(scene: Scene) {
  const { secrets, tokens } = await collect(scene);
  const { log } = scene.backend;
  // 没有日志说明没有接上后端，不能当作没有泄露。
  expect(log.length, '没有收到后端日志').toBeGreaterThan(0);
  const names = scene.people.map(({ name }) => ({
    label: '姓名',
    value: name,
  }));
  const company = { label: '飞书企业编号', value: tenantKey };
  const every = [...secrets, ...tokens, ...names, company];
  expect(found(log, every), '后端日志').toEqual([]);
}

/** 一条用例的收尾检查。 */
export async function sweep(scene: Scene) {
  await sweepLog(scene);
  for (const device of scene.devices) {
    await sweepDevice(device, scene);
    await sweepFaults(device);
  }
  await sweepReplies(scene);
  await sweepDatabase(scene);
  // 后端只请求过这两个地址，其他外联由系统沙箱拦住。
  const calls = new Set(scene.feishu.calls);
  calls.delete('POST accounts.feishu.cn/oauth/v3/token');
  calls.delete('GET open.feishu.cn/open-apis/authen/v1/user_info');
  expect([...calls], '后端请求了其他地址').toEqual([]);
}
