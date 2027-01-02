// 顶栏查找的文字多半是姓名，只放在内存里交给目标页，不写进网址和浏览记录。
import { shallowRef, watch } from 'vue';

const asked = shallowRef<{ path: string; text: string }>(); // 还没被取走的那一次

/** 记下要带去哪一页的文字，由目标页取走。 */
export function ask(path: string, text: string) {
  asked.value = { path, text };
}

/** 目标页取走自己的文字，取一次就清掉。没有就是空文字。 */
export function takeAsked(path: string) {
  if (asked.value?.path !== path) return '';
  const { text } = asked.value;
  asked.value = undefined;
  return text;
}

/** 已经停在目标页时又查了一次，马上交给它。 */
export function onAsked(path: string, run: (text: string) => void) {
  watch(asked, () => {
    const text = takeAsked(path);
    if (text) run(text);
  });
}
