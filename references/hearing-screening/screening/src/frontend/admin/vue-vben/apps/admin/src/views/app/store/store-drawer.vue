<script lang="ts" setup>
import type { UploadFile } from 'ant-design-vue';

import type { AmapPickResult } from '#/adapter/component/AmapPicker';
import type { storeservicev1_Store as Store } from '#/api';

import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  fetchStore,
  isStoreVersionConflict,
  storeStatusList,
  uploadFileWithResult,
  useCreateStore,
  useUpdateStore,
} from '#/api';
// 省市区级联数据源（与地图服务同源，失败自动回退静态数据，STO-R25）
import { fetchDistrictOptions, matchRegionPath } from '#/utils/amap-district';

const { mutateAsync: createStore } = useCreateStore();
const { mutateAsync: updateStore } = useUpdateStore();

// 抽屉入参：{ create: boolean, row?: Store }
const data = ref<{ create: boolean; row?: Store }>();
// 乐观锁版本号（编辑态打开时取自详情接口）
const version = ref<number>(0);
// 客服二维码文件列表（a-upload 展示态）
const qrFileList = ref<UploadFile[]>([]);
// 客服二维码已上传地址（提交时并入表单值）
const customerServiceQrUrl = ref<string>('');

// 抽屉标题：新建/编辑
const getTitle = computed(() =>
  data.value?.create
    ? $t('ui.modal.create', { moduleName: $t('page.store.moduleName') })
    : $t('ui.modal.update', { moduleName: $t('page.store.moduleName') }),
);

// 表单 schema：三组展示（基础信息 / 门店地址 / 联系方式，PRD §8.1）
const [BaseForm, baseFormApi] = useVbenForm({
  showDefaultActions: false,
  commonConfig: { componentProps: { class: 'w-full' } },
  schema: [
    // ---- 基础信息 ----
    {
      component: 'Divider',
      fieldName: '_divBase',
      hideLabel: true,
      componentProps: { orientation: 'left' },
      renderComponentContent() {
        return { default: () => $t('page.store.group.base') };
      },
    },
    {
      component: 'Input',
      fieldName: 'name',
      label: $t('page.store.name'),
      componentProps: { allowClear: true, maxlength: 50, showCount: true },
      rules: 'required',
    },
    {
      component: 'Input',
      fieldName: 'code',
      label: $t('page.store.code'),
      componentProps: { allowClear: true, maxlength: 20 },
      help: $t('page.store.codeHelp'),
    },
    {
      component: 'RadioGroup',
      fieldName: 'status',
      label: $t('page.store.status'),
      defaultValue: 'ENABLED',
      rules: 'selectRequired',
      componentProps: {
        optionType: 'button',
        buttonStyle: 'solid',
        class: 'flex flex-wrap',
        options: storeStatusList,
      },
    },
    {
      component: 'Textarea',
      fieldName: 'remark',
      label: $t('page.store.remark'),
      componentProps: { maxlength: 200, showCount: true, rows: 2 },
    },
    // ---- 门店地址 ----
    {
      component: 'Divider',
      fieldName: '_divAddress',
      hideLabel: true,
      componentProps: { orientation: 'left' },
      renderComponentContent() {
        return { default: () => $t('page.store.group.address') };
      },
    },
    {
      component: 'AmapPicker',
      fieldName: '_map',
      hideLabel: true,
      componentProps: {
        // 选点回填：省市区+经纬度自动写入，详细地址填建议值（STO-R25）
        onSelect: handleMapPick,
      },
    },
    {
      component: 'Cascader',
      fieldName: 'region',
      label: $t('page.store.region'),
      rules: 'selectRequired',
      componentProps: {
        // 选项在抽屉打开时经 ensureDistrictOptions 异步注入（同源数据源）
        options: [],
        showSearch: true,
        allowClear: true,
      },
    },
    {
      component: 'Input',
      fieldName: 'address',
      label: $t('page.store.address'),
      componentProps: { allowClear: true, maxlength: 200 },
      rules: 'required',
    },
    {
      component: 'InputNumber',
      fieldName: 'longitude',
      label: $t('page.store.longitude'),
      rules: 'required',
      componentProps: { min: -180, max: 180, precision: 6, step: 0.000_001 },
    },
    {
      component: 'InputNumber',
      fieldName: 'latitude',
      label: $t('page.store.latitude'),
      rules: 'required',
      componentProps: { min: -90, max: 90, precision: 6, step: 0.000_001 },
    },
    // ---- 联系方式 ----
    {
      component: 'Divider',
      fieldName: '_divContact',
      hideLabel: true,
      componentProps: { orientation: 'left' },
      renderComponentContent() {
        return { default: () => $t('page.store.group.contact') };
      },
    },
    {
      component: 'Input',
      fieldName: 'phone',
      label: $t('page.store.phone'),
      componentProps: { allowClear: true, maxlength: 20 },
      rules: 'required',
    },
  ],
});

const [Drawer, drawerApi] = useVbenDrawer({
  onCancel() {
    drawerApi.close();
  },
  async onConfirm() {
    // 表单校验通过才提交
    const validate = await baseFormApi.validate();
    if (!validate.valid) return;
    setLoading(true);
    try {
      await submitForm();
      drawerApi.close();
    } catch (error) {
      await handleSubmitError(error);
    } finally {
      setLoading(false);
    }
  },
  async onOpenChange(isOpen) {
    if (!isOpen) return;
    // 读取入参并初始化表单
    data.value = drawerApi.getData<{ create: boolean; row?: Store }>();
    await initForm();
  },
});

// 省市区选项是否已注入（同一抽屉实例只注入一次，数据源自身有会话缓存）
const districtLoaded = ref(false);

// 注入省市区级联选项：同源优先、静态回退（fetchDistrictOptions 永不抛错）
async function ensureDistrictOptions() {
  if (districtLoaded.value) return;
  const options = await fetchDistrictOptions();
  baseFormApi.updateSchema([
    { componentProps: { options }, fieldName: 'region' },
  ]);
  districtLoaded.value = true;
}

// 初始化表单：新建态重置；编辑态取最新详情（version 以详情为准）并回填
async function initForm() {
  setLoading(true);
  try {
    // 编辑态 code 置灰（创建后不可修改，STO-R17）
    baseFormApi.updateSchema([
      { fieldName: 'code', componentProps: { disabled: !data.value?.create } },
    ]);
    // 注入省市区级联选项（同源数据源，STO-R25）
    await ensureDistrictOptions();
    await (data.value?.create
      ? resetToCreate()
      : fillFromDetail(data.value?.row?.id as number));
  } finally {
    setLoading(false);
  }
}

// 新建态：清空表单与上传态
async function resetToCreate() {
  await baseFormApi.resetForm();
  version.value = 0;
  customerServiceQrUrl.value = '';
  qrFileList.value = [];
}

// 编辑态：详情回填（region 由省市区三字段组装）
async function fillFromDetail(id: number) {
  const detail = await fetchStore(id);
  version.value = (detail.version as number) ?? 0;
  customerServiceQrUrl.value = detail.customerServiceQrUrl ?? '';
  // 已有客服二维码时展示既有图片
  qrFileList.value = customerServiceQrUrl.value
    ? [
        {
          uid: '-1',
          name: 'qr.png',
          status: 'done',
          url: customerServiceQrUrl.value,
        } as UploadFile,
      ]
    : [];
  await baseFormApi.setValues({
    ...detail,
    // 编辑态回显：地图定位到既有坐标（伪字段，不参与提交）
    _map: { latitude: detail.latitude, longitude: detail.longitude },
    region: [detail.province, detail.city, detail.district],
  });
}

// 提交：拆 region → 省市区；编辑态剔除 code；version 顶层携带
async function submitForm() {
  const values = await baseFormApi.getValues();
  const payload = buildPayload(values);
  if (data.value?.create) {
    await createStore({ data: payload as Store });
    notification.success({ message: $t('ui.notification.create_success') });
  } else {
    // 编辑 mask 不得包含 code（后端拒改）
    delete (payload as Record<string, any>).code;
    await updateStore({
      id: data.value?.row?.id as number,
      values: payload,
      version: version.value,
    });
    notification.success({ message: $t('ui.notification.update_success') });
  }
}

// 组装提交载荷：剔除 Divider 伪字段与未定义值 → region 数组拆为省市区 → 并入客服二维码地址
// 注意：伪字段（下划线前缀）若混入 updateMask 会被后端白名单拒绝（"不支持更新的字段"）
function buildPayload(values: Record<string, any>) {
  const { region, ...rest } = values;
  // 中国大陆范围外经纬度给非阻断提示（STO-R26）
  warnIfOutOfChina(rest.longitude, rest.latitude);
  // 过滤掉分组 Divider 伪字段与 undefined 值，保证 mask 只含真实业务字段
  const cleaned: Record<string, any> = {};
  for (const [key, val] of Object.entries(rest)) {
    if (!key.startsWith('_') && val !== undefined) cleaned[key] = val;
  }
  return {
    ...cleaned,
    province: region?.[0] ?? '',
    city: region?.[1] ?? '',
    district: region?.[2] ?? '',
    customerServiceQrUrl: customerServiceQrUrl.value,
  };
}

// 大陆范围提示：经度 [73,136)、纬度 [3,54) 之外仅提醒不阻断
function warnIfOutOfChina(lng?: number, lat?: number) {
  if (lng === undefined || lat === undefined) return;
  if (lng < 73 || lng >= 136 || lat < 3 || lat >= 54) {
    notification.warning({ message: $t('page.store.geoOutOfChinaHint') });
  }
}

// 地图选点回填（STO-R25）：坐标必填回；省市区/建议地址按逆地理结果条件回填
async function handleMapPick(result: AmapPickResult) {
  // 坐标与 _map 回显值必回填（6 位小数已在组件内处理）
  const patch: Record<string, any> = {
    _map: { latitude: result.latitude, longitude: result.longitude },
    latitude: result.latitude,
    longitude: result.longitude,
  };
  // 逆地理成功才回填省市区（失败时保留用户已选，不清空）；
  // 经同源树反查对齐命名（直辖市/直筒子市差异），保证回填值命中级联选项
  if (result.province) {
    patch.region = await matchRegionPath(
      result.province,
      result.city,
      result.district,
    );
  }
  // 建议地址非空才覆盖详细地址（允许用户后续手动修正）
  if (result.address) {
    patch.address = result.address;
  }
  await baseFormApi.setValues(patch);
}

// 提交失败处理：版本冲突→toast 后端文案并重拉详情刷新表单（抽屉留在原地）；其余透出业务文案
async function handleSubmitError(error: unknown) {
  const message = (error as { message?: string })?.message;
  notification.error({
    message:
      message ||
      (data.value?.create
        ? $t('ui.notification.create_failed')
        : $t('ui.notification.update_failed')),
  });
  // 乐观锁冲突：以最新数据刷新表单供用户确认后重试
  if (!data.value?.create && isStoreVersionConflict(error)) {
    await fillFromDetail(data.value?.row?.id as number);
  }
}

// 客服二维码上传前拦截：jpg/png 且 ≤10MB（BR-08）
function beforeQrUpload(file: File) {
  const okType = ['image/jpeg', 'image/png'].includes(file.type);
  const okSize = file.size <= 10 * 1024 * 1024;
  if (!okType || !okSize) {
    notification.error({ message: $t('page.store.upload.invalidFile') });
    // 返回 false 拒绝进入上传队列
    return false;
  }
  return true;
}

// 自定义上传：走脚手架文件上传通道存 MinIO，成功后回填地址
async function customQrUpload(options: any) {
  try {
    const url = await uploadFileWithResult(
      'images',
      'store/customer-service',
      options.file as File,
    );
    customerServiceQrUrl.value = url;
    qrFileList.value = [
      {
        uid: '-1',
        name: (options.file as File).name,
        status: 'done',
        url,
      } as UploadFile,
    ];
    options.onSuccess?.(url);
  } catch (error) {
    options.onError?.(error);
    notification.error({ message: $t('ui.notification.create_failed') });
  }
}

// 移除已上传的客服二维码
function handleQrRemove() {
  customerServiceQrUrl.value = '';
  qrFileList.value = [];
}

// 抽屉 loading 状态
function setLoading(loading: boolean) {
  drawerApi.setState({ loading });
}
</script>

<template>
  <Drawer :title="getTitle">
    <BaseForm />
    <!-- 客服二维码上传（选填，jpg/png ≤10MB；上传即预览，STO-R28/R34） -->
    <div class="px-4 pb-4">
      <div class="mb-2">{{ $t('page.store.customerServiceQr') }}</div>
      <a-upload
        v-model:file-list="qrFileList"
        accept="image/jpeg,image/png"
        list-type="picture-card"
        :max-count="1"
        :before-upload="beforeQrUpload"
        :custom-request="customQrUpload"
        @remove="handleQrRemove"
      >
        <div v-if="qrFileList.length === 0">+</div>
      </a-upload>
    </div>
  </Drawer>
</template>
