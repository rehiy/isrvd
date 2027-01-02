<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import { isHandledRequestError } from '@/service/client'
import type { RemoteCredentialInfo, RemoteHostInfo, RemoteHostUpsert } from '@/service/types'

import BaseModal from '@/component/modal.vue'

@Component({
    expose: ['show'],
    components: { BaseModal },
    emits: ['success']
})
class HostEditModal extends Vue {
    portal = usePortal()
    @Setup(useId) readonly formId!: string

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    editId = ''
    formData: RemoteHostUpsert = { protocol: 'ssh', name: '', addr: '', description: '', credentialId: '', domain: '', user: '', password: '', privateKey: '' }
    credentials: RemoteCredentialInfo[] = []
    savedCredential: Pick<RemoteCredentialInfo, 'id' | 'name'> | null = null
    credentialsLoading = false
    credentialsFailed = false

    // ─── 计算属性 ───
    // 是否为编辑模式
    get isEdit() {
        return this.editId !== ''
    }

    // 弹窗标题
    get title() {
        return this.isEdit ? this.$t('编辑主机') : this.$t('添加主机')
    }

    // 当前选用的凭据
    get matchingCredentials() {
        return this.credentials.filter(c => (c.protocol || 'ssh') === this.formData.protocol)
    }

    get selectedCredential() {
        return this.matchingCredentials.find(c => c.id === this.formData.credentialId)
    }

    // ─── 方法 ───
    // 每次打开都刷新凭据；请求失败时保留上次读取的选项。
    async loadCredentials() {
        if (this.credentialsLoading) {
            return
        }
        this.credentialsLoading = true
        try {
            const res = await api.remoteCredentialList()
            this.credentials = res.payload ?? []
            this.credentialsFailed = false
        } catch (error) {
            if (!isHandledRequestError(error)) {
                throw error
            }
            this.credentialsFailed = true
        } finally {
            this.credentialsLoading = false
        }
    }

    // 切换凭据时清除手动填写的登录信息
    onCredentialChange() {
        this.formData.domain = ''
        this.formData.user = ''
        this.formData.password = ''
        this.formData.privateKey = ''
    }

    onProtocolChange() {
        this.formData.credentialId = ''
        this.onCredentialChange()
    }

    // 打开主机弹窗，未传主机时为新建。
    show(host: RemoteHostInfo | null = null) {
        this.editId = host?.id || ''
        this.formData = {
            protocol: host?.protocol || 'ssh',
            name: host?.name || '',
            addr: host?.addr || '',
            description: host?.description || '',
            credentialId: host?.credentialId || '',
            domain: host?.domain || '',
            user: host?.credentialId ? '' : host?.user || '',
            password: '',
            privateKey: ''
        }
        this.savedCredential = host?.credentialId
            ? { id: host.credentialId, name: host.credentialName || host.credentialId }
            : null
        this.isOpen = true
        void this.loadCredentials()
    }

    // 保存主机，绑定凭据时认证字段只提交凭据 ID。
    async handleConfirm() {
        if (this.modalLoading || !this.formData.name?.trim() || !this.formData.addr?.trim()) {
            return
        }
        if (this.formData.protocol !== 'vnc' && !this.formData.credentialId && !this.formData.user?.trim()) {
            return
        }

        this.modalLoading = true
        try {
            const submitData: RemoteHostUpsert = {
                name: this.formData.name,
                addr: this.formData.addr,
                description: this.formData.description,
            }

            const { protocol } = this.formData
            if (protocol === 'rdp' || protocol === 'vnc') {
                submitData.protocol = protocol
            }
            if (this.formData.credentialId) {
                submitData.credentialId = this.formData.credentialId
            } else {
                if (protocol === 'rdp') {
                    submitData.domain = this.formData.domain
                }
                submitData.user = this.formData.user
                submitData.password = this.formData.password
                if (protocol !== 'rdp' && protocol !== 'vnc') {
                    submitData.privateKey = this.formData.privateKey
                }
            }

            if (this.isEdit) {
                await api.remoteHostUpdate(this.editId, submitData)
                this.portal.showNotification('success', this.$t('主机更新成功'))
            } else {
                await api.remoteHostCreate(submitData)
                this.portal.showNotification('success', this.$t('主机添加成功'))
            }
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(HostEditModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="title" :loading="modalLoading" :confirm-form="formId" confirm-class="btn-emerald">
    <form :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
      <label class="block">
        <span class="form-label">{{ $t('协议') }}</span>
        <select v-model="formData.protocol" name="protocol" class="input" :disabled="isEdit" @change="onProtocolChange">
          <option value="ssh">SSH</option>
          <option value="rdp">RDP</option>
          <option value="vnc">VNC</option>
        </select>
      </label>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('名称') }} <span class="text-red-500">*</span></span>
          <input v-model="formData.name" type="text" :placeholder="$t('请输入主机名称')" required class="input" />
        </label>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('地址') }} <span class="text-red-500">*</span></span>
          <input v-model="formData.addr" type="text" :placeholder="$t('请输入主机地址')" required class="input" />
        </label>
        <p v-if="formData.protocol === 'rdp'" class="form-help">{{ $t('默认端口 3389') }}</p>
        <p v-else-if="formData.protocol === 'vnc'" class="form-help">VNC · TCP 5900</p>
        <p v-else class="form-help">{{ $t('格式：主机名或 IP [:端口]，如 192.168.1.100:2222，默认端口 22') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('描述') }}</span>
          <input v-model="formData.description" type="text" :placeholder="$t('请输入主机描述')" class="input" />
        </label>
        <p class="form-help">{{ $t('可选') }}</p>
      </div>

      <hr class="form-divider" />

      <!-- 认证信息 -->
      <div class="space-y-4">
        <div>
          <label class="block">
            <span class="form-label">{{ $t('选择凭据') }}</span>
            <select v-model="formData.credentialId" name="credentialId" class="input" :disabled="credentialsLoading" @change="onCredentialChange">
              <option value="">{{ credentialsLoading ? $t('加载中...') : $t('手动输入') }}</option>
              <option v-if="savedCredential && savedCredential.id === formData.credentialId && !selectedCredential" :value="savedCredential.id" disabled>
                {{ savedCredential.name }}
              </option>
              <option v-for="cred in matchingCredentials" :key="cred.id" :value="cred.id">
                {{ cred.name }} ({{ cred.user }})
              </option>
            </select>
          </label>
          <div v-if="!credentialsLoading && credentialsFailed" class="flex flex-wrap items-center gap-2 mt-2">
            <p class="form-help" role="status">{{ $t('加载失败') }}</p>
            <button type="button" class="btn btn-secondary btn-sm" @click="loadCredentials">{{ $t('重试') }}</button>
          </div>
        </div>
        <div v-if="selectedCredential?.user">
          <label class="block">
            <span class="form-label">{{ $t('用户名') }}</span>
            <input :value="selectedCredential.user" type="text" class="input bg-slate-50" disabled />
          </label>
          <p class="form-help">{{ $t('使用凭据中保存的用户名') }}</p>
        </div>
      </div>

      <!-- 手动输入认证信息 -->
      <div v-if="!formData.credentialId" class="space-y-4">
        <label v-if="formData.protocol === 'rdp'" class="block">
          <span class="form-label">{{ $t('域（可选）') }}</span>
          <input v-model.trim="formData.domain" type="text" class="input" />
        </label>
        <div v-if="formData.protocol !== 'vnc'">
          <label class="block">
            <span class="form-label">{{ $t('用户名') }} <span class="text-red-500">*</span></span>
            <input v-model="formData.user" type="text" :placeholder="$t('请输入用户名')" required class="input" autocomplete="off" />
          </label>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('密码') }}</span>
            <input v-model="formData.password" type="password" :maxlength="formData.protocol === 'vnc' ? 8 : undefined" :required="formData.protocol !== 'ssh' && !isEdit" :placeholder="isEdit ? $t('留空则保持不变') : $t('请输入登录密码')" class="input" autocomplete="new-password" />
          </label>
          <p v-if="formData.protocol === 'ssh'" class="form-help">{{ $t('可选') }}</p>
        </div>
        <div v-if="formData.protocol === 'ssh'">
          <label class="block">
            <span class="form-label">{{ $t('SSH 私钥') }}</span>
            <textarea
              v-model="formData.privateKey"
              rows="5"
              :placeholder="isEdit ? $t('留空则保持不变') : $t('请输入 SSH 私钥')"
              class="input font-mono text-xs"
              autocomplete="new-password"
              autocapitalize="off"
              :spellcheck="false"
            />
          </label>
          <p class="form-help">{{ $t('可选，PEM 格式私钥，以 "-----BEGIN" 开头，设置后优先使用私钥认证') }}</p>
        </div>
      </div>
    </form>

    <template #confirm-text>{{ isEdit ? $t('保存') : $t('添加') }}</template>
  </BaseModal>
</template>
