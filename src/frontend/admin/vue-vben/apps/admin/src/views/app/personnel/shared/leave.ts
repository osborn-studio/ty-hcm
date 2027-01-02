// 完整资料只在当前页面短暂存在，这里统一登记离开页面的各种情形。
import { getCurrentInstance, onDeactivated, onScopeDispose } from 'vue';

import { onPersonnelClear } from '../../../../stores/personnel';

// 页面隐藏、失权、KeepAlive 切出或卸载时清除内容。
export function clearOnLeave(clear: () => void) {
  const hide = () => {
    if (document.hidden) clear();
  };
  onPersonnelClear(clear);
  if (getCurrentInstance()) onDeactivated(clear);
  // 同时覆盖切换浏览器标签和离开当前文档。
  window.addEventListener('pagehide', clear);
  document.addEventListener('visibilitychange', hide);
  onScopeDispose(() => {
    clear();
    window.removeEventListener('pagehide', clear);
    document.removeEventListener('visibilitychange', hide);
  });
}
