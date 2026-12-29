// 图19下载只接受有权限的预检问题工作簿，不能退回到上传的原文件。
import { expect, it, vi } from 'vitest';

import { downloadReport } from './workbook';

// 工作簿的行列、原因和改法由后端生成。这里只校验交给浏览器的完整字节。
const report = 'PK\u0003\u00049 5 store use-current-store-name';
const reply = {
  content: btoa(report),
  phone: '10000000001',
  identity: '000000000000000000',
  amount: '6600.00',
};
// 观察浏览器接收的文件，不触发真实下载。
function observeDownload() {
  const capture = vi
    .spyOn(URL, 'createObjectURL')
    .mockReturnValue('blob:report');
  const click = vi
    .spyOn(HTMLAnchorElement.prototype, 'click')
    .mockImplementation(() => undefined);
  return { capture, click };
}
it('问题文件下载只取预检的安全清单，未授权或非表格时无下载', async () => {
  const { capture, click } = observeDownload();
  try {
    downloadReport(reply, '合成问题清单');
    const file = capture.mock.calls[0]?.[0] as Blob;
    expect(file).toBeInstanceOf(Blob);
    expect(await file.text()).toBe(report);
    expect(() => downloadReport({}, '合成问题清单')).toThrow();
    expect(() =>
      downloadReport({ content: btoa('not a workbook') }, '合成问题清单'),
    ).toThrow();
    expect(click).toHaveBeenCalledTimes(1);
  } finally {
    vi.restoreAllMocks();
  }
});
