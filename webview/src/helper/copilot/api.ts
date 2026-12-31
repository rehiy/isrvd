import axios from 'axios'

import { useLocaleStore } from '@/stores'

import api from '@/service/api'

import { clearCopilotBlobs, packToolResult } from './blob'
import { sanitizeCopilotValue } from './sanitize'

/** 工具错误提示也展示给用户，按当前语言输出 */
const t = (key: string, ...args: (string | number)[]): string => useLocaleStore().t(key, ...args)

export interface CopilotAPIArgs {
    callRef: string
    arguments?: string
}

interface CopilotAPIPreview {
    method: string
    path: string
    summary: string
    query?: Record<string, unknown>
    body?: unknown
    error?: string
}

type CopilotAPIMode = 'query' | 'mutation'

interface OpenAPIParameter {
    in?: unknown
    name?: unknown
    required?: unknown
    schema?: unknown
}

interface OpenAPIOperation {
    method: string
    path: string
    operationId: string
    summary: string
    tag: string
    parameters?: OpenAPIParameter[]
    requestBody?: unknown
    requestBodyRequired: boolean
    toolUnsupportedReason: string
}

interface RegisteredOperation extends OpenAPIOperation {
    expiresAt: number
    failures: Map<string, number>
    loaded: boolean
}

interface BusinessArguments {
    path: Record<string, unknown>
    query: Record<string, unknown>
    body?: unknown
}

interface ResolvedCall {
    method: string
    path: string
    query: Record<string, unknown>
    body?: unknown
}

// 接口调用引用的有效期
const callRefTTL = 30 * 60 * 1000
// 相同请求的失败次数上限，防止模型反复重试
const maxIdenticalFailures = 2
// 已发给模型的接口调用引用
const callRefs = new Map<string, RegisteredOperation>()
// 取消当前对话的全部请求
let sessionController = new AbortController()

// 返回当前会话的取消信号，会话重置后失效。
export function copilotSessionSignal() {
    return sessionController.signal
}

// registerCopilotAPILookup 将 OpenAPI 查询结果转换为当前页面会话内可执行的引用。
// callRef 只存在于内存中，刷新页面后失效，模型无法自行拼接 method/path。
export function registerCopilotAPILookup(payload: unknown): unknown {
    cleanupExpiredCallRefs()
    if (!isRecord(payload)) {
        return payload
    }

    if (payload.mode === 'detail') {
        return registerOperationPayload(payload)
    }
    if (payload.mode === 'list' && Array.isArray(payload.operations)) {
        const operations = payload.operations.map(operation => isRecord(operation) ? registerOperationPayload(operation) : operation)
        return {
            ...payload,
            hint: operations.length
                ? '从 operations 选择带 callRef 的匹配项；没有 callRef 时按 toolUnsupportedReason 的说明操作。'
                : payload.hint,
            operations,
        }
    }
    return payload
}

// 重置会话：中止进行中的请求，清空接口引用和临时文件。
export function resetCopilotSession() {
    sessionController.abort()
    sessionController = new AbortController()
    callRefs.clear()
    clearCopilotBlobs()
}

// 生成调用预览，供用户在确认前查看实际请求。
export function previewCopilotAPICall(args: Partial<CopilotAPIArgs>): CopilotAPIPreview {
    const operation = getOperation(String(args.callRef || ''))
    if (!operation) {
        return { method: '', path: '', summary: '', error: t('调用引用不存在或已过期，请重新调用 lookup_api。') }
    }
    const parsed = parseBusinessArguments(args.arguments)
    if ('error' in parsed) {
        return { method: operation.method.toUpperCase(), path: operation.path, summary: operation.summary, error: parsed.error }
    }
    const path = fillPath(operation.path, parsed.value.path)
    return {
        method: operation.method.toUpperCase(),
        path: 'error' in path ? operation.path : path.value,
        summary: operation.summary,
        query: parsed.value.query,
        body: parsed.value.body,
        error: 'error' in path ? path.error : undefined,
    }
}

// executeCopilotAPI 是 Chat 工具调用 iSrvd REST API 的唯一入口。
// 模型只能提交 lookup_api 签发的 callRef，method/path 均从 OpenAPI 快照解析。
export async function executeCopilotAPI(args: CopilotAPIArgs, mode: CopilotAPIMode): Promise<unknown> {
    const callRef = String(args.callRef || '')
    const operation = getOperation(callRef)
    if (!operation) {
        return copilotError('UNKNOWN_CALL_REF', t('调用引用不存在或已过期，请重新调用 lookup_api。'), true)
    }

    const failureKey = canonicalArguments(args.arguments)
    if ((operation.failures.get(failureKey) || 0) >= maxIdenticalFailures) {
        return copilotError('RETRY_LIMIT', t('相同调用已连续失败两次，请重新查询接口或调整参数后再试。'), false)
    }

    const signal = copilotSessionSignal()
    const retired = () => signal.aborted || getOperation(callRef) !== operation
    const unavailable = () => copilotError('UNKNOWN_CALL_REF', t('调用引用不存在或已过期，请重新调用 lookup_api。'), true)
    const detail = await ensureOperationDetail(operation, signal)
    if (retired()) {
        return unavailable()
    }
    if ('error' in detail) {
        return recordFailure(operation, failureKey, detail.error)
    }
    if (operation.toolUnsupportedReason) {
        return copilotError('UNSUPPORTED_OPERATION', operation.toolUnsupportedReason, false)
    }

    const resolved = resolveCall(operation, args.arguments, mode)
    if ('error' in resolved) {
        return recordFailure(operation, failureKey, resolved.error)
    }

    try {
        const { method, path, query, body } = resolved.value
        if (method !== 'get' && method !== 'delete' && method !== 'put' && method !== 'patch' && method !== 'post') {
            return recordFailure(operation, failureKey, copilotError('UNKNOWN_OPERATION', t('OpenAPI 中的 HTTP 方法不受支持。'), false))
        }
        const res = await api.copilotOperationRun(method, path, query, body, signal)

        if (retired()) {
            return unavailable()
        }
        if (!isRecord(res) || typeof res.success !== 'boolean') {
            return recordFailure(operation, failureKey, copilotError('UNSUPPORTED_RESPONSE', t('接口未返回标准 JSON 响应，请改用页面操作。'), false))
        }
        operation.failures.delete(failureKey)
        return packToolResult({
            success: res?.success ?? true,
            message: res?.message ?? '',
            payload: res?.payload ?? null,
        })
    } catch (error) {
        return retired() ? unavailable() : recordFailure(operation, failureKey, httpError(error))
    }
}

// 将请求错误转为工具结果，并标明是否可以修正后重试。
export function httpError(error: unknown, prefix = ''): Record<string, unknown> {
    if (!axios.isAxiosError(error)) {
        return copilotError('EXECUTION_FAILED', prefix || (error instanceof Error ? error.message : '请求失败'), false)
    }
    const status = error.response?.status
    const data = error.response?.data
    const detail = isRecord(data) ? stringValue(data.message) : ''
    const message = [prefix, detail || error.message].filter(Boolean).join('：')
    if (!status) {
        return copilotError('TRANSIENT_FAILURE', message || '网络请求失败。', true)
    }
    if (status === 400 || status === 422) {
        return copilotError('INVALID_ARGUMENTS', message, true, status)
    }
    if (status === 401 || status === 403) {
        return copilotError('PERMISSION_DENIED', message, false, status)
    }
    if (status === 404) {
        return copilotError('RESOURCE_NOT_FOUND', message, true, status)
    }
    if (status === 409) {
        return copilotError('PRECONDITION_FAILED', message, true, status)
    }
    if (status === 429 || status >= 500) {
        return copilotError('SERVICE_UNAVAILABLE', message, true, status)
    }
    return copilotError('EXECUTION_FAILED', message, false, status)
}

// ─── 辅助函数 ───

// 为目录接口签发带有效期的 callRef，模型只能凭引用调用。
function registerOperationPayload(payload: Record<string, unknown>): Record<string, unknown> {
    const operation = operationFromPayload(payload)
    if (!operation) {
        return payload
    }
    if (operation.toolUnsupportedReason) {
        return { ...payload, hint: operation.toolUnsupportedReason }
    }

    const bytes = new Uint8Array(16)
    globalThis.crypto.getRandomValues(bytes)
    const suffix = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('')
    const callRef = `call_${suffix}`
    callRefs.set(callRef, {
        ...operation,
        expiresAt: Date.now() + callRefTTL,
        failures: new Map(),
        loaded: payload.mode === 'detail',
    })
    return {
        ...payload,
        callRef,
        hint: payload.mode === 'detail'
            ? '使用 callRef 调用 isrvd_api 或 isrvd_mutation；arguments 为 JSON 字符串，结构为 {"path":{},"query":{},"body":{}}。不要自行填写 HTTP 方法或路径。'
            : payload.hint,
    }
}

// 从目录响应提取接口定义，缺少必要字段时返回 null。
function operationFromPayload(payload: Record<string, unknown>): OpenAPIOperation | null {
    const method = stringValue(payload.method).toLowerCase()
    const path = stringValue(payload.path)
    const operationId = stringValue(payload.operationId)
    if (!method || !path || !operationId) {
        return null
    }
    return {
        method,
        path,
        operationId,
        summary: stringValue(payload.summary),
        tag: stringValue(payload.tag),
        parameters: Array.isArray(payload.parameters) ? payload.parameters.filter(isRecord) : undefined,
        requestBody: payload.requestBody,
        requestBodyRequired: payload.requestBodyRequired === true,
        toolUnsupportedReason: stringValue(payload.toolUnsupportedReason),
    }
}

// 补全接口的完整定义，定义已变化时要求重新查询。
async function ensureOperationDetail(operation: RegisteredOperation, signal: AbortSignal): Promise<{ value: RegisteredOperation } | { error: Record<string, unknown> }> {
    if (operation.loaded) {
        return { value: operation }
    }
    try {
        const res = await api.copilotCatalog({ path: operation.path, method: operation.method }, signal)
        const payload = res?.payload
        if (!isRecord(payload)) {
            return { error: copilotError('OPERATION_CHANGED', t('接口定义已变化，请重新调用 lookup_api。'), true) }
        }
        const detail = operationFromPayload(payload)
        if (!detail || payload.mode !== 'detail' || detail.operationId !== operation.operationId) {
            return { error: copilotError('OPERATION_CHANGED', t('接口定义已变化，请重新调用 lookup_api。'), true) }
        }
        Object.assign(operation, detail)
        operation.loaded = true
        return { value: operation }
    } catch (error) {
        return { error: httpError(error, '无法刷新接口定义') }
    }
}

// 校验调用参数并解析为实际请求；查询和变更操作必须使用各自的工具。
function resolveCall(operation: RegisteredOperation, source: string | undefined, mode: CopilotAPIMode): { value: ResolvedCall } | { error: Record<string, unknown> } {
    const isQuery = operation.method === 'get'
    if ((mode === 'query') !== isQuery) {
        const expected = isQuery ? 'isrvd_api' : 'isrvd_mutation'
        return { error: copilotError('WRONG_TOOL', t('该操作必须使用 {0}。', expected), true) }
    }

    const parsed = parseBusinessArguments(source)
    if ('error' in parsed) {
        return { error: copilotError('INVALID_ARGUMENTS', parsed.error, true) }
    }

    const parameters = operation.parameters || []
    const pathParameters = parameters.filter(parameter => parameter.in === 'path')
    const queryParameters = parameters.filter(parameter => parameter.in === 'query')
    const pathError = validateParameterGroup(parsed.value.path, pathParameters, 'path')
    if (pathError) {
        return { error: copilotError('INVALID_ARGUMENTS', pathError, true) }
    }
    const queryError = validateParameterGroup(parsed.value.query, queryParameters, 'query')
    if (queryError) {
        return { error: copilotError('INVALID_ARGUMENTS', queryError, true) }
    }

    const bodyError = validateRequestBody(parsed.value.body, operation.requestBody, operation.requestBodyRequired)
    if (bodyError) {
        return { error: copilotError('INVALID_ARGUMENTS', bodyError, true) }
    }

    const path = fillPath(operation.path, parsed.value.path)
    if ('error' in path) {
        return { error: copilotError('INVALID_ARGUMENTS', path.error, true) }
    }
    const target = path.value.replace(/^\/+/, '')
    if (!target || target.includes('://') || target.split('/').includes('..')) {
        return { error: copilotError('INVALID_ARGUMENTS', t('解析后的 API 路径不是合法的站内路径。'), false) }
    }

    return {
        value: {
            method: operation.method,
            path: target,
            query: parsed.value.query,
            body: parsed.value.body,
        },
    }
}

// 解析 JSON 字符串参数，只接受 path、query 和 body。
function parseBusinessArguments(source?: string): { value: BusinessArguments } | { error: string } {
    if (!source) {
        return { value: { path: {}, query: {} } }
    }
    let parsed: unknown
    try {
        parsed = JSON.parse(source)
    } catch {
        return { error: t('arguments 不是合法 JSON。') }
    }
    if (!isRecord(parsed)) {
        return { error: t('arguments 必须是 JSON 对象。') }
    }
    const unknown = Object.keys(parsed).filter(key => !['path', 'query', 'body'].includes(key))
    if (unknown.length) {
        return { error: `arguments 包含未知字段：${unknown.join(', ')}。` }
    }
    if (parsed.path !== undefined && !isRecord(parsed.path)) {
        return { error: t('arguments.path 必须是对象。') }
    }
    if (parsed.query !== undefined && !isRecord(parsed.query)) {
        return { error: t('arguments.query 必须是对象。') }
    }
    return {
        value: {
            path: isRecord(parsed.path) ? parsed.path : {},
            query: isRecord(parsed.query) ? parsed.query : {},
            body: parsed.body,
        },
    }
}

// 返回键序无关的参数文本，用于识别重复的失败调用。
function canonicalArguments(source?: string): string {
    if (!source?.trim()) {
        return '{}'
    }
    try {
        const sorted = (value: unknown): unknown => {
            if (Array.isArray(value)) {
                return value.map(sorted)
            }
            if (isRecord(value)) {
                return Object.fromEntries(Object.keys(value).sort().map(key => [key, sorted(value[key])]))
            }
            return value
        }
        return JSON.stringify(sorted(JSON.parse(source)))
    } catch {
        // 非法 JSON 仍按原文计数，让同一格式错误不会无限重试。
        return source.trim()
    }
}

// 校验一组路径或查询参数，返回错误文本，通过时为空。
function validateParameterGroup(values: Record<string, unknown>, parameters: OpenAPIParameter[], group: string): string {
    const allowed = new Set(parameters.map(parameter => stringValue(parameter.name)).filter(Boolean))
    const unknown = Object.keys(values).filter(name => !allowed.has(name))
    if (unknown.length) {
        return `${group} 包含接口未声明的参数：${unknown.join(', ')}。`
    }

    for (const parameter of parameters) {
        const name = stringValue(parameter.name)
        const value = values[name]
        if (parameter.required === true && (value === undefined || value === null || value === '')) {
            return `${group}.${name} 是必填参数。`
        }
        if (value !== undefined) {
            const error = validateSchema(value, parameter.schema, `${group}.${name}`)
            if (error) {
                return error
            }
        }
    }
    return ''
}

// 校验请求体是否缺失及是否符合 schema，返回错误文本，通过时为空。
function validateRequestBody(body: unknown, schema: unknown, required: boolean): string {
    if (schema === undefined || schema === null) {
        return body === undefined ? '' : '该接口不接受 body。'
    }
    if (body === undefined) {
        if (required) {
            return 'body 是必填参数。'
        }
        const requiredFields = isRecord(schema) && Array.isArray(schema.required) ? schema.required : []
        return requiredFields.length ? `body 缺少必填字段：${requiredFields.join(', ')}。` : ''
    }
    return validateSchema(body, schema, 'body')
}

// 递归校验值是否符合 JSON Schema 子集，返回首个错误，通过时为空。
function validateSchema(value: unknown, schema: unknown, path: string): string {
    if (!isRecord(schema)) {
        return ''
    }
    if (Array.isArray(schema.enum) && !schema.enum.some(item => Object.is(item, value))) {
        return `${path} 必须是以下值之一：${schema.enum.map(String).join(', ')}。`
    }

    const type = stringValue(schema.type)
    if (type === 'object') {
        if (!isRecord(value)) {
            return `${path} 必须是对象。`
        }
        const properties = isRecord(schema.properties) ? schema.properties : {}
        const required = Array.isArray(schema.required) ? schema.required.map(String) : []
        for (const name of required) {
            if (value[name] === undefined || value[name] === null || value[name] === '') {
                return `${path}.${name} 是必填字段。`
            }
        }
        if (schema.additionalProperties === false) {
            const unknown = Object.keys(value).filter(name => !(name in properties))
            if (unknown.length) {
                return `${path} 包含未知字段：${unknown.join(', ')}。`
            }
        }
        for (const [name, child] of Object.entries(value)) {
            if (name in properties) {
                const error = validateSchema(child, properties[name], `${path}.${name}`)
                if (error) {
                    return error
                }
            }
        }
        return ''
    }
    if (type === 'array') {
        if (!Array.isArray(value)) {
            return `${path} 必须是数组。`
        }
        for (let index = 0; index < value.length; index++) {
            const error = validateSchema(value[index], schema.items, `${path}[${index}]`)
            if (error) {
                return error
            }
        }
        return ''
    }
    if (type === 'string' && typeof value !== 'string') {
        return `${path} 必须是字符串。`
    }
    if (type === 'boolean' && typeof value !== 'boolean') {
        return `${path} 必须是布尔值。`
    }
    if (type === 'number' && typeof value !== 'number') {
        return `${path} 必须是数字。`
    }
    if (type === 'integer' && !Number.isInteger(value)) {
        return `${path} 必须是整数。`
    }
    return ''
}

// 将参数编码后填入路径模板，缺少参数时返回错误。
function fillPath(template: string, values: Record<string, unknown>): { value: string } | { error: string } {
    let path = template
    for (const name of template.match(/\{([^}]+)\}/g)?.map(value => value.slice(1, -1)) || []) {
        const value = values[name]
        if (value === undefined || value === null || value === '') {
            return { error: `path.${name} 是必填参数。` }
        }
        path = path.replace(`{${name}}`, encodeURIComponent(String(value)))
    }
    return { value: path }
}

// 累计同一参数的失败次数并返回原错误。
function recordFailure(operation: RegisteredOperation, key: string, error: Record<string, unknown>): Record<string, unknown> {
    operation.failures.set(key, (operation.failures.get(key) || 0) + 1)
    return error
}

// 构造脱敏后的工具错误结果。
function copilotError(kind: string, message: string, recoverable: boolean, status?: number): Record<string, unknown> {
    return {
        success: false,
        message: sanitizeCopilotValue(message),
        error: {
            kind,
            recoverable,
            ...(status ? { status } : {}),
        },
    }
}

// 查找 callRef 对应的接口，过期引用会被删除。
function getOperation(callRef: string): RegisteredOperation | null {
    const operation = callRefs.get(callRef)
    if (!operation) {
        return null
    }
    if (operation.expiresAt <= Date.now()) {
        callRefs.delete(callRef)
        return null
    }
    return operation
}

// 清除过期的 callRef。
function cleanupExpiredCallRefs() {
    const now = Date.now()
    for (const [callRef, operation] of callRefs) {
        if (operation.expiresAt <= now) {
            callRefs.delete(callRef)
        }
    }
}

// 判断是否为普通对象，排除 null 和数组。
function isRecord(value: unknown): value is Record<string, unknown> {
    return typeof value === 'object' && value !== null && !Array.isArray(value)
}

// 返回字符串值，其他类型返回空字符串。
function stringValue(value: unknown): string {
    return typeof value === 'string' ? value : ''
}
