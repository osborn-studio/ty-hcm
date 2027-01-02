// 飞书登录联调：不该放行的情况、重启和关闭。环境和运行方式与 feishu-live.spec.ts 相同。
// 用例前的编号指飞书登录验收清单里的条目。
import type { Page } from '@playwright/test';

import type { Device, Size } from './feishu-live/device';
import type { Person } from './feishu-live/feishu';
import type { Live } from './feishu-live/live';

import { expect } from '@playwright/test';

import { origin } from './feishu-live/backend';
import { refusal } from './feishu-live/feishu';
import {
  both,
  button,
  byFeishu,
  byPassword,
  editUser,
  entered,
  login,
  me,
  shot,
  start,
  submit,
  test,
  told,
  wrong,
} from './feishu-live/live';
import { collect, found, stored } from './feishu-live/sweep';

const employee = 'sample_employee'; // 一店普通员工
const manager = 'sample_store'; // 一店店长

// 一种不该放行的情况。
interface Case {
  arrange: (live: Live, person: Person) => Promise<void> | void; // 准备这种情况
  name: string;
  record?: string; // 应该留下的业务记录
  tenant?: string; // 飞书里的另一家企业
  text: string; // 页面上的说明
}

// 说明文字以接口约定第 3 节和页面文字为准。
const cases: Case[] = [
  {
    arrange: async (live, person) => {
      await live.link(person, employee);
      await live.toggle('合成在职员', 'DISABLE');
    },
    name: '账号停用',
    record: 'FEISHU_LOGIN_REFUSED BLOCKED ACCOUNT_UNAVAILABLE',
    text: '这个账号现在不能使用',
  },
  // 由后端核对企业编号。
  {
    arrange: () => {},
    name: '飞书企业不对',
    record: 'FEISHU_LOGIN_REFUSED BLOCKED TENANT_MISMATCH',
    tenant: 'tenant-example-b',
    text: '这个应用只供本公司使用',
  },
  // 下面几种由飞书拒绝，数字是飞书官方错误码。
  {
    arrange: ({ feishu }) => {
      feishu.faults.token = refusal(20_010);
    },
    name: '没有应用权限',
    text: '你还没有使用这个应用的权限',
  },
  {
    arrange: ({ feishu }) => {
      feishu.faults.token = refusal(20_021);
    },
    name: '飞书账号停用',
    text: '飞书账号现在不能使用',
  },
  // 过期码会自动重取，所以连着几次都给过期码。
  {
    arrange: ({ feishu }) => {
      feishu.stale = 9;
    },
    name: '登录码用过',
    text: '登录已过期',
  },
  {
    arrange: ({ feishu }) => feishu.stop(),
    name: '连不上飞书',
    text: '暂时连不上飞书',
  },
];

/** 没有放行：停在登录页，服务器没有发任何令牌。 */
async function refused(device: Device) {
  for (const page of device.context.pages())
    await expect(page).toHaveURL(/#\/auth\/login/);
  expect(await device.issued()).toEqual([]);
}

/** 一台已经停在绑定页的设备。 */
async function binding(live: Live, size: Size, name: string) {
  const person = live.member(name);
  const device = await live.open({ client: true, person, size });
  const page = await device.page();
  await start(page, true);
  await expect(page.getByText(`当前飞书身份：${name}`)).toBeVisible();
  return { device, page, person };
}

/** 在绑定页输错若干次。 */
async function miss(live: Live, page: Page, times: number) {
  for (let left = times - 1; left > 0; left -= 1) {
    await submit(page, employee, wrong(live));
    await told(page, `还可以再试 ${left} 次`);
  }
  await submit(page, employee, wrong(live));
}

/** 业务记录里有这次绑定，但没有姓名和登录名。 */
function nameless(records: string) {
  const rows = records.split('\n');
  const mine = rows.filter((row) => row.includes('FEISHU_BIND')).join('\n');
  expect(mine).toContain('feishu:');
  for (const text of ['示例甲', employee]) expect(mine).not.toContain(text);
}

/** 直接向服务器要一个校验值。给出浏览器校验值时按浏览器方式。 */
async function newState(live: Live, codeChallenge?: string) {
  const browser = { codeChallenge, mode: 'BROWSER' };
  const input = codeChallenge ? browser : { mode: 'CLIENT' };
  const { body } = await live.ask('feishu/begin', input);
  return body.state as string;
}

/** 绑定页凭据，取自服务器的应答。 */
async function ticket(device: Device) {
  const all = await device.exchanges('feishu/login');
  return all.at(-1)?.body.bindPage?.ticket;
}

// 验收 A10、B10、E01、E04、E09。
for (const { arrange, name, record, tenant, text } of cases)
  both(`6 ${name}：说明原因，不发令牌`, async (live, size) => {
    const person = live.member('示例甲', tenant);
    await arrange(live, person);
    // 在飞书里和在浏览器里各走一遍。
    for (const client of [true, false]) {
      const device = await live.open({ client, person, size });
      const page = await device.page();
      await start(page, client);
      await told(page, text);
      await shot(page, `${size}-6-${name}-${client ? '飞书' : '浏览器'}`);
      await refused(device);
    }
    const records = await live.records();
    const last = records.filter((item) => item.includes('REFUSED'));
    expect(last).toEqual(record ? [record, record] : []);
  });

// 登录码在路上过期时不用本人重来。
both('6 登录码只过期一次时，飞书里自动重取', async (live, size) => {
  live.feishu.stale = 1;
  const { device } = await binding(live, size, '示例甲');
  expect(await device.exchanges('feishu/login')).toHaveLength(2);
});

// 验收 E03。
both('6 账号停用：绑定时不说明停用，已有登录不能再用', async (live, size) => {
  const options = { client: true, size, user: employee };
  const { device, page: old } = await byFeishu(live, options);
  await live.toggle('合成在职员', 'DISABLE');
  const reply = await device.call(await device.token(), 'me');
  expect(reply.status).toBe(401);
  await old.reload();
  await told(old, '这个账号现在不能使用');
  // 换一个飞书身份来绑这个停用的账号，口令是对的。
  const { device: other, page } = await binding(live, size, '示例乙');
  await submit(page, employee);
  await told(page, '账号或口令不对');
  expect(await other.issued()).toEqual([]);
});

// 验收 E06。
both('6 重新启用后：旧登录仍然无效，重新从飞书打开能进', async (live, size) => {
  const options = { client: true, size, user: employee };
  const { device, page } = await byFeishu(live, options);
  const before = await device.token();
  await live.toggle('合成在职员', 'DISABLE');
  await live.toggle('合成在职员', 'ENABLE');
  const reply = await device.call(before, 'me');
  expect(reply.status).toBe(401);
  await start(page, true);
  await entered(page);
  expect(await me(device)).toBe(employee);
});

// 验收 E16。
both('6 次数用完：回到登录页，原来的凭据作废', async (live, size) => {
  const { device, page } = await binding(live, size, '示例甲');
  await miss(live, page, 5);
  await told(page, '账号或口令不对，次数已用完');
  await shot(page, `${size}-6-次数用完`);
  await refused(device);
  // 口令正确也不能再用这份凭据。
  const reply = await live.bind(await ticket(device), employee);
  expect(reply.body.reason).toBe('FEISHU_TICKET_INVALID');
  const expected = ['FEISHU_BIND_REFUSED BLOCKED PASSWORD_LIMIT'];
  expect(await live.records()).toEqual(expected);
});

// 验收 E17。
both(
  '6 口令限速：绑定和口令登录同时受限，别的账号不受影响',
  async (live, size) => {
    const { device, page } = await binding(live, size, '示例甲');
    // 两轮共输错 10 次。
    await miss(live, page, 5);
    await told(page, '次数已用完');
    await start(page, true);
    await expect(page.getByText('当前飞书身份')).toBeVisible();
    await miss(live, page, 5);
    await told(page, '次数已用完');
    await submit(page, employee);
    await expect(page.getByText('请 15 分钟后再试')).toBeVisible();
    await start(page, true);
    await submit(page, employee);
    await told(page, '操作太频繁');
    await shot(page, `${size}-6-绑定受限`);
    expect(await device.issued()).toEqual([]);
    // 受限不扣次数，换一个账号马上可以绑。
    await submit(page, manager);
    await entered(page);
    expect(await me(device)).toBe(manager);
  },
);

// 两边各被占用一次。同时提交的情况由后端测试核对。
both('6 已经被绑定：说明是哪一边占用，不发令牌', async (live, size) => {
  const { device, page, person } = await binding(live, size, '示例甲');
  // 停在绑定页时，同一个飞书在别处先绑了店长。
  await live.link(person, manager);
  await submit(page, employee);
  await told(page, '这个飞书账号已经绑定了其他 HR 账号');
  await shot(page, `${size}-6-飞书账号被占用`);
  // 换一个飞书身份，去绑已经有人绑过的账号。
  const { device: other, page: next } = await binding(live, size, '示例乙');
  await submit(next, manager);
  await told(next, '这个 HR 账号已经绑定了其他飞书账号');
  const issued = [await device.issued(), await other.issued()];
  expect(issued).toEqual([[], []]);
});

// 验收 A09，服务器重启的情况。
both('7 重启后端：登录失效，绑定还在，飞书里自动回来', async (live, size) => {
  const options = { client: true, size, user: employee };
  const { device, page } = await byFeishu(live, options);
  const plain = await byPassword(live, size, employee);
  await live.backend.restart();
  await page.reload();
  await entered(page);
  expect(await me(device)).toBe(employee);
  expect(await device.exchanges('feishu/bind')).toHaveLength(0);
  // 口令登录的人要自己再登录。
  await plain.page.reload();
  await expect(plain.page).toHaveURL(/#\/auth\/login/);
  await submit(plain.page, employee);
  await entered(plain.page);
});

// 校验值和绑定凭据随重启作废。
both('7 重启后端：没有走完的绑定和授权要重新开始', async (live, size) => {
  const first = await binding(live, size, '示例甲');
  const { device: inside, page, person } = first;
  const outside = await live.open({ person, size });
  outside.hold = true;
  const other = await outside.page();
  await start(other, false);
  await expect(other.getByText('同意')).toBeVisible();
  // 校验值和绑定凭据只在内存里。
  await live.backend.restart();
  await submit(page, employee);
  await told(page, '绑定页已过期');
  await refused(inside);
  await other.getByText('同意').click();
  await told(other, '这次登录无法确认');
  await refused(outside);
});

// 验收 F01。
both('8 关闭飞书登录：没有按钮，口令登录照常', async (live, size) => {
  const person = live.member('示例甲');
  await live.backend.restart({ PLAT_FEISHU_LOGIN: '' });
  const device = await live.open({ person, size });
  const page = await device.page();
  await page.goto(login);
  await expect(page.locator('input[type=password]')).toBeVisible();
  await page.waitForLoadState('networkidle');
  await expect(button(page, '用飞书登录')).toHaveCount(0);
  await shot(page, `${size}-8a-没有开启`);
  await submit(page, employee);
  await entered(page);
  // 从飞书打开时说明原因，不加载飞书脚本。
  const inside = await live.open({ client: true, person, size });
  const other = await inside.page();
  await start(other, true);
  await told(other, '飞书登录没有开启');
  await shot(other, `${size}-8b-飞书里打开`);
  await refused(inside);
  expect(inside.scripts).toBe(0);
});

// 验收 F03。
both('8 先关再开：绑定还在，直接进入', async (live, size) => {
  const person = live.member('示例甲');
  await live.link(person, employee);
  await live.backend.restart({ PLAT_FEISHU_LOGIN: '' });
  const begun = await live.ask('feishu/begin', { mode: 'CLIENT' });
  expect(begun.body.reason).toBe('FEISHU_DISABLED');
  await live.backend.restart();
  const device = await live.open({ client: true, person, size });
  const page = await device.page();
  await start(page, true);
  await entered(page);
  expect(await me(device)).toBe(employee);
});

// 以下与屏幕宽度无关，只跑一次。验收 E11、E13。
test('6 校验值不对、用过或换了方式：不请求飞书，不发令牌', async ({ live }) => {
  const person = live.member('示例甲');
  await live.link(person, employee);
  const before = live.feishu.calls.length;
  const code = () => live.feishu.issue(person);
  const state = await newState(live);
  const other = await newState(live, 'a'.repeat(43));
  // 依次是：编造的、带着校验原文冒充浏览器方式、用过的、浏览器方式缺校验原文。
  const tries = [
    { code: code(), state: 'made-up-state-made-up-state-made-up-state-0' },
    { code: code(), codeVerifier: 'b'.repeat(43), state },
    { code: code(), state },
    { code: code(), state: other },
  ];
  for (const input of tries) {
    const reply = await live.ask('feishu/login', input);
    expect(reply.body.reason).toBe('FEISHU_STATE_INVALID');
    expect(reply.body.tokens).toBeUndefined();
  }
  expect(live.feishu.calls).toHaveLength(before);
});

// 验收 E12。
test('6 别人发来的登录链接：页面不发请求', async ({ live }) => {
  const person = live.member('示例甲');
  await live.link(person, employee);
  const device = await live.open({ person, size: 'mobile' });
  const page = await device.page();
  const query = `code=${live.feishu.issue(person)}&state=someone-else`;
  await page.goto(`${origin}/feishu/callback?${query}`);
  await told(page, '这次登录无法确认');
  await refused(device);
  expect(await device.exchanges('feishu/login')).toEqual([]);
});

// 验收 B04。
test('6 本人在授权页点拒绝：回到登录页说明', async ({ live }) => {
  const device = await live.open({ size: 'mobile' });
  const page = await device.page();
  await start(page, false);
  await told(page, '已取消飞书登录');
  await refused(device);
});

// 验收 F02。
test('8 配置缺一项：按关闭处理，日志只写变量名', async ({ live }) => {
  const { backend } = live;
  await backend.restart({ PLAT_FEISHU_APP_SECRET: '' });
  expect(backend.log).toContain('FEISHU_LOGIN_OFF');
  expect(backend.log).toContain('PLAT_FEISHU_APP_SECRET');
  const { page } = await byPassword(live, 'desktop', 'operator');
  await editUser(page, '合成在职员');
  await page.waitForLoadState('networkidle');
  // 用户管理里不显示飞书绑定，其余照常。
  await expect(page.getByTestId('field-username')).toBeVisible();
  await expect(page.getByText('绑定飞书')).toHaveCount(0);
  await expect(page.getByText('飞书登录没有开启')).toHaveCount(0);
});

// 验收 E26、E28。每条用例收尾都查，这里证明查得出来。
test('9 泄露检查本身有效：能认出每一类内容', async ({ live }) => {
  const person = live.member('示例甲');
  const device = await live.open({ person, size: 'desktop' });
  const page = await device.page();
  await start(page, false);
  await expect(page.getByText('当前飞书身份')).toBeVisible();
  await submit(page, employee);
  await entered(page);
  const { secrets, tokens } = await collect(live);
  const labels = new Set(secrets.map(({ label }) => label));
  for (const label of ['登录码', '校验值', '校验原文', '绑定凭据', '口令密文'])
    expect([...labels]).toContain(label);
  // 该有的地方要能查到：令牌在浏览器存储里，飞书用户编号在绑定表里。
  expect(found(await stored(page), tokens)).toEqual(['HR 令牌']);
  const tables = await live.backend.dump();
  const link = tables.sys_user_credentials ?? '';
  expect(found(link, secrets)).toEqual(['飞书用户编号']);
  nameless([tables.hcm_command, tables.hcm_event].join('\n'));
  expect(live.backend.log).toMatch(/FEISHU action=\w+ result=\w+ cost=\d+ms/);
});
