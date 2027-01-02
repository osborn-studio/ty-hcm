// 三个系统互相给链接：名称和另外两个产品自己的切换菜单一致，地址由运行环境提供。
import { expect, it } from 'vitest';

import { systemLinks } from '../systems';

it('用另外两个产品现在的名称，地址来自运行环境', () => {
  expect(
    systemLinks({
      VITE_APP_LINK_CRM: 'https://crm.example.test',
      VITE_APP_LINK_PA: 'https://pa.example.test',
    }),
  ).toEqual([
    { name: 'OS TEAM', url: 'https://pa.example.test' },
    { name: 'OS CRM', url: 'https://crm.example.test' },
  ]);
});

it('没配置或不是加密地址的不显示', () => {
  expect(systemLinks({})).toEqual([]);
  expect(systemLinks({ VITE_APP_LINK_PA: 'http://pa.example.test' })).toEqual(
    [],
  );
});
