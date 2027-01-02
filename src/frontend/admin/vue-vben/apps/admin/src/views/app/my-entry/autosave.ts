// 切到别的应用时自动存一次。手机可能在后台关掉页面，没存的内容就没有了。
import { onScopeDispose } from 'vue';

/**
 * 切到后台时存一次，回来后再告诉本人存上没有。
 * @param pending 有没有要存、并且现在能存的内容
 * @param save 与页面上的保存相同，返回存上没有
 * @param tell 回到页面后说明结果
 */
export function useAutosave(
  pending: () => boolean,
  save: () => boolean | Promise<boolean>,
  tell: (saved: boolean) => void,
) {
  let saving: Promise<boolean> | undefined; // 这次切走时的保存

  // 出错和没收下一样，都要告诉本人没存上。
  async function attempt() {
    try {
      return await save();
    } catch {
      console.warn('[我的入职] 切到后台时没有自动保存上');
      return false;
    }
  }

  // 切走时提示没人看得到，所以回来才说。
  async function change() {
    if (document.hidden) {
      if (!saving && pending()) saving = attempt();
      return;
    }
    const result = saving;
    saving = undefined;
    if (result) tell(await result);
  }
  document.addEventListener('visibilitychange', change);
  onScopeDispose(() =>
    document.removeEventListener('visibilitychange', change),
  );
}
