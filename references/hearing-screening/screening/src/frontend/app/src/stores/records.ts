// src/frontend/app/src/stores/records.ts
// MINI-HOME 模块：筛查记录 Pinia store（Composition API）
// 不持久化到 localStorage（每次 onShow 重新拉取，因后端可能推进状态）
import { defineStore } from 'pinia'
import { ref } from 'vue'
import { fetchMyRecords } from '@/api/subjects'
import type { SubjectRecord } from '@/types/subjects'

export const useRecordsStore = defineStore('records', () => {
  // 状态
  const records = ref<SubjectRecord[]>([])
  const loading = ref(false)
  const error = ref<string | null>(null)

  // 动作
  async function loadRecords() {
    loading.value = true
    error.value = null
    try {
      const res = await fetchMyRecords()
      records.value = res.records ?? []
    } catch (err: any) {
      error.value = err?.message || '加载失败'
      records.value = []
    } finally {
      loading.value = false
    }
  }

  function reset() {
    records.value = []
    loading.value = false
    error.value = null
  }

  return {
    records,
    loading,
    error,
    loadRecords,
    reset,
  }
})
