// 原单、预约撤销与当前命中来源使用各自含义的账套时刻标签。
import type { AccessPanel } from '#/api/composables/enterprise-access';

import { ref } from 'vue';

import { mount } from '@vue/test-utils';
import { expect, it, vi } from 'vitest';

import AccessOrigin from '../access-origin.vue';
import DirectEditor from '../direct-editor.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ locale: ref('zh-CN'), t: (key: string) => key }),
}));
vi.mock('#/api/composables/enterprise-access', () => ({
  enterpriseAccess: { ApplyDirect: vi.fn(), PreviewDirect: vi.fn() },
}));

const panel = {
  userId: 31,
  bookId: '4',
  guardVersion: '9',
  revision: 'r7',
  cases: undefined,
  current: undefined,
  timeZone: 'Asia/Shanghai',
  catalog: {
    bookId: '4',
    sourceVersion: 'v1',
    items: [
      { id: 'attend', name: '考勤查看', objects: [{ id: '1', name: '甲店' }] },
    ],
  },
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
      revokedAt: '2026-12-31T08:00:00Z',
      revokeReason: '提前失效',
    },
  ],
} as AccessPanel;

it('直授原单保留原定截止，预约撤销另列且均按账套时区显示', () => {
  const view = mount(DirectEditor, { props: { panel, writable: false } });
  expect(view.text()).toContain('originalUntil');
  expect(view.text()).toContain('2026-12-31 18:00:00（北京时间）');
  expect(view.text()).toContain('scheduled');
  expect(view.text()).toContain('2026-12-31 16:00:00（北京时间）');
  expect(view.text()).not.toContain('2026-12-31T10:00:00Z');
  view.unmount();
});

it('当前命中来源使用当前有效截止，不改写原单历史', () => {
  const origin = {
    source: 'ROLE',
    sourceId: 'role-1',
    label: '店长',
    itemId: 'attend',
    objectId: '1',
    until: '2026-12-31T12:00:00Z',
  };
  const view = mount(AccessOrigin, { props: { origin, panel } });
  expect(view.text()).toContain('currentUntil');
  expect(view.text()).toContain('2026-12-31 20:00:00（北京时间）');
  expect(view.text()).not.toContain('2026-12-31T12:00:00Z');
  view.unmount();
});
