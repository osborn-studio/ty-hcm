import { useMutation, type UseMutationOptions } from '@tanstack/vue-query';

import { apiClient } from '#/api/client';
import { RequestClient } from '#/transport/rest';

/**
 * 从MinIO下载文件
 * @param bucketName 文件桶名称
 * @param objectName 对象名称
 * @param preferPresignedUrl 是否优先使用预签名URL下载
 * @param saveAsFileName 落盘文件名（可选；缺省沿用对象名，含路径分隔符时浏览器会自行清洗）
 */
export async function downloadFile(
  bucketName: string,
  objectName: string,
  preferPresignedUrl: boolean,
  saveAsFileName?: string,
) {
  if (preferPresignedUrl) {
    const resp = await apiClient.fileTransferService.DownloadFile({
      storageObject: { bucketName, objectName },
      preferPresignedUrl,
    });

    const url = (resp as any).downloadUrl || '';
    if (!url) return;

    console.log('Downloading file transfer...', url);

    const a = document.createElement('a');
    a.href = url;
    a.target = '_blank';
    a.download = saveAsFileName || objectName || 'download';
    document.body.append(a);
    a.click();
    a.remove();
    return;
  }

  // 直传模式：后端 file/download 以原始字节流响应（含 Content-Type/Disposition 头），
  // 必须走 responseType=blob 的下载通道；普通 JSON 链路会把二进制按文本解析导致文件损坏
  const resp = await RequestClient.getInstance().download(
    'admin/v1/file/download',
    {
      params: {
        'storageObject.bucketName': bucketName,
        'storageObject.objectName': objectName,
        preferPresignedUrl: false,
      },
    },
  );

  // blob 响应保留完整响应对象，文件内容在 data 中（类型随响应头自动带出）
  const blob = resp.data;
  const objectUrl = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = objectUrl;
  a.download = saveAsFileName || objectName || 'download';
  document.body.append(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(objectUrl);
}

/**
 * 上传文件到MinIO
 * @param bucketName 文件桶名称
 * @param fileDirectory 远端存储文件目录
 * @param fileData 文件数据
 * @param method 上传方法，支持 'post' 和 'put'
 * @param onUploadProgress 上传进度回调函数
 */
export async function uploadFile(
  bucketName: string,
  fileDirectory: string,
  fileData: File,
  method: 'post' | 'put' = 'post',
  onUploadProgress?: (progressEvent: any) => void,
) {
  const storageObject = JSON.stringify({
    bucketName,
    fileDirectory,
  });

  await RequestClient.getInstance().upload(
    'admin/v1/file/upload',
    {
      file: fileData,
      storageObject,
      sourceFileName: fileData.name,
      mime: fileData.type,
      size: fileData.size,
      method,
    },
    { onUploadProgress },
  );
}

/**
 * 上传文件到 MinIO 并返回访问地址（客服二维码等需要回填 URL 的场景）
 * @param bucketName 文件桶名称
 * @param fileDirectory 远端存储文件目录
 * @param fileData 文件数据
 * @returns 上传后的文件访问地址（后端 UploadFileResponse.objectName 即下载地址）
 */
export async function uploadFileWithResult(
  bucketName: string,
  fileDirectory: string,
  fileData: File,
): Promise<string> {
  // 组装存储对象描述（与既有 uploadFile 保持一致的协议）
  const storageObject = JSON.stringify({ bucketName, fileDirectory });

  // 上传并取回响应体中的访问地址
  const resp = await RequestClient.getInstance().upload(
    'admin/v1/file/upload',
    {
      file: fileData,
      storageObject,
      sourceFileName: fileData.name,
      mime: fileData.type,
      size: fileData.size,
      method: 'post',
    },
  );
  return (resp as any)?.objectName ?? '';
}

// -----------------------------------------------------------------------------
// 下载文件 Hook
// -----------------------------------------------------------------------------
export function useDownloadFile(
  options?: UseMutationOptions<
    void,
    Error,
    {
      bucketName: string;
      objectName: string;
      preferPresignedUrl?: boolean;
    }
  >,
) {
  return useMutation({
    mutationFn: async ({
      bucketName,
      objectName,
      preferPresignedUrl = false,
    }) => {
      return downloadFile(bucketName, objectName, preferPresignedUrl);
    },
    ...options,
  });
}

// -----------------------------------------------------------------------------
// 上传文件 Hook（支持进度）
// -----------------------------------------------------------------------------
export function useUploadFile(
  options?: UseMutationOptions<
    void,
    Error,
    {
      bucketName: string;
      file: File;
      fileDirectory: string;
      method?: 'post' | 'put';
      onUploadProgress?: (progressEvent: any) => void;
    }
  >,
) {
  return useMutation({
    mutationFn: async ({
      bucketName,
      fileDirectory,
      file,
      method = 'post',
      onUploadProgress,
    }) => {
      return uploadFile(
        bucketName,
        fileDirectory,
        file,
        method,
        onUploadProgress,
      );
    },
    ...options,
  });
}
