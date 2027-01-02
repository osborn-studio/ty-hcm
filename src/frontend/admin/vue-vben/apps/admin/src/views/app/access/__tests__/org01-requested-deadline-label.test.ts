// 01-03 个人直授编辑与本次预览明确标注申请截止（PRD v0.2 第 92 行），其余时刻各留原语义。
import type { AccessPanel } from '#/api/composables/enterprise-access';

import { flushPromises, mount } from '@vue/test-utils';
import { Select } from 'ant-design-vue';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import AccessOrigin from '../access-origin.vue';
import DirectEditor from '../direct-editor.vue';
import { messages } from '../messages';

const api = vi.hoisted(() => ({
  ApplyDirect: vi.fn(),
  PreviewDirect: vi.fn(),
}));
vi.mock('#/api/composables/enterprise-access', () => ({
  enterpriseAccess: api,
}));
// 标签缺口是文案问题，用真实中文文案解析键，未定义的键原样返回。
vi.mock('@vben/locales', async () => {
  const { messages: labels } = await import('../messages');
  return {
    $t: (key: string) => key,
    useI18n: () => ({
      locale: 'zh-CN',
      t: (key: string) =>
        (labels['zh-CN'] as unknown as Record<string, string>)[key] ?? key,
    }),
  };
});

// 无状态旧事项未声明五维与业务日，这些键按契约原样为空。
const panel = {
  userId: 12,
  bookId: '6',
  guardVersion: '77',
  revision: 'g77',
  timeZone: 'Asia/Shanghai',
  catalog: {
    bookId: '6',
    sourceVersion: 'v3',
    items: [
      {
        id: 'attend',
        name: '考勤查看',
        resource: undefined,
        action: undefined,
        fields: undefined,
        flow: undefined,
        node: undefined,
        states: undefined,
        objects: [{ id: '1', name: '甲店', kind: undefined, group: undefined }],
      },
    ],
  },
  cases: undefined,
  current: [],
  direct: [
    {
      id: '44',
      version: '3',
      effect: 'ALLOW',
      status: 'ACTIVE',
      itemId: 'attend',
      itemName: '考勤查看',
      objectId: '1',
      objectName: '甲店',
      until: '2026-12-31T10:00:00Z',
      from: undefined,
      revokedAt: undefined,
      revokeReason: undefined,
      reason: undefined,
      dateFrom: undefined,
      dateTo: undefined,
    },
  ],
} as AccessPanel;
// 预览回包只含受理后的起止，起点省略即即时授权。
function impact(from: string | undefined, until: string) {
  return {
    action: 'GRANT',
    itemName: '考勤查看',
    objectName: '甲店',
    effect: 'ALLOW',
    tasks: '0',
    affected: '0',
    from,
    until,
  };
}
beforeEach(() => vi.resetAllMocks());
afterEach(() => vi.clearAllMocks());

// 选择器按核准 ID 触发，不能按可见标签构造权限。
async function pick(view: ReturnType<typeof mount>, id: string, value: string) {
  view
    .get(`[data-testid="${id}"]`)
    .getComponent(Select)
    .vm.$emit('update:value', value);
  await view.vm.$nextTick();
}

// 输入框所属 label 的首行说明即其标签。
function caption(view: ReturnType<typeof mount>, testid: string) {
  return (
    view
      .get(`[data-testid="${testid}"]`)
      .element.closest('label')
      ?.querySelector('span')
      ?.textContent?.trim() ?? ''
  );
}

// 本次预览按段落逐行核对，不依赖整块文本拼接。
function previewLines(view: ReturnType<typeof mount>) {
  return view
    .get('[data-testid="direct-impact"]')
    .findAll('p')
    .map((line) => line.text());
}

// 挂载两名入口共用的直授编辑并选中唯一事项和对象。
async function editor() {
  const view = mount(DirectEditor, { props: { panel, writable: true } });
  await pick(view, 'direct-item', 'attend');
  await pick(view, 'direct-object', '1');
  return view;
}

// 填齐一份可预览的申请；起点留空即即时授权。
async function fill(
  view: ReturnType<typeof mount>,
  times: { from?: string; until: string },
) {
  if (times.from)
    await view.get('[data-testid="direct-from"]').setValue(times.from);
  await view.get('[data-testid="direct-until"]').setValue(times.until);
  await view.get('[data-testid="direct-date-from"]').setValue('2026-12-01');
  await view.get('[data-testid="direct-date-to"]').setValue('2026-12-31');
  await view.get('[data-testid="direct-reason"]').setValue('临时允许');
}

async function run(view: ReturnType<typeof mount>) {
  await view.get('[data-testid="direct-preview"]').trigger('click');
  await flushPromises();
}

it('直授编辑的截止输入标明申请截止（不含）与账套时区，起点标签不变', async () => {
  const view = await editor();
  expect(caption(view, 'direct-until')).toBe('申请截止（不含） · 北京时间');
  expect(caption(view, 'direct-from')).toBe('生效时刻 · 北京时间');
  view.unmount();
});

// 即时授权：起点留空，申请截止取上海输入 2099-12-01 00:00。
async function immediatePreview() {
  api.PreviewDirect.mockResolvedValue(
    impact(undefined, '2099-11-30T16:00:00Z'),
  );
  const view = await editor();
  await fill(view, { until: '2099-12-01T00:00' });
  await run(view);
  return view;
}

// 个人授权记录的逐行文本。
function recordLines(view: ReturnType<typeof mount>) {
  return view
    .get('[data-testid="direct-record"]')
    .findAll('p')
    .map((line) => line.text());
}

it('即时授权的本次预览分列生效起点与申请截止，截止按账套时区显示', async () => {
  const view = await immediatePreview();
  const lines = previewLines(view);
  expect(lines).toContain('生效时刻 · 确认后立即生效');
  expect(lines).toContain('申请截止（不含） · 2099-12-01 00:00:00（北京时间）');
  // 原始时间串不进入预览。
  expect(view.get('[data-testid="direct-impact"]').text()).not.toContain(
    '2099-11-30T16:00:00Z',
  );
  view.unmount();
});

// 请求沿用账套输入换算的瞬时（ISO 毫秒形式），标签改动不触碰载荷。
it('预览请求仍发送原申请时刻', async () => {
  const view = await immediatePreview();
  expect(api.PreviewDirect).toHaveBeenCalledWith(
    expect.objectContaining({
      from: undefined,
      until: '2099-11-30T16:00:00.000Z',
    }),
  );
  view.unmount();
});

it('预约授权的本次预览写实际起点，申请截止另列', async () => {
  api.PreviewDirect.mockResolvedValue(
    impact('2099-12-01T00:00:00Z', '2099-12-01T04:00:00Z'),
  );
  const view = await editor();
  await fill(view, { from: '2099-12-01T08:00', until: '2099-12-01T12:00' });
  await run(view);
  const lines = previewLines(view);
  expect(lines).toContain('生效时刻 · 2099-12-01 08:00:00（北京时间）');
  expect(lines).toContain('申请截止（不含） · 2099-12-01 12:00:00（北京时间）');
  view.unmount();
});

it('原单仍标原定截止，撤销时刻保留自己的标签', async () => {
  const view = mount(DirectEditor, { props: { panel, writable: true } });
  expect(recordLines(view)).toContain(
    '原定截止 · 2026-12-31 18:00:00（北京时间）',
  );
  await view.get('[data-testid="direct-revoke"]').trigger('click');
  expect(caption(view, 'direct-revoke-at')).toBe('撤销生效时间 · 北京时间');
  expect(view.text()).not.toContain('申请截止');
  view.unmount();
});

it('当前命中来源仍标当前有效截止，不借用申请截止', () => {
  const origin = mount(AccessOrigin, {
    props: {
      panel,
      origin: {
        source: 'ROLE',
        sourceId: '4',
        label: '门店店长',
        itemId: 'attend',
        objectId: '1',
        until: '2026-12-31T12:00:00Z',
      },
    },
  });
  expect(origin.text()).toContain('当前有效截止');
  expect(origin.text()).not.toContain('申请截止');
  origin.unmount();
});

it('英文文案同样标明申请截止并保留不含端点', () => {
  expect(messages['en-US'].until).toBe('Requested end (exclusive)');
});
