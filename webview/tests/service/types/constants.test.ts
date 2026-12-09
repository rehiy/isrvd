import { describe, expect, it } from 'vitest'

import { RouteAccessPerm } from '@/service/types/account'
import { COMPOSE_PROJECT_LABEL, COMPOSE_SERVICE_LABEL } from '@/service/types/docker'

describe('service/types', () => {
    it('exports runtime constants used by permissions and compose', () => {
        expect(RouteAccessPerm).toBe(0)
        expect(COMPOSE_PROJECT_LABEL).toBe('com.docker.compose.project')
        expect(COMPOSE_SERVICE_LABEL).toBe('com.docker.compose.service')
    })
})
