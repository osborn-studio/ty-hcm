<script lang="ts" setup>
import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  fetchListStores,
  PaginationQuery,
  useCreateStoreStaff,
  useUpdateStoreStaff,
} from '#/api';

const { mutateAsync: create } = useCreateStoreStaff();
const { mutateAsync: update } = useUpdateStoreStaff();

const data = ref<any>({});

const getTitle = computed(() => (data.value?.create ? '新增员工' : '编辑员工'));

async function loadStoreOptions() {
  const result = await fetchListStores(
    new PaginationQuery({ formValues: { status: 'ENABLED' } }),
  );
  return (result.items ?? []).map((item: any) => ({
    label: item.name,
    value: item.id,
  }));
}

const [BaseForm, baseFormApi] = useVbenForm({
  showDefaultActions: false,
  commonConfig: { componentProps: { class: 'w-full' } },
  schema: [
    {
      component: 'Input',
      fieldName: 'username',
      label: '登录账号',
      componentProps: {
        placeholder: '请输入登录账号',
      },
      rules: 'required',
    },
    {
      component: 'InputPassword',
      fieldName: 'password',
      label: '登录密码',
      componentProps: {
        placeholder: '请输入密码',
      },
      rules: 'required',
      dependencies: {
        triggerFields: ['username'],
        if(values) {
          // 编辑模式下密码非必填
          return !values?._isEdit;
        },
      },
    },
    {
      component: 'Input',
      fieldName: 'name',
      label: '姓名',
      componentProps: {
        placeholder: '请输入姓名',
      },
      rules: 'required',
    },
    {
      component: 'Input',
      fieldName: 'phone',
      label: '手机号',
      componentProps: {
        placeholder: '请输入手机号',
        maxlength: 11,
      },
    },
    {
      component: 'Select',
      fieldName: 'storeId',
      label: '所属门店',
      componentProps: {
        showSearch: true,
        allowClear: false,
        placeholder: $t('ui.placeholder.select'),
        options: [],
        filterOption: (input: string, option: any) =>
          option.label.toLowerCase().includes(input.toLowerCase()),
      },
      rules: 'selectRequired',
    },
    {
      component: 'RadioGroup',
      fieldName: 'status',
      label: '状态',
      defaultValue: 'ACTIVE',
      componentProps: {
        options: [
          { label: '在职', value: 'ACTIVE' },
          { label: '停用', value: 'INACTIVE' },
        ],
      },
    },
  ],
});

const [Drawer, drawerApi] = useVbenDrawer({
  onCancel() {
    drawerApi.close();
  },
  async onConfirm() {
    const validate = await baseFormApi.validate();
    if (!validate.valid) return;
    drawerApi.setState({ loading: true });
    const values = await baseFormApi.getValues();
    try {
      if (data.value?.create) {
        // 创建
        await create({
          data: {
            username: values.username,
            password: values.password,
            name: values.name,
            phone: values.phone || undefined,
            storeId: values.storeId,
            status: values.status,
          },
        });
        notification.success({
          message: $t('ui.notification.create_success'),
        });
      } else {
        // 编辑
        const updateData: any = {
          username: values.username,
          name: values.name,
          phone: values.phone || undefined,
          storeId: values.storeId,
          status: values.status,
        };
        // 密码留空不修改
        if (values.password) {
          updateData.password = values.password;
        }
        // updateMask 显式置空：后端 StoreStaffRepo.Update 按字段逐个判空更新，不消费 mask
        await update({
          id: data.value.row.id,
          data: updateData,
          updateMask: undefined,
        });
        notification.success({
          message: $t('ui.notification.update_success'),
        });
      }
    } catch {
      notification.error({ message: $t('ui.notification.update_failed') });
    } finally {
      drawerApi.close();
      drawerApi.setState({ loading: false });
    }
  },
  async onOpenChange(isOpen) {
    if (isOpen) {
      data.value = drawerApi.getData<Record<string, any>>();
      const isEdit = !data.value?.create && !!data.value?.row;

      // 加载门店选项
      const storeOpts = await loadStoreOptions();
      baseFormApi.updateSchema([
        { componentProps: { options: storeOpts }, fieldName: 'storeId' },
      ]);

      if (isEdit) {
        // 编辑模式：回填数据，密码非必填
        baseFormApi.updateSchema([
          {
            fieldName: 'password',
            componentProps: { placeholder: '留空则不修改密码' },
            rules: '',
          },
        ]);
        await baseFormApi.setValues({
          ...data.value.row,
          _isEdit: true,
          status: data.value.row.status || 'ACTIVE',
        });
      } else {
        // 创建模式：重置表单
        await baseFormApi.resetForm();
      }
    }
  },
});
</script>

<template>
  <Drawer :title="getTitle">
    <BaseForm />
  </Drawer>
</template>
