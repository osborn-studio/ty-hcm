// 预览、政策确认与工作台原单的状态分开保留，重复点击不创建新请求。
import type { Row } from '../../directory/model';
import type { IntentKind } from './intent';

import type {
  OrgDecision,
  OrgIntent,
  OrgTree,
} from '#/api/composables/enterprise-org';
import type {
  WorkAction,
  WorkDesk,
  WorkPreview,
  WorkReceipt,
} from '#/api/composables/enterprise-workflow';

import { computed, onBeforeUnmount, reactive, ref, shallowRef } from 'vue';

import { listDirectory } from '#/api/composables/directory';
import { enterpriseOrg } from '#/api/composables/enterprise-org';
import { workflow } from '#/api/composables/enterprise-workflow';

import { request } from '../../workflow/requests';
import { asForm, blankIntent, makeIntent, workScope } from './intent';

export function useIntent(
  props: { kind: IntentKind; leaders: boolean; row: Row; tree: OrgTree },
  saved: () => void,
) {
  const form = reactive(blankIntent(props.kind, props.row, props.tree));
  const busy = ref(false);
  const issue = ref('');
  const stage = ref('edit');
  const decision = shallowRef<OrgDecision>();
  const desk = shallowRef<WorkDesk>();
  const checked = shallowRef<WorkPreview>();
  const people = ref<Row[]>([]);
  const receipt = shallowRef<WorkReceipt>();
  const scope = computed(() => workScope(desk.value, props.row, form));
  const evidence = computed(
    () =>
      desk.value?.evidence?.filter(
        (e) =>
          e.orgId === props.row.id &&
          e.business === decision.value?.review?.approval?.action,
      ) ?? [],
  );
  let current: OrgIntent | undefined;
  let pending: undefined | WorkAction;
  let active = true;
  onBeforeUnmount(() => {
    active = false;
  });
  // 在用户有目录读权时按本企业账号读取，候选失败时不能推定无人。
  async function candidates() {
    if (!props.leaders || !['CREATE', 'LEADER'].includes(props.kind)) return;
    try {
      const users = await listDirectory('user', { all: true });
      if (active)
        people.value = (users.items ?? []).filter(
          (u) => u.status === 'NORMAL' && u.id && u.realname,
        );
    } catch {
      if (active) issue.value = 'failed';
    }
  }
  void candidates();
  // 确认结果未知时仅重试相同载荷。失权和版本变动清除旧预览。
  async function run(fn: () => Promise<void>, write = false) {
    if (!active || busy.value) return;
    busy.value = true;
    issue.value = '';
    try {
      await fn();
    } catch (error) {
      if (!active) return;
      const code = Number((error as { code?: number } | null)?.code);
      if (write && (!code || code >= 500)) {
        issue.value = 'unknown';
        return;
      }
      issue.value = 'failed';
      if (code === 409) issue.value = 'stale';
      if (code === 400 || code === 422) issue.value = 'invalid';
      if (code === 403) issue.value = 'conflict';
      if (!receipt.value) {
        stage.value = 'edit';
        decision.value = undefined;
        pending = undefined;
      }
    } finally {
      if (active) busy.value = false;
    }
  }
  function preview() {
    const q = makeIntent(props.row, props.tree, form, crypto.randomUUID());
    if (
      !q.change?.reason ||
      !form.date ||
      (['CREATE', 'RENAME'].includes(form.kind) && !q.change.name) ||
      (form.kind === 'CREATE' && !q.change.code) ||
      (form.kind === 'LEADER' && !form.leader && !form.clear) ||
      (['MERGE', 'MOVE'].includes(form.kind) && !form.target)
    ) {
      issue.value = 'missing';
      return;
    }
    return run(async () => {
      const d = await enterpriseOrg.PreviewIntent(q);
      if (!active) return;
      if (
        !d.review ||
        d.review.guardVersion !== q.guardVersion ||
        !['APPROVAL', 'BLOCKED', 'DIRECT'].includes(d.route ?? '')
      )
        throw new Error('stale');
      // 受影响单据只供核对，不创建可提交的意图或沿用上次的审批范围。
      current = d.route === 'BLOCKED' ? undefined : q;
      desk.value = undefined;
      decision.value = d;
      stage.value = 'review';
      if (d.route === 'APPROVAL') {
        desk.value = await workflow.WorkflowDesk({
          tab: 'mine',
          page: 1,
          pageSize: 10,
          snapshot: undefined,
        });
        if (!scope.value) issue.value = 'noScope';
      }
    });
  }
  function edit() {
    if (busy.value || receipt.value || issue.value === 'unknown') return;
    current = undefined;
    pending = undefined;
    decision.value = undefined;
    issue.value = '';
    stage.value = 'edit';
    form.file = undefined;
  }
  // 只有成功返回的原单才有提交资格。独立审批由工作台原单继续办理。
  async function checkDraft() {
    const r = receipt.value;
    if (!r?.caseId) return;
    const cmd = {
      ...request('SUBMIT'),
      caseId: r.caseId,
      revision: r.revision,
      version: r.version,
    };
    const p = await workflow.WorkflowPreview(cmd);
    if (!active) return;
    checked.value = p;
    if (!p.issue && !p.missing?.length && p.proof) {
      pending = { ...cmd, proof: p.proof };
      stage.value = 'submit';
    }
  }
  function confirm() {
    const q = current;
    if (
      !q ||
      busy.value ||
      !decision.value ||
      decision.value.route === 'BLOCKED'
    )
      return;
    if (decision.value.route === 'DIRECT')
      return run(async () => {
        const result = await enterpriseOrg.ApplyIntent(q);
        if (!active) return;
        if (!result.id) throw new Error('receipt');
        saved();
      }, true);
    if (!scope.value) return;
    const submit = stage.value === 'submit';
    if (!submit && receipt.value) return run(checkDraft);
    if (!pending)
      pending = request(
        'SAVE',
        undefined,
        '',
        asForm(q, scope.value, form.file),
      );
    const cmd = pending;
    return run(async () => {
      const r = await workflow.WorkflowChange(cmd);
      if (!active) return;
      if (!r.caseId) throw new Error('receipt');
      receipt.value = r;
      pending = undefined;
      stage.value = submit ? 'sent' : 'drafted';
    }, true).then(() => {
      if (active && stage.value === 'drafted' && !issue.value)
        return run(checkDraft);
    });
  }
  return {
    form,
    stage,
    busy,
    issue,
    decision,
    people,
    receipt,
    scope,
    evidence,
    checked,
    preview,
    confirm,
    edit,
  };
}
