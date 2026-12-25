<template>
  <div class="flex flex-col gap-3 pt-2 border-t border-[#232936]">
    <div class="flex items-center justify-between gap-3 flex-wrap">
      <span class="font-medium text-txt-primary">Kullanım Geçmişi</span>
      <div class="flex items-center gap-1 bg-[#0c0e12] p-1 rounded-md border border-[#232936]" role="group" aria-label="Zaman aralığı">
        <button
          v-for="r in ranges"
          :key="r.hours"
          @click="hours = r.hours"
          :aria-pressed="hours === r.hours"
          :class="hours === r.hours ? 'bg-[#1e2533] text-white' : 'text-txt-muted hover:text-txt-primary'"
          class="px-2 py-0.5 rounded text-[11px] transition-colors"
        >{{ r.label }}</button>
      </div>
    </div>

    <p v-if="error" class="text-rose-400 text-[11px]">{{ error }}</p>
    <p v-else-if="!points.length" class="text-txt-muted text-[11px]">{{ loading ? 'Yükleniyor...' : 'Bu aralıkta ölçüm kaydı yok.' }}</p>
    <div v-else class="flex flex-col gap-2 rounded border border-[#232936] bg-[#0c0e12] p-3">
      <div class="flex items-center gap-4 text-[11px] text-txt-secondary flex-wrap">
        <span v-for="s in series" :key="s.key" class="flex items-center gap-1.5">
          <span class="w-3 h-0.5 rounded" :style="{ background: s.color }"></span>
          {{ s.label }}
        </span>
        <span class="ml-auto text-txt-muted">{{ bucketLabel }}</span>
      </div>
      <div class="flex gap-2">
        <div class="flex flex-col justify-between text-[10px] text-txt-muted text-right tabular-nums h-40 -my-1.5 w-8 shrink-0">
          <span>%100</span><span>%50</span><span>%0</span>
        </div>
        <div class="relative flex-1 h-40" @pointermove="move" @pointerleave="active = null">
          <svg class="absolute inset-0 w-full h-full" viewBox="0 0 1000 100" preserveAspectRatio="none" role="img" :aria-label="summary">
            <line v-for="y in [0, 50, 100]" :key="y" x1="0" x2="1000" :y1="y" :y2="y" stroke="#232936" stroke-width="1" vector-effect="non-scaling-stroke" />
            <template v-for="s in series" :key="s.key">
              <path v-for="(d, i) in s.paths" :key="i" :d="d" fill="none" :stroke="s.color" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" vector-effect="non-scaling-stroke" />
            </template>
            <line v-if="active" :x1="x(active)" :x2="x(active)" y1="0" y2="100" stroke="#64748b" stroke-width="1" vector-effect="non-scaling-stroke" />
          </svg>
          <div
            v-if="active"
            class="absolute top-1 z-10 pointer-events-none px-2.5 py-2 rounded border border-[#2c3547] bg-[#141820] shadow-xl text-[11px] flex flex-col gap-1 whitespace-nowrap"
            :style="x(active) > 500 ? { right: `calc(${100 - x(active) / 10}% + 10px)` } : { left: `calc(${x(active) / 10}% + 10px)` }"
          >
            <span class="text-txt-muted">{{ dateTime(active.t) }}</span>
            <span v-for="s in series" :key="s.key" class="flex items-center gap-1.5 text-txt-primary">
              <span class="w-3 h-0.5 rounded" :style="{ background: s.color }"></span>
              {{ s.label }}
              <span class="ml-auto pl-3 font-mono">{{ typeof active[s.key] === 'number' ? '%' + active[s.key].toFixed(1) : '—' }}</span>
            </span>
          </div>
        </div>
      </div>
      <div class="flex justify-between pl-10 text-[10px] text-txt-muted tabular-nums">
        <span>{{ dateTime(start) }}</span><span>{{ dateTime(end) }}</span>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, onUnmounted, ref, watch } from "vue";
import api from "../services/api";
import { apiError, dateTime, metricSegments } from "../devicePolicy";

const props = defineProps({ deviceId: Number });

const ranges = [
  { hours: 1, label: "1 saat" },
  { hours: 6, label: "6 saat" },
  { hours: 24, label: "24 saat" },
  { hours: 168, label: "7 gün" },
  { hours: 720, label: "30 gün" }
];
const measures = [
  { key: "cpu", label: "CPU", color: "#3987e5" },
  { key: "ram", label: "Bellek", color: "#199e70" },
  { key: "disk", label: "Disk", color: "#c98500" }
];

const hours = ref(24);
const points = ref([]);
const bucket = ref(15);
const end = ref(Date.now());
const loading = ref(false);
const error = ref("");
const active = ref(null);
let epoch = 0;

const start = computed(() => end.value - span.value);
const span = ref(24 * 36e5);
const x = (p) => Math.min(1000, Math.max(0, ((p.t - start.value) / span.value) * 1000));

const series = computed(() => measures.map((m) => ({
  ...m,
  paths: metricSegments(points.value, m.key, Math.max(bucket.value * 3000, 90000)).map((segment) =>
    "M" + segment.map((p) => `${x(p).toFixed(1)} ${(100 - p[m.key]).toFixed(1)}`).join("L") + (segment.length === 1 ? "h0.1" : ""))
})));

const bucketLabel = computed(() => {
  const min = bucket.value / 60;
  return min < 1 ? `${bucket.value} saniyelik ortalama` : min < 60 ? `${min} dakikalık ortalama` : `${min / 60} saatlik ortalama`;
});
const summary = computed(() => `CPU, bellek ve disk kullanım yüzdesi, son ${ranges.find((r) => r.hours === hours.value).label}, ${points.value.length} nokta`);

async function load(reset) {
  const current = ++epoch;
  if (reset) {
    points.value = [];
    active.value = null;
  }
  loading.value = true;
  try {
    const res = await api.getDeviceTelemetry(props.deviceId, hours.value);
    if (current !== epoch) return;
    end.value = Date.now();
    span.value = hours.value * 36e5;
    bucket.value = res.bucket_seconds;
    points.value = res.metrics.map((m) => ({ ...m, t: Date.parse(m.recorded_at) })).reverse();
    error.value = "";
  } catch (e) {
    if (current === epoch) error.value = apiError(e, "Ölçüm geçmişi okunamadı.");
  } finally {
    if (current === epoch) loading.value = false;
  }
}

function move(e) {
  const box = e.currentTarget.getBoundingClientRect();
  const t = start.value + ((e.clientX - box.left) / box.width) * span.value;
  active.value = points.value.reduce((best, p) => (!best || Math.abs(p.t - t) < Math.abs(best.t - t) ? p : best), null);
}

watch(() => [props.deviceId, hours.value], () => load(true), { immediate: true });
const timer = setInterval(() => load(false), 60000);
onUnmounted(() => {
  clearInterval(timer);
  epoch++;
});
</script>
