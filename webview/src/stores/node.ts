import { defineStore } from 'pinia'
import { ref } from 'vue'

import api from '@/service/api'
import type { NodeInfo } from '@/service/types'

import { POLL_INTERVAL } from '@/helper/format'

/**
 * 节点 Store（仅中控模式使用）
 *
 * 持有节点列表，供头部节点切换器、节点管理与端口转发页共用。
 * 当前节点由页面所在的路径决定（/n/<节点ID>/，见 helper/node.ts），切换节点是一次整页跳转，不放进 store。
 */
export const useNodeStore = defineStore('node', () => {
    // ─── 状态定义 ───

    const nodes = ref<NodeInfo[]>([])
    const loading = ref(true) // 首次加载或手动刷新期间为 true；静默刷新不改变它
    const fetching = ref(false)
    const loadFailed = ref(false) // 最近一次加载失败；用于区分「加载失败」与「暂无节点」

    // ─── 操作定义 ───

    // 并发调用共用同一次请求，避免轮询与手动刷新叠加
    let inflight: Promise<void> | null = null

    let generation = 0

    // 加载节点列表，进行中的请求不重复发起
    function load(silent = false) {
        if (!silent) {
            loading.value = true
        }
        if (inflight) {
            return inflight
        }
        const requestGeneration = generation
        fetching.value = true
        inflight = api.nodeList()
            .then(res => {
                if (requestGeneration === generation) {
                    nodes.value = res.payload || []
                    loadFailed.value = false
                }
            })
            .catch(() => {
                if (requestGeneration === generation) {
                    loadFailed.value = true
                }
            })
            .finally(() => {
                if (requestGeneration === generation) {
                    inflight = null
                    fetching.value = false
                    loading.value = false
                }
            })
        return inflight
    }

    // 修改节点后刷新，丢弃修改前发出的请求
    function refreshAfterWrite() {
        generation++
        inflight = null
        return load(true)
    }

    // 进入节点管理页面时立即静默刷新，再开始轮询。
    function poll() {
        load(true)
        const timer = setInterval(() => load(true), POLL_INTERVAL)
        return () => clearInterval(timer)
    }

    // 清空节点列表并作废未完成的请求
    function reset() {
        generation++
        inflight = null
        nodes.value = []
        loading.value = true
        fetching.value = false
        loadFailed.value = false
    }

    return {
        // 状态
        nodes,
        loading,
        fetching,
        loadFailed,
        // 操作
        load,
        refreshAfterWrite,
        poll,
        reset,
    }
})
