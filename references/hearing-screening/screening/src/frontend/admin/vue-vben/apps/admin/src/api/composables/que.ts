import type {
  questionnaireservicev1_GetProblemRequest,
  questionnaireservicev1_GetProblemTagRequest,
  questionnaireservicev1_GetQuestionnaireRequest,
  questionnaireservicev1_GetQuestionnaireUsageRequest,
  questionnaireservicev1_ListProblemResponse,
  questionnaireservicev1_ListProblemsByTagRequest,
  questionnaireservicev1_ListProblemTagResponse,
  questionnaireservicev1_ListQuestionnaireResponse,
  questionnaireservicev1_Problem,
  questionnaireservicev1_ProblemDetailResponse,
  questionnaireservicev1_ProblemTag,
  questionnaireservicev1_ProblemTagDetailResponse,
  questionnaireservicev1_Questionnaire,
  questionnaireservicev1_QuestionnaireDetailResponse,
  questionnaireservicev1_QuestionnaireItem,
  questionnaireservicev1_QuestionnaireUsageResponse,
  questionnaireservicev1_ScoringPreviewRequest,
  questionnaireservicev1_ScoringPreviewResponse,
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
import { makeUpdateMask, type PaginationQuery } from '#/transport/rest';

const t = i18n.global.t;

// ==============================
// 问题库管理 (Problem) — QUE-01
// ==============================

export function useListProblems(
  query: PaginationQuery,
  options?: UseQueryOptions<questionnaireservicev1_ListProblemResponse, Error>,
) {
  return useQuery({
    queryKey: ['listProblems', query],
    queryFn: () => apiClient.problemService.List(query.toRawParams()),
    ...options,
  });
}

// 命令式拉取问题列表（用于非响应式场景）
export async function fetchListProblems(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listProblems', params],
    queryFn: () => apiClient.problemService.List(params.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}

export function useGetProblem(
  req: questionnaireservicev1_GetProblemRequest,
  options?: UseQueryOptions<
    questionnaireservicev1_ProblemDetailResponse,
    Error
  >,
) {
  return useQuery({
    queryKey: ['getProblem', req],
    queryFn: () => apiClient.problemService.Get(req),
    ...options,
  });
}

// 命令式拉取问题详情（drawer 回查用）
export async function fetchProblem(
  params: questionnaireservicev1_GetProblemRequest,
) {
  return queryClient.fetchQuery({
    queryKey: ['getProblem', params],
    queryFn: () => apiClient.problemService.Get(params),
    staleTime: 0,
    retry: 0,
  });
}

// 创建问题：view 层传裸 values，内部包 { data }
export function useCreateProblem(
  options?: UseMutationOptions<object, Error, Record<string, any>>,
) {
  return useMutation({
    mutationFn: (values: Record<string, any>) =>
      apiClient.problemService.Create({
        data: { ...values } as questionnaireservicev1_Problem,
      }),
    ...options,
  });
}

export function useUpdateProblem(
  options?: UseMutationOptions<
    object,
    Error,
    { id: number; values: Record<string, any> }
  >,
) {
  return useMutation({
    mutationFn: ({ id, values }: { id: number; values: Record<string, any> }) =>
      apiClient.problemService.Update({
        id,
        data: { ...values } as questionnaireservicev1_Problem,
        updateMask: makeUpdateMask(Object.keys(values ?? {})),
      }),
    ...options,
  });
}

// 批量删除问题：view 层传 { ids }
export function useDeleteProblem(
  options?: UseMutationOptions<object, Error, { ids: number[] }>,
) {
  return useMutation({
    mutationFn: ({ ids }: { ids: number[] }) =>
      apiClient.problemService.Delete({ ids }),
    ...options,
  });
}

// ==============================
// 问题标签管理 (ProblemTag) — QUE-03
// ==============================

export function useListProblemTags(
  query: PaginationQuery,
  options?: UseQueryOptions<
    questionnaireservicev1_ListProblemTagResponse,
    Error
  >,
) {
  return useQuery({
    queryKey: ['listProblemTags', query],
    queryFn: () => apiClient.problemTagService.List(query.toRawParams()),
    ...options,
  });
}

// 命令式拉取标签列表（ApiSelect 远程用）
export async function fetchListProblemTags(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listProblemTags', params],
    queryFn: () => apiClient.problemTagService.List(params.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}

export function useGetProblemTag(
  req: questionnaireservicev1_GetProblemTagRequest,
  options?: UseQueryOptions<
    questionnaireservicev1_ProblemTagDetailResponse,
    Error
  >,
) {
  return useQuery({
    queryKey: ['getProblemTag', req],
    queryFn: () => apiClient.problemTagService.Get(req),
    ...options,
  });
}

export async function fetchProblemTag(
  params: questionnaireservicev1_GetProblemTagRequest,
) {
  return queryClient.fetchQuery({
    queryKey: ['getProblemTag', params],
    queryFn: () => apiClient.problemTagService.Get(params),
    staleTime: 0,
    retry: 0,
  });
}

// 创建标签：view 层传裸 values
export function useCreateProblemTag(
  options?: UseMutationOptions<object, Error, Record<string, any>>,
) {
  return useMutation({
    mutationFn: (values: Record<string, any>) =>
      apiClient.problemTagService.Create({
        data: { ...values } as questionnaireservicev1_ProblemTag,
      }),
    ...options,
  });
}

export function useUpdateProblemTag(
  options?: UseMutationOptions<
    object,
    Error,
    { id: number; values: Record<string, any> }
  >,
) {
  return useMutation({
    mutationFn: ({ id, values }: { id: number; values: Record<string, any> }) =>
      apiClient.problemTagService.Update({
        id,
        data: { ...values } as questionnaireservicev1_ProblemTag,
        updateMask: makeUpdateMask(Object.keys(values ?? {})),
      }),
    ...options,
  });
}

// 批量删除标签：view 层传 { ids }
export function useDeleteProblemTag(
  options?: UseMutationOptions<object, Error, { ids: number[] }>,
) {
  return useMutation({
    mutationFn: ({ ids }: { ids: number[] }) =>
      apiClient.problemTagService.Delete({ ids }),
    ...options,
  });
}

export function useListProblemsByTag(
  req: questionnaireservicev1_ListProblemsByTagRequest,
  options?: UseQueryOptions<questionnaireservicev1_ListProblemResponse, Error>,
) {
  return useQuery({
    queryKey: ['listProblemsByTag', req],
    queryFn: () => apiClient.problemTagService.ListProblemsByTag(req),
    ...options,
  });
}

// 命令式按标签反查问题（problems-drawer 用）
export async function fetchListProblemsByTag(
  req: questionnaireservicev1_ListProblemsByTagRequest,
) {
  return queryClient.fetchQuery({
    queryKey: ['listProblemsByTag', req],
    queryFn: () => apiClient.problemTagService.ListProblemsByTag(req),
    staleTime: 0,
    retry: 0,
  });
}

// ==============================
// 问卷管理 (Questionnaire) — QUE-04~QUE-12
// ==============================

export function useListQuestionnaires(
  query: PaginationQuery,
  options?: UseQueryOptions<
    questionnaireservicev1_ListQuestionnaireResponse,
    Error
  >,
) {
  return useQuery({
    queryKey: ['listQuestionnaires', query],
    queryFn: () => apiClient.questionnaireService.List(query.toRawParams()),
    ...options,
  });
}

// 命令式拉取问卷列表（template 回查用）
export async function fetchListQuestionnaires(params: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['listQuestionnaires', params],
    queryFn: () => apiClient.questionnaireService.List(params.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}

export function useGetQuestionnaire(
  req: questionnaireservicev1_GetQuestionnaireRequest,
  options?: UseQueryOptions<
    questionnaireservicev1_QuestionnaireDetailResponse,
    Error
  >,
) {
  return useQuery({
    queryKey: ['getQuestionnaire', req],
    queryFn: () => apiClient.questionnaireService.Get(req),
    ...options,
  });
}

export async function fetchQuestionnaire(
  params: questionnaireservicev1_GetQuestionnaireRequest,
) {
  return queryClient.fetchQuery({
    queryKey: ['getQuestionnaire', params],
    queryFn: () => apiClient.questionnaireService.Get(params),
    staleTime: 0,
    retry: 0,
  });
}

// 创建问卷：view 层传裸 values
export function useCreateQuestionnaire(
  options?: UseMutationOptions<object, Error, Record<string, any>>,
) {
  return useMutation({
    mutationFn: (values: Record<string, any>) =>
      apiClient.questionnaireService.Create({
        data: { ...values } as questionnaireservicev1_Questionnaire,
      }),
    ...options,
  });
}

export function useUpdateQuestionnaire(
  options?: UseMutationOptions<
    object,
    Error,
    { id: number; values: Record<string, any> }
  >,
) {
  return useMutation({
    mutationFn: ({ id, values }: { id: number; values: Record<string, any> }) =>
      apiClient.questionnaireService.Update({
        id,
        data: { ...values } as questionnaireservicev1_Questionnaire,
        updateMask: makeUpdateMask(Object.keys(values ?? {})),
      }),
    ...options,
  });
}

// 批量删除问卷：view 层传 { ids }
export function useDeleteQuestionnaire(
  options?: UseMutationOptions<object, Error, { ids: number[] }>,
) {
  return useMutation({
    mutationFn: ({ ids }: { ids: number[] }) =>
      apiClient.questionnaireService.Delete({ ids }),
    ...options,
  });
}

// ==============================
// 问卷题目挂载 (QuestionnaireItem) — QUE-08
// ==============================

// 创建挂载：view 调 createItem({ questionnaireId, ...values })
export function useCreateQuestionnaireItem(
  options?: UseMutationOptions<
    object,
    Error,
    { questionnaireId: number } & Record<string, any>
  >,
) {
  return useMutation({
    mutationFn: ({ questionnaireId, ...values }) =>
      apiClient.questionnaireService.CreateItem({
        questionnaireId,
        data: { ...values } as questionnaireservicev1_QuestionnaireItem,
      }),
    ...options,
  });
}

export function useUpdateQuestionnaireItem(
  options?: UseMutationOptions<
    object,
    Error,
    { id: number; questionnaireId: number; values: Record<string, any> }
  >,
) {
  return useMutation({
    mutationFn: ({
      id,
      questionnaireId,
      values,
    }: {
      id: number;
      questionnaireId: number;
      values: Record<string, any>;
    }) =>
      apiClient.questionnaireService.UpdateItem({
        id,
        questionnaireId,
        data: { ...values } as questionnaireservicev1_QuestionnaireItem,
        updateMask: makeUpdateMask(Object.keys(values ?? {})),
      }),
    ...options,
  });
}

// 删除挂载：单条 { id, questionnaireId }
export function useDeleteQuestionnaireItem(
  options?: UseMutationOptions<
    object,
    Error,
    { id: number; questionnaireId: number }
  >,
) {
  return useMutation({
    mutationFn: ({
      id,
      questionnaireId,
    }: {
      id: number;
      questionnaireId: number;
    }) => apiClient.questionnaireService.DeleteItem({ id, questionnaireId }),
    ...options,
  });
}

// ==============================
// 问卷自定义动作 (生命周期 / 模板 / 使用情况 / 计分)
// ==============================

export function usePublishQuestionnaire(
  options?: UseMutationOptions<object, Error, { id: number }>,
) {
  return useMutation({
    mutationFn: ({ id }: { id: number }) =>
      apiClient.questionnaireService.Publish({ id }),
    ...options,
  });
}

export function useUnpublishQuestionnaire(
  options?: UseMutationOptions<object, Error, { id: number }>,
) {
  return useMutation({
    mutationFn: ({ id }: { id: number }) =>
      apiClient.questionnaireService.Unpublish({ id }),
    ...options,
  });
}

export function useCopyQuestionnaire(
  options?: UseMutationOptions<
    object,
    Error,
    { name: string; sourceId: number }
  >,
) {
  return useMutation({
    mutationFn: ({ sourceId, name }: { name: string; sourceId: number }) =>
      apiClient.questionnaireService.Copy({ sourceId, name }),
    ...options,
  });
}

export function useFromTemplate(
  options?: UseMutationOptions<
    object,
    Error,
    { name: string; templateId: number }
  >,
) {
  return useMutation({
    mutationFn: ({ templateId, name }: { name: string; templateId: number }) =>
      apiClient.questionnaireService.FromTemplate({ templateId, name }),
    ...options,
  });
}

export function useSaveAsTemplate(
  options?: UseMutationOptions<
    object,
    Error,
    { name: string; sourceId: number }
  >,
) {
  return useMutation({
    mutationFn: ({ sourceId, name }: { name: string; sourceId: number }) =>
      apiClient.questionnaireService.SaveAsTemplate({ sourceId, name }),
    ...options,
  });
}

export function useListQuestionnaireUsage(
  req: questionnaireservicev1_GetQuestionnaireUsageRequest,
  options?: UseQueryOptions<
    questionnaireservicev1_QuestionnaireUsageResponse,
    Error
  >,
) {
  return useQuery({
    queryKey: ['questionnaireUsage', req],
    queryFn: () => apiClient.questionnaireService.GetUsage(req),
    ...options,
  });
}

export function useScoringPreview(
  req: questionnaireservicev1_ScoringPreviewRequest,
  options?: UseQueryOptions<
    questionnaireservicev1_ScoringPreviewResponse,
    Error
  >,
) {
  return useQuery({
    queryKey: ['scoringPreview', req],
    queryFn: () => apiClient.questionnaireService.ScoringPreview(req),
    ...options,
  });
}

// ==============================
// 枚举工具函数 (questionType / questionnaireStatus / sourceType)
// ==============================

// 题型枚举：proto3 JSON 序列化为大写名，键用 enum.que.* 命名空间
const QUESTION_TYPES = [
  'SINGLE',
  'MULTIPLE',
  'TEXT',
  'IMAGE',
  'COMPOSITE',
] as const;

export const questionTypeList = computed(() =>
  QUESTION_TYPES.map((v) => ({
    value: v,
    label: t(`enum.que.questionType.${v}`),
  })),
);

export function questionTypeToName(questionType?: string) {
  return questionType ? t(`enum.que.questionType.${questionType}`) : '';
}

export function questionTypeToColor(questionType?: string) {
  switch (questionType) {
    case 'COMPOSITE': {
      return '#FA8C16';
    }
    case 'IMAGE': {
      return '#722ED1';
    }
    case 'MULTIPLE': {
      return '#13C2C2';
    }
    case 'SINGLE': {
      return '#1677FF';
    }
    case 'TEXT': {
      return '#8C8C8C';
    }
    default: {
      return '#C9CDD4';
    }
  }
}

// 问卷状态枚举
const QUESTIONNAIRE_STATUS = ['DRAFT', 'PUBLISHED', 'LOCKED'] as const;

export const questionnaireStatusList = computed(() =>
  QUESTIONNAIRE_STATUS.map((v) => ({
    value: v,
    label: t(`enum.que.questionnaireStatus.${v}`),
  })),
);

export function questionnaireStatusToName(status?: string) {
  return status ? t(`enum.que.questionnaireStatus.${status}`) : '';
}

export function questionnaireStatusToColor(status?: string) {
  switch (status) {
    case 'DRAFT': {
      return '#86909C';
    }
    case 'LOCKED': {
      return '#ff4d4f';
    }
    case 'PUBLISHED': {
      return '#52C41A';
    }
    default: {
      return '#C9CDD4';
    }
  }
}

// 来源类型枚举
const SOURCE_TYPES = ['NEW', 'TEMPLATE', 'COPY'] as const;

export const sourceTypeList = computed(() =>
  SOURCE_TYPES.map((v) => ({
    value: v,
    label: t(`enum.que.sourceType.${v}`),
  })),
);

export function sourceTypeToName(sourceType?: string) {
  return sourceType ? t(`enum.que.sourceType.${sourceType}`) : '';
}
