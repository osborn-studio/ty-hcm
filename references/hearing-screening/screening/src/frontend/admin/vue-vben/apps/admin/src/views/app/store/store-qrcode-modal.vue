<script lang="ts" setup>
import type { storeservicev1_StoreQrCode as StoreQrCode } from '#/api';

import { computed, ref } from 'vue';

import { useAccess } from '@vben/access';
import { useVbenModal } from '@vben/common-ui';
import { $t } from '@vben/locales';
import { useUserStore } from '@vben/stores';

import { notification } from 'ant-design-vue';

import { downloadFile, fetchStoreQrCode, refreshStoreQrCode } from '#/api';

const { hasAccessByCodes } = useAccess();
const userStore = useUserStore();

// 弹窗数据：二维码信息（图片地址/验证码/刷新时间与操作人）
const qr = ref<StoreQrCode>();
// 当前门店 ID（来自弹窗入参）
const storeId = ref<number>(0);

// 刷新按钮显隐：超管角色码兜底 OR 权限点码（STO-R33，主计划风险 2）
const canRefresh = computed(() =>
  hasAccessByCodes(['sys:platform_admin', 'store:qrcode:refresh']),
);

// 图片展示地址：固定对象键 URL 追加时间戳参数破除浏览器缓存
const imageSrc = computed(() => {
  if (!qr.value?.qrImageUrl) return '';
  const ts = qr.value.qrRefreshedAt
    ? Date.parse(qr.value.qrRefreshedAt)
    : Date.now();
  return `${qr.value.qrImageUrl}?t=${ts}`;
});

// 刷新时间本地化展示（后端返回 RFC3339 UTC）
const refreshedAtText = computed(() =>
  qr.value?.qrRefreshedAt
    ? new Date(qr.value.qrRefreshedAt).toLocaleString()
    : '',
);

const [Modal, modalApi] = useVbenModal({
  // 自定义底部按钮，隐藏默认确认/取消
  footer: false,
  async onOpenChange(isOpen) {
    if (!isOpen) return;
    // 读取门店 ID 并加载二维码信息
    const data = modalApi.getData<{ id: number }>();
    storeId.value = data?.id ?? 0;
    await loadQrCode();
  },
});

// 加载二维码信息（成品图缺失时后端懒补偿生成，对前端透明）
async function loadQrCode() {
  modalApi.setState({ loading: true });
  try {
    qr.value = await fetchStoreQrCode(storeId.value);
  } catch (error) {
    // 透出后端业务文案（如懒补偿失败的 500 文案）后关闭弹窗
    const message = (error as { message?: string })?.message;
    notification.error({
      message: message || $t('ui.notification.update_failed'),
    });
    modalApi.close();
  } finally {
    modalApi.setState({ loading: false });
  }
}

// 从成品图地址解析存储对象（逻辑桶名 + 对象键）
// OSS 直链路径固定为 /{逻辑桶}/{对象键}，两种部署模式（单桶桶域名/多桶 path-style）下一致
function parseStorageObject(rawUrl: string) {
  try {
    // 去掉协议主机与查询参数，仅取路径段
    const path = new URL(rawUrl).pathname.replace(/^\//, '');
    const slash = path.indexOf('/');
    if (slash <= 0) return null;
    return {
      bucketName: path.slice(0, slash),
      objectName: path.slice(slash + 1),
    };
  } catch {
    // 地址非法时返回空，由调用方提示失败
    return null;
  }
}

// 下载成品图（≥1000×1000 PNG，前端不做图片合成）
// OSS 桶域名未对浏览器开放 CORS，fetch 直链会被拦截；改经后端 file/download 代理取字节保存
async function handleDownload() {
  // 解析出后端可识别的存储对象
  const target = parseStorageObject(qr.value?.qrImageUrl ?? '');
  if (!target) {
    notification.error({ message: $t('ui.notification.download_failed') });
    return;
  }
  modalApi.setState({ loading: true });
  try {
    // 后端直传字节 → Blob 触发保存，落盘名固定为 store-qrcode-{门店ID}.png
    await downloadFile(
      target.bucketName,
      target.objectName,
      false,
      `store-qrcode-${storeId.value}.png`,
    );
  } catch {
    notification.error({ message: $t('ui.notification.download_failed') });
  } finally {
    modalApi.setState({ loading: false });
  }
}

// 刷新验证码：旧码立即失效，用响应即时更新弹窗（操作人为当前登录人）
async function handleRefresh() {
  modalApi.setState({ loading: true });
  try {
    const result = await refreshStoreQrCode(storeId.value);
    // 刷新响应不含操作人姓名，回填当前登录人展示（realname > username 回退）；
    // 成品图重绘失败（响应图地址为空）时保留旧图，下次打开弹窗由后端懒补偿
    qr.value = {
      ...result,
      qrImageUrl: result.qrImageUrl || qr.value?.qrImageUrl,
      qrRefreshedByName:
        userStore.userInfo?.realname ?? userStore.userInfo?.username ?? '',
    };
    notification.success({ message: $t('page.store.qr.refreshSuccess') });
  } catch (error) {
    const message = (error as { message?: string })?.message;
    notification.error({
      message: message || $t('ui.notification.update_failed'),
    });
  } finally {
    modalApi.setState({ loading: false });
  }
}
</script>

<template>
  <Modal :title="$t('page.store.qr.title')" class="w-[420px]">
    <div class="flex flex-col items-center gap-3 pb-4">
      <!-- 二维码成品图（含门店名称落款） -->
      <img
        v-if="imageSrc"
        :src="imageSrc"
        :alt="$t('page.store.qr.title')"
        class="h-64 w-64 border"
      />
      <!-- 验证码明文与刷新信息 -->
      <div class="w-full px-6 text-sm">
        <div class="flex justify-between py-1">
          <span>{{ $t('page.store.qr.verifyCode') }}</span>
          <span class="font-mono font-bold">{{ qr?.verifyCode }}</span>
        </div>
        <div class="flex justify-between py-1">
          <span>{{ $t('page.store.qr.refreshedAt') }}</span>
          <span>{{ refreshedAtText }}</span>
        </div>
        <div class="flex justify-between py-1">
          <span>{{ $t('page.store.qr.refreshedBy') }}</span>
          <span>{{ qr?.qrRefreshedByName || qr?.qrRefreshedBy || '' }}</span>
        </div>
      </div>
      <!-- 操作按钮：下载 + 刷新（刷新需二次确认与权限，STO-R22/R33） -->
      <div class="flex gap-2">
        <a-button type="primary" @click="handleDownload">
          {{ $t('page.store.button.download') }}
        </a-button>
        <a-popconfirm
          v-if="canRefresh"
          :cancel-text="$t('ui.button.cancel')"
          :ok-text="$t('ui.button.ok')"
          :title="$t('page.store.confirm.refreshQr')"
          @confirm="handleRefresh"
        >
          <a-button danger>
            {{ $t('page.store.button.refreshQr') }}
          </a-button>
        </a-popconfirm>
      </div>
    </div>
  </Modal>
</template>
