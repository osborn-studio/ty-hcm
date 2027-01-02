// 在原工作台验证本人实际访问、授权撤销及单次文件下载。
import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import Workbench from '../../workbench/index.vue';

const api = vi.hoisted(() => ({
  ListMyAccess: vi.fn(),
  UseAccess: vi.fn(),
  load: vi.fn(),
  enabled: true,
  book: '8',
}));
vi.mock('#/api/client', () => ({ hcmApiClient: { enterpriseAccess: api } }));
vi.mock('@vben/common-ui', () => ({
  Page: { template: '<div><slot /></div>' },
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  useI18n: () => ({ t: (key: string) => key }),
}));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({
    accessCodes: ['hcm:books:enabled'],
    accessMenus: [],
  }),
  useUserStore: () => ({ userInfo: { id: 7, realname: '测试人员' } }),
}));
vi.mock('@vben/utils', () => ({ findMenuByPath: () => undefined }));
vi.mock('#/views/hcm/home/personal-scopes.vue', () => ({
  default: { template: '<p />' },
}));
vi.mock('../../books/use-books', () => ({
  useBooks: () => ({
    enabled: { value: api.enabled, __v_isRef: true },
    session: {
      state: { bookId: api.book },
      items: [{ id: '8', name: '账套甲' }],
      load: api.load,
    },
  }),
}));
const granted = { allowed: true, reason: 'ALLOWED', auditId: '450' };
const sample = {
  id: 'a',
  title: '查看甲店排班',
  state: '已审核',
  day: '2026-09-01',
};
const file = { ...sample, id: 'b', title: '下载出勤明细', download: true };
const create = vi.fn(() => 'blob:temporary');
const revoke = vi.fn();
const downloaded: string[] = [];

// 仅替换浏览器的保存动作，检查传入的 Blob 内容和文件名。
beforeEach(() => {
  vi.clearAllMocks();
  api.enabled = true;
  api.book = '8';
  downloaded.length = 0;
  api.ListMyAccess.mockResolvedValue({ cases: [sample, file], total: '2' });
  vi.stubGlobal(
    'URL',
    class extends URL {
      static override createObjectURL = create;
      static override revokeObjectURL = revoke;
    },
  );
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
    this: HTMLAnchorElement,
  ) {
    downloaded.push(this.download);
  });
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});
// 每次进入均从服务端获取本人获准案例。
async function page() {
  const view = mount(Workbench, { global: { stubs: { RouterLink: true } } });
  await flushPromises();
  return view;
}
it('未选账和旧目录模式不获取本人审批案例', async () => {
  api.book = '';
  const pending = await page();
  pending.unmount();
  api.enabled = false;
  api.book = '8';
  const legacy = await page();
  legacy.unmount();
  expect(api.ListMyAccess).not.toHaveBeenCalled();
});
it('每次访问只发案例编号，撤权清除原明细和按钮，拒绝正文不展示', async () => {
  api.UseAccess.mockResolvedValueOnce({
    decision: granted,
    text: '当前明细',
  }).mockResolvedValueOnce({
    decision: { allowed: false, reason: 'EXPLICIT_DENY' },
    text: '拒绝正文',
  });
  const view = await page();
  await view.get('[data-testid="use-case"]').trigger('click');
  await flushPromises();
  expect(api.UseAccess).toHaveBeenCalledWith({ caseId: 'a' });
  expect(view.get('[data-testid="case-text"]').text()).toContain('当前明细');
  await view.get('[data-testid="use-case"]').trigger('click');
  await flushPromises();
  expect(api.UseAccess).toHaveBeenCalledTimes(2);
  expect(view.text()).not.toContain('当前明细');
  expect(view.text()).not.toContain('拒绝正文');
  expect(view.find('[data-testid="use-case"]').exists()).toBe(false);
  view.unmount();
});
it('使用后释放一次性链接，失权重试不复用文件字节', async () => {
  api.UseAccess.mockResolvedValueOnce({
    decision: granted,
    filename: 'summary.txt',
    content: 'YWJj',
  }).mockRejectedValueOnce({ code: 403 });
  const view = await page();
  await view.get('[data-testid="download-case"]').trigger('click');
  await flushPromises();
  expect(api.UseAccess).toHaveBeenCalledWith({ caseId: 'b' });
  expect(downloaded).toEqual(['summary.txt']);
  expect(create).toHaveBeenCalledWith(expect.objectContaining({ size: 3 }));
  expect(revoke).toHaveBeenCalledWith('blob:temporary');
  await view.get('[data-testid="download-case"]').trigger('click');
  await flushPromises();
  expect(downloaded).toEqual(['summary.txt']);
  expect(view.find('[data-testid="download-case"]').exists()).toBe(false);
  view.unmount();
});
it('离开页签后迟到的下载响应不能继续生成文件', async () => {
  let complete!: () => void;
  api.UseAccess.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        complete = () =>
          resolve({ decision: granted, filename: 'old.txt', content: 'YWJj' });
      }),
  );
  const view = await page();
  await view.get('[data-testid="download-case"]').trigger('click');
  view.unmount();
  complete();
  await flushPromises();
  expect(create).not.toHaveBeenCalled();
});
it('切回窗口重新读取，失败清除旧案例和原有文本', async () => {
  api.UseAccess.mockResolvedValue({ decision: granted, text: '旧资料' });
  const view = await page();
  await view.get('[data-testid="use-case"]').trigger('click');
  await flushPromises();
  api.ListMyAccess.mockRejectedValueOnce({ code: 403 });
  window.dispatchEvent(new Event('focus'));
  await flushPromises();
  expect(view.text()).not.toContain('旧资料');
  expect(view.text()).not.toContain(sample.title);
  view.unmount();
});
