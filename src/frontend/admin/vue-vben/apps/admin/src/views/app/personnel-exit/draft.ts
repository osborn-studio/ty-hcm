// 图46仅在本次办理中持有可编辑正文与最后一次保存稿。
import type { Draft } from './issue';

// 每一项都单独复制，拒绝共享可变引用。
export function copyDraft(source?: Draft): Draft {
  return {
    lastDay: source?.lastDay ?? '',
    reason: source?.reason ?? '',
    explanation: source?.explanation ?? '',
    handovers: source?.handovers.map((item) => ({ ...item })) ?? [],
  };
}

// 本次办理的保存状态。
export function sameDraft(saved: Draft, current: Draft) {
  return JSON.stringify(saved) === JSON.stringify(current);
}

// 已办结项只能另行更正。
export function protectedItem(saved: Draft, index: number) {
  return saved.handovers[index]?.completed === true;
}
