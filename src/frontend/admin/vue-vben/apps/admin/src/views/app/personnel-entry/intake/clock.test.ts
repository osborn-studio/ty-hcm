// 0018 图 19、20。UTC 测试进程里也按账套当地时间标下一日。
import { expect, it } from 'vitest';

import { batchTime } from './clock';

// 同一时刻应跨本地日期，页面不显示接口的微秒和时区后缀。
it('批量导入上传时刻与截止时刻使用账套时区', () => {
  expect(batchTime('2026-12-29T18:35:06.105Z', 'Asia/Shanghai')).toBe(
    '2026-12-30 02:35',
  );
});

// 工作台时区缺失时显式说明使用协调世界时，不能随浏览器切换。
it('临时拿不到账套时区仍标明截止时刻的时区', () => {
  expect(batchTime('2026-12-29T18:35:06.105Z')).toBe('2026-12-29 18:35 UTC');
  expect(batchTime(undefined)).toBe('—');
});
