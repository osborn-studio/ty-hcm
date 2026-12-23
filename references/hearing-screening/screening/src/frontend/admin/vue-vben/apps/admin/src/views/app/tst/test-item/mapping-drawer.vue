<script lang="ts" setup>
import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { usePreviewMapping, useUpdateTestItem } from '#/api';
import { RequestClient } from '#/transport/rest';

import { bizErrMsg } from '../utils';

const { mutateAsync: updateTestItem } = useUpdateTestItem();
const { mutateAsync: previewMapping } = usePreviewMapping();

// 抽屉传入数据（row = 当前条目）
const data = ref();

// 强类型指标 → 合法取值键注册表（契约 §5，与后端 otoxml.TypedMetricValueKeys 同源）
const METRIC_VALUE_KEYS: Record<string, string[]> = {
  toneThr: ['thresholdDb'],
  tympanograms: [
    'tympType',
    'twDaPa',
    'staticAdmittanceMmho',
    'tppDaPa',
    'ecvMl',
    'probeToneFrequencyHz',
    'startDaPa',
    'stopDaPa',
    'sweepSpeed',
  ],
  dpGrams: ['result'],
  teOaeCurves: ['accepted', 'rejected'],
};

// 取值键的格式适用性备注：跨格式不通用的键在下拉里直接标注，避免配出取不到数的映射
const VALUE_KEY_NOTES: Record<string, string> = {
  twDaPa: $t('page.tst.mapping.valueKeyNote.twDaPa'),
};

// 命名空间前缀候选（真机实测格式优先；仍允许自由输入其它格式）
const NS_PREFIX_CANDIDATES = [
  'aud200',
  'admittance',
  'impedance100',
  'dpgram',
  'teoae',
  'rem200',
];

const nsPrefixOptions = computed(() =>
  NS_PREFIX_CANDIDATES.map((p) => ({
    label: $t(`page.tst.mapping.nsPrefixOption.${p}`),
    value: p,
  })),
);

const metricOptions = computed(() =>
  Object.keys(METRIC_VALUE_KEYS).map((m) => ({ label: m, value: m })),
);

// 当前 source / metric（驱动分支显隐与 valueKey 级联）
const currentSource = ref<string>('TYPED');
const currentMetric = ref<string>('toneThr');

// valueKey 选项随 metric 级联；带备注的键在标签上标注适用格式
const valueKeyOptions = computed(() =>
  (METRIC_VALUE_KEYS[currentMetric.value] ?? []).map((k) => ({
    label: VALUE_KEY_NOTES[k] ? `${k}（${VALUE_KEY_NOTES[k]}）` : k,
    value: k,
  })),
);

// 条目侧别 → 映射 side（NONE 时缺省）
const itemSide = computed<string>(() => {
  const s = data.value?.row?.side;
  if (s === 'LEFT') return 'left';
  if (s === 'RIGHT') return 'right';
  return '';
});
// 是否 TEXT 条目（RAW 仅允许 TEXT）
const isTextItem = computed(() => data.value?.row?.dataType === 'TEXT');

const getTitle = computed(
  () => `${$t('page.tst.mapping.title')} - ${data.value?.row?.name ?? ''}`,
);

// source 选项（RAW 仅 TEXT 条目）
const sourceOptions = computed(() => {
  const base = [
    { label: 'TYPED', value: 'TYPED' },
    { label: 'GENERIC', value: 'GENERIC' },
  ];
  if (isTextItem.value) base.push({ label: 'RAW', value: 'RAW' });
  return base;
});

const [ConfigForm, configFormApi] = useVbenForm({
  showDefaultActions: false,
  wrapperClass: 'grid-cols-1',
  commonConfig: { componentProps: { class: 'w-full' } },
  schema: [
    {
      component: 'AutoComplete',
      fieldName: 'nsPrefix',
      label: $t('page.tst.mapping.nsPrefix'),
      help: $t('page.tst.mapping.nsPrefixTip'),
      componentProps: {
        // 候选为真机实测格式；filterOption 保留自由输入（协议其它格式不在候选内）
        options: nsPrefixOptions,
        placeholder: 'aud200 / admittance',
        allowClear: true,
        filterOption: (input: string, option: any) =>
          String(option?.value ?? '')
            .toLowerCase()
            .includes(String(input).toLowerCase()),
      },
    },
    {
      component: 'RadioGroup',
      fieldName: 'source',
      label: $t('page.tst.mapping.source'),
      defaultValue: 'TYPED',
      componentProps: {
        optionType: 'button',
        buttonStyle: 'solid',
        options: sourceOptions,
        onChange: (e: any) => (currentSource.value = e?.target?.value ?? e),
      },
    },
    // TYPED 结构化
    {
      component: 'Select',
      fieldName: 'metric',
      label: $t('page.tst.mapping.metric'),
      defaultValue: 'toneThr',
      componentProps: {
        options: metricOptions,
        onChange: (val: string) => (currentMetric.value = val),
      },
      dependencies: {
        show: () => currentSource.value === 'TYPED',
        triggerFields: ['source'],
      },
    },
    {
      component: 'Select',
      fieldName: 'valueKey',
      label: $t('page.tst.mapping.valueKey'),
      componentProps: { options: valueKeyOptions },
      dependencies: {
        show: () => currentSource.value === 'TYPED',
        triggerFields: ['source', 'metric'],
      },
    },
    {
      component: 'InputNumber',
      fieldName: 'freqHz',
      label: $t('page.tst.mapping.freqHz'),
      componentProps: { min: 1, class: 'w-full' },
      dependencies: {
        show: () =>
          currentSource.value === 'TYPED' && currentMetric.value === 'toneThr',
        triggerFields: ['source', 'metric'],
      },
    },
    // GENERIC / RAW 高级 JSON
    {
      component: 'Textarea',
      fieldName: 'advancedJson',
      label: $t('page.tst.mapping.advancedJson'),
      componentProps: {
        rows: 6,
        placeholder:
          'GENERIC: {"path":"...","attr":"...","transform":"DB10"}\nRAW: 可留空',
      },
      dependencies: {
        show: () => currentSource.value !== 'TYPED',
        triggerFields: ['source'],
      },
    },
  ],
});

// 组装 xmlMapping JSON 串
function assembleMapping(v: Record<string, any>): string {
  const nsPrefix = String(v.nsPrefix ?? '').trim();
  const source = v.source ?? 'TYPED';
  const base: Record<string, any> = { nsPrefix, source };
  switch (source) {
    case 'GENERIC': {
      // 高级 JSON = generic 对象
      base.generic = JSON.parse(v.advancedJson ?? '{}');

      break;
    }
    case 'RAW': {
      // RAW 可选 generic（存在则透传）
      const raw = String(v.advancedJson ?? '').trim();
      if (raw) base.generic = JSON.parse(raw);

      break;
    }
    case 'TYPED': {
      const typed: Record<string, any> = {
        metric: v.metric,
        valueKey: v.valueKey,
      };
      // side 与条目一致（NONE 缺省）
      if (itemSide.value) typed.side = itemSide.value;
      // 听阈固定气导 + 频点
      if (v.metric === 'toneThr') {
        typed.conduction = 'air';
        typed.selector = { freqHz: Number(v.freqHz) };
      }
      base.typed = typed;

      break;
    }
    // No default
  }
  return JSON.stringify(base);
}

// 保存映射
async function handleSaveMapping() {
  const validate = await configFormApi.validate();
  if (!validate.valid) return;
  const v = await configFormApi.getValues();
  let mapping: string;
  try {
    mapping = assembleMapping(v);
  } catch {
    notification.error({ message: '高级 JSON 格式非法' });
    return;
  }
  try {
    await updateTestItem({
      id: data.value.row.id,
      values: { xmlMapping: mapping },
    });
    notification.success({ message: $t('ui.notification.update_success') });
  } catch (error) {
    notification.error({
      message: bizErrMsg(error, $t('ui.notification.update_failed')),
    });
  }
}

// ===== 预览 =====
const deviceFileId = ref<number>();
const previewLoading = ref(false);
const previewResults = ref<any[]>([]);
const fileSummary = ref<any>();

// 上传样例文件（multipart 直传，返回 objectName 作 fileUrl）
async function uploadSample(file: File): Promise<string> {
  const resp: any = await RequestClient.getInstance().upload(
    'admin/v1/file/upload',
    {
      file,
      storageObject: JSON.stringify({ fileDirectory: 'tst' }),
      sourceFileName: file.name,
      mime: file.type || 'application/xml',
      size: file.size,
      method: 'post',
    },
  );
  return resp?.objectName ?? '';
}

// 执行预览（fileUrl 优先，其次 deviceFileId）
async function runPreview(sample: { deviceFileId?: number; fileUrl?: string }) {
  previewLoading.value = true;
  try {
    const resp: any = await previewMapping({
      sample,
      itemIds: [data.value.row.id],
    });
    previewResults.value = resp?.results ?? [];
    fileSummary.value = resp?.fileSummary;
  } catch (error) {
    notification.error({
      message: bizErrMsg(error, $t('page.tst.preview.error')),
    });
  } finally {
    previewLoading.value = false;
  }
}

// 上传样例并预览
async function handleUploadPreview(opt: any) {
  const { file, onSuccess, onError } = opt;
  try {
    const url = await uploadSample(file);
    if (!url) throw new Error('upload missing objectName');
    onSuccess?.({}, file);
    await runPreview({ fileUrl: url });
  } catch (error) {
    onError?.(error, file);
    notification.error({ message: $t('ui.notification.upload_failed') });
  }
}

// 按 deviceFileId 预览
async function handleDevicePreview() {
  if (!deviceFileId.value) {
    notification.warning({ message: $t('page.tst.preview.deviceFileId') });
    return;
  }
  await runPreview({ deviceFileId: deviceFileId.value });
}

const [Drawer, drawerApi] = useVbenDrawer({
  onOpenChange(isOpen: boolean) {
    if (!isOpen) return;
    data.value = drawerApi.getData<Record<string, any>>();
    previewResults.value = [];
    fileSummary.value = undefined;
    deviceFileId.value = undefined;
    // 解析已存映射回填
    const raw = data.value?.row?.xmlMapping;
    let parsed: any = {};
    try {
      parsed = raw ? JSON.parse(raw) : {};
    } catch {
      parsed = {};
    }
    currentSource.value = parsed.source ?? 'TYPED';
    currentMetric.value = parsed.typed?.metric ?? 'toneThr';
    configFormApi.setValues({
      nsPrefix: parsed.nsPrefix ?? '',
      source: parsed.source ?? 'TYPED',
      metric: parsed.typed?.metric ?? 'toneThr',
      valueKey: parsed.typed?.valueKey ?? '',
      freqHz: parsed.typed?.selector?.freqHz,
      advancedJson: parsed.generic
        ? JSON.stringify(parsed.generic, null, 2)
        : '',
    });
  },
});
</script>

<template>
  <Drawer :title="getTitle" class="w-full max-w-[760px]">
    <a-alert
      v-if="data?.row?.entryMode !== 'DEVICE'"
      type="warning"
      :message="$t('page.tst.mapping.onlyDeviceTip')"
      class="mb-3"
    />
    <ConfigForm />
    <div class="mb-4 pl-[108px]">
      <a-button type="primary" @click="handleSaveMapping">
        {{ $t('ui.button.save') }}
      </a-button>
    </div>

    <a-divider>{{ $t('page.tst.preview.title') }}</a-divider>
    <!-- 预览：上传样例 或 deviceFileId -->
    <div class="mb-3 flex items-center gap-2">
      <a-upload
        :multiple="false"
        :show-upload-list="false"
        :custom-request="handleUploadPreview"
        accept=".xml,.gnd"
      >
        <a-button>{{ $t('page.tst.preview.uploadSample') }}</a-button>
      </a-upload>
      <a-input-number
        v-model:value="deviceFileId"
        :placeholder="$t('page.tst.preview.deviceFileId')"
        class="w-40"
      />
      <a-button :loading="previewLoading" @click="handleDevicePreview">
        {{ $t('page.tst.preview.run') }}
      </a-button>
    </div>
    <!-- 预览结果 -->
    <div v-if="fileSummary" class="mb-2 text-xs text-gray-500">
      {{ $t('page.tst.preview.actionCount') }}: {{ fileSummary.actionCount }} ·
      {{ $t('page.tst.preview.namespaces') }}:
      {{ (fileSummary.namespaces || []).join(', ') }}
    </div>
    <div
      v-for="r in previewResults"
      :key="r.itemId"
      class="mb-2 rounded border border-solid border-gray-200 p-2 text-sm"
    >
      <div class="flex items-center gap-2">
        <a-tag :color="r.hit ? '#52C41A' : '#C9CDD4'">
          {{ r.hit ? $t('page.tst.preview.hit') : '未命中' }}
        </a-tag>
        <span class="font-medium">{{ r.itemCode }}</span>
        <span v-if="r.hit">
          {{ $t('page.tst.preview.value') }}: {{ r.value }} {{ r.unit }}
        </span>
      </div>
      <div v-if="r.matchedPath" class="mt-1 text-xs text-gray-500">
        {{ $t('page.tst.preview.matchedPath') }}: {{ r.matchedPath }}
      </div>
      <div v-if="r.error" class="mt-1 text-xs text-orange-500">
        {{ r.error }}
      </div>
    </div>
  </Drawer>
</template>
