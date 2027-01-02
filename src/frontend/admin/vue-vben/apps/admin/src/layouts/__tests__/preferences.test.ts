// 外框由自己的顶栏提供，框架自带的版式和换页遮罩都要关着。
import { describe, expect, it } from 'vitest';

import { overridesPreferences } from '#/preferences';

describe('框架偏好', () => {
  it('不显示框架的顶栏、侧栏、标签栏和换页遮罩', () => {
    const { breadcrumb, header, sidebar, tabbar, transition } =
      overridesPreferences;
    const shown = [breadcrumb, header, sidebar, tabbar].map((it) => it?.enable);
    expect(shown).toEqual([false, false, false, false]);
    expect(transition?.loading).toBe(false);
  });
});
