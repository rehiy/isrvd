import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import type { ComposeDeployResult, SwarmDeployment } from '@/service/types'

type Submission = { projectName: string, session: number, at: number, supported: boolean } & SwarmDeployment

export const useSwarmDeploymentStore = defineStore('swarm-deployment', () => {
    const latest = shallowRef<Submission | null>(null)

    const isOpen = ref(false)

    function record(result: ComposeDeployResult | undefined, session: number, fallbackName = '') {
        latest.value = {
            projectName: result?.projectName || fallbackName,
            session,
            at: Date.now(),
            supported: !!result?.deployment,
            services: result?.deployment?.services || [],
        }
        isOpen.value = true
    }

    function reset() {
        isOpen.value = false
        latest.value = null
    }

    return { latest, isOpen, record, reset }
})
