// 挂载核验表，检查三方对照、按钮限制和敏感文字的显示范围。
import { createApp, nextTick, reactive } from 'vue';

import { expect, it, vi } from 'vitest';

import ReviewRows from '../review-rows.vue';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
// 保留真实的单选交互，仅在当前文档内展现确认弹窗。
vi.mock('ant-design-vue', async (importOriginal) => {
  const actual = await importOriginal<typeof import('ant-design-vue')>();
  return {
    ...actual,
    Modal: {
      props: ['open', 'title'],
      template:
        '<aside v-if="open">{{title}}<slot/><button data-confirm @click="$emit(\'ok\')">确定</button></aside>',
    },
  };
});
const row = {
  item: 'name',
  state: 'PENDING',
  generation: 1,
  recognitionHint: 'DIFFERENCE',
};

// 保留真实的选择组件，只替换页面全局输入和标签。
function render(items: object[], options: object = {}) {
  const seen = reactive<Record<string, string>>({});
  const draft = reactive({ name: {}, 'bank.holder': {} });
  const view = {
    items,
    values: { name: '虚构甲' },
    recognizedValues: { name: '虚构乙' },
    ...options,
  };
  const app = createApp(ReviewRows, { view, draft, seen });
  app.component('a-tag', { template: '<span><slot /></span>' });
  app.component('a-button', { template: '<button><slot /></button>' });
  app.component('a-input', { template: '<input />' });
  const root = document.createElement('div');
  app.mount(root);
  return { root, seen, draft, app };
}

it('填写和识别分列展示，展示回执前禁用通过，不生成无权栏目', async () => {
  const { root, seen, app } = render([row]);
  const radio = root.querySelector<HTMLInputElement>('input[value="pass"]');
  expect(radio?.disabled).toBe(true);
  expect(root.textContent).toContain('虚构甲');
  expect(root.textContent).toContain('虚构乙');
  expect(root.textContent).not.toContain('myEntry.bank');
  seen.ID_FRONT = '已展示';
  await nextTick();
  expect(radio?.disabled).toBe(false);
  app.unmount();
});

it('非居民证件逐项指向信息页，电话和登记表给出人工提示', () => {
  const items = ['name', 'phone', 'registration'].map((item) => ({
    ...row,
    item,
    recognitionHint: 'MANUAL',
  }));
  const { root, app } = render(items, {
    values: { 'identity.kind': 'PASSPORT' },
  });
  expect(root.textContent).toContain('myEntry.ID_INFO');
  expect(root.textContent).toContain('personnel-verify.call');
  expect(root.textContent).toContain('personnel-verify.checkForm');
  expect(root.textContent).not.toContain('myEntry.ID_FRONT');
  app.unmount();
});

it('选择真实异人卡强制退回并清空原通过说明', async () => {
  const { root, seen, draft, app } = render([
    { ...row, item: 'bank.holder', canReturn: true },
  ]);
  seen.BANK_CARD = '已展示';
  Object.assign(draft['bank.holder'], {
    choice: 'pass',
    owner: 'self',
    note: '仅经办人可见',
  });
  await nextTick();
  root
    .querySelector<HTMLInputElement>('input[value="other"]')
    ?.dispatchEvent(new Event('change', { bubbles: true }));
  await nextTick();
  expect(draft['bank.holder']).toMatchObject({
    owner: 'other',
    choice: 'return',
    note: '',
  });
  expect(
    root.querySelector<HTMLInputElement>('input[value="pass"]')?.disabled,
  ).toBe(true);
  app.unmount();
});

it('通过结果不再提供选择，显示核验时间', () => {
  const { root, app } = render([
    { ...row, state: 'PASSED', decidedAt: '2026-12-26T02:20:00+08:00' },
  ]);
  expect(root.querySelectorAll('input')).toHaveLength(0);
  expect(root.textContent).toContain('2026-12-26 02:20');
  app.unmount();
});
it('补交表显示上次退回原因，已通过项显示核验人和核验时间', () => {
  const { root, app } = render([
    { ...row, previousReason: '缺角请重拍' },
    {
      ...row,
      item: 'phone',
      state: 'PASSED',
      reviewer: '虚构核验人',
      decidedAt: '2026-12-20T10:15:00+08:00',
    },
  ]);
  expect(root.textContent).toContain('缺角请重拍');
  expect(root.textContent).toContain('虚构核验人');
  expect(root.textContent).toContain('2026-12-20');
  expect(root.querySelectorAll('input[value="pass"]')).toHaveLength(1);
  app.unmount();
});
it('人工核对将原件提示与缺少读数分列，避免把照片名当作读数', () => {
  const { root, app } = render([{ ...row, recognitionHint: 'MANUAL' }], {
    recognitionMessage: '请人工核对',
  });
  expect(root.textContent).toContain('personnel-verify.manualSource');
  expect(root.textContent).toContain('personnel-verify.noReading');
  expect(root.textContent).toContain('myEntry.ID_FRONT');
  app.unmount();
});
it('识别不一致点通过须先确认差异并说明，空说明不写结论', async () => {
  const { root, seen, draft, app } = render([row]);
  seen.ID_FRONT = '虚构回执';
  await nextTick();
  root
    .querySelector<HTMLInputElement>('input[value="pass"]')
    ?.dispatchEvent(new Event('change', { bubbles: true }));
  await nextTick();
  expect(root.querySelector('aside')?.textContent).toContain('虚构乙');
  root.querySelector<HTMLButtonElement>('[data-confirm]')?.click();
  expect(draft.name).not.toHaveProperty('choice');
  app.unmount();
});

// 公司在当地已跨日，测试进程仍使用 UTC。
it('核验结果按本单公司时区显示到分钟', () => {
  const { root, app } = render(
    [{ ...row, state: 'PASSED', decidedAt: '2026-12-26T18:20:00Z' }],
    { zone: 'Asia/Shanghai' },
  );
  expect(root.textContent).toContain('2026-12-27 02:20');
  app.unmount();
});

// 同一张单包括一项可退回的沿用结论和一项新核结论。
function retainedReview() {
  const passed = { ...row, state: 'PASSED' };
  return render(
    [
      { ...passed, canReturn: true },
      { ...passed, item: 'bank.holder' },
    ],
    { actions: ['RETURN_FIELDS'] },
  );
}

it('已通过区只给获准的沿用项提供退回，撤选清空原因', async () => {
  const { root, seen, draft, app } = retainedReview();
  const box = root.querySelector<HTMLInputElement>('input[type=checkbox]');
  expect(root.querySelectorAll('input')).toHaveLength(1);
  expect(box?.disabled).toBe(true);
  seen.ID_FRONT = '本次展示';
  await nextTick();
  expect(box?.disabled).toBe(false);
  box?.dispatchEvent(new Event('change', { bubbles: true }));
  await nextTick();
  expect(draft.name).toMatchObject({ choice: 'return' });
  expect(root.querySelectorAll('input')).toHaveLength(2);
  box?.dispatchEvent(new Event('change', { bubbles: true }));
  expect(draft.name).toMatchObject({ choice: undefined, note: '' });
  app.unmount();
});

it('本人待核项只显示获准的退回选项', () => {
  const { root, app } = render([
    row,
    { ...row, item: 'bank.holder', canReturn: true },
  ]);
  expect(root.querySelectorAll('input[value=pass]')).toHaveLength(2);
  expect(root.querySelectorAll('input[value=return]')).toHaveLength(1);
  app.unmount();
});
