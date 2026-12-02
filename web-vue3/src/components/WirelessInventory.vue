<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { getWirelessInventory, setWirelessController, bindWirelessPort, type WirelessInventory } from '../services/api'
import { localTime } from '../services/traffic-format'

const props = defineProps<{ deviceId: string }>()
const router = useRouter()
const inventory = ref<WirelessInventory>()
const error = ref('')
const busy = ref(false)
let sequence = 0
const states: Record<string, string> = { online: '在线', joining: '接入中', stale: '数据过期', not_seen: '本轮未观测到', unknown: '未知' }
const scans: Record<string, string> = { success: '完成', empty: '无结果', partial: '部分完成', failed: '失败' }
const online = computed(() => inventory.value?.aps.filter(ap => ap.state === 'online') ?? [])
const clients = computed(() => online.value.length && online.value.every(ap => ap.clients != null)
  ? online.value.reduce((total, ap) => total + (ap.clients ?? 0), 0) : '—')

async function run(change?: () => Promise<unknown>) {
  const token = ++sequence
  const deviceId = props.deviceId
  error.value = ''
  busy.value = true
  try {
    if (change) await change()
    const result = await getWirelessInventory(deviceId)
    if (token === sequence) inventory.value = result
  } catch (cause) {
    if (token === sequence) error.value = cause instanceof Error ? cause.message : '读取无线清单失败'
  } finally {
    if (token === sequence) busy.value = false
  }
}

watch(() => props.deviceId, () => {
  inventory.value = undefined
  void run()
}, { immediate: true })
</script>

<template>
  <div v-loading="busy">
    <div class="wireless-actions">
      <span>H3C AC · SNMP 每 3 分钟读取</span>
      <el-button v-if="inventory" :disabled="busy" @click="run(() => setWirelessController(deviceId, !inventory?.enabled))">
        {{ inventory.enabled ? '停用无线采集' : '启用 H3C 无线采集' }}
      </el-button>
      <el-button :disabled="busy" @click="run()">刷新结果</el-button>
    </div>
    <el-alert v-if="error" type="error" :title="error" :closable="false" />
    <template v-if="inventory">
      <p v-if="!inventory.enabled || !inventory.device_enabled">无线采集未运行。启用无线采集后，AC 设备也需要处于启用状态。</p>
      <p v-else>采集 {{ scans[inventory.scan_status || ''] || '等待首次执行' }} · {{ localTime(inventory.checked_at) }} · 最近完整采集 {{ localTime(inventory.last_success_at) }}</p>
      <p v-if="inventory.scan_reason">{{ inventory.scan_reason }}</p>
      <p v-if="inventory.aps.length">已观测 AP {{ inventory.aps.length }} · 在线 {{ online.length }} · 在线 AP 的客户端数合计 {{ clients }}</p>
      <el-table :data="inventory.aps" empty-text="暂无受管 AP">
        <el-table-column label="AP" min-width="175"><template #default="{row}">
          <strong>{{ row.name || row.mac }}</strong><br><small>{{ row.name ? row.mac + ' · ' : '' }}{{ row.management_ip || '—' }}</small>
        </template></el-table-column>
        <el-table-column label="无线状态" width="125"><template #default="{row}">{{ states[row.state] || '未知' }}</template></el-table-column>
        <el-table-column label="客户端" width="80"><template #default="{row}">{{ row.clients ?? '—' }}</template></el-table-column>
        <el-table-column label="最后观测" min-width="145"><template #default="{row}">{{ localTime(row.observed_at) }}</template></el-table-column>
        <el-table-column label="交换机端口" min-width="260"><template #default="{row}">
          <span v-if="!row.candidates.length">暂无端口证据</span>
          <div v-for="port in row.candidates" :key="port.interface_id">
            <el-button link type="primary" @click="router.push(`/devices/${port.device_id}/interfaces/${port.interface_id}`)">{{ port.device_name }} · {{ port.interface_name }}</el-button>
            <small>{{ port.sources.map((source: string) => source === 'manual' ? '已确认' : source.toUpperCase()).join(' / ') }} · {{ localTime(port.observed_at) }}</small>
            <el-button v-if="!port.sources.includes('manual')" link :disabled="busy" @click="run(() => bindWirelessPort(row.id, port.interface_id))">确认</el-button>
            <el-button v-else link :disabled="busy" @click="run(() => bindWirelessPort(row.id, null))">解除</el-button>
          </div>
        </template></el-table-column>
      </el-table>
    </template>
  </div>
</template>

<style scoped>
.wireless-actions{display:flex;align-items:center;gap:10px;flex-wrap:wrap;margin:8px 0}
</style>
