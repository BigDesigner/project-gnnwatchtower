<template>
  <div v-if="isOpen" class="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/75 backdrop-blur-sm">
    <div class="bg-[#141820] border border-[#232936] rounded-lg max-w-2xl w-full flex flex-col shadow-2xl overflow-hidden text-xs">
      <!-- Header -->
      <div class="p-4 border-b border-[#232936] flex items-center justify-between">
        <div class="flex items-center gap-2">
          <span class="material-symbols-outlined text-txt-secondary">tune</span>
          <h3 class="text-sm font-semibold text-white">Sistem Ayarları</h3>
        </div>
        <button @click="$emit('close')" class="text-txt-muted hover:text-white">
          <span class="material-symbols-outlined text-[20px]">close</span>
        </button>
      </div>

      <!-- Navigation Tabs -->
      <div class="flex items-center gap-1 px-4 pt-3 border-b border-[#232936] bg-[#0c0e12]/40">
        <button 
          @click="activeTab = 'general'"
          :class="activeTab === 'general' ? 'border-b-2 border-brand-500 text-white font-medium' : 'text-txt-secondary hover:text-white'"
          class="px-3 py-1.5 transition-colors"
        >
          Genel & Lokasyon
        </button>
        <button 
          @click="activeTab = 'alerts'"
          :class="activeTab === 'alerts' ? 'border-b-2 border-brand-500 text-white font-medium' : 'text-txt-secondary hover:text-white'"
          class="px-3 py-1.5 transition-colors"
        >
          Bildirim Kanalları
        </button>
        <button 
          @click="activeTab = 'thresholds'"
          :class="activeTab === 'thresholds' ? 'border-b-2 border-brand-500 text-white font-medium' : 'text-txt-secondary hover:text-white'"
          class="px-3 py-1.5 transition-colors"
        >
          Uyarı Eşikleri
        </button>
        <button 
          @click="activeTab = 'backup'"
          :class="activeTab === 'backup' ? 'border-b-2 border-brand-500 text-white font-medium' : 'text-txt-secondary hover:text-white'"
          class="px-3 py-1.5 transition-colors"
        >
          Yedekleme & Geri Yükleme
        </button>
      </div>

      <!-- Content -->
      <div class="p-5 max-h-[60vh] overflow-y-auto">
        <div v-if="formError" class="mb-4 p-2.5 rounded bg-rose-500/10 border border-rose-500/25 text-rose-400 text-[11px] flex items-center gap-2">
          <span class="material-symbols-outlined text-[16px]">error</span>
          <span>{{ formError }}</span>
        </div>
        <div v-if="formSuccess" class="mb-4 p-2.5 rounded bg-emerald-500/10 border border-emerald-500/25 text-emerald-400 text-[11px] flex items-center gap-2">
          <span class="material-symbols-outlined text-[16px]">check_circle</span>
          <span>{{ formSuccess }}</span>
        </div>

        <!-- Tab 1: General -->
        <div v-if="activeTab === 'general'" class="flex flex-col gap-4">
          <div class="flex flex-col gap-1">
            <label class="text-txt-muted font-medium">Müşteri Şirket Adı</label>
            <input 
              v-model="settings.client_company_name" 
              class="bg-[#0c0e12] border border-[#232936] rounded px-3 py-2 text-txt-primary focus:outline-none focus:border-blue-500"
            />
          </div>
          <div class="flex flex-col gap-1">
            <label class="text-txt-muted font-medium">Lokasyon / Sistem Odası</label>
            <input 
              v-model="settings.client_location" 
              class="bg-[#0c0e12] border border-[#232936] rounded px-3 py-2 text-txt-primary focus:outline-none focus:border-blue-500"
            />
          </div>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div class="flex flex-col gap-1">
              <label class="text-txt-muted font-medium">Varsayılan Ağ Geçidi (IP)</label>
              <input 
                v-model.trim="settings.default_gateway" 
                placeholder="Örn: 192.0.2.1"
                class="bg-[#0c0e12] border border-[#232936] rounded px-3 py-2 text-txt-primary font-mono focus:outline-none focus:border-blue-500"
              />
            </div>
            <div class="flex flex-col gap-1">
              <label class="text-txt-muted font-medium">Toplu Kesinti Eşiği (Cihaz Sayısı)</label>
              <input 
                v-model="settings.power_outage_threshold_count" 
                type="number"
                min="2"
                max="100"
                placeholder="3"
                class="bg-[#0c0e12] border border-[#232936] rounded px-3 py-2 text-txt-primary font-mono focus:outline-none focus:border-blue-500"
              />
            </div>
          </div>
        </div>

        <!-- Tab 2: Alerts -->
        <div v-if="activeTab === 'alerts'" class="flex flex-col gap-5">
          <!-- Telegram -->
          <div class="p-3 rounded border border-[#232936] bg-[#0c0e12]/60 flex flex-col gap-2.5">
            <div class="flex items-center justify-between">
              <span class="font-medium text-white flex items-center gap-1.5">
                <span class="material-symbols-outlined text-[16px] text-sky-400">send</span>
                Telegram Botu
              </span>
              <label class="flex items-center gap-1.5 cursor-pointer px-2 py-0.5 rounded border transition-colors"
                     :class="settings.telegram_enabled === 'true' ? 'border-emerald-500/50 bg-emerald-500/10 text-emerald-400' : 'border-zinc-700 bg-zinc-800/50 text-txt-muted'">
                <input type="checkbox" v-model="settings.telegram_enabled" true-value="true" false-value="false" class="rounded text-emerald-500 focus:ring-0">
                <span class="text-[11px] font-semibold">{{ settings.telegram_enabled === 'true' ? 'Aktif (Açık)' : 'Devre Dışı' }}</span>
              </label>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <div class="relative">
                <input 
                  v-model="settings.telegram_bot_token" 
                  :type="showSecrets.telegram ? 'text' : 'password'"
                  placeholder="Bot Anahtarı"
                  class="w-full bg-[#141820] border border-[#232936] rounded pl-2.5 pr-8 py-1.5 text-txt-primary font-mono"
                />
                <button type="button" @click="showSecrets.telegram = !showSecrets.telegram" class="absolute right-2 top-1/2 -translate-y-1/2 text-txt-muted hover:text-white" aria-label="Bot anahtarını göster/gizle">
                  <span class="material-symbols-outlined text-[15px]">{{ showSecrets.telegram ? 'visibility_off' : 'visibility' }}</span>
                </button>
              </div>
              <input 
                v-model="settings.telegram_chat_id" 
                placeholder="Chat ID (Örn: 12345678 veya -100...)" 
                class="bg-[#141820] border border-[#232936] rounded px-2.5 py-1.5 text-txt-primary font-mono"
              />
            </div>
            <div class="flex items-center justify-between pt-1">
              <button 
                type="button"
                @click="sendTestAlert('telegram')" 
                :disabled="testingChannel === 'telegram' || !settings.telegram_bot_token || !settings.telegram_chat_id"
                class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded bg-[#1e2533] hover:bg-[#283142] disabled:opacity-40 text-sky-400 text-[11px] font-medium transition-colors"
              >
                <span class="material-symbols-outlined text-[14px]">send</span>
                <span>{{ testingChannel === 'telegram' ? 'Gönderiliyor...' : 'Telegram Test Mesajı Gönder' }}</span>
              </button>
              <span v-if="testResults.telegram" :class="testResults.telegram.success ? 'text-emerald-400' : 'text-rose-400'" class="text-[11px] truncate max-w-xs">
                {{ testResults.telegram.message }}
              </span>
            </div>
            <p class="text-[10px] text-txt-muted">
              💡 Telegram Kuralı: Botun size mesaj atabilmesi için Telegram'da botunuza en az bir kez <strong>/start</strong> yazmış olmanız gerekir.
            </p>
          </div>

          <!-- Discord -->
          <div class="p-3 rounded border border-[#232936] bg-[#0c0e12]/60 flex flex-col gap-2.5">
            <div class="flex items-center justify-between">
              <span class="font-medium text-white flex items-center gap-1.5">
                <span class="material-symbols-outlined text-[16px] text-indigo-400">chat</span>
                Discord / Slack Webhook Adresi
              </span>
              <label class="flex items-center gap-1.5 cursor-pointer px-2 py-0.5 rounded border transition-colors"
                     :class="settings.discord_enabled === 'true' ? 'border-emerald-500/50 bg-emerald-500/10 text-emerald-400' : 'border-zinc-700 bg-zinc-800/50 text-txt-muted'">
                <input type="checkbox" v-model="settings.discord_enabled" true-value="true" false-value="false" class="rounded text-emerald-500 focus:ring-0">
                <span class="text-[11px] font-semibold">{{ settings.discord_enabled === 'true' ? 'Aktif (Açık)' : 'Devre Dışı' }}</span>
              </label>
            </div>
            <div class="relative">
              <input 
                v-model="settings.discord_webhook_url" 
                :type="showSecrets.discord ? 'text' : 'password'"
                placeholder="https://discord.com/api/webhooks/... veya https://hooks.slack.com/..." 
                class="w-full bg-[#141820] border border-[#232936] rounded pl-2.5 pr-8 py-1.5 text-txt-primary font-mono"
              />
              <button type="button" @click="showSecrets.discord = !showSecrets.discord" class="absolute right-2 top-1/2 -translate-y-1/2 text-txt-muted hover:text-white" aria-label="Webhook adresini göster/gizle">
                <span class="material-symbols-outlined text-[15px]">{{ showSecrets.discord ? 'visibility_off' : 'visibility' }}</span>
              </button>
            </div>
            <div class="flex items-center justify-between pt-1">
              <button 
                type="button"
                @click="sendTestAlert('discord')" 
                :disabled="testingChannel === 'discord' || !settings.discord_webhook_url"
                class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded bg-[#1e2533] hover:bg-[#283142] disabled:opacity-40 text-indigo-400 text-[11px] font-medium transition-colors"
              >
                <span class="material-symbols-outlined text-[14px]">chat</span>
                <span>{{ testingChannel === 'discord' ? 'Gönderiliyor...' : 'Discord / Slack Test Gönder' }}</span>
              </button>
              <span v-if="testResults.discord" :class="testResults.discord.success ? 'text-emerald-400' : 'text-rose-400'" class="text-[11px] truncate max-w-xs">
                {{ testResults.discord.message }}
              </span>
            </div>
          </div>

          <!-- Brevo -->
          <div class="p-3 rounded border border-[#232936] bg-[#0c0e12]/60 flex flex-col gap-2.5">
            <div class="flex items-center justify-between">
              <span class="font-medium text-white flex items-center gap-1.5">
                <span class="material-symbols-outlined text-[16px] text-emerald-400">mail</span>
                Brevo (Sendinblue) REST API (HTTPS Port 443)
              </span>
              <label class="flex items-center gap-1.5 cursor-pointer px-2 py-0.5 rounded border transition-colors"
                     :class="settings.brevo_enabled === 'true' ? 'border-emerald-500/50 bg-emerald-500/10 text-emerald-400' : 'border-zinc-700 bg-zinc-800/50 text-txt-muted'">
                <input type="checkbox" v-model="settings.brevo_enabled" true-value="true" false-value="false" class="rounded text-emerald-500 focus:ring-0">
                <span class="text-[11px] font-semibold">{{ settings.brevo_enabled === 'true' ? 'Aktif (Açık)' : 'Devre Dışı' }}</span>
              </label>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <div class="relative">
                <input 
                  v-model="settings.brevo_api_key" 
                  :type="showSecrets.brevo ? 'text' : 'password'"
                  placeholder="Brevo API Anahtarı (xkeysib-...)" 
                  class="w-full bg-[#141820] border border-[#232936] rounded pl-2.5 pr-8 py-1.5 text-txt-primary font-mono"
                />
                <button type="button" @click="showSecrets.brevo = !showSecrets.brevo" class="absolute right-2 top-1/2 -translate-y-1/2 text-txt-muted hover:text-white" aria-label="Brevo API anahtarını göster/gizle">
                  <span class="material-symbols-outlined text-[15px]">{{ showSecrets.brevo ? 'visibility_off' : 'visibility' }}</span>
                </button>
              </div>
              <input 
                v-model="settings.brevo_sender_name" 
                placeholder="Gönderici Adı (Örn: GNNwatchtower)" 
                class="bg-[#141820] border border-[#232936] rounded px-2.5 py-1.5 text-txt-primary"
              />
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <input 
                v-model="settings.brevo_sender_email" 
                placeholder="Gönderici E-posta" 
                class="bg-[#141820] border border-[#232936] rounded px-2.5 py-1.5 text-txt-primary"
              />
              <input 
                v-model="settings.brevo_recipient_email" 
                placeholder="Bildirim Alıcı E-posta" 
                class="bg-[#141820] border border-[#232936] rounded px-2.5 py-1.5 text-txt-primary"
              />
            </div>
            <div class="flex items-center justify-between pt-1">
              <button 
                type="button"
                @click="sendTestAlert('brevo')" 
                :disabled="testingChannel === 'brevo' || !settings.brevo_api_key || !settings.brevo_recipient_email"
                class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded bg-[#1e2533] hover:bg-[#283142] disabled:opacity-40 text-emerald-400 text-[11px] font-medium transition-colors"
              >
                <span class="material-symbols-outlined text-[14px]">mail</span>
                <span>{{ testingChannel === 'brevo' ? 'Gönderiliyor...' : 'E-posta Testi Gönder' }}</span>
              </button>
              <span v-if="testResults.brevo" :class="testResults.brevo.success ? 'text-emerald-400' : 'text-rose-400'" class="text-[11px] truncate max-w-xs">
                {{ testResults.brevo.message }}
              </span>
            </div>
          </div>
        </div>

        <div v-if="activeTab === 'thresholds'" class="flex flex-col gap-4">
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <label class="flex flex-col gap-1 text-txt-muted font-medium">CPU eşiği (%)
              <input v-model="settings.cpu_alert_threshold" type="number" min="0" max="100" step="1" class="bg-[#0c0e12] border border-[#232936] rounded px-3 py-2 text-txt-primary focus:outline-none focus:border-blue-500 font-mono" />
            </label>
            <label class="flex flex-col gap-1 text-txt-muted font-medium">Bellek eşiği (%)
              <input v-model="settings.ram_alert_threshold" type="number" min="0" max="100" step="1" class="bg-[#0c0e12] border border-[#232936] rounded px-3 py-2 text-txt-primary focus:outline-none focus:border-blue-500 font-mono" />
            </label>
            <label class="flex flex-col gap-1 text-txt-muted font-medium">Disk eşiği (%)
              <input v-model="settings.disk_alert_threshold" type="number" min="0" max="100" step="1" class="bg-[#0c0e12] border border-[#232936] rounded px-3 py-2 text-txt-primary focus:outline-none focus:border-blue-500 font-mono" />
            </label>
            <label class="flex flex-col gap-1 text-txt-muted font-medium">SSL bitiş uyarısı (gün)
              <input v-model="settings.tls_warning_days" type="number" min="0" max="90" step="1" class="bg-[#0c0e12] border border-[#232936] rounded px-3 py-2 text-txt-primary focus:outline-none focus:border-blue-500 font-mono" />
            </label>
          </div>
          <p class="text-txt-muted leading-relaxed">
            Kullanım en az 5 dakika eşiğin üzerinde kalırsa bildirim gönderilir; eşiğin 5 puan altına inince düzeldi bildirimi gelir. 0 değeri o uyarıyı kapatır.
          </p>
        </div>

        <!-- Tab 3: Backup & Portability -->
        <div v-if="activeTab === 'backup'" class="flex flex-col gap-4">
          <div class="p-4 rounded border border-[#232936] bg-[#0c0e12]/60 flex flex-col gap-3">
            <h4 class="font-medium text-white">Tek Tıkla Web Yedekleme</h4>
            <p class="text-txt-muted leading-relaxed">
              Tüm cihazları, port izleme ayarlarını, bildirim kanallarını ve kesinti kayıtlarını içeren tek bir JSON dosyası indirin.
            </p>
            <div>
              <button 
                @click="downloadBackup" 
                class="inline-flex items-center gap-1.5 px-4 py-2 rounded bg-blue-600 hover:bg-blue-500 text-white font-medium"
              >
                <span class="material-symbols-outlined text-[16px]">download</span>
                <span>Yedek Dosyası İndir (.json)</span>
              </button>
            </div>
          </div>

          <div class="p-4 rounded border border-[#232936] bg-[#0c0e12]/60 flex flex-col gap-3">
            <h4 class="font-medium text-white">Yedekten Geri Yükleme</h4>
            <p class="text-txt-muted leading-relaxed">
              Önceden indirilmiş bir GNNwatchtower yedek JSON dosyasını sisteme yükleyerek 5 saniyede geri yükleyin.
            </p>
            <input 
              type="file" 
              accept=".json"
              @change="handleFileRestore" 
              class="block w-full text-xs text-txt-muted file:mr-4 file:py-2 file:px-4 file:rounded file:border-0 file:text-xs file:font-semibold file:bg-[#1e2533] file:text-white hover:file:bg-[#2c3547]"
            />
          </div>
        </div>
      </div>

      <!-- Footer -->
      <div class="p-4 border-t border-[#232936] bg-[#0c0e12]/60 flex items-center justify-end gap-2">
        <button @click="$emit('close')" class="px-3 py-1.5 rounded text-txt-secondary hover:text-white">
          İptal
        </button>
        <button 
          v-if="activeTab !== 'backup'"
          @click="saveSettings" 
          :disabled="isSaving"
          class="px-4 py-1.5 rounded font-medium bg-blue-600 hover:bg-blue-500 disabled:opacity-50 text-white"
        >
          {{ isSaving ? 'Kaydediliyor...' : 'Ayarları Kaydet' }}
        </button>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, reactive, onMounted, watch } from 'vue'
import api from '../services/api'

const props = defineProps({
  isOpen: Boolean
})

const emit = defineEmits(['close', 'saved'])

const activeTab = ref('general')
const isSaving = ref(false)
const formError = ref('')
const formSuccess = ref('')
const showSecrets = reactive({ telegram: false, discord: false, brevo: false })

const editableKeys = [
  'client_company_name',
  'client_location',
  'default_gateway',
  'power_outage_threshold_count',
  'cpu_alert_threshold',
  'ram_alert_threshold',
  'disk_alert_threshold',
  'tls_warning_days',
  'telegram_bot_token',
  'telegram_chat_id',
  'telegram_enabled',
  'discord_webhook_url',
  'discord_enabled',
  'brevo_api_key',
  'brevo_sender_name',
  'brevo_sender_email',
  'brevo_recipient_email',
  'brevo_enabled'
]

const settings = ref({
  client_company_name: '',
  client_location: '',
  default_gateway: '',
  power_outage_threshold_count: '3',
  cpu_alert_threshold: '95',
  ram_alert_threshold: '95',
  disk_alert_threshold: '90',
  tls_warning_days: '14',
  telegram_bot_token: '',
  telegram_chat_id: '',
  telegram_enabled: 'false',
  discord_webhook_url: '',
  discord_enabled: 'false',
  brevo_api_key: '',
  brevo_sender_name: '',
  brevo_sender_email: '',
  brevo_recipient_email: '',
  brevo_enabled: 'false'
})

const loadSettings = async () => {
  formError.value = ''
  formSuccess.value = ''
  try {
    const data = await api.getSettings()
    if (data && typeof data === 'object') {
      editableKeys.forEach(k => {
        if (data[k] !== undefined && data[k] !== null) {
          settings.value[k] = String(data[k])
        }
      })
    }
  } catch (err) {
    formError.value = err.response?.data?.error || 'Ayarlar yüklenemedi.'
  }
}

onMounted(() => {
  loadSettings()
})

watch(() => props.isOpen, (newVal) => {
  if (newVal) {
    loadSettings()
  }
})

const testingChannel = ref(null)
const testResults = ref({
  telegram: null,
  discord: null,
  brevo: null
})

const sendTestAlert = async (channel) => {
  testingChannel.value = channel
  testResults.value[channel] = null
  try {
    const res = await api.testAlert({
      channel,
      telegram_bot_token: settings.value.telegram_bot_token,
      telegram_chat_id: settings.value.telegram_chat_id,
      discord_webhook_url: settings.value.discord_webhook_url,
      brevo_api_key: settings.value.brevo_api_key,
      brevo_sender_email: settings.value.brevo_sender_email,
      brevo_sender_name: settings.value.brevo_sender_name,
      brevo_recipient_email: settings.value.brevo_recipient_email
    })
    testResults.value[channel] = { success: true, message: (res.message || '✓ Gönderildi!') + ' Kanalı açmak için ayarları kaydedin.' }
    if (channel === 'telegram') settings.value.telegram_enabled = 'true'
    if (channel === 'discord') settings.value.discord_enabled = 'true'
    if (channel === 'brevo') settings.value.brevo_enabled = 'true'
  } catch (err) {
    testResults.value[channel] = { success: false, message: err.response?.data?.error || err.message }
  } finally {
    testingChannel.value = null
  }
}

const saveSettings = async () => {
  isSaving.value = true
  formError.value = ''
  formSuccess.value = ''
  try {
    const payload = {}
    for (const k of editableKeys) {
      if (settings.value[k] !== undefined && settings.value[k] !== null) {
        payload[k] = String(settings.value[k])
      }
    }
    await api.updateSettings(payload)
    emit('saved')
    emit('close')
  } catch (err) {
    formError.value = 'Ayar kaydetme hatası: ' + (err.response?.data?.error || err.message)
  } finally {
    isSaving.value = false
  }
}

const downloadBackup = async () => {
  formError.value = ''
  try {
    const bundle = await api.exportBackup()
    const blob = new Blob([JSON.stringify(bundle, null, 2)], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `gnnwatchtower-backup-${new Date().toISOString().slice(0, 10)}.json`
    a.click()
    URL.revokeObjectURL(url)
  } catch (err) {
    formError.value = 'Yedek alma hatası: ' + (err.response?.data?.error || err.message)
  }
}

const handleFileRestore = (e) => {
  const file = e.target.files?.[0]
  if (!file) return
  formError.value = ''
  formSuccess.value = ''

  if (file.size > 50 * 1024 * 1024) {
    formError.value = 'Yedek dosyası 50 MB sınırını aşıyor.'
    e.target.value = ''
    return
  }
  if (!confirm('Yedekteki ayar ve cihaz kayıtları mevcut yapılandırmaya uygulansın mı?')) {
    e.target.value = ''
    return
  }

  const reader = new FileReader()
  reader.onload = async (evt) => {
    try {
      const bundle = JSON.parse(evt.target.result)
      await api.importBackup(bundle)
      formSuccess.value = 'Yedek başarıyla geri yüklendi!'
      emit('saved')
      emit('close')
    } catch (err) {
      formError.value = 'Geri yükleme hatası: ' + (err.response?.data?.error || err.message)
    } finally {
      e.target.value = ''
    }
  }
  reader.readAsText(file)
}
</script>
