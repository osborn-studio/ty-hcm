// 图21发单、草稿和核对都必须携带原工作依据，不用姓名代替。
import { expect, it, vi } from 'vitest';

import { issueContent } from '../issue';
import { resumeDraft } from '../session';
import { resumeProof, sourceBinding } from './binding';
import { priorIssue } from './rehire';

// 超长工号和版本按文字往返，不混用另一个人的草稿。
it('已有档案携带原工作，保存草稿再打开仍绑定同一人', () => {
  const rehireEmploymentNo = '0009007199254740993';
  const saved = { rehireEmploymentNo };
  expect(sourceBinding(rehireEmploymentNo)).toEqual(saved);
  expect(sourceBinding(undefined, saved)).toEqual(saved);
  expect(sourceBinding(undefined, {})).toEqual({});
  expect(() => sourceBinding('002', saved)).toThrow();
});

// 原工作只来自返聘入口或服务器原稿，表单数据不能替换绑定。
it('重开草稿时不把原工作当作可编辑项，提交仍带上原工作', () => {
  const employmentNo = '0009007199254740993';
  const content = { name: '合成乙', rehireEmploymentNo: employmentNo };
  const values = resumeDraft({ content });
  expect(values).toEqual({ name: '合成乙' });
  expect(issueContent(values, employmentNo).rehireEmploymentNo).toBe(
    employmentNo,
  );
  expect(issueContent(content).rehireEmploymentNo).toBeUndefined();
});

// 跨天从本人经办入口重新读取核准安排，不以列表中的原号决定发单内容。
const row = {
  version: '02',
  revisionId: '007',
  registration: '0009',
  state: 'PASS',
};
it('只有本人经办的核准或退回案能按当前版取回原安排，过期版不发单', async () => {
  const issue = priorIssue({ name: '合成甲' }, '0009');

  const view = vi
    .fn()
    .mockResolvedValueOnce({ ...row, issue })
    .mockResolvedValueOnce({ ...row, version: '03', issue });
  const proof = await resumeProof(view, row);
  expect(proof.issue).toBe(issue);
  expect(view).toHaveBeenCalledWith({
    expectedVersion: '02',
    revisionId: '007',
    issueOnly: true,
  });
  await expect(resumeProof(view, row)).rejects.toMatchObject({ code: 409 });
  await expect(
    resumeProof(view, { ...row, state: 'PENDING' }),
  ).rejects.toMatchObject({ code: 409 });
  expect(view).toHaveBeenCalledTimes(2);
});
