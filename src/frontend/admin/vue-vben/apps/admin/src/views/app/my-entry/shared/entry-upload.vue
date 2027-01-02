<script setup lang="ts">
// 一份材料自己的上传按钮：进度、失败原因和重试都留在这一份里，不影响其他几份。
import type { MaterialPart } from '#/api';

import {
  computed,
  onBeforeUnmount,
  onScopeDispose,
  ref,
  shallowRef,
  watch,
} from 'vue';

import { $t } from '@vben/locales';

import { onPersonnelClear } from '#/api';
import { OsIcon } from '#/components/os';
import { useFeishuPhone } from '#/stores/feishu/phone';

import { useEntryDrop } from '../drop';
import { text } from '../words';

const props = defineProps<{
  category: string; // 材料类别
  disabled?: boolean; // 正在办理其他事，暂时不能传
  label: string; // 按钮文字
  present?: boolean; // 这一份是否已经交了
  primary?: boolean; // 页面上最该先做的一份
  send: (category: string, part: MaterialPart) => Promise<unknown>; // 绑定单据的上传
  version?: string; // 单据版本，换了以后要从头传
}>();
const emit = defineEmits<{
  busy: [value: boolean];
  uploaded: [receipt: unknown];
}>();

// 扩展名给苹果手机看，类型给安卓手机看，都写上才会出现拍照。
// 图片类型写在最前面，有的安卓客户端只看第一项，不是图片就不给相册。
const accept = 'image/jpeg,image/png,application/pdf,.jpg,.jpeg,.png,.pdf';
const root = ref<HTMLElement>(); // 这一份的外框
const input = ref<HTMLInputElement>(); // 原生文件框，不显示文件名
const camera = ref<HTMLInputElement>(); // 直接开相机的文件框
const inside = useFeishuPhone(); // 飞书手机里拍照和选文件分成两个按钮
const held = shallowRef<File>(); // 正在保存资料时选好的，存好再传
const drop = useEntryDrop(
  (category, part) => props.send(category, part),
  () => [props.category],
);
const { busy, failure, percent, selected } = drop;
// 文件还在手里才能重试，文件不合适只能换一份。
const again = computed(() => Boolean(failure.value) && selected.value);
const caption = computed(() => {
  if (busy.value) return $t('myEntry.uploading', { percent: percent.value });
  if (again.value) return text('uploadAgain');
  if (inside.value) return text(props.present ? 'retakePhoto' : 'takePhoto');
  return failure.value ? text('chooseOther') : props.label;
});

// 打开系统的拍照或选文件。
function pick() {
  input.value?.click();
}

// 飞书客户端不一定会问拍照还是相册，所以拍照单独给一个入口。
function shoot() {
  if (inside.value) camera.value?.click();
  else pick();
}

// 传完才通知外面，失败留在这里等重试。
async function start() {
  const receipt = await drop.upload(props.category);
  if (receipt) emit('uploaded', receipt);
}

// 选好立即上传。清空原生框，下次能再选同一份。
function choose(event: Event) {
  const target = event.target as HTMLInputElement;
  const file = target.files?.item(0);
  target.value = '';
  if (!file || busy.value) return;
  // 从相机回来时资料可能还在保存，先拿着，不让本人再拍一次。
  if (props.disabled) held.value = file;
  else take(file);
}

// 换上新的一份，马上开始传。
function take(file: File) {
  held.value = undefined;
  drop.select(file);
  void start();
}

// 主按钮只做一件事：没选过就选，断网后就重试。
function press() {
  if (again.value) void start();
  else shoot();
}

watch(busy, (value) => emit('busy', value));
// 多了说明和按钮，这一份会变高。滚到中间，不让底部的按钮压住。
watch(
  failure,
  (message) => {
    if (message) root.value?.scrollIntoView({ block: 'center' });
  },
  { flush: 'post' },
);
watch(() => props.version, drop.renew);
watch(
  () => props.disabled,
  (disabled) => {
    if (!disabled && held.value) take(held.value);
  },
);
// 查明其实已经传到时，不再显示失败。
watch(
  () => props.present,
  (present) => {
    if (present && !busy.value) drop.clear();
  },
);
// 首页上交好的一份会换到另一组，离开前先放开其他几份。
onBeforeUnmount(() => {
  if (busy.value) emit('busy', false);
});

// 换人、失权或离开时，照片不留在内存里。
function forget() {
  held.value = undefined;
  drop.clear();
}
onPersonnelClear(forget);
onScopeDispose(forget);
</script>

<template>
  <div ref="root" class="entry-upload">
    <input
      v-if="inside"
      ref="camera"
      accept="image/*"
      capture="environment"
      hidden
      type="file"
      @change="choose"
    />
    <input ref="input" :accept="accept" hidden type="file" @change="choose" />
    <p v-if="held" class="entry-upload-held" role="status">
      {{ text('holding') }}
    </p>
    <p v-if="failure" class="entry-upload-bad" role="alert">
      <OsIcon name="bad" small /><span>{{ failure }}</span>
    </p>
    <div class="entry-upload-actions">
      <a-button
        :disabled="disabled && !again"
        :loading="busy"
        :type="primary ? 'primary' : 'default'"
        @click="press"
      >
        <!-- 公共图标里没有相机，先画在这里。 -->
        <svg
          v-if="!busy && !failure && !present"
          aria-hidden="true"
          class="entry-upload-camera"
          viewBox="0 0 20 20"
        >
          <path d="M3 6.5h3l1.5-2h5l1.5 2h3v9.5H3z" />
          <circle cx="10" cy="11" r="2.8" />
        </svg>
        <span>{{ caption }}</span>
      </a-button>
      <!-- 断网后可以原样重传，也可以换一份。飞书手机里一直给相册和文件。 -->
      <a-button
        v-if="(again || inside) && !busy"
        :disabled="disabled"
        @click="pick"
      >
        {{ text(again ? 'chooseOther' : 'pickFile') }}
      </a-button>
      <a-button v-if="busy" @click="drop.clear">
        {{ $t('myEntry.cancelUpload') }}
      </a-button>
    </div>
  </div>
</template>

<style scoped>
.entry-upload {
  display: flex;
  flex-direction: column;
  gap: var(--os-s2);
}

.entry-upload-held {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.entry-upload-bad {
  display: flex;
  gap: var(--os-s1);
  max-width: 320px;
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-bad);

  @media (width <= 760px) {
    max-width: none;
  }
}

/* 图形和第一行文字对齐。 */
.entry-upload-bad svg {
  margin-top: 3px;
}

.entry-upload-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--os-s2);
}

.entry-upload-camera {
  display: inline-block;
  width: 18px;
  height: 18px;
  margin-right: var(--os-s1);
  vertical-align: -4px;
  fill: none;
  stroke: currentcolor;
  stroke-linejoin: round;
  stroke-width: 1.7;
}
</style>
