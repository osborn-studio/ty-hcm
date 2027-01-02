// 核验表的排序、一致项分组和退回理由。分组只收起展示，不替人选结论。
import { createApp, nextTick, reactive } from 'vue';

import { afterEach, expect, it, vi } from 'vitest';

import { comparison } from '../display';
import ReviewRows from '../review-rows.vue';

vi.mock('@vben/locales', () => ({
  $t: (key: string, values: object = {}) =>
    [key, ...Object.values(values)].join(' '),
}));

// 三种识别结论混排，原件均已展示。
const items = [
  { item: 'name', recognitionHint: 'MATCH' },
  { item: 'phone' },
  { item: 'identity.number', recognitionHint: 'MATCH' },
  { item: 'bank.number', recognitionHint: 'DIFFERENCE', canReturn: true },
].map((row) => ({ ...row, state: 'PENDING', generation: 1 }));
let app: ReturnType<typeof createApp>;
afterEach(() => app?.unmount());

// 只替换全局输入和按钮，单选保留真实交互。
// 挂载核对表，返回各行名称的读取方法。
function render(rows: object[] = items) {
  const draft = reactive<Record<string, { choice?: string; note?: string }>>(
    Object.fromEntries(items.map((row) => [row.item, {}])),
  );
  const seen = { ID_FRONT: '已展示', BANK_CARD: '已展示' };
  app = createApp(ReviewRows, { view: { items: rows }, draft, seen });
  app.component('a-button', { template: '<button><slot /></button>' });
  app.component('a-input', { template: '<input />' });
  const root = document.createElement('div');
  app.mount(root);
  // 行名按页面从上到下的顺序给出。
  const names = () =>
    [...root.querySelectorAll('th[scope=row]')].map((node) =>
      node.textContent?.trim(),
    );
  return { root, draft, names };
}

// 每个结论只对应一种状态，不带颜色。
it('识别结论按问题、留意、一致和说明分四类，不再返回颜色名', () => {
  const kind = (recognitionHint: string) =>
    comparison({ item: 'name', recognitionHint }, {}).kind;
  expect(['DIFFERENCE', 'EXPIRED'].map((code) => kind(code))).toEqual([
    'bad',
    'bad',
  ]);
  expect(['BLURRED', 'UNNAMED'].map((code) => kind(code))).toEqual([
    'warn',
    'warn',
  ]);
  expect(kind('MATCH')).toBe('good');
  expect(kind('MANUAL')).toBe('note');
});

// 两项一致、一项不同、一项不用比对。
it('有疑问的排最前，一致的收进最后的分组并写明数量', () => {
  const { root, names } = render();
  expect(names()).toEqual([
    'myEntry.bank_number',
    'myEntry.phone',
    'myEntry.name',
    'myEntry.identity_number',
  ]);
  const toggle = root.querySelector('button[aria-expanded]');
  expect(toggle?.textContent).toContain('osEntry.verify.matched 2');
  expect(toggle?.getAttribute('aria-expanded')).toBe('true');
});

// 收起后结论仍然是空的。
it('收起分组只隐藏这几行，写明还差几项结论，不代选通过', async () => {
  const { root, draft } = render();
  const toggle = root.querySelector<HTMLButtonElement>('button[aria-expanded]');
  toggle?.click();
  await nextTick();
  const body = root.querySelector<HTMLElement>(
    `[id="${toggle?.getAttribute('aria-controls')}"]`,
  );
  // 行还在页面里，只是看不见。
  expect(body?.style.display).toBe('none');
  expect(toggle?.getAttribute('aria-expanded')).toBe('false');
  expect(toggle?.closest('tr')?.textContent).toContain(
    'osEntry.verify.undecided 2',
  );
  expect(Object.values(draft).some((row) => row.choice)).toBe(false);
});

// 全部要人工核对时不分组。
it('没有识别结果时不出现一致分组', () => {
  const { root } = render(
    items.map((row) => ({ ...row, recognitionHint: 'MANUAL' })),
  );
  expect(root.querySelector('button[aria-expanded]')).toBeNull();
  expect(root.querySelectorAll('th[scope=row]')).toHaveLength(4);
});

// 空值和没有读数要能分清。
it('没有填写内容写没有记录，没有读数写没有识别', () => {
  const { root } = render([{ ...items[0], recognitionHint: 'MANUAL' }]);
  const cells = [...root.querySelectorAll('tbody td')].map(
    (node) => node.textContent,
  );
  expect(cells[0]).toContain('os.none');
  expect(cells[1]).toContain('personnel-verify.noReading');
  expect(cells[1]).toContain('myEntry.ID_FRONT');
});

// 员工会看到退回原因。
it('选退回后说明必填，写明员工会看到', async () => {
  const { root, draft } = render();
  draft['bank.number'] = { choice: 'return' };
  await nextTick();
  const row = root.querySelector('tbody tr');
  expect(row?.textContent).toContain('osEntry.verify.reasonNeeded');
  expect(row?.querySelector('input[aria-required=true]')).not.toBeNull();
});

// 浏览器测试按最后一列读取核验时间。
it('已通过项最后一列只有核验时间，标题和表格在同一块里', () => {
  const { root } = render([
    {
      item: 'name',
      state: 'PASSED',
      decidedAt: '2026-12-26T02:20:00+08:00',
    },
  ]);
  const block = root.querySelector('h2')?.parentElement;
  expect(block?.querySelector('tbody td:last-child')?.textContent).toBe(
    '2026-12-26 02:20',
  );
});
