// 首页和材料页共用的上传规则：同一时间只传一份，按钮文字按有没有交过来写。
import { ref } from 'vue';

import { text } from '../words';
import { entryLabel } from './labels';

/** 没交过写「拍照或选文件」，必交的写「重新拍」，选交的写「重新上传」。 */
export function uploadCaption(present: boolean, required: boolean) {
  if (!present) return text('pick');
  return entryLabel(required ? 'retake' : 'replace');
}

/** 传完会换单据版本，同时传两份会互相打断，所以先锁住其他几份。 */
export function useSending() {
  const sending = ref(''); // 正在传的是哪一份
  // 传完或取消后放开其他几份。
  function track(category: string, busy: boolean) {
    if (busy) sending.value = category;
    else if (sending.value === category) sending.value = '';
  }
  const locked = (category: string) =>
    sending.value !== '' && sending.value !== category;
  return { locked, track };
}
