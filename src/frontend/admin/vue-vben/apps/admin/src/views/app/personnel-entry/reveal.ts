// 入职单的「查看」沿用办理详情的读取入口，一次只问一项，后端先留记录再返回。
import type { PersonnelGroups } from '#/api';

import { personnelApi } from '#/api';

type Verify = PersonnelGroups['verify'];

// 办理权限有增减或到期变化就要重新遮住。
async function capabilities() {
  const reply = await personnelApi.PersonnelCapabilities();
  return JSON.stringify(reply.items ?? []);
}

// 返回的必须是同一张单，否则当作资料已变。
export function entryReader(
  verify: Pick<Verify, 'ReadEntryVerification'>,
  caseId: string,
) {
  const read = async (item: string) => {
    const view = await verify.ReadEntryVerification({
      caseId,
      purpose: 'DETAIL',
      reveal: item,
    });
    if (view.target?.caseId !== caseId)
      throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
    // 工资在安排里，证件号和卡号在本人资料里。
    const source = item === 'salary' ? view.arrangement : view.values;
    return source?.[item] ?? '';
  };
  return { guard: { check: capabilities }, read };
}
