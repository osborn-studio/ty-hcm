<script lang="ts" setup>
import type { questionnaireservicev1_ProblemOption as ProblemOption } from '#/api';

import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  enableBoolList,
  fetchListProblemTags,
  PaginationQuery,
  questionTypeList,
  useCreateProblem,
  useUpdateProblem,
} from '#/api';
import { RequestClient } from '#/transport/rest';
import { deepClone } from '#/utils';

// 创建/更新 hook（裸 values 契约：create 传 values、update 传 { id, values }）
const { mutateAsync: createProblem } = useCreateProblem();
const { mutateAsync: updateProblem } = useUpdateProblem();

// 抽屉传入数据
const data = ref();

// 锚定只读：被任一问卷引用后 title/questionType/options 不可改
// 注：当前 ProblemDetailResponse 暂无 referenced 标志，默认 false；预留接线，后端补字段后即生效
const anchored = ref(false);

// 当前题型（驱动编辑器区段显隐；与表单 questionType 双向同步）
const currentType = ref<string>('SINGLE');

// 选项（仅 SINGLE/MULTIPLE）—— 追加 _k 仅作表格行 key，保存时剔除
type EditOption = { _k: number } & ProblemOption;
let optSeq = 0;
const options = ref<EditOption[]>([]);

// 复合子字段行（仅 COMPOSITE）—— _k 为表格行 key，保存时剔除；select 子字段携带 options
type EditFieldOption = { _ok: number; label: string; value: string };
type EditField = {
  _k: number;
  key: string;
  name: string;
  type: string;
  options: EditFieldOption[];
};
let fieldSeq = 0;
let fieldOptSeq = 0;
const compositeFields = ref<EditField[]>([]);

// IMAGE：扁平 url 数组；COMPOSITE：[{ fieldKey, urls:[] }]
const referenceFileUrls = ref<string[]>([]);
const compositeFiles = ref<{ fieldKey: string; urls: string[] }[]>([]);

// 多选聚合策略（走 i18n，禁硬编码中文）
const multiSelectAggOptions = computed(() => [
  { value: 'sum', label: $t('page.que.problem.multiSelectAggSum') },
  { value: 'max', label: $t('page.que.problem.multiSelectAggMax') },
  { value: 'avg', label: $t('page.que.problem.multiSelectAggAvg') },
]);

// 复合子字段类型
const fieldTypeOptions = computed(() => [
  { value: 'select', label: $t('page.que.problem.fieldTypeSelect') },
  { value: 'text', label: $t('page.que.problem.fieldTypeText') },
  { value: 'image', label: $t('page.que.problem.fieldTypeImage') },
]);

// 选项计分二值（是=1/否=0；用 Select 避免 Switch 滑动控件）
const scoreOptions = computed(() => [
  { label: $t('ui.button.yes'), value: 1 },
  { label: $t('ui.button.no'), value: 0 },
]);

const getTitle = computed(() =>
  data.value?.create
    ? $t('ui.modal.create', { moduleName: $t('page.que.problem.moduleName') })
    : $t('ui.modal.update', { moduleName: $t('page.que.problem.moduleName') }),
);

// 编辑器区段显隐（与表单 questionType 同步）
const isChoice = computed(
  () => currentType.value === 'SINGLE' || currentType.value === 'MULTIPLE',
);
const isImage = computed(() => currentType.value === 'IMAGE');
const isComposite = computed(() => currentType.value === 'COMPOSITE');

// 复合字段中的图片子字段（用于分字段上传渲染）
const imageFields = computed(() =>
  compositeFields.value.filter((f) => f.type === 'image'),
);

// 复合字段中的下拉子字段（用于分字段 options 编辑渲染）
const selectFields = computed(() =>
  compositeFields.value.filter((f) => f.type === 'select'),
);

// 选项表格列
const optionColumns = computed(() => [
  { title: $t('page.que.problem.optionLabel'), dataIndex: 'label' },
  { title: $t('page.que.problem.optionValue'), dataIndex: 'value', width: 160 },
  { title: $t('page.que.problem.optionScore'), dataIndex: 'score', width: 90 },
  { title: $t('ui.table.action'), dataIndex: 'action', width: 70 },
]);

// 复合字段表格列
const fieldColumns = computed(() => [
  { title: $t('page.que.problem.fieldKey'), dataIndex: 'key' },
  { title: $t('page.que.problem.fieldName'), dataIndex: 'name' },
  { title: $t('page.que.problem.fieldType'), dataIndex: 'type', width: 140 },
  { title: $t('ui.table.action'), dataIndex: 'action', width: 70 },
]);

// 各题型的默认 config（切换题型或新建时初始化，保证 scoring 子对象存在）
function defaultConfigForType(type: string): Record<string, any> {
  switch (type) {
    case 'COMPOSITE': {
      return { fields: [], scoring: { enabled: false } };
    }
    case 'IMAGE': {
      return {
        maxCount: 3,
        maxSizeMB: 5,
        accept: 'image/*',
        scoring: { enabled: false },
      };
    }
    case 'MULTIPLE': {
      return {
        minSelect: 1,
        maxSelect: 3,
        scoring: { enabled: true, weight: 1, multiSelectAgg: 'sum' },
      };
    }
    case 'SINGLE': {
      // PRD §5.4 SINGLE 允许 maxSelect 恒 1
      return { maxSelect: 1, scoring: { enabled: true, weight: 1 } };
    }
    case 'TEXT': {
      return {
        minLen: 0,
        maxLen: 200,
        placeholder: '',
        scoring: { enabled: false },
      };
    }
    default: {
      return {};
    }
  }
}

// 按 dotted fieldName 逐字段写 config，绕开 setValues 对 object 值不可靠的深度合并
// （form-api setValues 源码注释自述：合并算法不支持 object 类型值，嵌套 config 会丢值）
async function applyConfigValues(cfg: Record<string, any>) {
  await baseFormApi.setFieldValue(
    'config.scoring.enabled',
    cfg.scoring?.enabled ?? false,
  );
  await baseFormApi.setFieldValue(
    'config.scoring.weight',
    cfg.scoring?.weight ?? 0,
  );
  await baseFormApi.setFieldValue(
    'config.scoring.multiSelectAgg',
    cfg.scoring?.multiSelectAgg ?? 'sum',
  );
  await baseFormApi.setFieldValue('config.minSelect', cfg.minSelect ?? 0);
  await baseFormApi.setFieldValue('config.maxSelect', cfg.maxSelect ?? 0);
  await baseFormApi.setFieldValue('config.minLen', cfg.minLen ?? 0);
  await baseFormApi.setFieldValue('config.maxLen', cfg.maxLen ?? 0);
  await baseFormApi.setFieldValue('config.placeholder', cfg.placeholder ?? '');
  await baseFormApi.setFieldValue('config.maxCount', cfg.maxCount ?? 0);
  await baseFormApi.setFieldValue('config.maxSizeMB', cfg.maxSizeMB ?? 0);
}

// 表单 config 字段全集复位（避免题型切换后无关字段残留）
function resetConfigFields(type: string) {
  return applyConfigValues(defaultConfigForType(type));
}

function newOption(): EditOption {
  return { label: '', value: '', score: 0, _k: ++optSeq };
}

function addOption() {
  if (anchored.value) return;
  options.value = [...options.value, newOption()];
}

function removeOption(index: number) {
  if (anchored.value) return;
  options.value = options.value.filter((_, i) => i !== index);
}

function addField() {
  compositeFields.value = [
    ...compositeFields.value,
    { key: '', name: '', type: 'text', options: [], _k: ++fieldSeq },
  ];
}

// select 子字段下拉项增删（options 落 config.fields[].options）
function addFieldOption(field: EditField) {
  field.options = [
    ...(field.options ?? []),
    { label: '', value: '', _ok: ++fieldOptSeq },
  ];
}

function removeFieldOption(field: EditField, index: number) {
  field.options = (field.options ?? []).filter((_, i) => i !== index);
}

function removeField(index: number) {
  compositeFields.value = compositeFields.value.filter((_, i) => i !== index);
}

// 题型切换：同步 currentType、重置结构化配置（仅用户主动切换触发，setValues 不触发 onChange）
async function onQuestionTypeChange(type: string) {
  currentType.value = type;
  await resetConfigFields(type);
  referenceFileUrls.value = [];
  compositeFiles.value = [];
  compositeFields.value = [];
  if (!(type === 'SINGLE' || type === 'MULTIPLE')) {
    options.value = [];
  } else if (options.value.length === 0) {
    options.value = [newOption()];
  }
}

// 图片直传（FileTransferService 直传分支，响应体 objectName = 下载 URL）
async function uploadToMinio(file: File): Promise<string> {
  const storageObject = JSON.stringify({
    bucketName: 'images',
    fileDirectory: 'que',
  });
  const resp: any = await RequestClient.getInstance().upload(
    'admin/v1/file/upload',
    {
      file,
      storageObject,
      sourceFileName: file.name,
      mime: file.type,
      size: file.size,
      method: 'post',
    },
  );
  const url = resp?.objectName ?? '';
  if (!url) throw new Error('upload response missing objectName');
  return url;
}

// 上传前校验：数量与体积上限（缺省兜底）
function checkImageLimits(
  currentCount: number,
  file: File,
  maxCount: number,
  maxSizeMB: number,
): boolean {
  if (currentCount >= (maxCount || 9)) {
    notification.warning({
      message: $t('page.que.problem.tip.maxCountExceed'),
    });
    return false;
  }
  if (file.size > (maxSizeMB || 10) * 1024 * 1024) {
    notification.warning({ message: $t('page.que.problem.tip.maxSizeExceed') });
    return false;
  }
  return true;
}

// 读取当前表单中 IMAGE 相关上限（供上传校验）
async function readImageLimits() {
  const values: any = await baseFormApi.getValues();
  return {
    maxCount: values?.config?.maxCount ?? 9,
    maxSizeMB: values?.config?.maxSizeMB ?? 10,
  };
}

// IMAGE 上传 custom-request
async function handleImageUpload(opt: any) {
  const { file, onSuccess, onError } = opt;
  const { maxCount, maxSizeMB } = await readImageLimits();
  if (!checkImageLimits(referenceFileUrls.value.length, file, maxCount, maxSizeMB))
    return;
  try {
    const url = await uploadToMinio(file);
    referenceFileUrls.value = [...referenceFileUrls.value, url];
    onSuccess?.({}, file);
    notification.success({ message: $t('ui.notification.upload_success') });
  } catch (error) {
    onError?.(error, file);
    notification.error({ message: $t('ui.notification.upload_failed') });
  }
}

// COMPOSITE 分字段上传 custom-request
async function handleCompositeUpload(fieldKey: string, opt: any) {
  const { file, onSuccess, onError } = opt;
  const { maxCount, maxSizeMB } = await readImageLimits();
  const currentCount = urlsOfField(fieldKey).length;
  if (!checkImageLimits(currentCount, file, maxCount, maxSizeMB)) return;
  try {
    const url = await uploadToMinio(file);
    const existing = compositeFiles.value.find((f) => f.fieldKey === fieldKey);
    if (existing) {
      existing.urls = [...existing.urls, url];
    } else {
      compositeFiles.value = [
        ...compositeFiles.value,
        { fieldKey, urls: [url] },
      ];
    }
    onSuccess?.({}, file);
    notification.success({ message: $t('ui.notification.upload_success') });
  } catch (error) {
    onError?.(error, file);
    notification.error({ message: $t('ui.notification.upload_failed') });
  }
}

function removeImage(index: number) {
  referenceFileUrls.value = referenceFileUrls.value.filter(
    (_, i) => i !== index,
  );
}

function removeCompositeUrl(fieldKey: string, index: number) {
  const target = compositeFiles.value.find((f) => f.fieldKey === fieldKey);
  if (!target) return;
  target.urls = target.urls.filter((_, i) => i !== index);
}

function urlsOfField(fieldKey: string): string[] {
  return compositeFiles.value.find((f) => f.fieldKey === fieldKey)?.urls ?? [];
}

function safeParse<T>(raw: any, fallback: T): T {
  if (!raw) return fallback;
  try {
    return JSON.parse(raw) as T;
  } catch {
    return fallback;
  }
}

// 仅保留当前题型 canonical config 键，杜绝题型切换后无关字段残留进 payload
function buildConfig(
  qt: string,
  formConfig: Record<string, any> | undefined,
): Record<string, any> {
  const defaults = defaultConfigForType(qt);
  const fc = formConfig ?? {};
  const result: Record<string, any> = { ...defaults };

  if (defaults.scoring) {
    result.scoring = { ...defaults.scoring };
    const ds = defaults.scoring;
    if (fc.scoring) {
      if ('enabled' in ds && 'enabled' in fc.scoring)
        result.scoring.enabled = fc.scoring.enabled;
      if ('weight' in ds && 'weight' in fc.scoring)
        result.scoring.weight = fc.scoring.weight;
      if ('multiSelectAgg' in ds && 'multiSelectAgg' in fc.scoring)
        result.scoring.multiSelectAgg = fc.scoring.multiSelectAgg;
    }
  }
  for (const k of [
    'minSelect',
    'maxSelect',
    'minLen',
    'maxLen',
    'placeholder',
    'maxCount',
    'maxSizeMB',
  ]) {
    if (k in defaults && k in fc) result[k] = fc[k];
  }
  return result;
}

// 单一表单：标量字段 + 按题型条件渲染的 config 字段（布尔项用 RadioGroup 按钮样式，对齐其他页面）
const [BaseForm, baseFormApi] = useVbenForm({
  showDefaultActions: false,
  // 单列布局：标签列(100px 右对齐)+控件列统一对齐
  wrapperClass: 'grid-cols-1',
  commonConfig: { componentProps: { class: 'w-full' } },
  schema: [
    {
      component: 'Input',
      fieldName: 'title',
      label: $t('page.que.problem.title'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
        maxlength: 200,
      },
      rules: 'required',
    },
    {
      component: 'Select',
      fieldName: 'questionType',
      label: $t('page.que.problem.questionType'),
      defaultValue: 'SINGLE',
      rules: 'selectRequired',
      componentProps: {
        options: questionTypeList,
        placeholder: $t('ui.placeholder.select'),
        showSearch: true,
        allowClear: false,
        filterOption: (input: string, option: any) =>
          option.label.toLowerCase().includes(input.toLowerCase()),
        onChange: (val: string) => onQuestionTypeChange(val),
      },
    },
    {
      component: 'RadioGroup',
      fieldName: 'isEnabled',
      label: $t('page.que.problem.isEnabled'),
      defaultValue: true,
      rules: 'selectRequired',
      componentProps: {
        optionType: 'button',
        buttonStyle: 'solid',
        class: 'flex flex-wrap',
        options: enableBoolList,
      },
    },
    {
      component: 'InputNumber',
      fieldName: 'sortOrder',
      label: $t('page.que.problem.sortOrder'),
      defaultValue: 0,
      componentProps: { min: 0, class: 'w-full' },
    },
    {
      component: 'Textarea',
      fieldName: 'remark',
      label: $t('page.que.problem.remark'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    // 标签多选（QUE-03 打标签）：远程拉启用标签，编辑态回填 tagIds，随 payload 透传
    {
      component: 'ApiSelect',
      fieldName: 'tagIds',
      label: $t('page.que.problem.tags'),
      componentProps: {
        mode: 'multiple',
        allowClear: true,
        showSearch: true,
        api: async () => {
          const result = await fetchListProblemTags(
            new PaginationQuery({ formValues: { is_enabled: 'true' } }),
          );
          return result.items;
        },
        afterFetch: (list: any[]) =>
          list.map((i) => ({ label: i.name, value: i.id })),
        filterOption: (input: string, option: any) =>
          option.label.toLowerCase().includes(input.toLowerCase()),
      },
    },

    // 计分配置（仅 SINGLE / MULTIPLE）
    {
      component: 'RadioGroup',
      fieldName: 'config.scoring.enabled',
      label: $t('page.que.problem.scoringEnabled'),
      defaultValue: true,
      componentProps: {
        optionType: 'button',
        buttonStyle: 'solid',
        class: 'flex flex-wrap',
        options: enableBoolList,
      },
      dependencies: {
        show: (values: any) =>
          values.questionType === 'SINGLE' || values.questionType === 'MULTIPLE',
        triggerFields: ['questionType'],
      },
    },
    {
      component: 'InputNumber',
      fieldName: 'config.scoring.weight',
      label: $t('page.que.problem.weight'),
      defaultValue: 1,
      componentProps: { min: 0, class: 'w-full' },
      dependencies: {
        show: (values: any) =>
          values.questionType === 'SINGLE' || values.questionType === 'MULTIPLE',
        triggerFields: ['questionType'],
      },
    },
    {
      component: 'InputNumber',
      fieldName: 'config.minSelect',
      label: $t('page.que.problem.minSelect'),
      defaultValue: 1,
      componentProps: { min: 0, class: 'w-full' },
      dependencies: {
        show: (values: any) => values.questionType === 'MULTIPLE',
        triggerFields: ['questionType'],
      },
    },
    {
      component: 'InputNumber',
      fieldName: 'config.maxSelect',
      label: $t('page.que.problem.maxSelect'),
      defaultValue: 3,
      componentProps: { min: 0, class: 'w-full' },
      dependencies: {
        show: (values: any) => values.questionType === 'MULTIPLE',
        triggerFields: ['questionType'],
      },
    },
    {
      component: 'Select',
      fieldName: 'config.scoring.multiSelectAgg',
      label: $t('page.que.problem.multiSelectAgg'),
      defaultValue: 'sum',
      componentProps: { options: multiSelectAggOptions },
      dependencies: {
        show: (values: any) => values.questionType === 'MULTIPLE',
        triggerFields: ['questionType'],
      },
    },

    // 文本题配置（仅 TEXT）
    {
      component: 'InputNumber',
      fieldName: 'config.minLen',
      label: $t('page.que.problem.minLen'),
      defaultValue: 0,
      componentProps: { min: 0, max: 2000, class: 'w-full' },
      dependencies: {
        show: (values: any) => values.questionType === 'TEXT',
        triggerFields: ['questionType'],
      },
    },
    {
      component: 'InputNumber',
      fieldName: 'config.maxLen',
      label: $t('page.que.problem.maxLen'),
      defaultValue: 200,
      componentProps: { min: 0, max: 2000, class: 'w-full' },
      dependencies: {
        show: (values: any) => values.questionType === 'TEXT',
        triggerFields: ['questionType'],
      },
    },
    {
      component: 'Input',
      fieldName: 'config.placeholder',
      label: $t('page.que.problem.placeholder'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
      dependencies: {
        show: (values: any) => values.questionType === 'TEXT',
        triggerFields: ['questionType'],
      },
    },

    // 图片题配置（仅 IMAGE）
    {
      component: 'InputNumber',
      fieldName: 'config.maxCount',
      label: $t('page.que.problem.maxCount'),
      defaultValue: 3,
      componentProps: { min: 1, max: 9, class: 'w-full' },
      dependencies: {
        show: (values: any) => values.questionType === 'IMAGE',
        triggerFields: ['questionType'],
      },
    },
    {
      component: 'InputNumber',
      fieldName: 'config.maxSizeMB',
      label: $t('page.que.problem.maxSizeMB'),
      defaultValue: 5,
      componentProps: { min: 1, max: 10, class: 'w-full' },
      dependencies: {
        show: (values: any) => values.questionType === 'IMAGE',
        triggerFields: ['questionType'],
      },
    },
  ],
});

// 组装提交 payload（config/referenceFileUrls 转 JSON 串；剔除内部 _k）
function assemblePayload(
  values: Record<string, any>,
  qt: string,
  choice: boolean,
): Record<string, any> {
  const configPayload = buildConfig(qt, values.config);
  if (qt === 'COMPOSITE') {
    // 仅 select 子字段携带 options（PRD §4.2）；剔除内部 _k/_ok
    configPayload.fields = compositeFields.value.map((f) => {
      const field: Record<string, any> = {
        key: f.key,
        name: f.name,
        type: f.type,
      };
      if (f.type === 'select') {
        field.options = (f.options ?? []).map(({ _ok, ...o }) => ({
          label: o.label,
          value: o.value,
        }));
      }
      return field;
    });
  }

  const assembled: Record<string, any> = {
    title: values.title,
    questionType: qt,
    isEnabled: values.isEnabled ?? true,
    sortOrder: values.sortOrder ?? 0,
    remark: values.remark ?? '',
    config: JSON.stringify(configPayload),
  };

  // 选项计分二值化：是=>1、否=>0；分值放大走 config.scoring.weight（不改 score）
  assembled.options = choice
    ? options.value.map((o) => ({
        label: o.label,
        value: o.value,
        score: Number(o.score) === 1 ? 1 : 0,
      }))
    : [];

  // 标签：随 create/update payload 透传（update 时 tagIds 进 values → makeUpdateMask 自动含 tagIds）
  assembled.tagIds = values.tagIds ?? [];

  if (qt === 'IMAGE') {
    assembled.referenceFileUrls = JSON.stringify(referenceFileUrls.value);
  } else if (qt === 'COMPOSITE') {
    assembled.referenceFileUrls = JSON.stringify(compositeFiles.value);
  }

  return assembled;
}

const [Drawer, drawerApi] = useVbenDrawer({
  onCancel() {
    drawerApi.close();
  },

  async onConfirm() {
    // 标量字段校验
    const validate = await baseFormApi.validate();
    if (!validate.valid) return;

    setLoading(true);

    const values = await baseFormApi.getValues();
    const qt = values.questionType;
    const choice = qt === 'SINGLE' || qt === 'MULTIPLE';

    // 选择题选项校验：label/value 非空、value 正则 ^[a-zA-Z0-9_-]+$、同题唯一（PRD §5.4）
    if (choice && !validateOptions()) {
      setLoading(false);
      return;
    }

    const assembled = assemblePayload(values, qt, choice);

    try {
      // 提交分支：create 裸 values；锚定态 update 只组非锚点字段；普通 update 全量
      if (data.value?.create) {
        await createProblem(assembled);
      } else if (anchored.value) {
        const anchoredPayload = buildAnchoredPayload(assembled, qt);
        await updateProblem({ id: data.value.row.id, values: anchoredPayload });
      } else {
        await updateProblem({ id: data.value.row.id, values: assembled });
      }
      notification.success({
        message: data.value?.create
          ? $t('ui.notification.create_success')
          : $t('ui.notification.update_success'),
      });
    } catch {
      // 后端引用态守卫返回 409 时走统一失败提示
      notification.error({
        message: data.value?.create
          ? $t('ui.notification.create_failed')
          : $t('ui.notification.update_failed'),
      });
    } finally {
      drawerApi.close();
      setLoading(false);
    }
  },

  onOpenChange(isOpen: boolean) {
    if (!isOpen) return;
    openHandler();
  },
});

// 选择题选项校验（label/value 非空、value 正则、同题唯一）
function validateOptions(): boolean {
  const tip = $t('page.que.problem.tip.optionValueRule');
  for (const o of options.value) {
    if (!o.label?.trim() || !o.value?.trim() || !/^[\w-]+$/.test(o.value)) {
      notification.error({ message: tip });
      return false;
    }
  }
  const vals = options.value.map((o) => o.value);
  if (new Set(vals).size !== vals.length) {
    notification.error({ message: tip });
    return false;
  }
  return true;
}

// 锚定态更新 payload：剔除 title/questionType/options 等锚点字段（C12）
function buildAnchoredPayload(
  assembled: Record<string, any>,
  qt: string,
): Record<string, any> {
  const payload: Record<string, any> = {
    isEnabled: assembled.isEnabled,
    sortOrder: assembled.sortOrder,
    remark: assembled.remark,
    config: assembled.config,
  };
  if (qt === 'IMAGE' || qt === 'COMPOSITE') {
    payload.referenceFileUrls = assembled.referenceFileUrls;
  }
  if (assembled.tagIds) payload.tagIds = assembled.tagIds;
  return payload;
}

// 抽屉打开：赋值标量字段、结构化数据、锚定态禁用接线
async function openHandler() {
  data.value = drawerApi.getData<Record<string, any>>();
  const row = data.value?.row;

  // 锚定态（暂无后端 referenced 标志，默认 false）
  anchored.value = !!row?.anchored;

  const qt = row?.questionType ?? 'SINGLE';
  currentType.value = qt;

  // 标量字段赋值（含 tagIds 回填）
  await baseFormApi.setValues({
    title: row?.title ?? '',
    questionType: qt,
    isEnabled: row?.isEnabled ?? true,
    sortOrder: row?.sortOrder ?? 0,
    remark: row?.remark ?? '',
    tagIds: row?.tagIds ?? [],
  });

  // config 字段：默认值与 row.config 合并后，按 dotted fieldName 逐字段写入
  // （setValues 对 object 值的深度合并不可靠，见 form-api 源码注释）
  const defaults = defaultConfigForType(qt);
  const parsed = safeParse<Record<string, any>>(row?.config, {});
  const mergedCfg = {
    ...defaults,
    ...parsed,
    scoring: { ...defaults.scoring, ...parsed.scoring },
  };
  await applyConfigValues(mergedCfg);

  // 锚定只读接线：被引用时禁用题干/题型
  baseFormApi.updateSchema([
    { fieldName: 'title', componentProps: { disabled: anchored.value } },
    { fieldName: 'questionType', componentProps: { disabled: anchored.value } },
  ]);

  // 选项（options 为类型化数组，直接取用并补内部 _k）
  if (row?.options && Array.isArray(row.options)) {
    options.value = deepClone(row.options).map((o: any) => ({
      ...o,
      _k: ++optSeq,
    }));
  } else if (qt === 'SINGLE' || qt === 'MULTIPLE') {
    options.value = [newOption()];
  } else {
    options.value = [];
  }

  // 复合子字段（COMPOSITE：从 config.fields 回填，补 _k）
  compositeFields.value = [];
  if (qt === 'COMPOSITE' && Array.isArray(parsed.fields)) {
    compositeFields.value = parsed.fields.map((f: any) => ({
      key: f.key ?? '',
      name: f.name ?? '',
      type: f.type ?? 'text',
      options: Array.isArray(f.options)
        ? f.options.map((o: any) => ({
            label: o.label ?? '',
            value: o.value ?? '',
            _ok: ++fieldOptSeq,
          }))
        : [],
      _k: ++fieldSeq,
    }));
  }

  // referenceFileUrls（JSON 字符串 -> 按题型结构）
  referenceFileUrls.value = [];
  compositeFiles.value = [];
  const files = safeParse<any>(row?.referenceFileUrls, null);
  if (files) {
    if (qt === 'IMAGE' && Array.isArray(files)) {
      referenceFileUrls.value = files.filter((u) => typeof u === 'string');
    } else if (qt === 'COMPOSITE' && Array.isArray(files)) {
      compositeFiles.value = files;
    }
  }

  setLoading(false);
}

function setLoading(loading: boolean) {
  drawerApi.setState({ confirmLoading: loading });
}
</script>

<template>
  <Drawer :title="getTitle" class="w-full max-w-[860px]">
    <!-- 标量字段 + 按题型条件渲染的 config 字段（schema 驱动） -->
    <BaseForm />

    <!-- 以下动态编辑器为表单同级区段，标签列与表单对齐(100px 右对齐)；
         按钮置于普通 drawer 作用域，避开 vee-validate Field 嵌套，交互可靠 -->

    <!-- 选项编辑器（仅 SINGLE / MULTIPLE） -->
    <div v-if="isChoice" class="flex items-start pb-6">
      <div
        class="mr-2 w-[100px] flex-shrink-0 pt-1 text-right text-sm leading-6"
      >
        {{ $t('page.que.problem.options') }}
      </div>
      <div class="w-full">
        <div class="mb-2 flex justify-end">
          <a-tooltip
            v-if="anchored"
            :title="$t('page.que.problem.tip.anchored')"
          >
            <a-button size="small" disabled>
              {{ $t('page.que.problem.button.addOption') }}
            </a-button>
          </a-tooltip>
          <a-button v-else size="small" type="primary" @click="addOption">
            {{ $t('page.que.problem.button.addOption') }}
          </a-button>
        </div>
        <a-table
          :data-source="options"
          :columns="optionColumns"
          :pagination="false"
          row-key="_k"
          size="small"
        >
          <template #bodyCell="{ column, record, index }">
            <template v-if="column.dataIndex === 'label'">
              <a-input
                v-model:value="record.label"
                :disabled="anchored"
                :placeholder="$t('ui.placeholder.input')"
                :maxlength="50"
              />
            </template>
            <template v-else-if="column.dataIndex === 'value'">
              <a-input
                v-model:value="record.value"
                :disabled="anchored"
                :placeholder="$t('ui.placeholder.input')"
                :maxlength="50"
              />
            </template>
            <template v-else-if="column.dataIndex === 'score'">
              <a-select
                :disabled="anchored"
                :value="Number(record.score) === 1 ? 1 : 0"
                :options="scoreOptions"
                class="w-full"
                @change="(v: number) => (record.score = v)"
              />
            </template>
            <template v-else-if="column.dataIndex === 'action'">
              <a-button
                danger
                size="small"
                type="link"
                :disabled="anchored"
                @click="removeOption(index)"
              >
                {{ $t('ui.button.delete', { moduleName: '' }) }}
              </a-button>
            </template>
          </template>
        </a-table>
      </div>
    </div>

    <!-- 参考图片直传（仅 IMAGE） -->
    <div v-if="isImage" class="flex items-start pb-6">
      <div class="mr-2 w-[100px] flex-shrink-0 pt-1 text-right text-sm leading-6">
        {{ $t('page.que.problem.referenceFiles') }}
      </div>
      <div class="w-full">
        <a-upload
          :multiple="false"
          :show-upload-list="false"
          :custom-request="handleImageUpload"
          accept="image/*"
        >
          <a-button>{{ $t('page.que.problem.referenceFiles') }}</a-button>
        </a-upload>
        <div class="mt-2 flex flex-wrap gap-2">
          <div
            v-for="(url, idx) in referenceFileUrls"
            :key="url + idx"
            class="relative"
          >
            <img
              :src="url"
              class="h-20 w-20 rounded border border-solid object-cover"
            />
            <a-button
              danger
              size="small"
              type="link"
              @click="removeImage(idx)"
            >
              {{ $t('ui.button.delete') }}
            </a-button>
          </div>
        </div>
      </div>
    </div>

    <!-- 复合题：子字段编辑器 + 分字段图片上传（仅 COMPOSITE） -->
    <div v-if="isComposite" class="flex items-start pb-6">
      <div class="mr-2 w-[100px] flex-shrink-0 pt-1 text-right text-sm leading-6">
        {{ $t('page.que.problem.fields') }}
      </div>
      <div class="w-full">
        <div class="mb-2 flex justify-end">
          <a-button size="small" type="primary" @click="addField">
            {{ $t('page.que.problem.button.addField') }}
          </a-button>
        </div>
        <a-table
          :data-source="compositeFields"
          :columns="fieldColumns"
          :pagination="false"
          row-key="_k"
          size="small"
        >
          <template #bodyCell="{ column, record, index }">
            <template v-if="column.dataIndex === 'key'">
              <a-input
                v-model:value="record.key"
                :placeholder="$t('ui.placeholder.input')"
                :maxlength="50"
              />
            </template>
            <template v-else-if="column.dataIndex === 'name'">
              <a-input
                v-model:value="record.name"
                :placeholder="$t('ui.placeholder.input')"
                :maxlength="50"
              />
            </template>
            <template v-else-if="column.dataIndex === 'type'">
              <a-select
                v-model:value="record.type"
                :options="fieldTypeOptions"
                class="w-full"
              />
            </template>
            <template v-else-if="column.dataIndex === 'action'">
              <a-button
                danger
                size="small"
                type="link"
                @click="removeField(index)"
              >
                {{ $t('ui.button.delete', { moduleName: '' }) }}
              </a-button>
            </template>
          </template>
        </a-table>

        <!-- 分字段下拉选项编辑（仅 type=select 的子字段） -->
        <div
          v-for="field in selectFields"
          :key="`opt-${field._k}`"
          class="mt-3"
        >
          <div class="mb-1 text-sm font-medium">
            {{ $t('page.que.problem.options') }} -
            {{ field.name || field.key }}
          </div>
          <div
            v-for="(opt, oi) in field.options"
            :key="opt._ok"
            class="mb-2 flex items-center gap-2"
          >
            <a-input
              v-model:value="opt.label"
              :placeholder="$t('page.que.problem.optionLabel')"
              :maxlength="50"
              class="flex-1"
            />
            <a-input
              v-model:value="opt.value"
              :placeholder="$t('page.que.problem.optionValue')"
              :maxlength="50"
              class="w-40"
            />
            <a-button
              danger
              size="small"
              type="link"
              @click="removeFieldOption(field, oi)"
            >
              {{ $t('ui.button.delete', { moduleName: '' }) }}
            </a-button>
          </div>
          <a-button size="small" type="primary" @click="addFieldOption(field)">
            {{ $t('page.que.problem.button.addOption') }}
          </a-button>
        </div>

        <!-- 分字段图片上传（仅 type=image 的子字段） -->
        <div v-for="field in imageFields" :key="field._k" class="mt-3">
          <div class="mb-1 text-sm font-medium">
            {{ $t('page.que.problem.referenceFiles') }} -
            {{ field.name || field.key }}
          </div>
          <a-upload
            :multiple="false"
            :show-upload-list="false"
            :custom-request="(opt: any) => handleCompositeUpload(field.key, opt)"
            accept="image/*"
          >
            <a-button>{{ $t('page.que.problem.referenceFiles') }}</a-button>
          </a-upload>
          <div class="mt-2 flex flex-wrap gap-2">
            <div
              v-for="(url, idx) in urlsOfField(field.key)"
              :key="url + idx"
              class="relative"
            >
              <img
                :src="url"
                class="h-20 w-20 rounded border border-solid object-cover"
              />
              <a-button
                danger
                size="small"
                type="link"
                @click="removeCompositeUrl(field.key, idx)"
              >
                {{ $t('ui.button.delete', { moduleName: '' }) }}
              </a-button>
            </div>
          </div>
        </div>
      </div>
    </div>
  </Drawer>
</template>
