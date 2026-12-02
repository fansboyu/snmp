<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRouter } from 'vue-router'
import { Graph } from '@antv/x6'
import { deviceIcon, assetNames } from '../services/topology-art'
import type { EChartsOption } from 'echarts'
import { ElMessage, ElMessageBox } from 'element-plus'
import EChartCard from '../components/EChartCard.vue'
import { formatRate, localTime, dataStatusNames } from '../services/traffic-format'
import {
  getDefaultTopology,
  syncAutoTopology,
  createTopologyNode,
  createTopologyLink,
  deleteTopologyNode,
  deleteTopologyLink,
  saveTopologyLayout,
  getTopologyLayoutPreview,
  getTopologyDetail,
  getTopologyTraffic,
  getTopologyHistory,
  setTopologyNode,
  setTopologyLink,
  bindTopologyNeighbor,
  requestTopologyScan,
  getTopologyNodeEndpoints,
  setTopologyRoot,
  setTopologyLifecycle,
  type TopologyData,
  type TopologyNode,
  type TopologyLink,
  type TopologyDetail,
  type TopologyFlow,
  type TopologyChange,
  type TopologyNodeEndpoints,
  type DeviceNeighbor,
} from '../services/api'

const router = useRouter()
const canvas = ref<HTMLDivElement>()
const showDetails = ref(false),
  showHistoryLinks = ref(false),
  flowMode = ref(false),
  showMap = ref(true)
const movingTraffic = ref(true),
  pageVisible = ref(!document.hidden)
function visibilityChanged() {
  pageVisible.value = !document.hidden
  render()
  if (pageVisible.value) void refreshTraffic()
}
const folded = ref<Set<string>>(new Set()),
  zoomLevel = ref(1),
  highlightPath = ref(true)
const miniNodes = ref<
  Array<{ id: string; x: number; y: number; width: number; height: number; status?: string }>
>([])
const viewport = ref({ x: 0, y: 0, width: 600, height: 400 })
function updateViewport() {
  if (!canvas.value || !graph) return
  const r = canvas.value.getBoundingClientRect()
  const v = graph.clientToLocal({ x: r.left, y: r.top, width: r.width, height: r.height })
  viewport.value = { x: v.x, y: v.y, width: v.width, height: v.height }
}
const mapBounds = computed(() => {
  const ns = miniNodes.value
  if (!ns.length) return { x: 0, y: 0, width: 600, height: 400 }
  const x = Math.min(...ns.map((n) => n.x)) - 40,
    y = Math.min(...ns.map((n) => n.y)) - 40
  return {
    x,
    y,
    width: Math.max(...ns.map((n) => n.x + n.width)) - x + 40,
    height: Math.max(...ns.map((n) => n.y + n.height)) - y + 40,
  }
})
function miniNavigate(event: MouseEvent) {
  const r = (event.currentTarget as SVGSVGElement).getBoundingClientRect(),
    b = mapBounds.value
  graph?.centerPoint(
    b.x + ((event.clientX - r.left) / r.width) * b.width,
    b.y + ((event.clientY - r.top) / r.height) * b.height,
  )
}
const hiddenBranches = computed(() => {
  const hidden = new Set<string>(),
    parent = data.value?.tree?.parent || {}
  for (const id of Object.keys(parent)) {
    let cursor = parent[id]
    const visited = new Set<string>()
    while (cursor && !visited.has(cursor)) {
      if (folded.value.has(cursor)) {
        hidden.add(id)
        break
      }
      visited.add(cursor)
      cursor = parent[cursor]
    }
  }
  return hidden
})
const pathLinks = computed(() => {
  const ids = new Set<string>()
  if (!highlightPath.value || !selectedNode.value) return ids
  let id = String(selectedNode.value.id)
  const tree = data.value?.tree,
    seen = new Set<string>()
  while (tree?.parent[id] && !seen.has(id)) {
    seen.add(id)
    ids.add(tree.parent_link[id])
    id = tree.parent[id]!
  }
  return ids
})
function toggleBranch() {
  const id = selectedId.value
  const next = new Set(folded.value)
  next.has(id) ? next.delete(id) : next.add(id)
  folded.value = next
  render()
}
function branchStats(root: string) {
  const parent = data.value?.tree?.parent || {},
    descendants = new Set<string>()
  for (const id of Object.keys(parent)) {
    let p = parent[id]
    const visited = new Set<string>()
    while (p && !visited.has(p)) {
      if (p === root) {
        descendants.add(id)
        break
      }
      visited.add(p)
      p = parent[p]
    }
  }
  return {
    total: descendants.size,
    abnormal: nodes.value.filter(
      (n) =>
        descendants.has(String(n.id)) &&
        ['offline', 'collection_error'].includes(n.device_status || ''),
    ).length,
  }
}
function unfoldAll() {
  folded.value = new Set()
  render()
}
function locateDevice() {
  const hit = nodes.value.find((n) =>
    `${n.label} ${n.device_host || ''}`.toLowerCase().includes(keyword.value.trim().toLowerCase()),
  )
  if (!hit || !keyword.value.trim()) return
  folded.value = new Set()
  keyword.value = ''
  group.value = 'all'
  select('node', String(hit.id))
  nextTick(() => {
    const cell = graph?.getCellById(`node-${hit.id}`)
    if (cell) graph?.centerCell(cell)
  })
}
async function changeRoot(id: string) {
  await action(async () => {
    if (dirty.value) throw Error('请先保存布局')
    await setTopologyRoot(id || null)
    await load(true)
    ElMessage.success('根节点已保存，点击自动布局预览查看新布局')
  })
}
async function changeLifecycle() {
  await action(async () => {
    if (!selectedLink.value) return
    await setTopologyLifecycle(
      selectedId.value,
      selectedLink.value.lifecycle === 'history' ? 'current' : 'history',
    )
    selectedId.value = ''
    await load(true)
  })
}
const data = ref<TopologyData | null>(null)
const editing = ref(false),
  dirty = ref(false),
  busy = ref(false),
  loading = ref(false)
const maximized = ref(false),
  autoRefresh = ref(true),
  collapseBundles = ref(true)
const group = ref('all'),
  keyword = ref(''),
  selectedId = ref(''),
  selectedKind = ref('')
const flows = ref<Record<string, TopologyFlow>>({}),
  flowError = ref(''),
  refreshedAt = ref('')
const detail = ref<TopologyDetail | null>(null),
  detailLoading = ref(false),
  range = ref('1h')
const nodeEndpoints = ref<TopologyNodeEndpoints | null>(null)
const nodeEndpointsLoading = ref(false)
const nodeEndpointsError = ref('')
const history = ref<TopologyChange[]>([]),
  historyVisible = ref(false)
const discoveryVisible = ref(false)
const scanSubmitting = ref('')
const discoveryNames: Record<string, string> = {
  waiting: '等待采集',
  disabled: '已停用',
  stale: '结果过期',
  success: '读取成功',
  partial: '部分成功',
  failed: '查询失败',
  unsupported: '不支持或不可见',
  pending: '排队中',
  running: '采集中',
  expired: '排队超时',
}
async function scanDevice(id: string) {
  scanSubmitting.value = id
  try {
    await requestTopologyScan(id)
    ElMessage.success('已提交拓扑与终端数据采集，将由采集器按设备串行执行')
    await load()
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '提交失败')
  } finally {
    scanSubmitting.value = ''
  }
}
const nodeDevice = ref(''),
  customLabel = ref('')
const linkForm = reactive({ source_node_id: '', target_node_id: '', label: '' })
const nodeForm = reactive({
  label: '',
  layer: 'access',
  position_locked: false,
  asset_kind: 'auto',
  asset_vendor: '',
  asset_model: '',
})
const bindingForm = reactive({
  source_interface_id: '',
  target_interface_id: '',
  label: '',
  bundle_id: '',
})
const neighborDialog = ref(false),
  neighbor = ref<DeviceNeighbor | null>(null)
const neighborForm = reactive({ device: '', port: '' })
let graph: Graph | null = null,
  rendering = false,
  disposed = false,
  loadSequence = 0,
  detailSequence = 0,
  endpointSequence = 0
let detailAbort: AbortController | undefined, flowAbort: AbortController | undefined, endpointAbort: AbortController | undefined
let timer: ReturnType<typeof setInterval> | undefined
const statusNames: Record<string, string> = {
  online: '在线',
  offline: '离线',
  checking: '正在确认',
  collection_error: '采集异常',
  unknown: '状态未知',
  pending: '等待首次采集',
  disabled: '已停用',
  up: '正常',
  down: '异常',
  stale: '证据过期',
  unconfirmed: '待确认',
  degraded: '部分成员异常',
}
const scanNames: Record<string, string> = {
  success: '完整成功',
  empty: '成功·无邻居',
  partial: '部分成功',
  failed: '失败',
  unsupported: '不支持或不可见',
}
const endpointStatusNames: Record<string, string> = {
  fresh: '数据新鲜',
  empty: '当前无 MAC 记录',
  stale: '数据过期',
  failed: '采集失败',
  unsupported: '设备不支持',
  not_collected: '尚未采集',
}
const layerNames: Record<string, string> = {
  core: '核心',
  aggregation: '汇聚',
  access: '接入',
  external: '外部/区域',
}
const nodes = computed(() => data.value?.nodes || [])
const links = computed(() => data.value?.links || [])
const ports = computed(() => data.value?.ports || [])
const devices = computed(() => data.value?.devices || [])
const unmatched = computed(() =>
  (data.value?.neighbors || []).filter((n) => n.match_state !== 'matched'),
)
const groups = computed(
  () => [...new Set(devices.value.map((d) => d.group_name).filter(Boolean))] as string[],
)
const layers = computed(() => [...new Set(nodes.value.map((n) => n.layer).filter(Boolean))] as string[])
const layerFilter = ref('all')
const selectedNode = computed(() =>
  selectedKind.value === 'node'
    ? nodes.value.find((n) => String(n.id) === selectedId.value)
    : undefined,
)
const selectedLink = computed(() =>
  selectedKind.value === 'link'
    ? links.value.find((l) => String(l.id) === selectedId.value)
    : undefined,
)
const visibleNodes = computed(() =>
  nodes.value.filter(
    (n) =>
      !hiddenBranches.value.has(String(n.id)) &&
      (group.value === 'all' || n.group_name === group.value) &&
      (layerFilter.value === 'all' || n.layer === layerFilter.value) &&
      `${n.label} ${n.device_host || ''}`
        .toLowerCase()
        .includes(keyword.value.trim().toLowerCase()),
  ),
)
const visibleLinks = computed(() => {
  const ids = new Set(visibleNodes.value.map((n) => String(n.id)))
  return links.value.filter(
    (l) =>
      ids.has(String(l.source_node_id)) &&
      (showHistoryLinks.value || l.lifecycle !== 'history') &&
      ids.has(String(l.target_node_id)) &&
      (!collapseBundles.value ||
        !l.bundle_id ||
        !links.value.some((p) => String(p.id) === String(l.bundle_id))),
  )
})
const unusedDevices = computed(() =>
  devices.value.filter((d) => !nodes.value.some((n) => String(n.device_id) === String(d.id))),
)
const sourceNode = computed(() =>
  nodes.value.find((n) => String(n.id) === String(selectedLink.value?.source_node_id)),
)
const targetNode = computed(() =>
  nodes.value.find((n) => String(n.id) === String(selectedLink.value?.target_node_id)),
)
const sourcePorts = computed(() =>
  ports.value.filter((p) => String(p.device_id) === String(sourceNode.value?.device_id)),
)
const targetPorts = computed(() =>
  ports.value.filter((p) => String(p.device_id) === String(targetNode.value?.device_id)),
)
const sourceLinkPort = computed(() => ports.value.find((p) => String(p.id) === String(selectedLink.value?.source_interface_id)))
const targetLinkPort = computed(() => ports.value.find((p) => String(p.id) === String(selectedLink.value?.target_interface_id)))
function evidenceAgeLabel(value?: string | null): string {
  if (!value) return '无自动发现时间'
  const ageMs = Date.now() - Date.parse(value)
  if (!Number.isFinite(ageMs) || ageMs < 0) return '时间未知'
  if (ageMs <= 20 * 60 * 1000) return '新鲜（20 分钟内）'
  if (ageMs <= 6 * 60 * 60 * 1000) return '已过期（超过 20 分钟）'
  return '长期未更新（超过 6 小时）'
}
const neighborPorts = computed(() =>
  ports.value.filter((p) => String(p.device_id) === neighborForm.device),
)
const bundleOptions = computed(() =>
  links.value.filter(
    (l) =>
      l.id !== selectedLink.value?.id &&
      !l.bundle_id &&
      ((l.source_node_id === selectedLink.value?.source_node_id &&
        l.target_node_id === selectedLink.value?.target_node_id) ||
        (l.target_node_id === selectedLink.value?.source_node_id &&
          l.source_node_id === selectedLink.value?.target_node_id)),
  ),
)
const portLabel = (p: { if_name?: string | null; if_descr?: string | null; if_index?: number }) =>
  p.if_name || p.if_descr || `ifIndex ${p.if_index}`
const color = (status?: string) =>
  status === 'online' || status === 'up'
    ? '#16a34a'
    : status === 'offline' || status === 'down'
      ? '#dc2626'
      : ['checking', 'collection_error', 'stale', 'unconfirmed', 'degraded'].includes(status || '')
        ? '#d97706'
        : '#94a3b8'
const tagType = (status?: string): 'success' | 'danger' | 'warning' | 'info' =>
  status === 'online' || status === 'up'
    ? 'success'
    : status === 'offline' || status === 'down'
      ? 'danger'
      : ['checking', 'collection_error', 'stale', 'unconfirmed', 'degraded'].includes(status || '')
        ? 'warning'
        : 'info'

async function action(work: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  try {
    await work()
  } catch (error) {
    if (error !== 'cancel' && error !== 'close')
      ElMessage.error(error instanceof Error ? error.message : '操作失败')
  } finally {
    busy.value = false
  }
}
async function load(force = false) {
  if (disposed || (!force && dirty.value)) return
  const sequence = ++loadSequence
  loading.value = true
  try {
    const result = await getDefaultTopology()
    if (disposed || sequence !== loadSequence || (!force && dirty.value)) return
    data.value = result
    refreshedAt.value = new Date().toISOString()
    render()
    await refreshTraffic()
    if (selectedLink.value) await loadDetail()
    if (selectedNode.value?.device_id) await loadNodeEndpoints()
  } catch (error) {
    if (!disposed) ElMessage.error(error instanceof Error ? error.message : '加载拓扑失败')
  } finally {
    if (sequence === loadSequence) loading.value = false
  }
}

async function loadNodeEndpoints() {
  const node = selectedNode.value
  if (!node?.device_id) {
    nodeEndpoints.value = null
    nodeEndpointsError.value = ''
    return
  }
  const sequence = ++endpointSequence
  endpointAbort?.abort()
  const controller = new AbortController()
  endpointAbort = controller
  nodeEndpointsLoading.value = true
  nodeEndpointsError.value = ''
  try {
    const result = await getTopologyNodeEndpoints(String(node.id), controller.signal)
    if (!disposed && sequence === endpointSequence) nodeEndpoints.value = result
  } catch (error) {
    if (!controller.signal.aborted && !disposed && sequence === endpointSequence) {
      nodeEndpoints.value = null
      nodeEndpointsError.value = error instanceof Error ? error.message : '终端信息加载失败'
    }
  } finally {
    if (sequence === endpointSequence) nodeEndpointsLoading.value = false
  }
}

async function scanSelectedNode() {
  if (!selectedNode.value?.device_id) return
  await scanDevice(String(selectedNode.value.device_id))
}

function endpointBadge(node: TopologyNode): string {
  if (!node.device_id) return ''
  const summary = node.endpoint_summary
  if (summary?.data_status === 'fresh' || summary?.data_status === 'empty')
    return `终端 ~${summary.terminal_count}`
  return `终端 ${endpointStatusNames[summary?.data_status || 'not_collected'] || '未知'}`
}

function endpointKindName(kind: string): string {
  if (kind === 'network_link') return '已识别网络链路'
  if (kind === 'shared_port') return '疑似共享口'
  return '终端估算'
}

function endpointIpMatchName(state: string): string {
  if (state === 'unique_candidate') return '单一候选'
  if (state === 'ambiguous') return '存在歧义'
  return '仅 MAC'
}
function rate(link: TopologyLink): { in: number | null; out: number | null; hint: string } {
  if (link.lifecycle === 'history') return { in: null, out: null, hint: '历史连接，不显示当前速率' }
  const members = links.value.filter(
    (l) => l.lifecycle !== 'history' && String(l.bundle_id) === String(link.id),
  )
  if (members.length && !link.source_interface_id && !link.target_interface_id) {
    const values = members.map((m) => {
      const r = rate(m)
      return m.source_node_id === link.source_node_id ? r : { in: r.out, out: r.in, hint: r.hint }
    })
    return {
      in: values.every((v) => v.in !== null) ? values.reduce((s, v) => s + v.in!, 0) : null,
      out: values.every((v) => v.out !== null) ? values.reduce((s, v) => s + v.out!, 0) : null,
      hint: `聚合 ${members.length} 条成员，仅单端计数`,
    }
  }
  const flow = flows.value[String(link.id)],
    summary = flow?.source || flow?.target
  if (
    !summary ||
    summary.data_status !== 'fresh' ||
    !summary.sampled_at ||
    Date.now() - Date.parse(summary.sampled_at) > 180000
  )
    return {
      in: null,
      out: null,
      hint: summary ? dataStatusNames[summary.data_status] : '无有效流量',
    }
  return flow?.source
    ? { in: summary.in_bps, out: summary.out_bps, hint: 'A 端参考' }
    : { in: summary.out_bps, out: summary.in_bps, hint: 'B 端反向参考' }
}
function edgeText(link: TopologyLink) {
  const r = rate(link)
  return `${link.label || '未命名链路'}\n${statusNames[link.status] || link.status} · ↓${formatRate(r.in)} ↑${formatRate(r.out)}`
}
function render() {
  if (!graph || !data.value) return
  rendering = true
  const expected = new Set([
    ...nodes.value.map((n) => `node-${n.id}`),
    ...links.value.map((l) => `link-${l.id}`),
  ])
  for (const cell of graph.getCells()) if (!expected.has(cell.id)) graph.removeCell(cell)
  const visible = new Set(visibleNodes.value.map((n) => String(n.id)))
  for (const n of nodes.value) {
    let cell = graph.getCellById(`node-${n.id}`)
    const width = Math.max(220, Number(n.width)),
      height = Math.max(136, Number(n.height))
    if (!cell)
      cell = graph.addNode({
        id: `node-${n.id}`,
        shape: 'rect',
        x: Number(n.x),
        y: Number(n.y),
        width,
        height,
        markup: [
          { tagName: 'rect', selector: 'body' },
          { tagName: 'image', selector: 'icon' },
          { tagName: 'circle', selector: 'state' },
          { tagName: 'rect', selector: 'endpointBadge' },
          { tagName: 'text', selector: 'endpointCount' },
          { tagName: 'text', selector: 'name' },
          { tagName: 'text', selector: 'model' },
          { tagName: 'text', selector: 'meta' },
          { tagName: 'text', selector: 'summary' },
        ],
        data: { backendId: String(n.id) },
        ports: {
          groups: {
            top: {
              position: 'top',
              attrs: { circle: { r: 4, magnet: true, stroke: '#2563eb', fill: '#fff' } },
            },
            bottom: {
              position: 'bottom',
              attrs: { circle: { r: 4, magnet: true, stroke: '#2563eb', fill: '#fff' } },
            },
            left: {
              position: 'left',
              attrs: { circle: { r: 4, magnet: true, stroke: '#2563eb', fill: '#fff' } },
            },
            right: {
              position: 'right',
              attrs: { circle: { r: 4, magnet: true, stroke: '#2563eb', fill: '#fff' } },
            },
          },
          items: [
            { id: 'top', group: 'top' },
            { id: 'bottom', group: 'bottom' },
            { id: 'left', group: 'left' },
            { id: 'right', group: 'right' },
          ],
        },
      })
    cell.attr({
      text: { refX: 0, refY: 0, textVerticalAnchor: 'middle' },
      body: {
        rx: 9,
        ry: 9,
        fill: '#ffffff',
        strokeDasharray: n.device_id ? '' : '5 4',
        stroke: color(n.device_status),
        strokeWidth: selectedId.value === String(n.id) && selectedKind.value === 'node' ? 3 : 1.8,
      },
      icon: {
        href: deviceIcon(n.display_kind || 'device'),
        x: width / 2 - 34,
        y: 7,
        width: 68,
        height: 46,
      },
      state: { cx: width - 14, cy: 14, r: 4.5, fill: color(n.device_status) },
      endpointBadge: {
        x: width - 79,
        y: 48,
        width: 72,
        height: 19,
        rx: 9,
        ry: 9,
        fill: '#eff6ff',
        stroke: '#bfdbfe',
        display: n.device_id ? '' : 'none',
      },
      endpointCount: {
        text: zoomLevel.value < 0.65 ? '' : endpointBadge(n),
        x: width - 43,
        y: 61,
        textAnchor: 'middle',
        fill: '#1d4ed8',
        fontSize: 9,
        fontWeight: 600,
      },
      name: {
        text: `${n.position_locked ? '🔒 ' : ''}${n.label}${folded.value.has(String(n.id)) ? ' [+]' : ''}`,
        x: width / 2,
        y: 68,
        textAnchor: 'middle',
        fill: '#172033',
        fontSize: 12,
        fontWeight: 600,
        textWrap: { width: width - 22, height: 18, ellipsis: true },
      },
      model: {
        text: zoomLevel.value < 0.6 ? '' : n.asset_model || assetNames[n.display_kind || 'device'],
        x: width / 2,
        y: 87,
        textAnchor: 'middle',
        fill: '#64748b',
        fontSize: 11,
      },
      meta: {
        text:
          zoomLevel.value < 0.75
            ? ''
            : `${n.device_host || '未纳管 / 人工节点'} · ${statusNames[n.device_status || 'unknown']}`,
        x: width / 2,
        y: 105,
        textAnchor: 'middle',
        fill: '#64748b',
        fontSize: 10,
      },
      summary: {
        text: folded.value.has(String(n.id))
          ? `已折叠 ${branchStats(String(n.id)).total} 台 · 异常 ${branchStats(String(n.id)).abnormal} 台`
          : zoomLevel.value < 0.85
            ? ''
            : n.interface_summary?.total
              ? `接口概览 ${n.interface_summary.up} UP / ${n.interface_summary.down} DOWN${n.interface_summary.fresh ? '' : ' · 过期'}`
              : '接口数据待补充',
        x: width / 2,
        y: 123,
        textAnchor: 'middle',
        fill: n.interface_summary?.fresh ? '#0f9f82' : '#94a3b8',
        fontSize: 10,
      },
    })
    if (cell.isNode())
      for (const p of cell.getPorts())
        cell.portProp(p.id!, 'attrs/circle/opacity', editing.value ? 1 : 0)
    visible.has(String(n.id)) ? cell.show() : cell.hide()
  }
  const visibleEdges = new Set(visibleLinks.value.map((l) => String(l.id)))
  // Distinct vertices keep real parallel links separate.
  const pairs = new Map<string, TopologyLink[]>()
  for (const l of links.value) {
    const key = [l.source_node_id, l.target_node_id].sort().join(':')
    if (!pairs.has(key)) pairs.set(key, [])
    pairs.get(key)!.push(l)
  }
  for (const l of links.value) {
    let edge = graph.getCellById(`link-${l.id}`)
    if (!edge)
      edge = graph.addEdge({
        id: `link-${l.id}`,
        source: `node-${l.source_node_id}`,
        target: `node-${l.target_node_id}`,
        data: { backendId: String(l.id) },
        zIndex: 0,
        connector: { name: 'rounded' },
        markup: [
          {
            tagName: 'path',
            selector: 'wrap',
            groupSelector: 'lines',
            attrs: {
              fill: 'none',
              stroke: 'transparent',
              cursor: 'pointer',
              strokeLinecap: 'round',
            },
          },
          {
            tagName: 'path',
            selector: 'line',
            groupSelector: 'lines',
            attrs: { fill: 'none', pointerEvents: 'none' },
          },
          {
            tagName: 'path',
            selector: 'flowOut',
            attrs: { fill: 'none', pointerEvents: 'none', class: 'traffic-flow traffic-flow--out' },
          },
          {
            tagName: 'path',
            selector: 'flowIn',
            attrs: { fill: 'none', pointerEvents: 'none', class: 'traffic-flow traffic-flow--in' },
          },
        ],
      })
    if (!edge.isEdge()) continue
    const a = graph.getCellById(`node-${l.source_node_id}`),
      b = graph.getCellById(`node-${l.target_node_id}`)
    const downward = !!(a?.isNode() && b?.isNode() && a.getBBox().center.y <= b.getBBox().center.y)
    const traffic = rate(l)
    const animate =
      movingTraffic.value &&
      pageVisible.value &&
      !editing.value &&
      l.status === 'up' &&
      l.lifecycle !== 'history' &&
      visibleEdges.has(String(l.id))
    edge.setSource({ cell: `node-${l.source_node_id}`, port: downward ? 'bottom' : 'top' })
    edge.setTarget({ cell: `node-${l.target_node_id}`, port: downward ? 'top' : 'bottom' })
    edge.attr({
      flowOut: {
        connection: true,
        stroke: '#3b82f6',
        strokeWidth: 3.5,
        strokeDasharray: '6 46',
        strokeLinecap: 'round',
        display: animate && traffic.out != null && traffic.out > 0 ? '' : 'none',
      },
      flowIn: {
        connection: true,
        stroke: '#06b6d4',
        strokeWidth: 3.5,
        strokeDasharray: '6 46',
        strokeLinecap: 'round',
        display: animate && traffic.in != null && traffic.in > 0 ? '' : 'none',
      },
      line: {
        stroke:
          l.lifecycle === 'history'
            ? '#cbd5e1'
            : pathLinks.value.has(String(l.id))
              ? '#2563eb'
              : color(l.status),
        strokeWidth: pathLinks.value.has(String(l.id)) ? 3.5 : l.bundle_id ? 1.5 : 2,
        strokeDasharray:
          l.lifecycle === 'history' || ['stale', 'unconfirmed', 'unknown'].includes(l.status)
            ? '6 4'
            : '',
        targetMarker: null,
      },
    })
    const siblings = pairs.get([l.source_node_id, l.target_node_id].sort().join(':')) || []
    const centerText =
      l.lifecycle === 'history'
        ? '历史连接'
        : flowMode.value
          ? edgeText(l)
          : ['down', 'stale', 'unconfirmed', 'degraded'].includes(l.status)
            ? statusNames[l.status]
            : ''
    edge.setLabels([
      ...(zoomLevel.value >= 0.65
        ? [
            {
              position: { distance: 0.12, offset: 14 },
              attrs: {
                label: {
                  text: l.source_interface_name || 'A 端口待确认',
                  fontSize: 10,
                  fill: '#475569',
                },
                body: { fill: '#fff', stroke: 'none' },
              },
            },
            {
              position: { distance: 0.88, offset: -14 },
              attrs: {
                label: {
                  text: l.target_interface_name || 'B 端口待确认',
                  fontSize: 10,
                  fill: '#475569',
                },
                body: { fill: '#fff', stroke: 'none' },
              },
            },
          ]
        : []),
      {
        position: {
          distance:
            siblings.length > 1 ? 0.32 + (0.36 * siblings.indexOf(l)) / (siblings.length - 1) : 0.5,
        },
        attrs: {
          label: { text: zoomLevel.value >= 0.6 ? centerText : '', fontSize: 10, fill: '#334155' },
          body: { fill: centerText ? '#ffffff' : 'none', stroke: 'none' },
        },
      },
    ])
    if (a?.isNode() && b?.isNode()) {
      const ca = a.getBBox().center,
        cb = b.getBBox().center,
        offset = (siblings.indexOf(l) - (siblings.length - 1) / 2) * 24
      const middle = (ca.y + cb.y) / 2 + offset
      edge.setVertices([
        { x: ca.x, y: middle },
        { x: cb.x, y: middle },
      ])
    } else edge.setVertices([])
    visibleEdges.has(String(l.id)) ? edge.show() : edge.hide()
  }
  miniNodes.value = visibleNodes.value.map((n) => {
    const cell = graph?.getCellById(`node-${n.id}`)
    const box = cell?.isNode() ? cell.getBBox() : null
    return {
      id: String(n.id),
      x: box?.x ?? Number(n.x),
      y: box?.y ?? Number(n.y),
      width: box?.width || 220,
      height: box?.height || 136,
      status: n.device_status,
    }
  })
  rendering = false
}
async function refreshTraffic() {
  flowAbort?.abort()
  if (!flowMode.value && !movingTraffic.value) return
  const controller = new AbortController()
  flowAbort = controller
  const relevant = new Set(visibleLinks.value.map((l) => String(l.id)))
  for (const l of links.value)
    if (l.bundle_id && relevant.has(String(l.bundle_id))) relevant.add(String(l.id))
  const ids = [...relevant],
    next: Record<string, TopologyFlow> = {}
  try {
    for (let i = 0; i < ids.length; i += 100) {
      const rows = await getTopologyTraffic(ids.slice(i, i + 100), controller.signal)
      for (const row of rows) next[String(row.id)] = row
    }
    if (disposed || controller.signal.aborted) return
    flows.value = next
    flowError.value = ''
    render()
  } catch (error) {
    if (controller.signal.aborted || disposed) return
    flows.value = {}
    flowError.value = error instanceof Error ? error.message : '流量更新失败'
    render()
  }
}
async function loadDetail() {
  const link = selectedLink.value
  if (!link) {
    detail.value = null
    return
  }
  const sequence = ++detailSequence
  detailAbort?.abort()
  const controller = new AbortController()
  detailAbort = controller
  detailLoading.value = true
  try {
    const result = await getTopologyDetail(String(link.id), range.value, controller.signal)
    if (!disposed && sequence === detailSequence) detail.value = result
  } catch (error) {
    if (!controller.signal.aborted && !disposed) {
      detail.value = null
      ElMessage.error(error instanceof Error ? error.message : '详情加载失败')
    }
  } finally {
    if (sequence === detailSequence) detailLoading.value = false
  }
}
function select(kind: string, id: string) {
  showDetails.value = true
  selectedKind.value = kind
  selectedId.value = id
  detail.value = null
  if (kind === 'node') {
    detailAbort?.abort()
    endpointAbort?.abort()
    nodeEndpoints.value = null
    nodeEndpointsError.value = ''
    const n = selectedNode.value
    if (n)
      Object.assign(nodeForm, {
        label: n.label,
        layer: n.layer || 'access',
        position_locked: !!n.position_locked,
        asset_kind: n.asset_kind || 'auto',
        asset_vendor: n.asset_vendor || '',
        asset_model: n.asset_model || '',
      })
    void loadNodeEndpoints()
  } else {
    endpointAbort?.abort()
    nodeEndpoints.value = null
    const l = selectedLink.value
    if (l) {
      Object.assign(bindingForm, {
        source_interface_id: l.source_interface_id || '',
        target_interface_id: l.target_interface_id || '',
        label: l.label || '',
        bundle_id: l.bundle_id || '',
      })
      void loadDetail()
    }
  }
  render()
}
async function switchMode() {
  await action(async () => {
    if (editing.value && dirty.value) {
      await ElMessageBox.confirm('布局尚未保存，是否放弃本次位置调整？', '退出编辑', {
        type: 'warning',
      })
      dirty.value = false
      graph?.clearCells()
      await load(true)
    }
    editing.value = !editing.value
    render()
  })
}
async function saveLayout() {
  await action(async () => {
    if (!graph) return
    const result = await saveTopologyLayout(
      graph
        .getNodes()
        .map((n) => ({ id: n.id.replace('node-', ''), ...n.position(), ...n.size() })),
    )
    data.value = result
    dirty.value = false
    render()
    ElMessage.success('布局已保存')
  })
}
async function previewLayout() {
  await action(async () => {
    const positions = await getTopologyLayoutPreview()
    rendering = true
    for (const n of positions) {
      const cell = graph?.getCellById(`node-${n.id}`)
      if (cell?.isNode()) cell.position(Number(n.x), Number(n.y))
    }
    rendering = false
    dirty.value = true
    render()
    graph?.zoomToFit({ padding: 40, maxScale: 1 })
  })
}
async function sync() {
  await action(async () => {
    if (dirty.value) throw Error('请先保存布局，再同步发现结果')
    await syncAutoTopology()
    await load(true)
    ElMessage.success('已同步数据库中的发现证据；未触发即时扫描')
  })
}
function newPosition() {
  const count = nodes.value.length
  return { x: 80 + (count % 4) * 240, y: 80 + Math.floor(count / 4) * 150 }
}
async function addNode(custom = false) {
  await action(async () => {
    const d = devices.value.find((d) => String(d.id) === nodeDevice.value)
    if (custom && !customLabel.value.trim()) throw Error('请输入区域名称')
    if (!custom && !d) throw Error('请选择设备')
    await createTopologyNode({
      device_id: custom ? null : d!.id,
      label: custom ? customLabel.value.trim() : d!.name,
      node_type: custom ? 'network' : 'device',
      ...newPosition(),
    })
    customLabel.value = ''
    nodeDevice.value = ''
    await load(true)
  })
}
async function addLink() {
  await action(async () => {
    if (
      !linkForm.source_node_id ||
      !linkForm.target_node_id ||
      linkForm.source_node_id === linkForm.target_node_id
    )
      throw Error('请选择两个不同节点')
    await createTopologyLink({ ...linkForm, link_type: 'manual', status: 'unknown' })
    await load(true)
  })
}
async function removeSelected() {
  await action(async () => {
    if (!selectedId.value) return
    await ElMessageBox.confirm('确认删除选中元素？自动链路删除后会停止自动重建。', '删除拓扑元素', {
      type: 'warning',
    })
    if (selectedKind.value === 'node') await deleteTopologyNode(selectedId.value)
    else await deleteTopologyLink(selectedId.value)
    selectedId.value = ''
    await load(true)
  })
}
async function saveNode() {
  await action(async () => {
    if (!selectedNode.value) return
    await setTopologyNode(selectedId.value, {
      label: nodeForm.label,
      layer: nodeForm.layer as TopologyNode['layer'],
      position_locked: nodeForm.position_locked,
      asset_kind: nodeForm.asset_kind,
      asset_vendor: nodeForm.asset_vendor,
      asset_model: nodeForm.asset_model,
    })
    await load(true)
    ElMessage.success('节点设置已保存')
  })
}
async function saveBinding() {
  await action(async () => {
    if (!selectedLink.value) return
    await setTopologyLink(selectedId.value, {
      ...bindingForm,
      source_interface_id: bindingForm.source_interface_id || null,
      target_interface_id: bindingForm.target_interface_id || null,
      bundle_id: bindingForm.bundle_id || null,
    })
    await load(true)
    ElMessage.success('人工绑定已保存，自动同步不会覆盖')
  })
}
function openNeighbor(n: DeviceNeighbor) {
  neighbor.value = n
  neighborForm.device = ''
  neighborForm.port = ''
  neighborDialog.value = true
}
async function confirmNeighbor() {
  await action(async () => {
    if (!neighbor.value || !neighborForm.device) throw Error('请选择匹配的已纳管设备')
    await bindTopologyNeighbor(neighbor.value.id, neighborForm.device, neighborForm.port)
    neighborDialog.value = false
    await load(true)
  })
}
async function showHistory() {
  await action(async () => {
    history.value = await getTopologyHistory()
    historyVisible.value = true
  })
}
async function moreHistory() {
  await action(async () => {
    if (history.value.length)
      history.value.push(...(await getTopologyHistory(history.value[history.value.length - 1].id)))
  })
}
function historyAction(value: string) {
  return (
    (
      { insert: '新增', update: '修改', delete: '删除', confirm: '确认匹配' } as Record<
        string,
        string
      >
    )[value] || value
  )
}
function fitView() {
  graph?.zoomToFit({ padding: 40, maxScale: 1 })
}
const trafficChart = computed<EChartsOption>(() => {
  const first = detail.value?.traffic[0]
  return {
    color: ['#2563eb', '#0f9f82'],
    tooltip: { trigger: 'axis' },
    legend: { data: ['入方向', '出方向'] },
    grid: { left: 65, right: 15, top: 40, bottom: 35 },
    xAxis: { type: 'category', data: first?.points.map((p) => localTime(p.time)) || [] },
    yAxis: { type: 'value', axisLabel: { formatter: (v: number) => formatRate(v) } },
    series: [
      {
        name: '入方向',
        type: 'line',
        showSymbol: false,
        connectNulls: false,
        data: first?.points.map((p) => p.in_bps),
      },
      {
        name: '出方向',
        type: 'line',
        showSymbol: false,
        connectNulls: false,
        data: first?.points.map((p) => p.out_bps),
      },
    ],
  }
})
onBeforeRouteLeave(async () => {
  if (!dirty.value) return true
  try {
    await ElMessageBox.confirm('布局未保存，是否离开？', '未保存布局')
    return true
  } catch {
    return false
  }
})
watch([group, keyword, collapseBundles], () => {
  render()
  void refreshTraffic()
})
watch([showHistoryLinks, flowMode, movingTraffic, highlightPath], () => {
  render()
  void refreshTraffic()
})
watch(
  () => neighborForm.device,
  () => {
    neighborForm.port = ''
  },
)
onMounted(async () => {
  document.addEventListener('visibilitychange', visibilityChanged)
  await nextTick()
  graph = new Graph({
    container: canvas.value!,
    autoResize: true,
    grid: { visible: false, size: 16 },
    background: { color: '#f1f4f7' },
    panning: true,
    mousewheel: { enabled: true, modifiers: ['ctrl', 'meta'], minScale: 0.2, maxScale: 2 },
    interacting: (cell) =>
      editing.value &&
      !(
        cell.cell.isNode() &&
        nodes.value.find((n) => `node-${n.id}` === cell.cell.id)?.position_locked
      ),
    connecting: {
      allowBlank: false,
      allowLoop: false,
      allowNode: false,
      validateConnection: () => editing.value,
      createEdge: () => graph!.createEdge({ shape: 'edge' }),
    },
  })
  graph.on('cell:click', ({ cell }) =>
    select(cell.isNode() ? 'node' : 'link', String(cell.getData()?.backendId || '')),
  )
  graph.on('blank:click', () => {
    if (!editing.value) showDetails.value = false
    selectedId.value = ''
    selectedKind.value = ''
    detailAbort?.abort()
    endpointAbort?.abort()
    nodeEndpoints.value = null
    render()
  })
  graph.on('node:change:position', () => {
    if (!rendering && editing.value) dirty.value = true
  })
  graph.on('node:moved', () => render())
  graph.on('scale', ({ sx }) => {
    zoomLevel.value = sx
    render()
    updateViewport()
  })
  graph.on('translate', () => updateViewport())
  graph.on('edge:connected', ({ edge }) => {
    if (rendering || edge.getData()?.backendId || !editing.value) return
    void action(async () => {
      try {
        await createTopologyLink({
          source_node_id: edge.getSourceCellId()!.replace('node-', ''),
          target_node_id: edge.getTargetCellId()!.replace('node-', ''),
          link_type: 'manual',
          status: 'unknown',
        })
        await load(true)
      } finally {
        if (graph?.hasCell(edge)) graph.removeCell(edge)
      }
    })
  })
  await load(true)
  graph.zoomToFit({ padding: 40, maxScale: 1 })
  timer = setInterval(() => {
    // Expire motion even when the user has disabled automatic data refresh.
    if (movingTraffic.value && !document.hidden)
      for (const l of visibleLinks.value) {
        const r = rate(l),
          edge = graph?.getCellById(`link-${l.id}`)
        if (r.out == null || r.out <= 0) edge?.attr('flowOut/display', 'none')
        if (r.in == null || r.in <= 0) edge?.attr('flowIn/display', 'none')
      }
    const pending = (data.value?.discovery?.summary.pending || 0) > 0
    if (
      (autoRefresh.value || pending) &&
      !document.hidden &&
      !editing.value &&
      !loading.value &&
      !busy.value &&
      (pending || Date.now() - Date.parse(refreshedAt.value) > 28000)
    )
      void load()
  }, 5000)
})
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', visibilityChanged)
  disposed = true
  loadSequence++
  detailSequence++
  clearInterval(timer)
  detailAbort?.abort()
  endpointAbort?.abort()
  flowAbort?.abort()
  graph?.dispose()
  graph = null
})
watch(maximized, async () => {
  await nextTick()
  graph?.resize()
})
</script>

<template>
  <div class="topology-page" :class="{ 'topology-max': maximized }">
    <div class="page-toolbar">
      <div>
        <h2 class="page-title">网络拓扑</h2>
        <p class="page-subtitle">
          连接证据、端口状态与流量独立呈现 · 状态刷新 {{ localTime(refreshedAt) }}
        </p>
      </div>
      <div class="topology-tools">
        <el-switch v-model="autoRefresh" active-text="30 秒更新" /><el-button
          @click="discoveryVisible = true"
          >发现诊断 / 立即采集</el-button
        ><el-button @click="showHistory">变更记录</el-button
        ><el-button :loading="loading" :disabled="dirty || busy" @click="load()">刷新状态</el-button
        ><el-button :type="editing ? 'warning' : 'primary'" @click="switchMode">{{
          editing ? '退出编辑' : '编辑拓扑'
        }}</el-button
        ><el-button @click="maximized = !maximized">{{
          maximized ? '退出最大化' : '最大化'
        }}</el-button>
      </div>
    </div>
    <el-alert
      v-if="dirty"
      type="warning"
      :closable="false"
      title="布局尚未保存；自动刷新已暂停。"
    />
    <el-alert
      v-if="flowError"
      type="warning"
      :closable="false"
      :title="`流量读取失败：${flowError}；不影响连接状态判定`"
    />
    <div class="topology-filter">
      <el-input
        v-model="keyword"
        clearable
        placeholder="定位设备名称或 IP"
        style="width: 230px"
      /><el-select v-model="group" style="width: 180px"
        ><el-option label="全部设备分组" value="all" /><el-option
          v-for="g in groups"
          :key="g"
          :label="g"
          :value="g" /></el-select
      ><el-select v-model="layerFilter" style="width: 130px" aria-label="按网络层级筛选"
        ><el-option label="全部层级" value="all" /><el-option
          v-for="layer in layers"
          :key="layer"
          :label="layerNames[layer] || layer"
          :value="layer" /></el-select
      ><el-checkbox v-model="collapseBundles">折叠聚合成员</el-checkbox
      ><el-checkbox v-model="showHistoryLinks">显示历史连接</el-checkbox
      ><el-checkbox v-model="flowMode">流量模式</el-checkbox
      ><el-checkbox v-model="movingTraffic">流动效果</el-checkbox
      ><span
        v-if="movingTraffic"
        class="flow-hint"
        title="固定速度的方向示意，不代表逐包回放；仅新鲜有效采样且链路正常时显示。入方向朝 A 端，出方向朝 B 端。"
        >蓝 A→B · 青 B→A（有效采样时流动）</span
      ><el-checkbox v-model="showMap">小地图</el-checkbox
      ><el-button @click="locateDevice">定位设备</el-button
      ><el-button v-if="folded.size" @click="unfoldAll">展开全部分支</el-button
      ><el-button @click="fitView">适配视图</el-button
      ><span>{{ visibleNodes.length }} 节点 / {{ visibleLinks.length }} 链路</span
      ><span class="legend"
        ><i style="background: #16a34a" />正常 <i style="background: #dc2626" />异常
        <i style="background: #d97706" />过期/待确认
        <i style="background: #94a3b8" />未知/停用</span
      >
    </div>
    <div v-if="editing" class="edit-bar">
      <el-select
        :model-value="String(data?.map.root_node_id || '')"
        clearable
        placeholder="自动选择根节点"
        style="width: 220px"
        :disabled="dirty"
        @change="changeRoot"
      >
        <el-option v-for="n in nodes" :key="n.id" :value="String(n.id)" :label="n.label" />
      </el-select>
      <el-button :loading="busy" @click="sync">同步发现结果</el-button
      ><el-button @click="previewLayout">自动布局预览</el-button
      ><el-button type="primary" :disabled="!dirty" @click="saveLayout">保存布局</el-button
      ><el-button type="danger" plain :disabled="!selectedId" @click="removeSelected"
        >删除选中</el-button
      ><span>同步使用已保存邻居，不会立即扫描；锁定节点保持原位。</span>
    </div>
    <div class="topology-workspace">
      <div class="topology-canvas-wrap">
        <div ref="canvas" class="topology-canvas" />
        <svg
          v-if="showMap && miniNodes.length"
          class="topology-minimap"
          :viewBox="`${mapBounds.x} ${mapBounds.y} ${mapBounds.width} ${mapBounds.height}`"
          preserveAspectRatio="none"
          aria-label="拓扑小地图，点击定位"
          @click="miniNavigate"
        >
          <title>点击小地图定位画布</title>
          <template v-for="l in visibleLinks" :key="l.id">
            <line
              v-if="
                miniNodes.find((n) => n.id === String(l.source_node_id)) &&
                miniNodes.find((n) => n.id === String(l.target_node_id))
              "
              :x1="miniNodes.find((n) => n.id === String(l.source_node_id))!.x + 110"
              :y1="miniNodes.find((n) => n.id === String(l.source_node_id))!.y + 68"
              :x2="miniNodes.find((n) => n.id === String(l.target_node_id))!.x + 110"
              :y2="miniNodes.find((n) => n.id === String(l.target_node_id))!.y + 68"
              stroke="#94a3b8"
              :stroke-width="Math.max(2, mapBounds.width / 400)"
            />
          </template>
          <rect
            v-for="n in miniNodes"
            :key="n.id"
            :x="n.x"
            :y="n.y"
            :width="n.width"
            :height="n.height"
            :fill="color(n.status)"
            rx="8"
          />
          <rect
            :x="viewport.x"
            :y="viewport.y"
            :width="viewport.width"
            :height="viewport.height"
            fill="#2563eb"
            fill-opacity="0.05"
            stroke="#2563eb"
            :stroke-width="Math.max(2, mapBounds.width / 200)"
          />
        </svg>
        <div v-if="!nodes.length" class="canvas-empty">
          <el-empty image="/icons/network/topology-full.svg" :image-size="116" description="尚无拓扑，进入编辑模式添加设备或同步发现结果" />
        </div>
      </div>
      <aside v-show="editing || showDetails" class="topology-sidebar">
        <el-button v-if="!editing" @click="showDetails = false">关闭详情</el-button>
        <el-card v-if="editing" shadow="never"
          ><template #header>添加元素</template
          ><el-select v-model="nodeDevice" filterable clearable placeholder="选择已纳管设备"
            ><el-option
              v-for="d in unusedDevices"
              :key="d.id"
              :label="`${d.name} · ${d.host}`"
              :value="String(d.id)" /></el-select
          ><el-button :disabled="!nodeDevice" @click="addNode()">添加设备</el-button
          ><el-input v-model="customLabel" placeholder="区域 / Internet 等自定义节点" /><el-button
            @click="addNode(true)"
            >添加区域节点</el-button
          ><el-divider /><el-select v-model="linkForm.source_node_id" placeholder="A 端节点"
            ><el-option
              v-for="n in nodes"
              :key="n.id"
              :label="n.label"
              :value="String(n.id)" /></el-select
          ><el-select v-model="linkForm.target_node_id" placeholder="B 端节点"
            ><el-option
              v-for="n in nodes"
              :key="n.id"
              :label="n.label"
              :value="String(n.id)" /></el-select
          ><el-input v-model="linkForm.label" placeholder="链路名 / 聚合名称" /><el-button
            @click="addLink"
            >添加手工连线</el-button
          ></el-card
        >
        <el-card v-if="selectedNode" shadow="never"
          ><template #header>{{ selectedNode.label }}</template
          ><el-tag :type="tagType(selectedNode.device_status)">{{
            statusNames[selectedNode.device_status || 'unknown']
          }}</el-tag>
          <p>{{ selectedNode.device_host || '未纳管 / 自定义节点' }}</p>
          <p>最后采集：{{ localTime(selectedNode.last_sample_at) }}</p>
          <p>{{ selectedNode.probe_reason }}</p>
          <p>
            设备类型：{{ assetNames[selectedNode.display_kind || 'device'] }} · 资产信息：{{
              selectedNode.asset_source === 'manual' ? '人工维护' : '待补充'
            }}
          </p>
          <p v-if="selectedNode.asset_model">
            型号：{{ selectedNode.asset_model }} · {{ selectedNode.asset_vendor || '厂商待补充' }}
          </p>
          <p>
            接口概览（包含逻辑接口，不代表物理面板）：{{
              selectedNode.interface_summary?.total || 0
            }}
            个
          </p>
          <el-divider v-if="selectedNode.device_id" content-position="left">下联终端</el-divider>
          <div v-if="selectedNode.device_id" v-loading="nodeEndpointsLoading" class="topology-endpoints">
            <p v-if="nodeEndpoints?.wireless_aps?.length">
              已确认接入的 AP
              <el-button v-for="ap in nodeEndpoints.wireless_aps" :key="ap.id" link type="primary"
                @click="router.push(`/devices/${selectedNode?.device_id}/interfaces/${ap.interface_id}`)">
                {{ ap.name || ap.mac }} · {{ ap.interface_name }}
              </el-button>
            </p>
            <el-alert
              v-if="nodeEndpointsError"
              type="error"
              :closable="false"
              :title="nodeEndpointsError"
            />
            <template v-else>
              <div class="topology-endpoint-summary">
                <div>
                  <strong>
                    {{ nodeEndpoints?.summary.terminal_count ?? selectedNode.endpoint_summary?.terminal_count ?? 0 }}
                  </strong>
                  <span>终端估算</span>
                </div>
                <div>
                  <strong>{{ nodeEndpoints?.summary.ip_count ?? selectedNode.endpoint_summary?.ip_count ?? 0 }}</strong>
                  <span>有 IP 候选</span>
                </div>
                <el-tag size="small" :type="nodeEndpoints?.summary.data_status === 'fresh' ? 'success' : 'info'">
                  {{ endpointStatusNames[nodeEndpoints?.summary.data_status || selectedNode.endpoint_summary?.data_status || 'not_collected'] }}
                </el-tag>
              </div>
              <p class="topology-endpoint-meta">
                共学习到 {{ nodeEndpoints?.summary.mac_count ?? selectedNode.endpoint_summary?.mac_count ?? 0 }} 个 MAC；
                {{ nodeEndpoints?.summary.known_uplink_mac_count ?? selectedNode.endpoint_summary?.known_uplink_mac_count ?? 0 }} 个位于已识别网络设备链路，
                {{ nodeEndpoints?.summary.shared_port_mac_count ?? selectedNode.endpoint_summary?.shared_port_mac_count ?? 0 }} 个位于疑似共享端口。
                更新时间：{{ localTime(nodeEndpoints?.summary.observed_at || selectedNode.endpoint_summary?.observed_at || '') }}
              </p>
              <el-button
                v-if="!editing && selectedNode.device_id"
                size="small"
                :loading="scanSubmitting === String(selectedNode.device_id)"
                @click="scanSelectedNode"
              >立即采集 FDB / ARP</el-button>
              <el-table
                v-if="nodeEndpoints?.items.length"
                :data="nodeEndpoints.items"
                row-key="row_key"
                size="small"
                max-height="260"
                class="topology-endpoint-table"
              >
                <el-table-column label="MAC / VLAN" min-width="145">
                  <template #default="{ row }">
                    <span>{{ row.mac_address }}</span>
                    <small class="topology-endpoint-sub">VLAN {{ row.vlan_id ?? '未知' }}</small>
                  </template>
                </el-table-column>
                <el-table-column label="IP 候选" min-width="130">
                  <template #default="{ row }">
                    <span>{{ row.ip_address || '未识别' }}</span>
                    <small v-if="row.ip_address" class="topology-endpoint-sub">{{ endpointIpMatchName(row.ip_match_state) }} · {{ row.ip_source_device_name || 'ARP 来源未知' }}</small>
                  </template>
                </el-table-column>
                <el-table-column label="端口" min-width="120">
                  <template #default="{ row }">
                    <span>{{ row.interface_name }}</span>
                    <small v-if="row.interface_alias" class="topology-endpoint-sub">{{ row.interface_alias }}</small>
                  </template>
                </el-table-column>
                <el-table-column label="分类" min-width="125">
                  <template #default="{ row }">
                    <el-tooltip v-if="row.exclusion_reason" :content="row.exclusion_reason" placement="top">
                      <el-tag size="small" type="warning">{{ endpointKindName(row.endpoint_kind) }}</el-tag>
                    </el-tooltip>
                    <el-tag v-else size="small" type="success">{{ endpointKindName(row.endpoint_kind) }}</el-tag>
                  </template>
                </el-table-column>
              </el-table>
              <el-empty v-else-if="nodeEndpoints?.summary.data_status === 'empty'" :image-size="56" description="最近一次 FDB 采集没有 MAC 记录" />
              <p v-else-if="!nodeEndpoints" class="topology-endpoint-meta">{{ endpointStatusNames[selectedNode.endpoint_summary?.data_status || 'not_collected'] }}；选择“立即采集”读取设备 MAC 表。</p>
              <p class="topology-endpoint-note">
                数量按当前新鲜 FDB 学到的唯一 MAC 估算；已确认的 LLDP/CDP 链路和单端口学习到 20 个以上 MAC 的共享口不计入终端估算。AP、下级交换机、虚拟化和未发现的网络设备仍可能影响数量。IP 来自 ARP 关联，可能缺失或有歧义。
              </p>
            </template>
          </div>
          <el-checkbox v-model="highlightPath">高亮到根节点的展示路径</el-checkbox>
          <p>展示路径用于阅读层级，不代表实际转发或路由路径；其他上联仍保留。</p>
          <el-button
            v-if="Object.values(data?.tree?.parent || {}).includes(String(selectedNode.id))"
            @click="toggleBranch"
            >{{ folded.has(String(selectedNode.id)) ? '展开下属分支' : '折叠下属分支' }}</el-button
          >
          <p v-if="folded.has(String(selectedNode.id))">
            当前折叠共隐藏 {{ hiddenBranches.size }} 个节点；其中
            {{
              nodes.filter(
                (n) =>
                  hiddenBranches.has(String(n.id)) &&
                  ['offline', 'collection_error'].includes(n.device_status || ''),
              ).length
            }}
            个离线或采集异常。折叠不改变监控和告警。
          </p>
          <el-button
            v-if="selectedNode.device_id"
            type="primary"
            link
            @click="router.push(`/devices/${selectedNode.device_id}`)"
            >打开设备监控</el-button
          ><template v-if="editing"
            ><el-divider /><el-input v-model="nodeForm.label" placeholder="显示名称" /><el-select
              v-model="nodeForm.layer"
              ><el-option
                v-for="(label, key) in layerNames"
                :key="key"
                :value="key"
                :label="label" /></el-select
            ><el-checkbox v-model="nodeForm.position_locked">锁定节点位置</el-checkbox
            ><el-select v-model="nodeForm.asset_kind" placeholder="设备图标类型"
              ><el-option v-for="(label, key) in assetNames" :key="key" :label="label" :value="key">
                <span class="asset-kind-option"><img :src="deviceIcon(String(key))" alt="" />{{ label }}</span>
              </el-option></el-select>
            <el-input
              v-model="nodeForm.asset_vendor"
              maxlength="100"
              placeholder="厂商（人工维护）"
            />
            <el-input
              v-model="nodeForm.asset_model"
              maxlength="100"
              placeholder="型号（人工维护，未知时留空）"
            />
            ><el-button @click="saveNode">保存节点设置</el-button></template
          ></el-card
        >
        <el-card v-if="selectedLink" v-loading="detailLoading" shadow="never"
          ><template #header>链路详情</template>
          <h3>{{ selectedLink.label || '未命名链路' }}</h3>
          <p v-if="selectedLink.lifecycle === 'history'">
            历史连接 · {{ selectedLink.retired_reason }} · {{ localTime(selectedLink.retired_at) }}
          </p>
          <el-button v-if="editing" type="warning" plain @click="changeLifecycle">{{
            selectedLink.lifecycle === 'history' ? '恢复到当前拓扑' : '归档为历史连接'
          }}</el-button>
          <el-tag :type="tagType(selectedLink.status)">{{
            statusNames[selectedLink.status]
          }}</el-tag>
          <p>{{ selectedLink.reason }}</p>
          <p>
            A：{{ sourceNode?.label }} · {{ selectedLink.source_interface_name || '端口未绑定' }}
          </p>
          <p>
            B：{{ targetNode?.label }} · {{ selectedLink.target_interface_name || '端口未绑定' }}
          </p>
          <div v-for="(port, index) in [sourceLinkPort, targetLinkPort]" :key="index">
            <p v-if="port">
              {{ index === 0 ? 'A 端' : 'B 端' }} · 最近端口状态
              {{ ['1', 'up'].includes(port.oper_status || '') ? 'UP' : ['2', 'down'].includes(port.oper_status || '') ? 'DOWN' : '未知' }}
              · {{ localTime(port.oper_status_sampled_at) }}
              <el-tag v-if="!port.oper_status_sampled_at || Date.now() - Date.parse(port.oper_status_sampled_at) > 180000" size="small" type="warning">状态缺失或过期</el-tag>
              <el-button type="primary" link @click="router.push(`/devices/${port.device_id}/interfaces/${port.id}`)">查看端口流量</el-button>
            </p>
          </div>
          <p>
            证据：{{ selectedLink.protocols?.join(' / ') || '手工' }} ·
            {{
              selectedLink.confirmation === 'bidirectional'
                ? '双端发现'
                : selectedLink.confirmation === 'single'
                  ? '单端发现'
                  : '人工维护'
            }}
          </p>
          <p>
            自动发现证据：{{ selectedLink.evidence_count || 0 }} 条 · {{ evidenceAgeLabel(selectedLink.last_seen_at) }}
          </p>
          <p>最近发现：{{ selectedLink.last_seen_at ? localTime(selectedLink.last_seen_at) : '无自动发现记录（可能为手工连接）' }}</p>
          <p v-if="selectedLink.binding_locked">人工绑定已锁定，自动同步不会覆盖。</p>
          <template v-for="t in detail?.traffic" :key="t.port.id"
            ><el-divider /><strong
              >{{ portLabel(t.port) }} · {{ formatRate(Number(t.port.speed_bps) || null) }}</strong
            >
            <p>入 {{ formatRate(t.summary.in_bps) }} / 出 {{ formatRate(t.summary.out_bps) }}</p>
            <p>
              利用率：{{
                t.summary.in_utilization == null
                  ? '未知'
                  : t.summary.in_utilization.toFixed(1) + '%'
              }}
              /
              {{
                t.summary.out_utilization == null
                  ? '未知'
                  : t.summary.out_utilization.toFixed(1) + '%'
              }}
            </p>
            <p>
              {{ dataStatusNames[t.summary.data_status] }} · {{ localTime(t.summary.sampled_at) }}
            </p>
            <el-button
              link
              type="primary"
              @click="router.push(`/devices/${t.port.device_id}/interfaces/${t.port.id}`)"
              >查看端口详情</el-button
            ></template
          >
          <template v-if="detail?.traffic.length"
            ><el-radio-group v-model="range" size="small" @change="loadDetail"
              ><el-radio-button value="1h">1 小时</el-radio-button
              ><el-radio-button value="6h">6 小时</el-radio-button
              ><el-radio-button value="24h">24 小时</el-radio-button></el-radio-group
            ><el-empty
              v-if="!detail.traffic[0]?.points.some((p) => p.in_bps != null || p.out_bps != null)"
              description="所选时段暂无有效流量样本"
              :image-size="60" />
            <EChartCard
              v-else
              title="参考端口流量"
              description="以首个绑定端口为参考，两端速率不相加"
              :height="230"
              :options="trafficChart"
          /></template>
          <template v-if="detail?.members.length"
            ><el-divider />聚合成员（人工维护，不推断 LACP）
            <div v-for="m in detail.members" :key="m.id" class="neighbor-item">
              <el-button link @click="select('link', String(m.id))">{{
                m.label || m.id
              }}</el-button>
              <p>
                {{ statusNames[m.status] }} · 入 {{ formatRate(rate(m).in) }} / 出
                {{ formatRate(rate(m).out) }}
              </p>
            </div></template
          >
          <el-divider />相关告警<el-empty
            v-if="!detail?.alerts.length"
            :image-size="40"
            description="暂无相关告警"
          />
          <div v-for="a in detail?.alerts" :key="a.id" class="neighbor-item">
            <strong>{{ a.title }}</strong>
            <p>{{ a.status }} · {{ localTime(a.last_seen_at) }}</p>
          </div>
          <template v-if="editing"
            ><el-divider />人工绑定<el-input
              v-model="bindingForm.label"
              placeholder="链路名称"
            /><el-select
              v-model="bindingForm.source_interface_id"
              clearable
              filterable
              placeholder="绑定 A 端端口"
              ><el-option
                v-for="p in sourcePorts"
                :key="p.id"
                :value="String(p.id)"
                :label="portLabel(p)" /></el-select
            ><el-select
              v-model="bindingForm.target_interface_id"
              clearable
              filterable
              placeholder="绑定 B 端端口"
              ><el-option
                v-for="p in targetPorts"
                :key="p.id"
                :value="String(p.id)"
                :label="portLabel(p)" /></el-select
            ><el-select v-model="bindingForm.bundle_id" clearable placeholder="聚合父链路（可选）"
              ><el-option
                v-for="l in bundleOptions"
                :key="l.id"
                :value="String(l.id)"
                :label="l.label || String(l.id)" /></el-select
            ><el-button type="primary" @click="saveBinding">保存并锁定人工绑定</el-button></template
          >
        </el-card>
        <el-card v-if="!selectedId" shadow="never"
          ><template #header>监控说明</template>
          <p>点击设备或链路查看详情。</p>
          <p>绿色表示最新运行证据正常；黄色表示证据过期或待确认，不能据此认定物理断线。</p>
          <p>箭头速率以 A 端为参考；仅有 B 端时反向展示。聚合仅汇总成员的单端有效速率。</p></el-card
        >
        <el-card shadow="never"
          ><template #header>待匹配邻居 · {{ unmatched.length }}</template
          ><el-empty v-if="!unmatched.length" :image-size="40" description="没有待匹配邻居" />
          <div v-for="n in unmatched" :key="n.id" class="neighbor-item">
            <strong>{{ n.remote_sys_name || n.remote_device_name || n.remote_chassis_id }}</strong>
            <p>
              {{ n.protocol.toUpperCase() }} · {{ n.local_port_descr || n.local_port_id }} →
              {{ n.remote_port_descr || n.remote_port_id }}
            </p>
            <p>
              {{
                n.match_state === 'needs_confirmation'
                  ? '仅短名称相同，需人工确认'
                  : n.match_state === 'conflict'
                    ? '多个候选，需人工确认'
                    : '尚未匹配到已纳管设备'
              }}
              ·
              {{ localTime(n.last_seen_at) }}
            </p>
            <el-button v-if="editing" type="primary" link @click="openNeighbor(n)"
              >确认匹配</el-button
            >
          </div></el-card
        >
        <el-card shadow="never"
          ><template #header>邻居采集状态</template>
          <div v-for="s in data?.scans" :key="`${s.device_id}-${s.protocol}`" class="neighbor-item">
            <strong>{{ s.device_name }} · {{ s.protocol.toUpperCase() }}</strong>
            <p>{{ scanNames[s.status] || s.status }} · {{ s.neighbor_count }} 条</p>
            <p>{{ s.reason }}</p>
            <p>
              最近尝试 {{ localTime(s.checked_at) }}<br />最后完整成功
              {{ localTime(s.last_success_at) }}
            </p>
          </div>
          <el-empty v-if="!data?.scans?.length" :image-size="40" description="等待下一次邻居采集"
        /></el-card>
      </aside>
    </div>
    <el-dialog v-model="discoveryVisible" title="邻居发现诊断" width="min(1100px,95vw)">
      <p>
        拓扑关系主要依据已纳管设备的 LLDP/CDP；FDB/ARP 仅用于补充端口终端观测，不能单独证明设备物理互联。默认邻居周期 10
        分钟；手动请求共用有界工作池，可能需要等待正在执行的设备任务结束。无邻居或协议不可见不代表断线。
      </p>
      <el-table :data="data?.discovery?.devices || []" max-height="540">
        <el-table-column label="设备" min-width="170"
          ><template #default="{ row }"
            ><strong>{{ row.name }}</strong>
            <p>{{ row.host }}</p></template
          ></el-table-column
        >
        <el-table-column label="状态" width="110"
          ><template #default="{ row }">{{
            discoveryNames[row.status] || row.status
          }}</template></el-table-column
        >
        <el-table-column label="诊断详情" min-width="330"
          ><template #default="{ row }">
            <p v-if="row.request">
              最近手动请求：{{ row.request.reason }} · {{ localTime(row.request.created_at) }}
            </p>
            <p v-if="!row.scans.length">
              尚无协议结果；检查采集器是否运行、设备是否启用，以及管理网 SNMP 连通性。
            </p>
            <p v-for="s in row.scans" :key="s.protocol">
              {{ s.protocol.toUpperCase() }}：{{ scanNames[s.status] || s.status }} ·
              {{ s.neighbor_count }} 条 · {{ s.reason }} · {{ localTime(s.checked_at) }}
            </p>
            <p v-for="s in row.endpoint_scans" :key="s.protocol">
              终端数据 {{ s.protocol.toUpperCase() }}：{{ scanNames[s.status] || s.status }} ·
              {{ s.neighbor_count }} 条 · {{ s.reason }} · {{ localTime(s.checked_at) }}
            </p>
          </template></el-table-column
        >
        <el-table-column label="操作" width="120"
          ><template #default="{ row }"
            ><el-button
              type="primary"
              link
              :loading="scanSubmitting === String(row.id)"
              :disabled="
                !row.enabled || ['pending', 'running'].includes(row.status) || dirty || editing
              "
              @click="scanDevice(String(row.id))"
              >立即采集</el-button
            ></template
          ></el-table-column
        >
      </el-table>
      <template #footer
        ><el-button :disabled="dirty" :loading="loading" @click="load()">刷新诊断</el-button
        ><el-button @click="discoveryVisible = false">关闭</el-button></template
      >
    </el-dialog>
    <el-dialog v-model="neighborDialog" title="确认邻居身份" width="min(540px,95vw)"
      ><p>仅绑定现有设备，不会自动创建监控设备或继承 SNMP 凭据。</p>
      <p v-if="neighbor?.candidates?.length">
        候选：{{ neighbor.candidates.map((c) => c.name).join(' / ') }}
      </p>
      <el-select v-model="neighborForm.device" filterable placeholder="选择真实设备"
        ><el-option
          v-for="d in devices.filter((d) => String(d.id) !== String(neighbor?.device_id))"
          :key="d.id"
          :label="`${d.name} · ${d.host}`"
          :value="String(d.id)" /></el-select
      ><el-select
        v-model="neighborForm.port"
        clearable
        filterable
        placeholder="选择远端端口（可选）"
        ><el-option
          v-for="p in neighborPorts"
          :key="p.id"
          :label="portLabel(p)"
          :value="String(p.id)" /></el-select
      ><template #footer
        ><el-button @click="neighborDialog = false">取消</el-button
        ><el-button type="primary" :loading="busy" @click="confirmNeighbor"
          >保存匹配</el-button
        ></template
      ></el-dialog
    >
    <el-drawer v-model="historyVisible" title="拓扑变更记录" size="min(600px,95vw)"
      ><el-timeline
        ><el-timeline-item v-for="h in history" :key="h.id" :timestamp="localTime(h.created_at)"
          ><strong
            >{{
              h.entity_type === 'topology_nodes'
                ? '节点'
                : h.entity_type === 'topology_links'
                  ? '链路'
                  : '邻居匹配'
            }}
            #{{ h.entity_id }} · {{ historyAction(h.action) }}</strong
          >
          <details>
            <summary>查看前后数据</summary>
            <pre>{{ JSON.stringify({ before: h.before_data, after: h.after_data }, null, 2) }}</pre>
          </details></el-timeline-item
        ></el-timeline
      ><el-button @click="moreHistory">加载更早记录</el-button></el-drawer
    >
  </div>
</template>

<style scoped>
.flow-hint {
  color: #64748b;
  font-size: 12px;
}
:deep(.traffic-flow--out) {
  animation: traffic-forward 2s linear infinite;
}
:deep(.traffic-flow--in) {
  animation: traffic-backward 2.6s linear infinite;
}
@keyframes traffic-forward {
  from {
    stroke-dashoffset: 0;
  }
  to {
    stroke-dashoffset: -52;
  }
}
@keyframes traffic-backward {
  from {
    stroke-dashoffset: 26;
  }
  to {
    stroke-dashoffset: 78;
  }
}
@media (prefers-reduced-motion: reduce) {
  :deep(.traffic-flow) {
    animation: none;
    display: none;
  }
}
.topology-tools,
.topology-filter,
.edit-bar {
  display: flex;
  gap: 12px;
  align-items: center;
  flex-wrap: wrap;
}
.topology-filter,
.edit-bar {
  padding: 12px 0;
  color: #64748b;
  font-size: 13px;
}
.edit-bar {
  border-top: 1px solid #e2e8f0;
}
.topology-workspace {
  position: relative;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
}
.topology-canvas-wrap {
  position: relative;
  border: 1px solid #e2e8f0;
  border-radius: 12px;
  overflow: hidden;
}
.topology-canvas {
  height: calc(100vh - 175px);
  min-height: 600px;
  width: 100%;
}
.topology-sidebar {
  position: absolute;
  top: 0;
  right: 0;
  width: min(370px, 100%);
  z-index: 5;
  background: #f8fafc;
  padding: 10px;
  box-sizing: border-box;
  border: 1px solid #e2e8f0;
  border-radius: 12px;
  box-shadow: -8px 0 28px #0f172a12;
  display: grid;
  grid-auto-rows: max-content;
  gap: 14px;
  align-content: start;
  max-height: calc(100vh - 245px);
  overflow: auto;
}
.topology-minimap {
  position: absolute;
  bottom: 14px;
  left: 14px;
  width: 190px;
  height: 115px;
  background: #ffffffef;
  border: 1px solid #cbd5e1;
  border-radius: 8px;
  box-shadow: 0 4px 16px #0f172a10;
  cursor: crosshair;
}
.topology-sidebar :deep(.el-card__body) {
  display: grid;
  gap: 9px;
}
.topology-sidebar p {
  font-size: 12px;
  color: #64748b;
  margin: 3px 0;
  line-height: 1.6;
}
.topology-sidebar h3 {
  margin: 0;
  font-size: 16px;
}
.topology-endpoints {
  display: grid;
  gap: 8px;
  min-width: 0;
}
.topology-endpoint-summary {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.topology-endpoint-summary > div {
  display: grid;
  gap: 2px;
  min-width: 68px;
}
.topology-endpoint-summary strong {
  color: #0f766e;
  font-size: 18px;
  line-height: 1.1;
}
.topology-endpoint-summary span {
  color: #64748b;
  font-size: 11px;
}
.topology-endpoint-meta,
.topology-endpoint-note {
  font-size: 11px !important;
}
.topology-endpoint-note {
  padding: 7px 8px;
  background: #f8fafc;
  border-left: 3px solid #93c5fd;
}
.topology-endpoint-table {
  width: 100%;
  font-size: 11px;
}
.topology-endpoint-sub {
  display: block;
  color: #94a3b8;
  font-size: 10px;
  line-height: 1.4;
}
.topology-sidebar .el-select,
.topology-sidebar .el-input {
  width: 100%;
}
.neighbor-item {
  padding: 10px 0;
  border-bottom: 1px solid #edf0f4;
  font-size: 13px;
}
.canvas-empty {
  position: absolute;
  inset: 25% 10% auto;
  pointer-events: none;
}
.asset-kind-option {
  display: inline-flex;
  align-items: center;
  gap: 9px;
}
.asset-kind-option img {
  width: 34px;
  height: 24px;
  object-fit: contain;
}
.legend {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-left: auto;
}
.legend i {
  width: 9px;
  height: 9px;
  border-radius: 50%;
}
.topology-max {
  position: fixed;
  inset: 0;
  background: #f3f6fb;
  z-index: 1900;
  padding: 20px;
  overflow: auto;
}
.topology-max .topology-canvas,
.topology-max .topology-sidebar {
  height: calc(100vh - 112px);
  max-height: calc(100vh - 112px);
}
pre {
  font-size: 11px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.el-dialog .el-select {
  width: 100%;
  margin-top: 12px;
}
@media (max-width: 1100px) {
  .topology-workspace {
    grid-template-columns: 1fr;
  }
  .topology-sidebar {
    max-height: none;
  }
  .topology-canvas {
    min-height: 460px;
  }
  .legend {
    margin-left: 0;
  }
}
</style>
