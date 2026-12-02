<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import type { EChartsOption } from 'echarts'
import EChartCard from '../components/EChartCard.vue'
import { createProbe, enableProbe, enqueueProbe, listProbeResults, listProbes, type ProbeConfig, type ProbeResult, type ProbeTarget } from '../services/api'
import { localTime } from '../services/traffic-format'

const form = reactive<ProbeConfig>({name:'',kind:'http',target:'',interval_seconds:60,timeout_seconds:6,expected_status:200})
const tasks = ref<ProbeTarget[]>([])
const results = ref<ProbeResult[]>([])
const selected = ref<ProbeTarget>()
const creating = ref(false)
const busy = ref(false)
const error = ref('')
let timer: ReturnType<typeof setInterval>
let sequence = 0
let disposed = false
const labels: Record<string,string> = {
  success:'可用', failed:'目标失败', disabled:'已停用', pending:'等待拨测',
  probe_error:'探针执行错误', agent_unavailable:'探针无数据', stale:'结果过期'
}
const hasLoss = computed(() => selected.value?.kind === 'icmp')
const chart = computed<EChartsOption>(() => {
  const samples = [...results.value].reverse()
  return {
    tooltip:{trigger:'axis'}, grid:{top:20, left:55, right:hasLoss.value ? 55 : 20, bottom:30},
    xAxis:{type:'category',data:samples.map(result=>new Date(result.checked_at).toLocaleTimeString('zh-CN',{hour12:false}))},
    yAxis:hasLoss.value ? [{type:'value',name:'ms'},{type:'value',name:'%',max:100}] : {type:'value',name:'ms'},
    series:[
      {type:'line',name:hasLoss.value?'平均 RTT':'响应耗时',showSymbol:false,connectNulls:false,
        data:samples.map(r=>hasLoss.value?r.details.avg_rtt_ms??null:r.status==='probe_error'?null:r.duration_ms)},
      ...(hasLoss.value?[{type:'line' as const,name:'丢包率',yAxisIndex:1,showSymbol:false,connectNulls:false,
        data:samples.map(r=>r.details.loss_percent??null)}]:[])
    ]
  }
})
async function refresh() {
  const token = ++sequence
  const id = selected.value?.id
  try {
    const [rows, history] = await Promise.all([listProbes(), id ? listProbeResults(id) : Promise.resolve([])])
    if (disposed || token !== sequence) return
    tasks.value = rows
    results.value = history
    error.value = ''
  } catch (cause) {
    if (!disposed && token === sequence) error.value = cause instanceof Error ? cause.message : '读取拨测失败'
  }
}
async function apply(action: () => Promise<unknown>, message: string) {
  busy.value = true
  try { await action(); ElMessage.success(message); await refresh(); return true }
  catch (cause) { ElMessage.error(cause instanceof Error ? cause.message : '执行失败'); return false }
  finally { busy.value = false }
}
async function save() {
  if (await apply(() => createProbe(form), '拨测任务已创建')) creating.value = false
}
function open(task: ProbeTarget) {
  selected.value = task
  results.value = []
  void refresh()
}
onMounted(() => { void refresh(); timer=setInterval(refresh,5000) })
onUnmounted(() => { disposed=true; clearInterval(timer) })
</script>

<template>
  <div class="page-header"><h2>主动拨测</h2><el-button type="primary" @click="creating=true">新增任务</el-button></div>
  <el-alert v-if="error" :title="error" type="error" :closable="false" />
  <el-card class="page-card" shadow="never">
    <el-table :data="tasks" empty-text="暂无拨测任务">
      <el-table-column prop="name" label="任务" min-width="135" />
      <el-table-column label="目标" min-width="250" show-overflow-tooltip><template #default="{row}">{{ row.kind.toUpperCase() }} · {{ row.target }}</template></el-table-column>
      <el-table-column label="探针" width="100"><template #default="{row}">{{ row.agent_id==='local'?'本地':row.agent_id }}</template></el-table-column>
      <el-table-column label="状态" width="140"><template #default="{row}">
        <el-tag :type="row.status==='success'?'success':row.status==='failed'?'danger':'info'">{{ labels[row.status] }}</el-tag>
      </template></el-table-column>
      <el-table-column label="最近结果" min-width="175"><template #default="{row}">{{ localTime(row.checked_at) }}</template></el-table-column>
      <el-table-column label="操作" min-width="205"><template #default="{row}">
        <el-button link type="primary" @click="open(row)">历史</el-button>
        <el-button link :disabled="busy || !row.enabled" @click="apply(() => enqueueProbe(row.id),'已加入拨测队列')">立即拨测</el-button>
        <el-button link :disabled="busy" @click="apply(() => enableProbe(row.id,!row.enabled),'任务状态已更新')">{{ row.enabled?'停用':'启用' }}</el-button>
      </template></el-table-column>
    </el-table>
  </el-card>
  <section v-if="selected" class="dashboard-row">
    <EChartCard :title="selected.name" description="最近 120 次拨测" :options="chart" />
    <el-card class="page-card" shadow="never">
      <el-table :data="results" empty-text="尚无拨测结果">
        <el-table-column label="时间" width="185"><template #default="{row}">{{ localTime(row.checked_at) }}</template></el-table-column>
        <el-table-column label="状态" width="135"><template #default="{row}">{{ labels[row.status] }}</template></el-table-column>
        <el-table-column label="测量" min-width="210"><template #default="{row}">
          <span v-if="hasLoss">{{ row.details.received ?? '—' }}/{{ row.details.sent ?? '—' }} 回包 · 丢包 {{ row.details.loss_percent ?? '—' }}%</span>
          <span v-else>HTTP {{ row.details.status_code ?? '—' }} · {{ row.duration_ms.toFixed(1) }} ms</span>
        </template></el-table-column>
        <el-table-column prop="reason" label="原因" min-width="180" />
      </el-table>
    </el-card>
  </section>
  <el-dialog v-model="creating" title="新增拨测任务" width="min(520px, calc(100% - 32px))">
    <el-form :model="form" label-position="top">
      <el-form-item label="任务名称"><el-input v-model="form.name" maxlength="100" /></el-form-item>
      <el-form-item label="协议"><el-radio-group v-model="form.kind"><el-radio-button value="http">HTTP(S)</el-radio-button><el-radio-button value="icmp">ICMP</el-radio-button></el-radio-group></el-form-item>
      <el-form-item label="目标"><el-input v-model="form.target" :placeholder="form.kind==='http'?'https://example.com/health':'IP 地址或域名'" /></el-form-item>
      <el-form-item label="周期（秒）"><el-input-number v-model="form.interval_seconds" :min="30" :max="86400" /></el-form-item>
      <el-form-item label="超时（秒）"><el-input-number v-model="form.timeout_seconds" :min="2" :max="20" /></el-form-item>
      <el-form-item v-if="form.kind==='http'" label="预期状态码"><el-input-number v-model="form.expected_status" :min="100" :max="599" /></el-form-item>
    </el-form>
    <template #footer><el-button @click="creating=false">取消</el-button><el-button type="primary" :loading="busy" @click="save">创建</el-button></template>
  </el-dialog>
</template>
