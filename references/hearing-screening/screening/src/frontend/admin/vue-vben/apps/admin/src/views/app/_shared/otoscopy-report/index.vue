<script setup lang="ts">
import type {
  screeningservicev1_OtoscopyImage,
  screeningservicev1_OtoscopyReport,
} from '#/api';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import {
  groupOtoscopyImages,
  hasOtoscopyContent,
  otoscopyImageTime,
  otoscopyText,
} from './model';

interface Props {
  compact?: boolean;
  reports: screeningservicev1_OtoscopyReport[];
}

const props = defineProps<Props>();

/** 报告与侧别分组只计算一次，模板不重复执行分组规则。 */
const reportViews = computed(() =>
  props.reports
    .filter((report) => hasOtoscopyContent(report))
    .map((report) => ({
      groups: groupOtoscopyImages(report.images),
      report,
    })),
);

/** 稳定关联图片与所属设备文件，避免仅用数组序号冲突。 */
function imageKey(
  image: screeningservicev1_OtoscopyImage,
  index: number,
): string {
  return [
    image.deviceFileId ?? 0,
    image.side ?? 'unknown',
    image.capturedAt ?? image.actionTime ?? '',
    index,
  ].join(':');
}
</script>

<template>
  <div class="otoscopy-reports">
    <section
      v-for="({ report, groups }, reportIndex) in reportViews"
      :key="`${report.deviceFileId ?? 0}:${reportIndex}`"
      class="otoscopy-report"
    >
      <div
        v-if="!compact && otoscopyText(report.fileName)"
        class="otoscopy-report__file"
      >
        {{
          $t('page.report.otoscopy.fileTitle', {
            name: otoscopyText(report.fileName),
          })
        }}
      </div>

      <div
        v-if="otoscopyText(report.reportComment)"
        class="otoscopy-report__comment"
      >
        <div class="otoscopy-report__label">
          {{ $t('page.report.otoscopy.reportComment') }}
        </div>
        <div class="whitespace-pre-wrap">
          {{ otoscopyText(report.reportComment) }}
        </div>
      </div>

      <div
        v-if="groups.left.length > 0 || groups.right.length > 0"
        class="otoscopy-report__grid"
      >
        <section class="otoscopy-report__ear">
          <h4 class="otoscopy-report__ear-title">
            {{ $t('page.report.otoscopy.leftEar') }}
          </h4>
          <article
            v-for="(image, imageIndex) in groups.left"
            :key="imageKey(image, imageIndex)"
            class="otoscopy-report__image-group"
          >
            <div class="otoscopy-report__image">
              <a-image :src="image.dataUri" />
            </div>
            <div v-if="otoscopyImageTime(image)" class="otoscopy-report__time">
              {{ otoscopyImageTime(image) }}
            </div>
            <div
              v-if="otoscopyText(image.comment)"
              class="otoscopy-report__caption"
            >
              {{ otoscopyText(image.comment) }}
            </div>
          </article>
        </section>

        <section class="otoscopy-report__ear">
          <h4 class="otoscopy-report__ear-title">
            {{ $t('page.report.otoscopy.rightEar') }}
          </h4>
          <article
            v-for="(image, imageIndex) in groups.right"
            :key="imageKey(image, imageIndex)"
            class="otoscopy-report__image-group"
          >
            <div class="otoscopy-report__image">
              <a-image :src="image.dataUri" />
            </div>
            <div v-if="otoscopyImageTime(image)" class="otoscopy-report__time">
              {{ otoscopyImageTime(image) }}
            </div>
            <div
              v-if="otoscopyText(image.comment)"
              class="otoscopy-report__caption"
            >
              {{ otoscopyText(image.comment) }}
            </div>
          </article>
        </section>
      </div>

      <section
        v-if="groups.unknown.length > 0"
        class="otoscopy-report__unknown"
      >
        <h4 class="otoscopy-report__ear-title">
          {{ $t('page.report.otoscopy.unknownSide') }}
        </h4>
        <div class="otoscopy-report__unknown-grid">
          <article
            v-for="(image, imageIndex) in groups.unknown"
            :key="imageKey(image, imageIndex)"
            class="otoscopy-report__image-group"
          >
            <div class="otoscopy-report__image">
              <a-image :src="image.dataUri" />
            </div>
            <div v-if="otoscopyImageTime(image)" class="otoscopy-report__time">
              {{ otoscopyImageTime(image) }}
            </div>
            <div
              v-if="otoscopyText(image.comment)"
              class="otoscopy-report__caption"
            >
              {{ otoscopyText(image.comment) }}
            </div>
          </article>
        </div>
      </section>
    </section>
  </div>
</template>

<style scoped>
.otoscopy-reports {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.otoscopy-report {
  min-width: 0;
}

.otoscopy-report__file {
  margin-bottom: 8px;
  font-size: 14px;
  font-weight: 600;
}

.otoscopy-report__comment {
  margin-bottom: 12px;
  padding: 10px 12px;
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
  background: hsl(var(--muted) / 30%);
  line-height: 1.65;
}

.otoscopy-report__label {
  margin-bottom: 2px;
  color: hsl(var(--muted-foreground));
  font-size: 12px;
}

.otoscopy-report__grid,
.otoscopy-report__unknown-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
}

.otoscopy-report__ear {
  min-width: 0;
}

.otoscopy-report__ear-title {
  margin: 0 0 10px;
  padding: 6px 10px;
  border-radius: 4px;
  background: hsl(var(--muted));
  font-size: 14px;
  font-weight: 600;
  text-align: center;
}

.otoscopy-report__image-group {
  margin-bottom: 14px;
  break-inside: avoid;
  page-break-inside: avoid;
}

.otoscopy-report__image {
  display: flex;
  min-height: 160px;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  border-radius: 6px;
  background: hsl(var(--muted) / 35%);
}

.otoscopy-report__image :deep(.ant-image) {
  width: 100%;
  text-align: center;
}

.otoscopy-report__image :deep(.ant-image-img) {
  width: 100%;
  max-height: 360px;
  object-fit: contain;
}

.otoscopy-report__time {
  margin-top: 6px;
  color: hsl(var(--muted-foreground));
  font-size: 12px;
}

.otoscopy-report__caption {
  margin-top: 4px;
  padding-bottom: 6px;
  border-bottom: 1px solid hsl(var(--border));
  line-height: 1.55;
  white-space: pre-wrap;
}

.otoscopy-report__unknown {
  margin-top: 4px;
}

@media (max-width: 640px) {
  .otoscopy-report__grid,
  .otoscopy-report__unknown-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media print {
  .otoscopy-report__image-group {
    break-inside: avoid;
    page-break-inside: avoid;
  }
}
</style>
