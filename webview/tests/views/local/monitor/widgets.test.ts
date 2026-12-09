import { describe, it } from 'vitest'

import CpuMem from '@/views/local/monitor/cpu_mem.vue'
import Disk from '@/views/local/monitor/disk.vue'
import Go from '@/views/local/monitor/go.vue'
import Gpu from '@/views/local/monitor/gpu.vue'
import Network from '@/views/local/monitor/network.vue'
import { expectVueComponents } from '../../../support/component'

describe('views/local/monitor', () => {
    it('exports all host monitor widgets', () => {
        expectVueComponents([CpuMem, Disk, Go, Gpu, Network])
    })
})
