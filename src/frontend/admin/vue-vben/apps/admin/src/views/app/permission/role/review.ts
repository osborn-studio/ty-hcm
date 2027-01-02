// 生命周期和业务模板共用的预览会话。调用者离开抽屉时必须清理。
import { ref, shallowRef } from 'vue';

interface Guarded {
  guardVersion?: string; // 授权版本，保持十进制原值
}
interface Callbacks<Input, Impact, Result> {
  preview: (input: Input) => Promise<Impact>; // 仅读取影响
  apply: (input: Input) => Promise<Result>; // 经二次确认才允许提交
  valid: (impact: Impact) => boolean; // 统计和版本是否齐备
  denied: () => void; // 清理失权页面
  explain?: (reason: string) => string | undefined; // 可以改完再办的拒绝，返回提示键
  held?: () => void; // 申请已存为待核，授权尚未生效
  saved: (result: Result) => void; // 回读服务端
}

// 待核、缺核准件与版本冲突的状态码相同，只能按原因码区分。
function conflictReason(error: unknown) {
  const rejected = error as { code?: number; reason?: string } | null;
  return Number(rejected?.code) === 409 ? (rejected?.reason ?? '') : '';
}

// 一个抽屉同一时刻最多存在一份预览。重新预览、关闭或失权后废弃旧响应。
export function useReview<
  Input extends Guarded,
  Impact extends Guarded,
  Result,
>(actions: Callbacks<Input, Impact, Result>) {
  const impact = shallowRef<Impact>();
  const issue = ref('');
  const busy = ref(false);
  let command: Input | undefined;
  let sequence = 0;
  let expires = 0;

  // 取消本轮读写关联，释放快照。
  function clear(error = '') {
    sequence++;
    command = undefined;
    impact.value = undefined;
    busy.value = false;
    issue.value = error;
  }

  // 失权直接清屏，版本冲突必须回读，响应丢失只允许用原请求重试。
  function fail(error: unknown) {
    const code = Number((error as { code?: number })?.code);
    if (code === 401 || code === 403) {
      clear();
      return actions.denied();
    }
    // 待核既不是失败也不是授权成功，原请求作废，由页面清空表单并说明结果。
    const reason = conflictReason(error);
    if (actions.held && reason === 'GRANT_HELD') {
      clear();
      return actions.held();
    }
    // 服务端整笔没有办，也不是内容过期。回到填写页，改好后可以再预览。
    const known = reason && actions.explain?.(reason);
    if (known) return clear(known);
    if (code === 409 || code === 404 || code === 410) return clear('stale');
    if (code === 400 || code === 422) return clear('invalid');
    issue.value = command ? 'retry' : 'failed';
    busy.value = false;
  }

  // 开始请求即计时，避免慢响应延长预览有效期。
  async function preview(input: Input) {
    if (busy.value || command || issue.value === 'stale') return;
    clear();
    const current = sequence;
    busy.value = true;
    expires = Date.now() + 600_000;
    try {
      const result = await actions.preview(input);
      if (current !== sequence) return;
      impact.value = result;
      if (actions.valid(result))
        command = { ...input, guardVersion: result.guardVersion };
      else issue.value = 'blocked';
    } catch (error) {
      if (current === sequence) fail(error);
    } finally {
      if (current === sequence) busy.value = false;
    }
  }

  // 确认使用冻结的输入和原始请求键，拒绝重复点击与迟到回执。
  async function confirm(now = Date.now()) {
    if (busy.value || !command) return;
    if (now >= expires) return clear('stale');
    const current = sequence;
    busy.value = true;
    try {
      const result = await actions.apply(command);
      if (current !== sequence) return;
      clear();
      actions.saved(result);
    } catch (error) {
      if (current === sequence) fail(error);
    }
  }
  return { busy, clear, confirm, impact, issue, preview };
}
