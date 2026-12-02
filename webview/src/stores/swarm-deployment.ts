import { defineStore } from 'pinia'
import { shallowRef } from 'vue'

import type { ComposeDeployResult, SwarmDeployment } from '@/service/types'

type Submission = { projectName: string, session: number, at: number } & SwarmDeployment

export const useSwarmDeploymentStore = defineStore('swarm-deployment', () => {
    const latest = shallowRef<Submission | null>(null)

    function record(result: ComposeDeployResult, session: number) {
        latest.value = result.deployment
            ? { projectName: result.projectName, session, at: Date.now(), services: result.deployment.services }
            : null
    }

    function reset() {
        latest.value = null
    }

    return { latest, record, reset }
})
