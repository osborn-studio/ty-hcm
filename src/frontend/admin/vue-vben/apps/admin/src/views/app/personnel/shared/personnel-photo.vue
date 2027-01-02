<script setup lang="ts">
// 按次获取原件并回执，详情默认点击查看，核验页可内嵌。
import type { PhotoSource } from './photo-viewer';

import { onMounted, ref, watch } from 'vue';

import { useVbenModal } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { onPersonnelClear, personnelMessage } from '../../../../api';
import { photoViewer } from './photo-viewer';

const props = defineProps<
  {
    inline?: boolean; // 核验页内嵌查看
    label: string; // 资料名
  } & PhotoSource
>();
const preview = ref<HTMLCanvasElement>(); // 原件画布
const viewer = photoViewer(
  () => props.read(),
  (key) => props.shown(key),
);
const { pdf, visible } = viewer;
const expanded = ref(false); // 放大时沿用当前像素
const [Modal, modal] = useVbenModal({
  footer: false,
  fullscreenButton: false,
  onOpened: load,
  onOpenChange(open) {
    // 弹层自行关闭时也同步恢复原比例，杜绝快速重开继承缩放。
    if (!open) {
      expanded.value = false;
      viewer.clear();
    }
  },
});

// 仅在真实画布就绪后读取。
async function load() {
  if (!preview.value || document.hidden) return;
  try {
    await viewer.open(preview.value);
  } catch (error) {
    const message = personnelMessage(error, 'failed');
    if (message) notification.error({ message });
  }
}

// 事件中的地址随原生节点创建，避免旧文档回执串到新文档。
async function loaded(event: Event) {
  const element = event.currentTarget as HTMLObjectElement;
  try {
    await viewer.loaded(element.data);
  } catch (error) {
    const message = personnelMessage(error, 'failed');
    if (message) notification.error({ message });
  }
}

// 无法加载时保留重新查看入口。
function failed(event: Event) {
  if ((event.currentTarget as HTMLObjectElement).data === pdf.value)
    viewer.clear();
}

// 放大时退出键和手机返回键只缩小照片，不连外面的弹窗一起关。
function shrink(event: KeyboardEvent) {
  if (!expanded.value) return;
  event.stopPropagation();
  expanded.value = false;
}

// 隐藏后需用户重新查看。
function close() {
  expanded.value = false;
  viewer.clear();
  if (!props.inline) modal.close();
}
onPersonnelClear(close);
watch(visible, (value) => {
  if (!value) expanded.value = false;
});
onMounted(() => {
  if (props.inline) void load();
});
defineExpose({ close });
</script>

<template>
  <figure
    v-if="inline"
    class="border-border bg-card m-0 overflow-hidden rounded-lg border"
    :class="{
      'photo-large fixed inset-6 z-[1100] flex flex-col shadow-xl': expanded,
    }"
    :data-back-layer="expanded ? '' : undefined"
    @keydown.esc="shrink"
  >
    <object
      v-if="pdf"
      :key="pdf"
      :data="pdf"
      :aria-label="label"
      class="h-[60vh] min-h-0 w-full flex-1"
      type="application/pdf"
      @load="loaded"
      @error="failed"
    ></object>
    <!-- 放大后照片比屏幕宽时，只在这一框里滑动。 -->
    <div v-show="visible && !pdf" class="min-h-0 flex-1 overflow-auto">
      <canvas
        ref="preview"
        :aria-label="label"
        class="block w-full object-contain"
        :class="{ 'h-full': expanded }"
      ></canvas>
    </div>
    <figcaption class="flex items-center justify-between px-3 py-1">
      {{ label }}
      <a-button v-if="visible" type="link" @click="expanded = !expanded">
        {{ $t(expanded ? 'personnel.reduce' : 'personnel.enlarge') }}
      </a-button>
      <a-button v-else type="link" @click="load">
        {{ $t('personnel.view') }}
      </a-button>
    </figcaption>
  </figure>
  <!-- 详情仅显示当前获准的照片名称。 -->
  <template v-else>
    <a-button type="link" @click="modal.open()">{{ label }}</a-button>
    <Modal :title="label" class="w-[min(90vw,960px)]">
      <object
        v-if="pdf"
        :key="pdf"
        :data="pdf"
        :aria-label="label"
        class="h-[60vh] min-h-0 w-full flex-1"
        type="application/pdf"
        @load="loaded"
        @error="failed"
      ></object>
      <!-- 放大只改变显示宽度，沿用本次回执绑定的画布。 -->
      <div v-show="!pdf" class="max-h-[75vh] overflow-auto">
        <canvas
          ref="preview"
          :aria-label="label"
          :class="
            expanded
              ? 'w-[200%] max-w-none'
              : 'max-h-[75vh] w-full object-contain'
          "
        ></canvas>
      </div>
      <a-button
        v-if="visible && !pdf"
        type="link"
        :aria-pressed="expanded"
        @click="expanded = !expanded"
      >
        {{ $t(expanded ? 'personnel.reduce' : 'personnel.enlarge') }}
      </a-button>
      <a-button v-if="!visible" type="link" @click="load">
        {{ $t('personnel.view') }}
      </a-button>
    </Modal>
  </template>
</template>

<style scoped>
/* 手机页面不能双指放大。占满整屏，照片再放大一倍，证件上的字才看得清。 */
@media (width <= 760px) {
  .photo-large {
    inset: 0;
    padding-bottom: env(safe-area-inset-bottom);
    border-radius: 0;
  }

  .photo-large canvas {
    width: 200%;
    max-width: none;
    height: auto;
  }
}
</style>
