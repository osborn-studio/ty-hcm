// 发布前必须核对服务端返回的版本，取消、冲突和过期均不得写入。
import { describe, expect, it, vi } from 'vitest';

import { businessEntry } from '../../../directory/business';
import { useReview } from '../review';

function session() {
  const preview = vi.fn(
    async (_input: { guardVersion?: string; requestKey: string }) => ({
      guardVersion: '901',
    }),
  );
  const apply = vi.fn(
    async (input: { guardVersion?: string; requestKey: string }) =>
      input.requestKey,
  );
  const denied = vi.fn();
  const saved = vi.fn();
  return {
    preview,
    apply,
    denied,
    saved,
    review: useReview({ preview, apply, denied, saved, valid: () => true }),
  };
}

describe('两阶段业务提交', () => {
  it('账套模式移除角色旧业务上限入口，保留个人范围', () => {
    const codes = [
      'hcm:directory:workspace',
      'hcm:role:manage',
      'hcm:account:manage',
      'hcm:books:enabled',
    ];
    expect(businessEntry('role', codes)).toBe(false);
    expect(businessEntry('user', codes)).toBe(true);
  });

  it('取消或过期的预览无法确认', async () => {
    const { review, apply } = session();
    await review.preview({ requestKey: 'p' });
    review.clear();
    await review.confirm();
    expect(apply).not.toHaveBeenCalled();
    await review.preview({ requestKey: 'q' });
    await review.confirm(Date.now() + 600_001);
    expect(apply).not.toHaveBeenCalled();
    expect(review.issue.value).toBe('stale');
  });

  it('丢失响应后仅按原键和原版本重试，重复点击不能重复写入', async () => {
    const { review, apply, saved } = session();
    apply.mockRejectedValueOnce(new Error('network'));
    await review.preview({ requestKey: 'r' });
    await Promise.all([review.confirm(), review.confirm()]);
    expect(apply).toHaveBeenCalledTimes(1);
    expect(review.issue.value).toBe('retry');
    await review.confirm();
    expect(apply).toHaveBeenNthCalledWith(2, {
      requestKey: 'r',
      guardVersion: '901',
    });
    expect(saved).toHaveBeenCalledWith('r');
    expect(review.impact.value).toBeUndefined();
  });

  it('403 清空页面，409 必须重读，取消时忽略迟到响应', async () => {
    const { review, preview, apply, denied } = session();
    const opening = review.preview({ requestKey: 'q' });
    review.clear();
    await opening;
    expect(review.impact.value).toBeUndefined();
    await review.preview({ requestKey: 'r' });
    apply.mockRejectedValueOnce({ code: 409 });
    await review.confirm();
    expect(review.impact.value).toBeUndefined();
    expect(review.issue.value).toBe('stale');
    review.clear();
    preview.mockRejectedValueOnce({ code: 403 });
    await review.preview({ requestKey: 's' });
    expect(denied).toHaveBeenCalledOnce();
    expect(review.impact.value).toBeUndefined();
  });
});
