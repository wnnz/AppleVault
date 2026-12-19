<template>
  <div class="view-panel">
    <div class="view-header">
      <div>
        <div class="title-with-badge"><h2 class="view-title">历史版本</h2></div>
        <p class="view-desc">解析与枚举 App Store 所有历史构建版本，支持快速精准检索</p>
      </div>
      <div class="header-right-badges">
        <span class="count-pill">共 {{ filteredVersions.length }} / {{ versionItems.length }} 条记录</span>
      </div>
    </div>

    <AppCard class="clean-card mb-4">
      <div class="versions-toolbar">
        <div class="bundle-input-row">
          <AppInputGroup
            v-model="versionForm.bundleId"
            prefix="Bundle ID"
            size="small"
            placeholder="例如: com.alipay.iphoneclient"
            @keydown.enter="handleListVersions"
          />
          <AppButton
            type="primary"
            size="small"
            :loading="isListingVersions"
            :disabled="isListingVersions || isBatchQuerying || isTargetQuerying"
            @click="handleListVersions"
          >
            获取历史版本
          </AppButton>
          <AppButton
            :type="isBatchQuerying ? 'error' : 'default'"
            :secondary="!isBatchQuerying"
            size="small"
            :disabled="versionItems.length === 0 || isListingVersions || isTargetQuerying"
            @click="handleBatchQueryClick"
          >
            {{ isBatchQuerying ? '停止查询' : '批量解析前 30 项' }}
          </AppButton>
          <AppButton
            :type="isTargetQuerying ? 'error' : 'default'"
            :secondary="!isTargetQuerying"
            size="small"
            :disabled="versionItems.length === 0 || isListingVersions || isBatchQuerying"
            @click="handleTargetQueryClick"
          >
            {{ isTargetQuerying ? '停止查询' : '查找指定版本' }}
          </AppButton>
        </div>

        <div class="filter-search-row">
          <div class="filter-search-box">
            <AppInput
              v-model="versionForm.filter"
              size="small"
              placeholder="输入版本号 (如 10.2.80)、构建 ID 或体积进行实时筛选..."
            />
          </div>
        </div>
      </div>
    </AppCard>

    <AppCard class="clean-card table-flex-card">
      <AppTable
        :columns="displayedVersionColumns"
        :data="filteredVersions"
        :loading="isListingVersions"
        :scroll-x="720"
        style="height: 100%;"
      >
        <template #empty>
          <div class="table-empty-box">
            <div class="empty-state-title">{{ versionForm.bundleId ? '未查询到版本信息' : '历史版本时光机' }}</div>
            <div class="empty-state-desc">{{ versionForm.bundleId ? '请检查 Bundle ID 是否正确，或当前账号是否具备权限' : '输入应用 Bundle ID 并点击「获取历史版本」，即可枚举所有构建历史' }}</div>
          </div>
        </template>
      </AppTable>
    </AppCard>

    <!-- 查找指定版本弹窗 -->
    <AppDialog v-model="showTargetVersionModal" title="查找指定版本" style="width: 440px;">
      <div class="modal-dialog-inner">
        <p class="dialog-desc">
          请输入目标版本号（例如 <code>10.2.80</code> 或 <code>8.0.0</code>），程序将智能检索历史构建记录并快速定位匹配版本。
        </p>
        <AppInput
          ref="targetVersionInputRef"
          v-model="targetVersionInput"
          placeholder="例如: 10.2.80"
          autofocus
          @keydown.enter="confirmStartTargetQuery"
        />
        <div class="dialog-action-buttons mt-4">
          <AppButton secondary @click="showTargetVersionModal = false">取消</AppButton>
          <AppButton type="primary" :disabled="!targetVersionInput.trim()" @click="confirmStartTargetQuery">开始查询</AppButton>
        </div>
      </div>
    </AppDialog>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, nextTick, h } from 'vue'
import { backend as main } from '../../../wailsjs/go/models'
import { ListVersions, GetVersionMetadata } from '../../../wailsjs/go/backend/App'
import AppButton from '../../ui/components/AppButton.vue'
import AppCard from '../../ui/components/AppCard.vue'
import AppDialog from '../../ui/components/AppDialog.vue'
import AppInput from '../../ui/components/AppInput.vue'
import AppInputGroup from '../../ui/components/AppInputGroup.vue'
import AppTable from '../../ui/components/AppTable.vue'
import { useAppDialog, useAppMessage } from '../../ui/feedback'
import type { AppTheme } from '../../ui/theme'
import { compareVersions, isVersionMatch } from '../../utils/version'

export interface VersionItem {
  versionId: string
  displayVersion: string
  fileSize: string
  releaseDate: string
  isQuerying?: boolean
}

const props = defineProps<{
  effectiveTheme?: AppTheme
}>()

const emit = defineEmits<{
  (e: 'downloadVersion', row: VersionItem, form: { appName: string; bundleId: string; appId: number; platform: string }): void
  (e: 'busyChange', busy: boolean, text?: string): void
}>()

const message = useAppMessage()
const dialog = useAppDialog()

const isListingVersions = ref(false)
const isBatchQuerying = ref(false)
const shouldStopBatchQuery = ref(false)
const isTargetQuerying = ref(false)
const shouldStopTargetQuery = ref(false)
const showTargetVersionModal = ref(false)
const targetVersionInput = ref('')
const targetVersionInputRef = ref<InstanceType<typeof AppInput> | null>(null)
const selectedBundleId = ref('')
let queryEpoch = 0

watch(showTargetVersionModal, async visible => {
  if (!visible) return
  await nextTick()
  targetVersionInputRef.value?.focus()
})

const versionForm = ref({
  bundleId: '',
  appId: 0,
  appName: '',
  platform: '',
  filter: ''
})

// Snapshot of the app that owns the currently displayed versionItems table so
// editing the Bundle ID input without re-querying cannot corrupt row actions.
const loadedApp = ref({
  bundleId: '',
  appId: 0,
  appName: '',
  platform: ''
})

const versionItems = ref<VersionItem[]>([])

const filteredVersions = computed(() => {
  const f = versionForm.value.filter.trim().toLowerCase()
  if (!f) return versionItems.value
  return versionItems.value.filter(item =>
    item.versionId.toLowerCase().includes(f) ||
    item.displayVersion.toLowerCase().includes(f) ||
    item.fileSize.toLowerCase().includes(f) ||
    item.releaseDate.toLowerCase().includes(f)
  )
})

function activeVersionTarget() {
  if (loadedApp.value.bundleId) {
    return loadedApp.value
  }
  return {
    bundleId: versionForm.value.bundleId,
    appId: versionForm.value.appId,
    appName: versionForm.value.appName,
    platform: versionForm.value.platform
  }
}

async function cancellableSleep(ms: number, stopRef: { value: boolean }, epoch: number): Promise<boolean> {
  const start = Date.now()
  while (Date.now() - start < ms) {
    if (stopRef.value || epoch !== queryEpoch) return false
    await new Promise(r => setTimeout(r, 20))
  }
  return !stopRef.value && epoch === queryEpoch
}

/**
 * 查询单项构建版本的详细版本号与文件体积
 */
async function querySingleVersionMetadata(row: VersionItem) {
  const epoch = queryEpoch
  const target = activeVersionTarget()
  row.isQuerying = true
  emit('busyChange', true, `正在查询版本 ID ${row.versionId} 的详情...`)

  try {
    const res = await GetVersionMetadata(target.bundleId, row.versionId, target.appId, target.platform)
    if (epoch !== queryEpoch) return
    row.displayVersion = res.displayVersion
    row.fileSize = res.displayFileSize
    row.releaseDate = res.releaseDate ? res.releaseDate.replace(/T.*/, '') : '-'
    versionItems.value = [...versionItems.value]
    emit('busyChange', false, `构建 ID ${row.versionId} 对应版本: ${res.displayVersion} (${res.displayFileSize})`)
  } catch (err: any) {
    if (epoch !== queryEpoch) return
    message.error(`查询详情失败: ${err}`)
    emit('busyChange', false, '查询版本详情失败')
  } finally {
    row.isQuerying = false
  }
}

/**
 * 枚举所有历史版本构建 ID
 */
async function handleListVersions() {
  versionForm.value.bundleId = versionForm.value.bundleId.trim()
  if (!versionForm.value.bundleId) {
    message.warning('请输入 Bundle ID')
    return
  }
  if (versionForm.value.bundleId !== selectedBundleId.value) {
    versionForm.value.appName = ''
    versionForm.value.appId = 0
    versionForm.value.platform = ''
    selectedBundleId.value = ''
  }
  stopAllQueries()
  const epoch = ++queryEpoch
  versionItems.value = []
  loadedApp.value = { bundleId: '', appId: 0, appName: '', platform: '' }

  const requestBundleId = versionForm.value.bundleId
  const requestAppId = versionForm.value.appId
  const requestAppName = versionForm.value.appName
  const requestPlatform = versionForm.value.platform

  isListingVersions.value = true
  emit('busyChange', true, `正在查询 ${requestBundleId} 的历史版本列表...`)

  try {
    const res = await ListVersions(requestBundleId, requestAppId, requestPlatform)
    if (epoch !== queryEpoch) return
    const resolvedAppId = res.appID && res.appID > 0 ? res.appID : requestAppId
    const resolvedAppName = requestAppName || res.appName || ''
    const resolvedBundleId = res.bundleID || requestBundleId

    versionForm.value.appId = resolvedAppId
    versionForm.value.appName = resolvedAppName
    selectedBundleId.value = resolvedBundleId
    loadedApp.value = {
      bundleId: resolvedBundleId,
      appId: resolvedAppId,
      appName: resolvedAppName,
      platform: requestPlatform
    }

    versionItems.value = (res.externalVersionIdentifiers || []).map(id => {
      const cached = res.metadata?.[id]
      if (cached && cached.displayVersion) {
        return {
          versionId: id,
          displayVersion: cached.displayVersion,
          fileSize: cached.displayFileSize || '-',
          releaseDate: cached.releaseDate ? cached.releaseDate.replace(/T.*/, '') : '-'
        }
      }
      return {
        versionId: id,
        displayVersion: '未查询',
        fileSize: '-',
        releaseDate: '-'
      }
    })
    emit('busyChange', false, `共获取到 ${versionItems.value.length} 个历史版本记录。`)
  } catch (err: any) {
    if (epoch !== queryEpoch) return
    message.error(`查询历史版本失败: ${err}`)
    emit('busyChange', false, '查询历史版本失败')
  } finally {
    if (epoch === queryEpoch) {
      isListingVersions.value = false
    }
  }
}

async function fetchItemMetadata(index: number, epoch: number): Promise<{ ok: boolean; version: string; cached?: boolean; stale?: boolean; error?: unknown }> {
  if (epoch !== queryEpoch) return { ok: false, version: '', stale: true }
  if (index < 0 || index >= versionItems.value.length) return { ok: false, version: '' }
  const item = versionItems.value[index]
  if (item.displayVersion && item.displayVersion !== '未查询') {
    return { ok: true, version: item.displayVersion, cached: true }
  }
  const target = activeVersionTarget()
  item.isQuerying = true
  try {
    const res = await GetVersionMetadata(target.bundleId, item.versionId, target.appId, target.platform)
    if (epoch !== queryEpoch) return { ok: false, version: '', stale: true }
    item.displayVersion = res.displayVersion
    item.fileSize = res.displayFileSize
    item.releaseDate = res.releaseDate ? res.releaseDate.replace(/T.*/, '') : '-'
    versionItems.value = [...versionItems.value]
    return { ok: true, version: item.displayVersion }
  } catch (err) {
    if (epoch !== queryEpoch) return { ok: false, version: '', stale: true }
    console.warn(`查询构建 ID ${item.versionId} 失败:`, err)
    return { ok: false, version: '', error: err }
  } finally {
    item.isQuerying = false
  }
}

async function fetchItemMetadataWithRetry(index: number, stopRef: { value: boolean }, epoch: number) {
  const first = await fetchItemMetadata(index, epoch)
  if (first.ok || first.stale || stopRef.value || epoch !== queryEpoch) return first
  if (!await cancellableSleep(200, stopRef, epoch)) return first
  return fetchItemMetadata(index, epoch)
}

/**
 * 批量解析前 N 个版本的真实版本号
 */
async function runBatchQuery(count: number) {
  const epoch = queryEpoch
  isBatchQuerying.value = true
  shouldStopBatchQuery.value = false
  emit('busyChange', true, `正在批量查询前 ${count} 个历史版本号...`)

  try {
    let consecutiveFailures = 0
    for (let i = 0; i < count; i++) {
      if (epoch !== queryEpoch) return
      if (shouldStopBatchQuery.value) {
        emit('busyChange', false, '批量查询已手动停止。')
        message.info('批量查询已停止')
        break
      }

      const item = versionItems.value[i]
      if (!item || item.displayVersion !== '未查询') continue

      emit('busyChange', true, `正在查询 (${i + 1}/${count}): ${item.versionId}...`)
      const res = await fetchItemMetadata(i, epoch)
      if (res.stale || epoch !== queryEpoch) return
      if (res.ok) {
        consecutiveFailures = 0
      } else {
        consecutiveFailures++
        if (consecutiveFailures >= 3) {
          emit('busyChange', false, '批量查询因连续错误中断')
          message.error(`批量查询中断，连续请求失败: ${res.error}`)
          return
        }
      }

      if (shouldStopBatchQuery.value || epoch !== queryEpoch) break
      if (!await cancellableSleep(120, shouldStopBatchQuery, epoch)) break
    }

    if (epoch === queryEpoch && !shouldStopBatchQuery.value) {
      emit('busyChange', false, '批量查询完成。')
      message.success('批量查询完成')
    } else if (epoch === queryEpoch && shouldStopBatchQuery.value) {
      emit('busyChange', false, '批量查询已手动停止。')
    }
  } catch (err: any) {
    if (epoch === queryEpoch) {
      emit('busyChange', false, `批量查询失败: ${err}`)
      message.error(`批量查询失败: ${err}`)
    }
  } finally {
    isBatchQuerying.value = false
    shouldStopBatchQuery.value = false
  }
}

function stopBatchQuery() {
  shouldStopBatchQuery.value = true
  emit('busyChange', true, '正在停止批量查询...')
}

function handleBatchQuery() {
  const count = Math.min(versionItems.value.length, 30)
  dialog.info({
    title: '批量解析确认',
    content: `即将批量解析前 ${count} 个版本的详细版本号与体积，是否继续？`,
    positiveText: '开始解析',
    negativeText: '取消',
    onPositiveClick: () => {
      void runBatchQuery(count)
    }
  })
}

function handleBatchQueryClick() {
  if (isBatchQuerying.value) {
    stopBatchQuery()
    return
  }
  handleBatchQuery()
}

function stopTargetQuery() {
  shouldStopTargetQuery.value = true
  emit('busyChange', true, '正在停止版本检索...')
}

function handleTargetQueryClick() {
  if (isTargetQuerying.value) {
    stopTargetQuery()
    return
  }
  if (versionItems.value.length === 0) {
    message.warning('请先点击「获取历史版本」')
    return
  }
  showTargetVersionModal.value = true
}

function confirmStartTargetQuery() {
  const target = targetVersionInput.value.trim()
  if (!target) {
    message.warning('请输入目标版本号')
    return
  }
  showTargetVersionModal.value = false
  void runTargetQuery(target)
}

/**
 * 通过二分法快速定位匹配指定版本号的构建 ID
 */
async function runTargetQuery(targetVersion: string) {
  const epoch = queryEpoch
  isTargetQuerying.value = true
  shouldStopTargetQuery.value = false
  emit('busyChange', true, `正在检索目标版本: ${targetVersion}...`)

  const total = versionItems.value.length
  let found = false
  let foundItem: VersionItem | null = null

  try {
    let low = 0
    let high = total - 1

    emit('busyChange', true, `正在核对最新版本 (1/${total})...`)
    const r0 = await fetchItemMetadataWithRetry(0, shouldStopTargetQuery, epoch)
    if (r0.stale || epoch !== queryEpoch) return
    if (shouldStopTargetQuery.value) {
      emit('busyChange', false, `已停止查询指定版本 (${targetVersion})。`)
      return
    }
    if (!r0.ok) {
      emit('busyChange', false, '查询指定版本失败')
      message.error(`查询构建详情失败，已中止检索: ${r0.error}`)
      return
    }
    const v0 = r0.version

    if (v0 && isVersionMatch(v0, targetVersion)) {
      found = true
      foundItem = versionItems.value[0]
    } else if (v0 && compareVersions(v0, targetVersion) < 0) {
      emit('busyChange', false, `当前最新版本 (${v0}) 小于目标版本 ${targetVersion}，未找到该版本。`)
      message.warning(`当前最新版本为 ${v0}，未找到更高版本 ${targetVersion}`)
      return
    } else {
      low = 1
    }

    if (!found && high >= low) {
      emit('busyChange', true, `正在核对早期版本 (${total}/${total})...`)
      const rLast = await fetchItemMetadataWithRetry(high, shouldStopTargetQuery, epoch)
      if (rLast.stale || epoch !== queryEpoch) return
      if (shouldStopTargetQuery.value) {
        emit('busyChange', false, `已停止查询指定版本 (${targetVersion})。`)
        return
      }
      if (!rLast.ok) {
        emit('busyChange', false, '查询指定版本失败')
        message.error(`查询构建详情失败，已中止检索: ${rLast.error}`)
        return
      }
      const vLast = rLast.version

      if (vLast && isVersionMatch(vLast, targetVersion)) {
        found = true
        foundItem = versionItems.value[high]
      } else if (vLast && compareVersions(vLast, targetVersion) > 0) {
        emit('busyChange', false, `当前早期版本 (${vLast}) 大于目标版本 ${targetVersion}，未找到该版本。`)
        message.warning(`当前早期版本为 ${vLast}，未找到更低版本 ${targetVersion}`)
        return
      } else {
        high = high - 1
      }
    }

    if (!found) {
      while (low <= high && !shouldStopTargetQuery.value && epoch === queryEpoch) {
        const mid = Math.floor((low + high) / 2)
        emit('busyChange', true, `正在核对版本 (构建 ID: ${versionItems.value[mid].versionId})...`)
        const rMid = await fetchItemMetadataWithRetry(mid, shouldStopTargetQuery, epoch)
        if (rMid.stale || epoch !== queryEpoch) return

        if (shouldStopTargetQuery.value) break
        if (!rMid.ok) {
          emit('busyChange', false, '查询指定版本失败')
          message.error(`查询构建详情失败，已中止检索: ${rMid.error}`)
          return
        }
        if (!rMid.cached && !await cancellableSleep(120, shouldStopTargetQuery, epoch)) break

        const vMid = rMid.version
        if (vMid && isVersionMatch(vMid, targetVersion)) {
          found = true
          foundItem = versionItems.value[mid]
          break
        }

        if (vMid) {
          if (compareVersions(vMid, targetVersion) < 0) {
            high = mid - 1
          } else {
            low = mid + 1
          }
        } else {
          low++
        }
      }
    }

    if (epoch !== queryEpoch) return
    if (shouldStopTargetQuery.value) {
      emit('busyChange', false, `已停止查询指定版本 (${targetVersion})。`)
      message.info('已停止查询指定版本')
    } else if (found && foundItem) {
      emit('busyChange', false, `已找到目标版本 ${foundItem.displayVersion} (构建 ID: ${foundItem.versionId})！`)
      message.success(`已查询到指定版本 ${foundItem.displayVersion}！`)
      versionForm.value.filter = foundItem.displayVersion !== '未查询' ? foundItem.displayVersion : foundItem.versionId
    } else {
      emit('busyChange', false, `检索完成，未在历史记录中找到指定版本: ${targetVersion}`)
      message.warning(`未找到版本号: ${targetVersion}`)
    }
  } catch (err: any) {
    if (epoch === queryEpoch) {
      emit('busyChange', false, `查询指定版本失败: ${err}`)
      message.error(`查询失败: ${err}`)
    }
  } finally {
    isTargetQuerying.value = false
    shouldStopTargetQuery.value = false
  }
}

/**
 * 供搜索或已购页面选中某应用后跳转并开始枚举
 */
function selectAppForVersions(app: main.AppItem, platform = '') {
  selectedBundleId.value = app.bundleID
  versionForm.value.appName = app.name
  versionForm.value.bundleId = app.bundleID
  versionForm.value.appId = app.id
  versionForm.value.platform = platform
  versionForm.value.filter = ''
  targetVersionInput.value = ''
  void handleListVersions()
}

function resetVersionsState() {
  queryEpoch++
  stopAllQueries()
  isListingVersions.value = false
  selectedBundleId.value = ''
  versionForm.value.appName = ''
  versionForm.value.appId = 0
  versionForm.value.platform = ''
  loadedApp.value = { bundleId: '', appId: 0, appName: '', platform: '' }
  versionItems.value = []
}

/**
 * 终止所有异步查询
 */
function stopAllQueries() {
  shouldStopBatchQuery.value = true
  shouldStopTargetQuery.value = true
}

const versionColumns = [
  { title: '构建 ID', key: 'versionId', minWidth: 160 },
  {
    title: '版本号',
    key: 'displayVersion',
    width: 120,
    render(row: VersionItem) {
      if (row.displayVersion === '未查询') {
        return h('span', { class: 'text-dim italic' }, '未查询')
      }
      return h('span', { class: 'tag-version-highlight' }, row.displayVersion)
    }
  },
  {
    title: '文件体积',
    key: 'fileSize',
    width: 110,
    render(row: VersionItem) {
      return h('span', row.fileSize && row.fileSize !== '-' ? row.fileSize : '-')
    }
  },
  {
    title: '发布日期',
    key: 'releaseDate',
    width: 120,
    render(row: VersionItem) {
      return h('span', row.releaseDate && row.releaseDate !== '-' ? row.releaseDate : '-')
    }
  },
  {
    title: '操作',
    key: 'actions',
    width: 160,
    fixed: 'right' as const,
    render(row: VersionItem) {
      return h('div', { class: 'app-button-group' }, [
        h(AppButton, {
          size: 'tiny',
          secondary: true,
          disabled: isListingVersions.value || isBatchQuerying.value || isTargetQuerying.value,
          loading: row.isQuerying,
          onClick: () => querySingleVersionMetadata(row)
        }, () => '查详情'),
        h(AppButton, {
          size: 'tiny',
          type: 'primary',
          onClick: () => emit('downloadVersion', row, { ...activeVersionTarget() })
        }, () => '下载')
      ])
    }
  }
]

const displayedVersionColumns = computed(() => {
  if (props.effectiveTheme !== 'handdrawn') return versionColumns

  const widths = [314, 139, 101, 129, 155]
  return versionColumns.map((column, index) => ({
    ...column,
    minWidth: undefined,
    width: widths[index]
  }))
})

defineExpose({
  versionForm,
  versionItems,
  selectAppForVersions,
  stopAllQueries,
  resetVersionsState
})
</script>
