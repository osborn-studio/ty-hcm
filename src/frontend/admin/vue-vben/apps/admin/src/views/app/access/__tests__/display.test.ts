// 展示换算只改写法：缺时间不写横线，编码不直接显示，来源按角色分开。
import type { AccessPanel } from '#/api/composables/enterprise-access';

import { expect, it, vi } from 'vitest';

import {
  caseState,
  dayRange,
  originGroups,
  otherOrigins,
  timeText,
} from '../display';

vi.mock('#/api/client', () => ({ hcmApiClient: {} }));

// 一个人有两个角色和一条个人授权，其中一个角色给了两条。
const until = '2099-12-31T10:00:00Z';
const shared = { itemId: 'view', objectId: 'A', until };
const store = { ...shared, label: '店长', source: 'ROLE', sourceId: '4' };
const clerk = { ...shared, label: '排班员', source: 'ROLE', sourceId: '5' };
const direct = { ...shared, label: '', source: 'DIRECT', sourceId: '83' };
const second = { ...direct, itemId: 'edit', sourceId: '84' };
const current = [store, clerk, { ...store, itemId: 'edit' }, direct, second];

it('有时间按账套时区写，没有时间返回空值，不返回横线', () => {
  expect(timeText(until, 'zh-CN', 'Asia/Shanghai')).toBe(
    '2099-12-31 18:00:00（北京时间）',
  );
  expect(timeText('', 'zh-CN', 'Asia/Shanghai')).toBe('');
  expect(timeText(until, 'zh-CN', '')).toBe('');
});

// 两头都缺由资料栏统一写没有记录。
it('业务日期两头都缺返回空值，缺一头时写明', () => {
  expect(dayRange('2026-09-01', '2026-09-30')).toBe('2026-09-01 – 2026-09-30');
  expect(dayRange('', '', '没有记录')).toBe('');
  expect(dayRange('2026-09-01', '', '没有记录')).toBe('2026-09-01 – 没有记录');
});

it('无状态不显示，只有编码时写待核对，可读状态照原样', () => {
  expect(caseState('STATELESS', '待核对')).toBe('');
  expect(caseState(undefined, '待核对')).toBe('');
  expect(caseState('ready', '待核对')).toBe('待核对');
  expect(caseState('已审核', '待核对')).toBe('已审核');
});

// 个人授权每条编号都不同，不能按编号分组。
it('一个角色一组，个人授权不论几条都归成一组', () => {
  const groups = originGroups(current);
  expect(groups.map((group) => [group.label, group.rows.length])).toEqual([
    ['店长', 2],
    ['排班员', 1],
    ['', 2],
  ]);
  expect(originGroups()).toEqual([]);
});

it('其他来源只认同一事项和范围，不把正在撤销的这条算进去', () => {
  const panel = { current } as unknown as AccessPanel;
  const labels = (id?: string) =>
    otherOrigins(panel, shared, id).map((group) => group.key);
  expect(labels('83')).toEqual(['ROLE:4', 'ROLE:5']);
  expect(labels()).toEqual(['ROLE:4', 'ROLE:5', 'DIRECT']);
  expect(otherOrigins(panel, { itemId: 'view' })).toEqual([]);
});
