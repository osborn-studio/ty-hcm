// 长表单的失败说明写在最下面，人停在上面时看不到，会以为没有反应。
import type { ComponentPublicInstance, WatchSource } from 'vue';
import { ref, watch } from 'vue';

/** 说明出现或换了一句就滚到眼前，返回值写在说明的 ref 上。 */
export function useSeen(source: WatchSource<unknown>) {
  const shown = ref<ComponentPublicInstance>();
  // 说明框可能比文字晚一步画出来，两样都等。
  watch(
    [source, shown],
    ([value, notice]) => {
      const el = notice?.$el as HTMLElement | undefined;
      // 放在中间，不被底部按钮条挡住。
      if (value) el?.scrollIntoView?.({ block: 'center' });
    },
    { flush: 'post' },
  );
  return shown;
}
