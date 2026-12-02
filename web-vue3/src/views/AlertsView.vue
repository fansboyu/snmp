<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Bell, WarningFilled, Warning, CircleCheckFilled, Message, ChatDotRound } from '@element-plus/icons-vue'
import MetricCard from '../components/MetricCard.vue'
import EmailConfigDialog from '../components/EmailConfigDialog.vue'
import WeComConfigDialog from '../components/WeComConfigDialog.vue'
import { useRouter } from 'vue-router'
const router = useRouter()
import {
  createAlertRule,
  getAlertSummary,
  getAlertExplanation,
  type AlertExplanation,
  listAlertEvents,
  listAlertNotifications,
  listAlertRules,
  retryAlertNotification,
  resolveAlertEvent,
  sendTestEmail,
  sendTestWeComNotification,
  updateAlertRule,
  type AlertEvent,
  type AlertNotification,
  type AlertRule,
  type AlertSummary
} from '../services/api'

const loading = ref(false)
const summary = ref<AlertSummary | null>(null)
const events = ref<AlertEvent[]>([])
const rules = ref<AlertRule[]>([])
const notifications = ref<AlertNotification[]>([])
const eventStatus = ref<'active' | 'resolved' | ''>('active')
const notificationStatus = ref<'all' | 'pending' | 'sending' | 'sent' | 'failed'>('all')
const resolvingId = ref('')
const explainedEvent = ref<AlertEvent>()
const explanation = ref<AlertExplanation>()
const explanationVisible = ref(false)
const explanationLoading = ref(false)
const explanationError = ref('')
let explanationSequence = 0
const phaseName = (phase: string | null) => phase === 'triggered' ? '触发' : phase === 'resolved' ? '恢复' : '旧记录'
const decisionNames: Record<string, string> = {
  port_not_followed: '端口未关注 Down 通知', disabled: '渠道已停用', unconfigured: '渠道未配置', no_targets: '未配置接收人',
  resolved_disabled: '未启用恢复通知', config_error: '读取渠道配置失败', queued: '符合策略，已进入发送队列'
}
async function openExplanation(event: AlertEvent): Promise<void> {
  const sequence = ++explanationSequence
  explainedEvent.value = event
  explanation.value = undefined
  explanationError.value = ''
  explanationVisible.value = true
  explanationLoading.value = true
  try {
    const result = await getAlertExplanation(event.id)
    if (sequence === explanationSequence) explanation.value = result
  } catch (error) {
    if (sequence === explanationSequence) explanationError.value = error instanceof Error ? error.message : '加载失败'
  } finally {
    if (sequence === explanationSequence) explanationLoading.value = false
  }
}
const retryingNotificationId = ref('')
const testingEmail = ref(false)
const testingWeCom = ref(false)
const emailConfigVisible = ref(false)
const weComConfigVisible = ref(false)
const ruleForm = reactive({
  name: '',
  rule_type: 'cpu_threshold',
  severity: 'warning' as AlertRule['severity'],
  metric_name: 'cpuUsage',
  operator: '>',
  threshold: 80,
  duration_seconds: 60,
  enabled: true
})

const activeEvents = computed(() => events.value.filter((event) => event.status === 'active'))

async function loadData(): Promise<void> {
  loading.value = true
  try {
    const [summaryResult, eventResult, ruleResult, notificationResult] = await Promise.all([
      getAlertSummary(),
      listAlertEvents({ status: eventStatus.value || '', limit: 200 }),
      listAlertRules(),
      listAlertNotifications({ status: notificationStatus.value === 'all' ? '' : notificationStatus.value, limit: 100 })
    ])
    summary.value = summaryResult
    events.value = eventResult
    rules.value = ruleResult
    notifications.value = notificationResult
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '加载告警中心失败')
  } finally {
    loading.value = false
  }
}

async function submitRule(): Promise<void> {
  if (!ruleForm.name) {
    ElMessage.warning('请输入规则名称')
    return
  }
  await createAlertRule({ ...ruleForm })
  ElMessage.success('告警规则已创建')
  ruleForm.name = ''
  await loadData()
}

async function toggleRule(rule: AlertRule): Promise<void> {
  await updateAlertRule(rule.id, { enabled: !rule.enabled })
  ElMessage.success(rule.enabled ? '规则已停用' : '规则已启用')
  await loadData()
}

async function resolveEvent(event: AlertEvent): Promise<void> {
  resolvingId.value = event.id
  try {
    await resolveAlertEvent(event.id)
    ElMessage.success('事件已手动关闭；如果条件仍成立，后续采集会再次触发')
    await loadData()
  } finally {
    resolvingId.value = ''
  }
}

async function retryNotification(notification: AlertNotification): Promise<void> {
  retryingNotificationId.value = notification.id
  try {
    await retryAlertNotification(notification.id)
    ElMessage.success('通知已重新入队')
    await loadData()
  } finally {
    retryingNotificationId.value = ''
  }
}

async function testEmailNotification(): Promise<void> {
  testingEmail.value = true
  try {
    const result = await sendTestEmail()
    ElMessage.success(`测试邮件已入队：${result.notifications.length} 封`)
    notificationStatus.value = 'all'
    await loadData()
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '发送测试邮件失败，请检查邮件配置')
  } finally {
    testingEmail.value = false
  }
}

async function testWeComNotification(): Promise<void> {
  testingWeCom.value = true
  try {
    const result = await sendTestWeComNotification()
    ElMessage.success(`企业微信测试消息已入队：${result.notifications.length} 条`)
    notificationStatus.value = 'all'
    await loadData()
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '发送企业微信测试消息失败，请检查应用配置')
  } finally { testingWeCom.value = false }
}

function notificationChannelName(channel: string): string {
  return ({ email: '邮件', wecom_app: '企业微信应用' } as Record<string, string>)[channel] || channel
}

function severityType(severity: AlertEvent['severity']): 'danger' | 'warning' | 'info' {
  if (severity === 'critical') return 'danger'
  if (severity === 'warning') return 'warning'
  return 'info'
}

function statusType(status: AlertEvent['status']): 'danger' | 'success' {
  return status === 'active' ? 'danger' : 'success'
}

function notificationStatusType(status: AlertNotification['status']): 'info' | 'warning' | 'success' | 'danger' {
  if (status === 'sent') return 'success'
  if (status === 'failed') return 'danger'
  if (status === 'sending') return 'warning'
  return 'info'
}

function ruleTypeName(type: string): string {
  const names: Record<string, string> = {
    cpu_threshold: 'CPU 阈值',
    interface_down: '接口 Down',
    device_no_data: '旧版采集无数据（已停用）',
    device_offline: '设备确认离线',
    collection_error: '设备采集异常'
  }
  return names[type] || type
}

onMounted(loadData)
</script>

<template>
  <div v-loading="loading">
    <div class="page-toolbar alerts-page-toolbar">
      <h2 class="page-title">告警中心</h2>
      <div class="toolbar-actions alerts-toolbar-actions">
        <el-button :icon="Message" @click="emailConfigVisible = true">邮件配置</el-button>
        <el-button :icon="ChatDotRound" @click="weComConfigVisible = true">企业微信应用配置</el-button>
        <el-select v-model="eventStatus" placeholder="事件状态" @change="loadData">
          <el-option label="当前告警" value="active" />
          <el-option label="历史恢复" value="resolved" />
          <el-option label="全部事件" value="" />
        </el-select>
        <el-button type="primary" :loading="loading" @click="loadData">刷新</el-button>
      </div>
    </div>

    <el-row :gutter="16">
      <el-col :span="6">
        <MetricCard title="当前告警" :value="summary?.active_count || 0" description="未恢复事件" :icon="Bell" type="danger" />
      </el-col>
      <el-col :span="6">
        <MetricCard title="严重告警" :value="summary?.critical_count || 0" description="critical 级别" :icon="WarningFilled" type="danger" />
      </el-col>
      <el-col :span="6">
        <MetricCard title="警告告警" :value="summary?.warning_count || 0" description="warning 级别" :icon="Warning" type="warning" />
      </el-col>
      <el-col :span="6">
        <MetricCard title="已恢复" :value="summary?.resolved_count || 0" description="历史恢复事件" :icon="CircleCheckFilled" type="success" />
      </el-col>
    </el-row>

    <el-card class="page-card dashboard-row" shadow="never">
      <template #header>当前 / 历史告警事件</template>
      <el-table :data="events" row-key="id" empty-text="暂无告警事件">
        <el-table-column label="级别" width="100">
          <template #default="{ row }">
            <el-tag :type="severityType(row.severity)">{{ row.severity }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag :type="statusType(row.status)">{{ row.status === 'active' ? '告警中' : row.resolution_source === 'manual' ? '手动关闭' : '已恢复' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="title" label="标题" min-width="160" />
        <el-table-column prop="device_name" label="设备" min-width="150" />
        <el-table-column prop="interface_name" label="接口" min-width="140">
          <template #default="{ row }"><el-button v-if="row.interface_id && row.device_id" type="primary" link @click="router.push(`/devices/${row.device_id}/interfaces/${row.interface_id}`)">{{ row.interface_name || '查看端口' }}</el-button><span v-else>—</span></template>
        </el-table-column>
        <el-table-column prop="message" label="详情" min-width="260" show-overflow-tooltip />
        <el-table-column prop="last_seen_at" label="最近触发" width="220" />
        <el-table-column label="操作" width="155" fixed="right">
          <template #default="{ row }">
            <el-button type="primary" link @click="openExplanation(row)">查看依据</el-button>
            <el-button
              v-if="row.status === 'active'"
              type="success"
              link
              :loading="resolvingId === row.id"
              @click="resolveEvent(row)"
            >
              手动关闭
            </el-button>
          </template>
        </el-table-column>
      </el-table>
      <div class="alert-empty-hint" v-if="activeEvents.length === 0 && eventStatus === 'active'">当前没有未恢复告警</div>
    </el-card>

    <el-card class="page-card dashboard-row" shadow="never">
      <template #header>
        <div class="card-header-row notification-card-header">
          <span>通知发送记录</span>
          <div class="toolbar-actions notification-header-actions">
            <el-select v-model="notificationStatus" placeholder="通知状态" @change="loadData">
              <el-option label="全部" value="all" />
              <el-option label="待发送" value="pending" />
              <el-option label="发送中" value="sending" />
              <el-option label="已发送" value="sent" />
              <el-option label="失败" value="failed" />
            </el-select>
            <el-button :loading="testingEmail" @click="testEmailNotification">发送测试邮件</el-button>
            <el-button :icon="Message" @click="emailConfigVisible = true">邮件配置</el-button>
            <el-button :loading="testingWeCom" @click="testWeComNotification">发送企业微信测试消息</el-button>
            <el-button :icon="ChatDotRound" @click="weComConfigVisible = true">企业微信应用配置</el-button>
          </div>
        </div>
      </template>
      <el-table :data="notifications" row-key="id" empty-text="暂无通知记录">
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag :type="notificationStatusType(row.status)">{{ row.status }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="通道" width="125"><template #default="{ row }">{{ notificationChannelName(row.channel) }}</template></el-table-column>
        <el-table-column prop="target" label="收件人 / UserID" min-width="180" show-overflow-tooltip />
        <el-table-column prop="subject" label="标题" min-width="260" show-overflow-tooltip />
        <el-table-column prop="device_name" label="设备" min-width="140" />
        <el-table-column prop="retry_count" label="重试" width="80" />
        <el-table-column prop="error" label="错误" min-width="220" show-overflow-tooltip>
          <template #default="{ row }">{{ row.error || '-' }}</template>
        </el-table-column>
        <el-table-column prop="created_at" label="创建时间" width="220" />
        <el-table-column prop="sent_at" label="发送时间" width="220">
          <template #default="{ row }">{{ row.sent_at || '-' }}</template>
        </el-table-column>
        <el-table-column label="操作" width="120" fixed="right">
          <template #default="{ row }">
            <el-button
              v-if="row.status === 'failed'"
              link
              type="primary"
              :loading="retryingNotificationId === row.id"
              @click="retryNotification(row)"
            >
              重试
            </el-button>
            <span v-else>-</span>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-row :gutter="16" class="dashboard-row">
      <el-col :span="10">
        <el-card class="page-card" shadow="never">
          <template #header>新增告警规则</template>
          <el-form :model="ruleForm" label-width="96px" @submit.prevent="submitRule">
            <el-form-item label="规则名称">
              <el-input v-model="ruleForm.name" placeholder="例如 CPU 超过 90%" />
            </el-form-item>
            <el-form-item label="规则类型">
              <el-select v-model="ruleForm.rule_type">
                <el-option label="CPU 阈值" value="cpu_threshold" />
                <el-option label="接口 Down" value="interface_down" />
              </el-select>
            </el-form-item>
            <el-form-item label="级别">
              <el-select v-model="ruleForm.severity">
                <el-option label="warning" value="warning" />
                <el-option label="critical" value="critical" />
              </el-select>
            </el-form-item>
            <el-form-item label="指标名">
              <el-input v-model="ruleForm.metric_name" placeholder="cpuUsage / ifOperStatus" />
            </el-form-item>
            <el-form-item label="条件">
              <div class="rule-condition">
                <el-select v-model="ruleForm.operator">
                  <el-option label=">" value=">" />
                  <el-option label=">=" value=">=" />
                  <el-option label="=" value="=" />
                  <el-option label="<=" value="<=" />
                  <el-option label="<" value="<" />
                </el-select>
                <el-input-number v-model="ruleForm.threshold" :min="0" :max="1000000" />
              </div>
            </el-form-item>
            <el-form-item label="持续时间">
              <el-input-number v-model="ruleForm.duration_seconds" :min="0" :max="86400" />
              <span class="form-hint">秒；设为 0 表示立即触发</span>
            </el-form-item>
            <el-form-item label="启用">
              <el-switch v-model="ruleForm.enabled" />
            </el-form-item>
            <el-form-item>
              <el-button type="primary" native-type="submit">创建规则</el-button>
            </el-form-item>
          </el-form>
        </el-card>
      </el-col>

      <el-col :span="14">
        <el-card class="page-card" shadow="never">
          <template #header>告警规则</template>
          <el-table :data="rules" row-key="id" empty-text="暂无规则">
            <el-table-column prop="name" label="规则名称" min-width="180" show-overflow-tooltip />
            <el-table-column label="类型" width="120">
              <template #default="{ row }">{{ ruleTypeName(row.rule_type) }}</template>
            </el-table-column>
            <el-table-column prop="severity" label="级别" width="100" />
            <el-table-column label="条件" min-width="140">
              <template #default="{ row }">{{ row.metric_name || '-' }} {{ row.operator || '' }} {{ row.threshold || '' }}</template>
            </el-table-column>
            <el-table-column label="持续" width="100">
              <template #default="{ row }">{{ row.duration_seconds || 0 }} 秒</template>
            </el-table-column>
            <el-table-column label="状态" width="100">
              <template #default="{ row }">
                <el-tag :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '启用' : '停用' }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column label="操作" width="120">
              <template #default="{ row }">
                <el-button link type="primary" @click="toggleRule(row)">{{ row.enabled ? '停用' : '启用' }}</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-col>
    </el-row>
    <EmailConfigDialog v-model="emailConfigVisible" @tested="loadData" />
    <WeComConfigDialog v-model="weComConfigVisible" @tested="loadData" />
  </div>
  <el-drawer v-model="explanationVisible" title="告警触发与通知记录" size="min(680px, 100%)">
    <div v-loading="explanationLoading" style="min-height: 80px">
      <el-alert v-if="explanationError" :title="explanationError" type="error" :closable="false" />
      <template v-if="explanation">
        <h3>{{ explainedEvent?.title }}</h3>
        <p>{{ explanation.trigger_evidence?.message || explainedEvent?.message }}</p>
        <p v-if="explanation.trigger_evidence">
          {{ explanation.trigger_evidence.rule_name }} · {{ explanation.trigger_evidence.condition }}
          · 持续 {{ explanation.trigger_evidence.duration_seconds }} 秒 · 触发值 {{ explanation.trigger_evidence.value }}
        </p>
        <p v-else>该事件没有保存触发规则快照。</p>
        <h4>通知决策</h4>
        <ul v-if="explanation.decisions.length">
          <li v-for="row in explanation.decisions" :key="row.event_phase + row.channel">
            {{ phaseName(row.event_phase) }} · {{ notificationChannelName(row.channel) }} · {{ decisionNames[row.reason] || row.reason }}
          </li>
        </ul>
        <p v-else>没有保存通知决策。旧告警可查看下方实际投递记录。</p>
        <p v-if="explanation.resolution_source === 'manual'">手动关闭不发送恢复通知。</p>
        <h4>实际投递</h4>
        <el-table :data="explanation.deliveries" empty-text="暂无投递记录">
          <el-table-column label="阶段" width="80"><template #default="{ row }">{{ phaseName(row.event_phase) }}</template></el-table-column>
          <el-table-column label="渠道" width="105"><template #default="{ row }">{{ notificationChannelName(row.channel) }}</template></el-table-column>
          <el-table-column prop="target" label="接收人" min-width="120" show-overflow-tooltip />
          <el-table-column label="投递结果" min-width="170"><template #default="{ row }">
            {{ ({ pending: '待发送', sending: '发送中', sent: '已发送', failed: '失败' } as Record<string, string>)[row.status] || row.status }}
            · 重试 {{ row.retry_count }} 次
            <div v-if="row.error">{{ row.error }}</div>
            <div v-if="row.sent_at">{{ new Date(row.sent_at).toLocaleString() }}</div>
          </template></el-table-column>
        </el-table>
      </template>
    </div>
  </el-drawer>
</template>
