// 说明在长表单最下面，出现时要滚到眼前。
import { createApp, defineComponent, nextTick, ref } from 'vue';

import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { OsNotice, useSeen } from '..';

const text = ref('');
const drawn = ref(true); // 说明框画出来没有
let app: ReturnType<typeof createApp> | undefined;

// 只挂一条说明，文字由用例改。
beforeEach(() => {
  text.value = '';
  drawn.value = true;
  Element.prototype.scrollIntoView = vi.fn();
  app = createApp(
    defineComponent({
      components: { OsNotice },
      setup: () => ({ drawn, shown: useSeen(text), text }),
      template:
        '<OsNotice v-if="text && drawn" ref="shown">{{ text }}</OsNotice>',
    }),
  );
  app.mount(document.createElement('div'));
});
afterEach(() => app?.unmount());

it('说明出现和换成另一句时都滚到眼前', async () => {
  text.value = '没有保存成功';
  await nextTick();
  expect(Element.prototype.scrollIntoView).toHaveBeenCalledTimes(1);
  text.value = '单据已变化';
  await nextTick();
  expect(Element.prototype.scrollIntoView).toHaveBeenCalledTimes(2);
});

it('说明收起时不滚动', async () => {
  text.value = '没有保存成功';
  await nextTick();
  text.value = '';
  await nextTick();
  expect(Element.prototype.scrollIntoView).toHaveBeenCalledTimes(1);
});

it('说明框比文字晚一步画出来时，也滚到眼前', async () => {
  drawn.value = false;
  text.value = '结果还没确认';
  await nextTick();
  expect(Element.prototype.scrollIntoView).not.toHaveBeenCalled();
  drawn.value = true;
  await nextTick();
  expect(Element.prototype.scrollIntoView).toHaveBeenCalledTimes(1);
});
