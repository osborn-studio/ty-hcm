import type {
  screeningservicev1_DeviceFile,
  screeningservicev1_GetDeviceFileRequest,
  screeningservicev1_ListDeviceFileActionResponse,
  screeningservicev1_ListDeviceFileResponse,
} from '#/api/generated/admin/service/v1';

import { computed } from 'vue';

import { i18n } from '@vben/locales';

import {
  useMutation,
  type UseMutationOptions,
  useQuery,
  type UseQueryOptions,
} from '@tanstack/vue-query';

import { apiClient } from '#/api/client';
import { queryClient } from '#/plugins/vue-query';
import { type PaginationQuery, RequestClient } from '#/transport/rest';

const t = i18n.global.t;

// ==============================
// 设备文件 (DeviceFile) — DEV-05
// ==============================

export function useListDeviceFiles(
  query: PaginationQuery,
  options?: UseQueryOptions<screeningservicev1_ListDeviceFileResponse, Error>,
) {
  return useQuery({
    queryKey: ['listDeviceFiles', query],
    queryFn: () => apiClient.deviceFileService.List(query.toRawParams()),
    ...options,
  });
}

// 命令式拉取设备文件列表（VxeGrid proxyConfig 用）
export async function fetchListDeviceFiles(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listDeviceFiles', params],
    queryFn: () => apiClient.deviceFileService.List(params.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}

export function useGetDeviceFile(
  req: screeningservicev1_GetDeviceFileRequest,
  options?: UseQueryOptions<screeningservicev1_DeviceFile, Error>,
) {
  return useQuery({
    queryKey: ['getDeviceFile', req],
    queryFn: () => apiClient.deviceFileService.Get(req),
    ...options,
  });
}

// 命令式拉取详情（详情抽屉打开/操作后回查用）
export async function fetchDeviceFile(
  params: screeningservicev1_GetDeviceFileRequest,
) {
  return queryClient.fetchQuery({
    queryKey: ['getDeviceFile', params],
    queryFn: () => apiClient.deviceFileService.Get(params),
    staleTime: 0,
    retry: 0,
  });
}

// 命令式拉取解析结果列表（解析结果 Tab 懒加载用；响应可达数十 MB，勿预取）
export async function fetchDeviceFileActions(
  deviceFileId: number,
): Promise<screeningservicev1_ListDeviceFileActionResponse> {
  return queryClient.fetchQuery({
    queryKey: ['listDeviceFileActions', deviceFileId],
    queryFn: () => apiClient.deviceFileService.ListActions({ deviceFileId }),
    staleTime: 0,
    retry: 0,
  });
}

// 手动关联受试记录（仅 pending_assoc/associated 可用，其余状态后端 400 拦截）
export function useAssociateDeviceFile(
  options?: UseMutationOptions<
    object,
    Error,
    { id: number; subjectRecordId: number }
  >,
) {
  return useMutation({
    mutationFn: ({
      id,
      subjectRecordId,
    }: {
      id: number;
      subjectRecordId: number;
    }) => apiClient.deviceFileService.Associate({ id, subjectRecordId }),
    ...options,
  });
}

// 重新解析（异步语义：200 仅表示任务已投递，需延时刷新列表）
export function useReparseDeviceFile(
  options?: UseMutationOptions<object, Error, { id: number }>,
) {
  return useMutation({
    mutationFn: ({ id }: { id: number }) =>
      apiClient.deviceFileService.Reparse({ id }),
    ...options,
  });
}

// ==============================
// 原始文件下载（blob 文件流，不走 apiClient unary）
// ==============================

// 从 Content-Disposition 解析文件名：优先 RFC5987 filename*=UTF-8''…，退化 filename="…"
function parseDispositionFileName(disposition?: string): string {
  if (!disposition) {
    return '';
  }
  const starMatch = disposition.match(/filename\*\s*=\s*utf-8''([^;]+)/i);
  if (starMatch?.[1]) {
    try {
      return decodeURIComponent(starMatch[1].trim());
    } catch {
      // 编码异常时退化到普通 filename
    }
  }
  const plainMatch = disposition.match(/filename\s*=\s*"?([^";]+)"?/i);
  return plainMatch?.[1]?.trim() ?? '';
}

// 下载设备文件原件：transport 层 axios blob（自动带 Bearer），文件名取自响应头，缺失用 fallbackName
export async function downloadDeviceFile(id: number, fallbackName: string) {
  const response = await RequestClient.getInstance().download(
    `admin/v1/device-files/${id}/download`,
  );
  const fileName =
    parseDispositionFileName(response.headers['content-disposition']) ||
    fallbackName;
  const objectUrl = URL.createObjectURL(response.data);
  try {
    const anchor = document.createElement('a');
    anchor.href = objectUrl;
    anchor.download = fileName;
    document.body.append(anchor);
    anchor.click();
    anchor.remove();
  } finally {
    URL.revokeObjectURL(objectUrl);
  }
}

// 文件大小人性化展示：契约 uint64 序列化为 JSON string，先 Number() 再换算
export function formatDeviceFileSize(size?: number | string): string {
  const bytes = Number(size ?? 0);
  if (!Number.isFinite(bytes) || bytes <= 0) {
    return '0 B';
  }
  if (bytes < 1024) {
    return `${bytes} B`;
  }
  if (bytes < 1024 * 1024) {
    return `${(bytes / 1024).toFixed(1)} KB`;
  }
  return `${(bytes / 1024 / 1024).toFixed(2)} MB`;
}

// ==============================
// 状态枚举工具（status 为小写字符串四态，非 proto 枚举）
// ==============================

const DEVICE_FILE_STATUS = [
  'received',
  'pending_assoc',
  'associated',
  'parse_failed',
] as const;

export const deviceFileStatusList = computed(() =>
  DEVICE_FILE_STATUS.map((v) => ({
    value: v,
    label: t(`enum.deviceFile.status.${v}`),
  })),
);

export function deviceFileStatusToName(status?: string) {
  return status ? t(`enum.deviceFile.status.${status}`) : '';
}

export function deviceFileStatusToColor(status?: string) {
  switch (status) {
    case 'associated': {
      return '#52C41A';
    }
    case 'parse_failed': {
      return '#FF4D4F';
    }
    case 'pending_assoc': {
      return '#FA8C16';
    }
    case 'received': {
      return '#86909C';
    }
    default: {
      return '#C9CDD4';
    }
  }
}
