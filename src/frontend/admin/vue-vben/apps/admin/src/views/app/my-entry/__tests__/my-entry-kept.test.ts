import type { EntryData } from '../shared/fields';

// 在职的人到第二家公司入职：写清哪些沿用、这张单还要补什么，照片传错找谁。
import type { Component } from 'vue';
import { createApp } from 'vue';

import { afterEach, describe, expect, it, vi } from 'vitest';

import EntryCorrections from '../entry-corrections.vue';
import EntryHome from '../entry-home.vue';

// 只替换原件查看和传输，不产生文件和网络请求。
vi.mock('#/views/app/personnel/shared', () => ({
  PersonnelPhoto: { template: '<button>查看</button>' },
}));
vi.mock('#/api', () => ({
  materialUpload: vi.fn(),
  onPersonnelClear: vi.fn(),
  personnelFailure: vi.fn(),
  personnelMessage: vi.fn(),
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string, values?: object) =>
    values ? `${key}:${Object.values(values).join(',')}` : key,
}));
vi.mock('ant-design-vue', () => ({
  Checkbox: { template: '<label><slot /></label>' },
}));

const carried = {
  name: '虚构甲',
  'identity.kind': 'CN_ID',
  'bank.number': '000',
}; // 带出的在用资料

let close = () => {}; // 撤下当前页面

// 只挂要看的这一块，返回页面上的文字。
function words(block: Component, data: EntryData) {
  const app = createApp(block, {
    data,
    disabled: false,
    errors: [],
    kindSaved: true,
    send: vi.fn(),
  });
  for (const name of ['a-button', 'a-input', 'a-select'])
    app.component(name, { template: '<button><slot /></button>' });
  const root = document.createElement('div');
  app.mount(root);
  close = () => app.unmount();
  return root.textContent ?? '';
}

afterEach(() => close());

describe('沿用在用资料的单据', () => {
  it('首页写清沿用的不用重填，只列还要补的照片', () => {
    const shown = words(EntryHome, {
      allowed: ['bank.photo'],
      uploaded: ['ID_BOTH'],
      both: true,
      values: carried,
    });
    expect(shown).toContain('osMine.keptLacking:myEntry.BANK_CARD');
    expect(shown).toContain('osMine.photoFixed');
  });

  it('照片都有时只说逐项确认，不说还要补', () => {
    const shown = words(EntryHome, {
      allowed: [],
      uploaded: ['ID_BOTH', 'BANK_CARD'],
      both: true,
      values: carried,
    });
    expect(shown).toContain('osMine.keptReady');
    expect(shown).not.toContain('osMine.keptLacking');
  });

  it('补交页里已交的照片也写明找谁重拍', () => {
    const shown = words(EntryCorrections, {
      allowed: ['phone'],
      uploaded: ['BANK_CARD'],
      values: carried,
      reasons: { phone: '请重填' },
    });
    expect(shown).toContain('osMine.photoFixed');
  });
});

describe('自己填写的单据', () => {
  // 能改的照片有重拍按钮，再写找 HR 就自相矛盾。
  it('资料和照片都能改时两句都不出现', () => {
    const shown = words(EntryHome, {
      allowed: ['name', 'identity.photo', 'bank.photo'],
      uploaded: ['BANK_CARD'],
      values: carried,
    });
    expect(shown).not.toMatch(/osMine\.(?:kept|photoFixed)/);
  });
});
