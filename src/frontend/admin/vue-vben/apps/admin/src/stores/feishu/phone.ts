// 是不是在飞书手机客户端里，以及飞书标题栏现在写着什么。
// 电脑版飞书和普通浏览器一样处理，不算在内。
import { computed, ref } from 'vue';

import { useMediaQuery } from '@vueuse/core';

import { inFeishu } from './auto-login';

const phone = '(max-width: 760px)'; // 与样式表里的手机宽度用同一个界线

/** 飞书标题栏显示的是网页标题。页面里写着同样的字时不再重复。 */
export const barTitle = ref('');

/** 这一刻是不是飞书手机。 */
export function isFeishuPhone() {
  return inFeishu() && window.matchMedia(phone).matches;
}

/** 随窗口宽度变化的写法，给页面用。 */
export function useFeishuPhone() {
  const narrow = useMediaQuery(phone);
  return computed(() => narrow.value && inFeishu());
}
