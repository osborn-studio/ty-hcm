<script lang="ts" setup>
import type { AmapPickResult } from '#/adapter/component/AmapPicker';

import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

// zod：场次跨字段校验（endDate >= startDate）依赖 z.refine，与 register.vue 确认密码同范式
import { useVbenForm, z } from '#/adapter/form';
import {
  fetchActivity,
  fetchListQuestionnaires,
  fetchListTestCombos,
  PaginationQuery,
  useCreateActivity,
  useUpdateActivity,
} from '#/api';
// 省市区级联数据源（与地图同源，失败自动回退静态；复用门店 STO-R25 能力）
import { fetchDistrictOptions, matchRegionPath } from '#/utils/amap-district';

// 提交成功事件（父表 index.vue 在抽屉关闭后 reload 列表）
const emit = defineEmits<{ success: [] }>();

// 创建/更新 hook（update 内部 version: values.version ?? 0 + makeUpdateMask(values)）
const { mutateAsync: createActivity } = useCreateActivity();
const { mutateAsync: updateActivity } = useUpdateActivity();

// 抽屉入参：{ create, row? }
const data = ref<{ create: boolean; row?: any }>();
// 乐观锁版本号（编辑态取自详情接口）
const version = ref<number>(0);
// 活动状态（驱动 locked 守卫 ACT-R06）
const activityStatus = ref<string>('DRAFT');
// 省市区选项是否已注入（同源数据源自带会话缓存，同一抽屉实例只注入一次）
const districtLoaded = ref(false);

// 抽屉标题：新建/编辑
const getTitle = computed(() => (data.value?.create ? '新建活动' : '编辑活动'));

// 状态守卫：非新建且非草稿 → 场次/问卷/组合不可改（ACT-R06）
const locked = computed(
  () => !!data.value && !data.value.create && activityStatus.value !== 'DRAFT',
);

// 表单 schema：基础信息 / 活动地点 / 关联配置 三组展示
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
        return { default: () => '基础信息' };
      },
    },
    {
      component: 'Input',
      fieldName: 'name',
      label: '活动名称',
      componentProps: {
        allowClear: true,
        maxlength: 50,
        placeholder: '1~50 字符',
      },
      rules: 'required',
    },
    {
      component: 'DatePicker',
      fieldName: 'startDate',
      label: '场次开始日期',
      componentProps: {
        format: 'YYYY-MM-DD',
        valueFormat: 'YYYY-MM-DDTHH:mm:ssZ',
        style: 'width:100%',
      },
      rules: 'required',
    },
    {
      component: 'DatePicker',
      fieldName: 'endDate',
      label: '场次结束日期',
      componentProps: {
        format: 'YYYY-MM-DD',
        valueFormat: 'YYYY-MM-DDTHH:mm:ssZ',
        style: 'width:100%',
      },
      rules: 'required',
      // 场次时间先后校验：结束不得早于开始（endDate >= startDate，允许同一天单日活动）
      // 照搬 register.vue 确认密码跨字段范式：dependencies.rules(values) + triggerFields + z.refine
      dependencies: {
        // 监听 startDate 变化，自动重算 endDate 的校验状态
        triggerFields: ['startDate'],
        rules(values) {
          const { startDate } = values;
          return z
            .string({ required_error: '请选择场次结束日期' })
            .min(1, { message: '请选择场次结束日期' })
            // startDate 为空时跳过比较（其自身必填校验兜底）；valueFormat 为 ISO 串，new Date 可直接比较
            .refine(
              (end) => !startDate || new Date(end) >= new Date(startDate),
              { message: '场次结束时间不得早于开始时间' },
            );
        },
      },
    },
    // ---- 活动地点（参考门店 AmapPicker 选点联动，ACT-02 复用 STO-R25）----
    {
      component: 'Divider',
      fieldName: '_divPlace',
      hideLabel: true,
      componentProps: { orientation: 'left' },
      renderComponentContent() {
        return { default: () => '活动地点' };
      },
    },
    {
      component: 'Input',
      fieldName: 'placeName',
      label: '地点名称',
      componentProps: {
        allowClear: true,
        maxlength: 50,
        placeholder: '如：XX社区中心',
      },
      rules: 'required',
    },
    {
      component: 'AmapPicker',
      fieldName: '_map',
      hideLabel: true,
      componentProps: {
        // 选点回填：省市区+经纬度自动写入，详细地址填建议值（复用门店 STO-R25）
        onSelect: handleMapPick,
      },
    },
    {
      component: 'Cascader',
      fieldName: 'region',
      label: '所在地区',
      rules: 'selectRequired',
      componentProps: {
        // 选项抽屉打开时经 ensureDistrictOptions 异步注入（同源数据源）
        options: [],
        showSearch: true,
        allowClear: true,
        placeholder: '省 / 市 / 区县',
      },
    },
    {
      component: 'Input',
      fieldName: 'address',
      label: '详细地址',
      componentProps: {
        allowClear: true,
        maxlength: 200,
        placeholder: '1~200 字符',
      },
      rules: 'required',
    },
    {
      component: 'InputNumber',
      fieldName: 'longitude',
      label: '经度',
      rules: 'required',
      componentProps: { min: -180, max: 180, precision: 6, step: 0.000_001 },
    },
    {
      component: 'InputNumber',
      fieldName: 'latitude',
      label: '纬度',
      rules: 'required',
      componentProps: { min: -90, max: 90, precision: 6, step: 0.000_001 },
    },
    // ---- 关联配置 ----
    {
      component: 'Divider',
      fieldName: '_divRel',
      hideLabel: true,
      componentProps: { orientation: 'left' },
      renderComponentContent() {
        return { default: () => '关联配置' };
      },
    },
    {
      component: 'ApiSelect',
      fieldName: 'questionnaireId',
      label: '关联问卷',
      // 选填：不关联问卷时受试者扫码签到后直接进入检测流程（活动-问卷解耦，计划 203834）
      help: '选填。不关联问卷时，受试者扫码签到后将直接进入检测流程，不填写问卷。',
      componentProps: {
        placeholder: '选填，不选则不填写问卷',
        showSearch: true,
        allowClear: true,
        // 仅列已发布/已锁定 + 启用 + 非模板（活动关联的应是可用正式项）
        // 已锁定(LOCKED)问卷结构虽冻结，仍可被新活动关联（PRD S4 / ACT-R25c）；
        // status 不在后端过滤，改在 afterFetch 本地筛除草稿(DRAFT)，避免依赖后端多值 status 解析
        api: async () => {
          const result = await fetchListQuestionnaires(
            new PaginationQuery({
              paging: { page: 1, pageSize: 999 },
              formValues: {
                isEnabled: 'true',
                isTemplate: 'false',
              },
            }),
          );
          return result.items ?? [];
        },
        afterFetch: (list: any[]) =>
          list
            // 草稿(DRAFT)不可关联活动，仅保留已发布/已锁定问卷
            .filter(
              (item: any) =>
                item.status === 'PUBLISHED' || item.status === 'LOCKED',
            )
            .map((item: any) => ({
              // 已锁定问卷加徽标提示运营：该问卷不可再编辑，仅可复制/转模板
              label:
                item.status === 'LOCKED' ? `${item.name}（已锁定）` : item.name,
              value: item.id,
            })),
      },
    },
    {
      component: 'ApiSelect',
      fieldName: 'testComboId',
      label: '关联测试组合',
      // 必填：活动核心业务内容，新建/编辑均强制（与后端 validateActivityComboRequired 对齐）
      rules: 'required',
      componentProps: {
        placeholder: '请选择已发布/已锁定测试组合',
        showSearch: true,
        allowClear: true,
        // 仅列启用 + 非模板
        // 同关联问卷下拉（questionnaireId）同因同策：后端多值 status 解析不可靠
        // （go-crud QueryStringConverter 对 enum 列字符串 EQ 过滤不稳定），
        // status 不在后端过滤，改在 afterFetch 本地筛，仅保留 PUBLISHED/LOCKED
        api: async () => {
          const result = await fetchListTestCombos(
            new PaginationQuery({
              paging: { page: 1, pageSize: 999 },
              formValues: {
                isEnabled: 'true',
                isTemplate: 'false',
              },
            }),
          );
          return result.items ?? [];
        },
        afterFetch: (list: any[]) =>
          list
            // 草稿(DRAFT)不可关联活动，仅保留已发布/已锁定组合
            // 已锁定(LOCKED)组合结构虽冻结，仍可被新活动关联（与关联问卷下拉同策略）
            .filter(
              (item: any) =>
                item.status === 'PUBLISHED' || item.status === 'LOCKED',
            )
            .map((item: any) => ({
              // 已锁定组合加徽标提示运营：该组合不可再编辑，仅可复制
              label:
                item.status === 'LOCKED' ? `${item.name}（已锁定）` : item.name,
              value: item.id,
            })),
      },
    },
    {
      component: 'Input',
      fieldName: 'communityCode',
      label: '归属社区',
      // 非必填纯输入（非重要字段，不接字典）
      componentProps: {
        allowClear: true,
        maxlength: 32,
        placeholder: '选填，如 XX社区',
      },
    },
    {
      component: 'Textarea',
      fieldName: 'remark',
      label: '备注',
      componentProps: { maxlength: 200, showCount: true, rows: 2 },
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
      emit('success');
      drawerApi.close();
    } catch (error) {
      notification.error({ message: (error as any)?.message || '操作失败' });
    } finally {
      setLoading(false);
    }
  },
  async onOpenChange(isOpen) {
    if (!isOpen) return;
    // 读取入参并初始化表单
    data.value = drawerApi.getData<{ create: boolean; row?: any }>();
    await initForm();
  },
});

// 注入省市区级联选项：同源优先、静态回退（fetchDistrictOptions 永不抛错）
async function ensureDistrictOptions() {
  if (districtLoaded.value) return;
  const options = await fetchDistrictOptions();
  baseFormApi.updateSchema([
    { componentProps: { options }, fieldName: 'region' },
  ]);
  districtLoaded.value = true;
}

// 初始化表单：注入省市区 → 新建态重置 / 编辑态详情回填 → 应用 locked 守卫
async function initForm() {
  setLoading(true);
  try {
    await ensureDistrictOptions();
    // 编辑态先回填（确定 activityStatus）再置灰，保证 locked 判定准确
    await (data.value?.create
      ? resetToCreate()
      : fillFromDetail(data.value?.row?.id as number));
    applyLockState();
  } finally {
    setLoading(false);
  }
}

// 新建态：重置表单与版本/状态
async function resetToCreate() {
  await baseFormApi.resetForm();
  version.value = 0;
  activityStatus.value = 'DRAFT';
}

// 编辑态：详情回填（region 由省市区三字段组装；_map 回显坐标定位）
async function fillFromDetail(id: number) {
  const detail: any = await fetchActivity({ id });
  version.value = detail.version ?? 0;
  activityStatus.value = detail.status ?? 'DRAFT';
  await baseFormApi.setValues({
    ...detail,
    // 地图定位到既有坐标（伪字段，不参与提交）
    _map: { latitude: detail.latitude, longitude: detail.longitude },
    region: [detail.province, detail.city, detail.district],
  });
}

// 应用 locked 守卫：已发布后场次开始/结束 + 关联问卷/组合置灰不可改（ACT-R06）
function applyLockState() {
  const disabled = locked.value;
  baseFormApi.updateSchema([
    { fieldName: 'startDate', componentProps: { disabled } },
    { fieldName: 'endDate', componentProps: { disabled } },
    { fieldName: 'questionnaireId', componentProps: { disabled } },
    { fieldName: 'testComboId', componentProps: { disabled } },
  ]);
}

// 提交：新建/编辑分支；version 合入 values（hook 内部 version: values.version ?? 0）
async function submitForm() {
  const values = await baseFormApi.getValues();
  const payload = buildPayload(values);
  if (data.value?.create) {
    await createActivity({ data: payload });
    notification.success({ message: '创建成功' });
  } else {
    await updateActivity({
      id: data.value?.row?.id as number,
      values: { ...payload, version: version.value },
    });
    notification.success({ message: '保存成功' });
  }
}

// 组装提交载荷：region 拆省市区；剔除下划线前缀伪字段与 undefined（防 updateMask 白名单拒）
function buildPayload(values: Record<string, any>) {
  const { region, ...rest } = values;
  const cleaned: Record<string, any> = {};
  for (const [key, val] of Object.entries(rest)) {
    if (!key.startsWith('_') && val !== undefined) cleaned[key] = val;
  }
  // 问卷选填且可解除关联：清空后值为 undefined 会被上面过滤掉、连带不进 updateMask，
  // 后端就永远收不到「清空」意图。此处显式补 0，后端据 0 执行 ClearQuestionnaireID。
  if ('questionnaireId' in rest && !rest.questionnaireId) {
    cleaned.questionnaireId = 0;
  }
  return {
    ...cleaned,
    province: region?.[0] ?? '',
    city: region?.[1] ?? '',
    district: region?.[2] ?? '',
  };
}

// 地图选点回填：坐标必填回；省市区经同源树对齐后回填；建议地址非空才覆盖（复用门店 STO-R25）
async function handleMapPick(result: AmapPickResult) {
  const patch: Record<string, any> = {
    _map: { latitude: result.latitude, longitude: result.longitude },
    latitude: result.latitude,
    longitude: result.longitude,
  };
  // 逆地理成功才回填省市区（失败时保留用户已选，不清空）
  if (result.province) {
    patch.region = await matchRegionPath(
      result.province,
      result.city,
      result.district,
    );
  }
  // 建议地址非空才覆盖（允许用户后续手动修正）
  if (result.address) patch.address = result.address;
  await baseFormApi.setValues(patch);
}

// 抽屉 loading 状态
function setLoading(loading: boolean) {
  drawerApi.setState({ loading });
}
</script>

<template>
  <Drawer :title="getTitle" class="w-[640px]">
    <BaseForm />
  </Drawer>
</template>
