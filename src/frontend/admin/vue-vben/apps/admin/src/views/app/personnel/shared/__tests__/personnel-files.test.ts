// 真实组件结合内存上传任务，检查选择、续传、撤权与关闭。
import { createApp, nextTick } from 'vue';

import { expect, it, vi } from 'vitest';

import { clearPersonnel } from '../../../../../stores/personnel';
import PersonnelPhoto from '../personnel-photo.vue';
import PersonnelUpload from '../personnel-upload.vue';

// 保留真实清场回调和分块协议，替换界面框架。
vi.mock('../../../../../api', async () => ({
  ...(await import('../../../../../api/composables/personnel-material')),
  ...(await import('../../../../../stores/personnel')),
  personnelMessage: () => '重试',
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('ant-design-vue', () => ({ notification: { error: vi.fn() } }));
// 保留表单注册参数，触发真实的上传前检查。
const capture = vi.hoisted(() => vi.fn());
vi.mock('../../../../../adapter/form', () => ({
  useVbenForm: (options: object) => {
    capture(options);
    return [{ template: '<div />' }, {}];
  },
}));
vi.mock('@vben/common-ui', () => ({
  useVbenModal: () => [
    { template: '<div />' },
    { open: vi.fn(), close: vi.fn() },
  ],
}));

// 表单不得自动上传原文件；成功归单后只返回回执。
it('按选择的材料上传，失权后隐藏续传按钮', async () => {
  const send = vi.fn().mockRejectedValue(new Error('中断'));
  const host = document.createElement('div');
  const app = createApp(PersonnelUpload, { send, label: '证明' });
  app.component('a-button', { template: '<button><slot /></button>' });
  app.mount(host);
  const column = capture.mock.calls.at(-1)?.[0].schema[0];
  expect(column.component).toBe('Upload');
  expect(
    column.componentProps.beforeUpload(new File(['%PDF-1.7'], '证明.pdf')),
  ).toBe(false);
  // 验证失败保留可续传入口，失权时清空。
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnel.resume'),
  );
  clearPersonnel();
  await nextTick();
  expect(host.textContent).not.toContain('personnel.resume');
  app.unmount();
});

// 服务端收不完会断开，已选的文件不放掉，接着传没传完的那一块。
it('网络太慢没传完时留着文件，再点一次接着传', async () => {
  const send = vi.fn().mockRejectedValueOnce({ code: 408 });
  send.mockResolvedValue({ assetId: '1' });
  const host = document.createElement('div');
  const uploaded = vi.fn();
  const app = createApp(PersonnelUpload, {
    label: '证明',
    onUploaded: uploaded,
    send,
  });
  app.component('a-button', { template: '<button><slot /></button>' });
  app.mount(host);
  const column = capture.mock.calls.at(-1)?.[0].schema[0];
  column.componentProps.beforeUpload(new File(['%PDF-1.7'], '证明.pdf'));
  // 出现「继续上传」就说明文件还在。
  await vi.waitFor(() =>
    expect(host.textContent).toContain('personnel.resume'),
  );
  host.querySelector('button')?.click();
  await vi.waitFor(() => expect(uploaded).toHaveBeenCalledOnce());
  expect(send.mock.calls[1]).toEqual(send.mock.calls[0]);
  app.unmount();
});

// 未打开前没有图片地址，也不提前加载照片。
it('详情默认只提供查看按钮，不发出预读', () => {
  const read = vi.fn();
  const host = document.createElement('div');
  const app = createApp(PersonnelPhoto, {
    read,
    shown: vi.fn(),
    label: '证件',
  });
  // 页面只展示原件名称，不提前生成图片。
  app.component('a-button', { template: '<button><slot /></button>' });
  app.mount(host);
  expect(host.querySelector('img')).toBeNull();
  expect(host.textContent).toContain('证件');
  expect(read).not.toHaveBeenCalled();
  app.unmount();
});
