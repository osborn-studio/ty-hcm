// 统一使用同一套生成客户端，账套候选不放入跨会话查询缓存。
import type { BookOpening } from '#/api/generated/hcm/hcm/service/v1';

import { hcmApiClient } from '#/api/client';

const books = hcmApiClient.enterpriseBooks;

// 可用账套和核准资料随当前登录身份重新获取。
export function listBooks() {
  return books.ListBooks({});
}

// 后端重新校验账套选择，客户端不接受额外的管理权限参数。
export function selectBook(bookId: string) {
  return books.SelectBook({ bookId });
}

// 请求号由核准组合的确认流程创建，重试必须复用。
export function openBook(request: BookOpening) {
  return books.OpenBook(request);
}
