<template>
  <section class="rounded-lg bg-[#141820] border border-[#232936] flex flex-col overflow-hidden shadow-sm text-xs">
    <div class="p-4 border-b border-[#232936] flex items-center gap-3 flex-wrap">
      <input v-model.trim="query" placeholder="Kullanıcı, işlem veya hedef ara" aria-label="Kayıtlarda ara" class="bg-[#0c0e12] border border-[#232936] rounded px-3 py-1.5 text-txt-primary focus:outline-none focus:border-blue-500 w-72 max-w-full" />
      <button @click="load" :disabled="loading" class="px-3 py-1.5 rounded bg-[#181e28] hover:bg-[#1f2736] text-txt-primary border border-[#232936] disabled:opacity-50">Yenile</button>
      <span v-if="error" class="text-rose-400">{{ error }}</span>
    </div>
    <div v-if="visible.length" class="overflow-x-auto">
      <table class="w-full text-left">
        <thead>
          <tr class="border-b border-[#232936] bg-[#0c0e12]/60 text-txt-muted text-[11px]">
            <th class="py-3 px-4">Zaman</th><th class="py-3 px-4">Kullanıcı</th><th class="py-3 px-4">İşlem</th><th class="py-3 px-4">Hedef</th><th class="py-3 px-4">Ayrıntı</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-[#1e2533]">
          <tr v-for="r in visible" :key="r.id">
            <td class="py-2.5 px-4 font-mono text-txt-secondary whitespace-nowrap">{{ dateTime(r.created_at) }}</td>
            <td class="py-2.5 px-4 text-txt-secondary">{{ r.actor }}</td>
            <td class="py-2.5 px-4 text-txt-primary">{{ r.action }}</td>
            <td class="py-2.5 px-4 text-txt-secondary break-all">{{ r.target || '—' }}</td>
            <td class="py-2.5 px-4 text-txt-muted break-words">{{ r.detail || '—' }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <p v-else-if="!loading && !error" class="p-12 text-center text-txt-muted">Kayıt bulunamadı.</p>
    <p class="p-3 border-t border-[#232936] bg-[#0c0e12]/40 text-[11px] text-txt-muted">En yeni 300 kayıt gösterilir; kayıtlar 365 gün saklanır. Parola ve anahtar değerleri kaydedilmez.</p>
  </section>
</template>

<script setup>
import { computed, onMounted, ref } from "vue";
import api from "../services/api";
import { apiError, dateTime } from "../devicePolicy";

const records = ref([]);
const query = ref("");
const loading = ref(false);
const error = ref("");
const lower = (v) => String(v || "").toLocaleLowerCase("tr-TR");
const visible = computed(() => records.value.filter((r) => [r.actor, r.action, r.target, r.detail].some((v) => lower(v).includes(lower(query.value)))));

async function load() {
  loading.value = true;
  error.value = "";
  try {
    records.value = await api.getActivity();
  } catch (e) {
    error.value = apiError(e);
  } finally {
    loading.value = false;
  }
}

onMounted(load);
</script>
