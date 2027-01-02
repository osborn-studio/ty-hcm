// 手机宽度的界线与样式表、组件库主题一致。
import { useMediaQuery } from '@vueuse/core';

// 手机上不画表格，只画两三行一条的清单。
export function usePhone() {
  return useMediaQuery('(max-width: 760px)');
}
