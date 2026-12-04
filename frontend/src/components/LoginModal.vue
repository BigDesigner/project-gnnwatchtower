<template>
  <div v-if="isOpen" class="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/90 backdrop-blur-md">
    <div class="bg-[#141820] border border-[#232936] rounded-xl max-w-sm w-full p-6 flex flex-col gap-5 shadow-2xl text-xs">
      <!-- Brand Logo -->
      <div class="flex flex-col items-center gap-2 text-center">
        <div class="w-10 h-10 rounded-lg bg-[#232936] flex items-center justify-center text-txt-primary">
          <span class="material-symbols-outlined text-[24px] text-blue-400">token</span>
        </div>
        <h2 class="text-base font-semibold text-white">GNNwatchtower</h2>
        <p class="text-txt-muted text-[11px]">Altyapı ve Ağ Yönetim Konsolu Girişi</p>
      </div>

      <details v-if="setupRequired" class="rounded border border-[#283142] bg-[#0c0e12] p-3 text-[11px] text-txt-secondary leading-relaxed">
        <summary class="cursor-pointer font-medium text-txt-primary">İlk kez mi giriş yapıyorsunuz?</summary>
        <p class="mt-2">Yeni kurulumda kullanıcı adı <strong>admin</strong>, parola <strong>admin</strong>. İlk girişte kendi parolanızı belirlemeniz istenir.</p>
        <p class="mt-2">Güncelleme mevcut hesapların parolasını sıfırlamaz. Daha önce belirlediğiniz parolayı kullanın; kurulumu başka biri yaptıysa giriş bilgilerini sistem yöneticinizden alın.</p>
      </details>

      <!-- Login Form -->
      <form @submit.prevent="handleLogin" class="flex flex-col gap-3.5">
        <div class="flex flex-col gap-1">
          <label class="text-txt-muted font-medium">Kullanıcı Adı</label>
          <input 
            v-model="username" 
            required 
            autofocus
            placeholder="Kullanıcı Adı"
            autocomplete="username"
            class="bg-[#0c0e12] border border-[#232936] rounded px-3 py-2 text-txt-primary focus:outline-none focus:border-blue-500"
          />
        </div>

        <div class="flex flex-col gap-1">
          <label class="text-txt-muted font-medium">Parola</label>
          <div class="relative">
            <input 
              v-model="password" 
              :type="showPassword ? 'text' : 'password'"
              required 
              placeholder="••••••••"
              autocomplete="current-password"
              class="w-full bg-[#0c0e12] border border-[#232936] rounded pl-3 pr-9 py-2 text-txt-primary focus:outline-none focus:border-blue-500"
            />
            <button
              type="button"
              @click="showPassword = !showPassword"
              class="absolute right-2.5 top-1/2 -translate-y-1/2 text-txt-muted hover:text-white"
              aria-label="Parolayı göster/gizle"
            >
              <span class="material-symbols-outlined text-[16px]">{{ showPassword ? 'visibility_off' : 'visibility' }}</span>
            </button>
          </div>
        </div>

        <div v-if="errorMessage" class="p-2 rounded bg-rose-500/10 border border-rose-500/20 text-rose-400 text-[11px]">
          {{ errorMessage }}
        </div>

        <button 
          type="submit" 
          :disabled="isSubmitting"
          class="w-full mt-2 py-2 bg-blue-600 hover:bg-blue-500 disabled:opacity-50 text-white font-medium rounded transition-colors"
        >
          {{ isSubmitting ? 'Doğrulanıyor...' : 'Giriş Yap' }}
        </button>
      </form>
    </div>
  </div>
</template>

<script setup>
import { ref, watch, onUnmounted } from 'vue'
import api from '../services/api'

const props = defineProps({
  isOpen: Boolean
})

const emit = defineEmits(['logged-in'])

const username = ref('admin')
const password = ref('')
const showPassword = ref(false)
const isSubmitting = ref(false)
const errorMessage = ref('')
const setupRequired = ref(false)
let setupRequest = 0
watch(() => props.isOpen, async open => {
  const request = ++setupRequest
  setupRequired.value = false
  if (!open) return
  try {
    const health = await api.getHealth()
    if (request === setupRequest && props.isOpen) setupRequired.value = health.setup_required === true
  } catch { /* Unknown setup state must not display default credentials. */ }
}, { immediate: true })
onUnmounted(() => { setupRequest++; setupRequired.value = false })

const handleLogin = async () => {
  isSubmitting.value = true
  errorMessage.value = ''
  try {
    const res = await api.login(username.value, password.value)
    emit('logged-in', res)
  } catch (err) {
    errorMessage.value = err.response?.data?.error || 'Giriş başarısız. Kullanıcı adı veya şifre hatalı.'
  } finally {
    isSubmitting.value = false
  }
}
</script>
