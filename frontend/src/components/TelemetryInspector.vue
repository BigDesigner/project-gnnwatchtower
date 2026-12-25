<template>
  <section v-if="device && device.monitoring_mode === 'server'" class="rounded-lg bg-[#141820] border border-[#232936] p-5 flex flex-col gap-5 shadow-xl text-xs">
    <!-- Header -->
    <div class="flex items-center justify-between pb-3.5 border-b border-[#232936]">
      <div class="flex items-center gap-3 flex-wrap">
        <span class="text-xs text-txt-muted">Seçili Sunucu Telemetrisi:</span>
        <div class="flex items-center gap-2">
          <span 
            class="w-2 h-2 rounded-full"
            :class="telemetryCurrent(device, now) ? 'bg-emerald-400 led-pulse-emerald' : 'bg-slate-500'"
          ></span>
          <span class="text-sm font-semibold text-white">{{ device.name }}</span>
          <span class="font-mono text-txt-muted text-xs">({{ device.ip_address }})</span>
        </div>
        <span class="text-[11px] font-mono px-2 py-0.5 rounded bg-[#181e28] text-txt-secondary border border-[#232936]">
          Ajan v{{ device.agent_version || 'Bilinmiyor' }}
        </span>
      </div>

      <button 
        @click="$emit('close')" 
        class="p-1 rounded text-txt-muted hover:text-white hover:bg-[#1d2432] transition-colors"
        title="Paneli Kapat"
        aria-label="Kapat"
      >
        <span class="material-symbols-outlined text-[18px]">close</span>
      </button>
    </div>

    <!-- Telemetry Metric Cards -->
    <div class="grid grid-cols-1 sm:grid-cols-3 gap-3.5">
      <!-- CPU -->
      <div class="p-3.5 rounded-lg bg-[#0c0e12] border border-[#232936] flex flex-col gap-2">
        <div class="flex items-center justify-between text-txt-muted text-[11px]">
          <span>İşlemci (CPU)</span>
          <span class="material-symbols-outlined text-[15px] text-blue-400">memory</span>
        </div>
        <div class="flex items-baseline justify-between">
          <span class="text-2xl font-mono font-semibold" :class="getTextColor(device.latest_cpu)">
            {{ metric(device, 'latest_cpu') }}
          </span>
          <span class="text-[10px] text-txt-muted">Yük</span>
        </div>
        <div class="w-full h-1.5 bg-[#181e28] rounded-full overflow-hidden">
          <div 
            class="h-full rounded-full transition-all duration-500"
            :class="getBarColor(device.latest_cpu)"
            :style="{ width: Math.min(100, Math.max(0, device.latest_cpu || 0)) + '%' }"
          ></div>
        </div>
      </div>

      <!-- RAM -->
      <div class="p-3.5 rounded-lg bg-[#0c0e12] border border-[#232936] flex flex-col gap-2">
        <div class="flex items-center justify-between text-txt-muted text-[11px]">
          <span>Bellek (RAM)</span>
          <span class="material-symbols-outlined text-[15px] text-emerald-400">developer_board</span>
        </div>
        <div class="flex items-baseline justify-between">
          <span class="text-2xl font-mono font-semibold" :class="getTextColor(device.latest_ram)">
            {{ metric(device, 'latest_ram') }}
          </span>
          <span class="text-[10px] text-txt-muted">Kullanım</span>
        </div>
        <div class="w-full h-1.5 bg-[#181e28] rounded-full overflow-hidden">
          <div 
            class="h-full rounded-full transition-all duration-500"
            :class="getBarColor(device.latest_ram)"
            :style="{ width: Math.min(100, Math.max(0, device.latest_ram || 0)) + '%' }"
          ></div>
        </div>
      </div>

      <!-- Disk -->
      <div class="p-3.5 rounded-lg bg-[#0c0e12] border border-[#232936] flex flex-col gap-2">
        <div class="flex items-center justify-between text-txt-muted text-[11px]">
          <span>Disk Doluluğu</span>
          <span class="material-symbols-outlined text-[15px] text-cyan-400">storage</span>
        </div>
        <div class="flex items-baseline justify-between">
          <span class="text-2xl font-mono font-semibold" :class="getTextColor(device.latest_disk)">
            {{ metric(device, 'latest_disk') }}
          </span>
          <span class="text-[10px] text-txt-muted">Kullanılan Alan</span>
        </div>
        <div class="w-full h-1.5 bg-[#181e28] rounded-full overflow-hidden">
          <div 
            class="h-full rounded-full transition-all duration-500"
            :class="getBarColor(device.latest_disk)"
            :style="{ width: Math.min(100, Math.max(0, device.latest_disk || 0)) + '%' }"
          ></div>
        </div>
      </div>
    </div>

    <!-- Upgrade Error Banner (if failed) -->
    <div v-if="device.agent_upgrade_status === 'failed' && device.agent_upgrade_error" class="p-3 rounded-lg bg-rose-500/10 border border-rose-500/25 text-rose-300 text-[11px] flex items-start gap-2">
      <span class="material-symbols-outlined text-[16px] text-rose-400 shrink-0 mt-0.5">error</span>
      <div>
        <span class="font-semibold text-rose-200">Son Ajan Güncellemesi Başarısız:</span>
        {{ device.agent_upgrade_error }}
      </div>
    </div>

    <div v-if="device.agent_silent" class="p-3 rounded-lg bg-amber-500/10 border border-amber-500/25 text-amber-300 text-[11px] flex items-start gap-2">
      <span class="material-symbols-outlined text-[16px] shrink-0">warning</span>
      <span>Sunucu yanıt veriyor ancak ajan rapor göndermiyor. Ajan servisinin çalıştığını sunucu üzerinde kontrol edin.</span>
    </div>

    <!-- All measured volumes -->
    <div v-if="telemetryCurrent(device, now) && (device.disks || []).length > 1" class="flex flex-col gap-2">
      <span class="font-medium text-txt-primary">Diskler</span>
      <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-2">
        <div v-for="v in device.disks" :key="v.mount" class="p-2.5 rounded bg-[#0c0e12] border border-[#232936] flex flex-col gap-1.5">
          <div class="flex items-center justify-between gap-2 font-mono text-[11px]">
            <span class="text-txt-primary truncate" :title="v.mount">{{ v.mount }}</span>
            <span :class="getTextColor(v.used_pct)">{{ v.used_pct.toFixed(1) }}%</span>
          </div>
          <div class="w-full h-1 bg-[#181e28] rounded-full overflow-hidden">
            <div class="h-full rounded-full" :class="getBarColor(v.used_pct)" :style="{ width: v.used_pct + '%' }"></div>
          </div>
          <span class="text-[10px] text-txt-muted">Toplam {{ capacity(v.total_bytes) }}</span>
        </div>
      </div>
    </div>

    <!-- Network & Temperature Strip (when available) -->
    <div v-if="telemetryCurrent(device, now) && (typeof device.latest_net_rx === 'number' || typeof device.latest_net_tx === 'number' || typeof device.latest_temp === 'number')" class="grid grid-cols-1 sm:grid-cols-3 gap-3 text-[11px]">
      <div class="px-3 py-2 rounded bg-[#0c0e12] border border-[#232936] flex items-center justify-between font-mono">
        <span class="text-txt-muted">Ağ İndirme (Rx)</span>
        <span class="text-cyan-400">{{ typeof device.latest_net_rx === 'number' ? device.latest_net_rx.toFixed(1) + ' KB/s' : '—' }}</span>
      </div>
      <div class="px-3 py-2 rounded bg-[#0c0e12] border border-[#232936] flex items-center justify-between font-mono">
        <span class="text-txt-muted">Ağ Yükleme (Tx)</span>
        <span class="text-blue-400">{{ typeof device.latest_net_tx === 'number' ? device.latest_net_tx.toFixed(1) + ' KB/s' : '—' }}</span>
      </div>
      <div class="px-3 py-2 rounded bg-[#0c0e12] border border-[#232936] flex items-center justify-between font-mono">
        <span class="text-txt-muted">Sıcaklık</span>
        <span :class="device.latest_temp >= 80 ? 'text-rose-400' : 'text-txt-primary'">{{ typeof device.latest_temp === 'number' && device.latest_temp > 0 ? device.latest_temp.toFixed(1) + ' °C' : '—' }}</span>
      </div>
    </div>

    <!-- Data Veracity Note -->
    <div class="text-[11px] text-txt-muted flex items-center gap-1.5 bg-[#0c0e12]/60 px-3 py-2 rounded border border-[#232936]">
      <span class="material-symbols-outlined text-[14px] text-txt-secondary">info</span>
      <span>Kaynak: Cihazın yerel ajanından toplanan gerçek telemetridir. Disk doluluğu disk arızasını veya RAID sağlığını göstermez.</span>
    </div>

    <!-- Monitored Services Section -->
    <div class="flex flex-col gap-3 pt-2 border-t border-[#232936]">
      <div class="flex items-center justify-between">
        <span class="font-medium text-txt-primary">İzlenen Port & Servisler (TCP/HTTP)</span>
        <span class="text-[11px] text-txt-muted">{{ (device.services || []).length }} Servis Tanımlı</span>
      </div>

      <!-- Existing Services -->
      <div v-if="(device.services || []).length" class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-2">
        <div 
          v-for="s in device.services" 
          :key="s.id"
          class="p-2.5 rounded bg-[#0c0e12] border border-[#232936] flex items-center justify-between"
        >
          <div class="flex items-center gap-2">
            <span 
              class="w-2 h-2 rounded-full"
              :class="s.status === 'online' ? 'bg-emerald-400' : s.status === 'offline' ? 'bg-rose-400' : 'bg-slate-500'"
            ></span>
            <div class="flex flex-col">
              <span class="font-medium text-txt-primary">{{ s.name }}</span>
              <span class="text-[10px] font-mono text-txt-muted">
                {{ s.check_type || 'tcp_port' }}:{{ s.target_port }}{{ s.check_type === 'http' && s.target_path ? s.target_path : '' }}
                <span v-if="s.status === 'online' && s.response_time_ms > 0"> · {{ s.response_time_ms }} ms</span>
              </span>
            </div>
          </div>
          <button 
            v-if="isAdmin"
            @click="removeService(s)"
            :disabled="busy"
            class="p-1 rounded text-txt-muted hover:text-rose-400 hover:bg-rose-950/20 transition-colors"
            title="Servis izlemesini kaldır"
          >
            <span class="material-symbols-outlined text-[15px]">delete</span>
          </button>
        </div>
      </div>
      <p v-else class="text-txt-muted text-xs italic">
        Henüz özel bir TCP portu veya servis izlemesi tanımlanmadı.
      </p>

      <!-- Add Service Inline Form -->
      <form v-if="isAdmin" @submit.prevent="addService" class="mt-1 flex flex-wrap items-center gap-2 bg-[#0c0e12] p-2.5 rounded border border-[#232936]">
        <input 
          v-model.trim="serviceName" 
          required 
          placeholder="Servis adı (örn: SSH, Nginx)" 
          class="bg-[#141820] border border-[#232936] rounded px-2.5 py-1 text-xs text-txt-primary placeholder-txt-muted focus:outline-none focus:border-blue-500 flex-1 min-w-[140px]"
        />
        <input 
          v-model.number="port" 
          required 
          type="number" 
          min="1" 
          max="65535" 
          placeholder="Port (örn: 22, 80)" 
          class="bg-[#141820] border border-[#232936] rounded px-2.5 py-1 text-xs font-mono text-txt-primary placeholder-txt-muted focus:outline-none focus:border-blue-500 w-28"
        />
        <select 
          v-model="serviceType"
          class="bg-[#141820] border border-[#232936] rounded px-2 py-1 text-xs text-txt-primary focus:outline-none focus:border-blue-500"
        >
          <option value="tcp_port">TCP Port</option>
          <option value="http">HTTP Sağlık</option>
        </select>
        <input 
          v-if="serviceType === 'http'"
          v-model.trim="servicePath" 
          placeholder="Yol (örn: /health)" 
          class="bg-[#141820] border border-[#232936] rounded px-2.5 py-1 text-xs font-mono text-txt-primary placeholder-txt-muted focus:outline-none focus:border-blue-500 w-36"
        />
        <button 
          type="submit" 
          :disabled="busy"
          class="px-3 py-1 rounded bg-blue-600 hover:bg-blue-500 text-white font-medium transition-colors disabled:opacity-50"
        >
          + Servis Ekle
        </button>
      </form>
      <span v-if="serviceError" class="text-rose-400 text-[11px]">{{ serviceError }}</span>
    </div>

    <TelemetryHistory :device-id="device.id" />

    <!-- Recent Telemetry Samples Table -->
    <div v-if="metrics.length" class="flex flex-col gap-2 pt-2 border-t border-[#232936]">
      <span class="font-medium text-txt-primary">Son Ölçüm Geçmişi (En Son 10 Kayıt)</span>
      <div class="overflow-x-auto rounded border border-[#232936]">
        <table class="w-full text-left text-xs">
          <thead>
            <tr class="bg-[#0c0e12] text-txt-muted border-b border-[#232936] text-[11px]">
              <th class="py-2 px-3">Zaman Damgası</th>
              <th class="py-2 px-3 text-center">CPU</th>
              <th class="py-2 px-3 text-center">Bellek</th>
              <th class="py-2 px-3 text-center">Disk</th>
              <th class="py-2 px-3 text-right">Ağ (↓ / ↑ KB/s)</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-[#1e2533]">
            <tr v-for="(m, idx) in metrics.slice(0, 10)" :key="idx" class="hover:bg-[#181e28]">
              <td class="py-2 px-3 font-mono text-txt-secondary">{{ dateTime(m.recorded_at || m.timestamp || m.created_at) }}</td>
              <td class="py-2 px-3 text-center font-mono" :class="getTextColor(m.cpu ?? m.cpu_usage)">{{ (m.cpu ?? m.cpu_usage) != null ? Number(m.cpu ?? m.cpu_usage).toFixed(1) + '%' : '—' }}</td>
              <td class="py-2 px-3 text-center font-mono" :class="getTextColor(m.ram ?? m.ram_usage)">{{ (m.ram ?? m.ram_usage) != null ? Number(m.ram ?? m.ram_usage).toFixed(1) + '%' : '—' }}</td>
              <td class="py-2 px-3 text-center font-mono" :class="getTextColor(m.disk ?? m.disk_usage)">{{ (m.disk ?? m.disk_usage) != null ? Number(m.disk ?? m.disk_usage).toFixed(1) + '%' : '—' }}</td>
              <td class="py-2 px-3 text-right font-mono text-txt-secondary">
                {{ m.net_rx?.toFixed(1) ?? '—' }} / {{ m.net_tx?.toFixed(1) ?? '—' }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </section>
</template>

<script setup>
import { ref, inject } from "vue";
import api from "../services/api";
import TelemetryHistory from "./TelemetryHistory.vue";
import { dateTime, metric, apiError, telemetryCurrent } from "../devicePolicy";

const props = defineProps({ 
  now: Number, 
  device: Object, 
  metrics: { type: Array, default: () => [] }, 
  loading: Boolean, 
  error: String 
});

const emit = defineEmits(["close", "changed"]);

const isAdmin = inject("isAdmin");
const serviceName = ref("");
const port = ref(null);
const serviceType = ref("tcp_port");
const servicePath = ref("");
const serviceError = ref("");
const busy = ref(false);

function capacity(bytes) {
  const gb = bytes / 1024 ** 3;
  return gb >= 1024 ? (gb / 1024).toLocaleString('tr-TR', { maximumFractionDigits: 1 }) + ' TB' : gb.toLocaleString('tr-TR', { maximumFractionDigits: 1 }) + ' GB';
}

function getTextColor(val) {
  if (typeof val !== 'number') return 'text-txt-muted';
  if (val >= 85) return 'text-rose-400';
  if (val >= 70) return 'text-amber-400';
  return 'text-emerald-400';
}

function getBarColor(val) {
  if (val >= 85) return 'bg-rose-500';
  if (val >= 70) return 'bg-amber-500';
  return 'bg-emerald-500';
}

async function addService() {
  if (props.device?.monitoring_mode !== "server") return;
  busy.value = true;
  serviceError.value = "";
  try {
    await api.addService(props.device.id, { 
      name: serviceName.value, 
      target_port: port.value, 
      check_type: serviceType.value, 
      target_path: servicePath.value, 
      expected_status_code: 200 
    });
    serviceName.value = "";
    port.value = null;
    servicePath.value = "";
    emit("changed");
  } catch (e) {
    serviceError.value = apiError(e);
  } finally {
    busy.value = false;
  }
}

async function removeService(s) {
  if (props.device?.monitoring_mode !== "server" || !confirm(s.name + " servis izlemesi kaldırılsın mı?")) return;
  busy.value = true;
  serviceError.value = "";
  try {
    await api.deleteService(props.device.id, s.id);
    emit("changed");
  } catch (e) {
    serviceError.value = apiError(e);
  } finally {
    busy.value = false;
  }
}
</script>
