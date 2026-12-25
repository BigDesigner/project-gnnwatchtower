<template>
  <section class="rounded-lg bg-[#141820] border border-[#232936] flex flex-col overflow-hidden shadow-sm text-xs">
    <form @submit.prevent="create" class="p-4 border-b border-[#232936] flex flex-wrap items-end gap-3">
      <label class="flex flex-col gap-1 text-txt-muted">Kullanıcı adı
        <input v-model.trim="form.username" required minlength="3" maxlength="32" autocomplete="off" class="bg-[#0c0e12] border border-[#232936] rounded px-3 py-2 text-txt-primary focus:outline-none focus:border-blue-500" />
      </label>
      <label class="flex flex-col gap-1 text-txt-muted">Geçici parola
        <input v-model="form.password" required minlength="8" maxlength="72" type="password" autocomplete="new-password" class="bg-[#0c0e12] border border-[#232936] rounded px-3 py-2 text-txt-primary focus:outline-none focus:border-blue-500" />
      </label>
      <label class="flex flex-col gap-1 text-txt-muted">Rol
        <select v-model="form.role" class="bg-[#0c0e12] border border-[#232936] rounded px-3 py-2 text-txt-primary focus:outline-none focus:border-blue-500">
          <option value="viewer">İzleyici</option>
          <option value="admin">Yönetici</option>
        </select>
      </label>
      <button :disabled="busy" class="px-4 py-2 rounded-md bg-blue-600 hover:bg-blue-500 text-white font-medium disabled:opacity-50">Kullanıcı Ekle</button>
      <p class="basis-full text-[11px] text-txt-muted">İzleyici durumu, ölçümleri ve olayları görür; değişiklik yapamaz, ayarları ve anahtarları göremez. Yeni kullanıcı ilk girişte parolasını değiştirir.</p>
      <p v-if="error" class="basis-full text-rose-400">{{ error }}</p>
      <p v-if="message" class="basis-full text-emerald-400">{{ message }}</p>
    </form>

    <div class="overflow-x-auto">
      <table class="w-full text-left">
        <thead>
          <tr class="border-b border-[#232936] bg-[#0c0e12]/60 text-txt-muted text-[11px]">
            <th class="py-3 px-4">Kullanıcı</th><th class="py-3 px-4">Rol</th><th class="py-3 px-4">Parola</th><th class="py-3 px-4">Eklenme</th><th class="py-3 px-4 text-right">İşlemler</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-[#1e2533]">
          <tr v-for="u in users" :key="u.id">
            <td class="py-3 px-4 font-medium text-white">{{ u.username }}<span v-if="u.username === username" class="text-txt-muted font-normal"> (siz)</span></td>
            <td class="py-3 px-4 text-txt-secondary">{{ u.role === 'admin' ? 'Yönetici' : 'İzleyici' }}</td>
            <td class="py-3 px-4" :class="u.must_change_password ? 'text-amber-400' : 'text-txt-secondary'">{{ u.must_change_password ? 'Değiştirilmesi bekleniyor' : 'Belirlendi' }}</td>
            <td class="py-3 px-4 text-txt-secondary">{{ dateTime(u.created_at) }}</td>
            <td class="py-3 px-4">
              <form v-if="resetting === u.id" @submit.prevent="reset(u)" class="flex justify-end gap-2">
                <input v-model="newPassword" required minlength="8" maxlength="72" type="password" autocomplete="new-password" placeholder="Yeni geçici parola" aria-label="Yeni geçici parola" class="bg-[#0c0e12] border border-[#232936] rounded px-2 py-1 text-txt-primary" />
                <button :disabled="busy" class="px-2 py-1 rounded bg-blue-600 text-white">Kaydet</button>
                <button type="button" @click="resetting = null" class="px-2 py-1 text-txt-muted hover:text-white">İptal</button>
              </form>
              <div v-else-if="u.username !== username" class="flex justify-end gap-2">
                <button @click="resetting = u.id; newPassword = ''" class="px-2 py-1 rounded bg-[#181e28] hover:bg-[#1f2736] text-txt-primary border border-[#232936]">Parola Sıfırla</button>
                <button v-if="!u.protected" :disabled="busy" @click="remove(u)" class="px-2 py-1 rounded text-rose-400 hover:bg-rose-950/30 border border-[#232936]">Sil</button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<script setup>
import { onMounted, reactive, ref } from "vue";
import api from "../services/api";
import { apiError, dateTime } from "../devicePolicy";

defineProps({ username: String });

const users = ref([]);
const form = reactive({ username: "", password: "", role: "viewer" });
const resetting = ref(null);
const newPassword = ref("");
const busy = ref(false);
const error = ref("");
const message = ref("");

async function run(action) {
  busy.value = true;
  error.value = "";
  message.value = "";
  try {
    const res = await action();
    message.value = res?.message || "";
    users.value = await api.getUsers();
    return true;
  } catch (e) {
    error.value = apiError(e);
    return false;
  } finally {
    busy.value = false;
  }
}

async function create() {
  if (await run(() => api.createUser(form))) Object.assign(form, { username: "", password: "", role: "viewer" });
}

async function reset(u) {
  if (await run(() => api.resetUserPassword(u.id, newPassword.value))) {
    resetting.value = null;
    newPassword.value = "";
  }
}

function remove(u) {
  if (confirm(u.username + " kullanıcısı silinsin ve açık oturumları kapatılsın mı?")) run(() => api.deleteUser(u.id));
}

onMounted(() => run(async () => null));
</script>
