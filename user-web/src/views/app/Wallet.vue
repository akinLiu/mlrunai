<template>
  <div class="page wallet-page">
    <PageHeader title="Wallet" subtitle="Review your credits, pending charges and transaction history.">
      <template #actions>
        <el-button :icon="Refresh" :loading="loading" @click="load">Refresh</el-button>
      </template>
    </PageHeader>

    <el-alert v-if="error" type="error" show-icon :closable="false" class="mb-20">
      <template #title>
        {{ error }}
        <el-button size="small" text type="primary" class="retry-btn" @click="load">Retry</el-button>
      </template>
    </el-alert>

    <!-- Balance cards -->
    <div class="bal-grid">
      <div class="bal-card bal-main">
        <div class="bc-top">
          <span class="bc-label">Available balance</span>
          <span class="bc-currency">{{ wallet?.currency || 'USD' }}</span>
        </div>
        <div v-if="loading && !wallet" class="skeleton" style="height: 44px; width: 60%; margin-top: 10px" />
        <div v-else class="bc-value">{{ formatUsd(wallet?.available_micros ?? 0) }}</div>
        <div class="bc-note">{{ wallet?.available_micros ? 'Ready to spend on new generations' : 'Contact the platform team for credits.' }}</div>
      </div>
      <div class="bal-card">
        <div class="bc-top">
          <span class="bc-label">On hold</span>
          <span class="bc-icon hold"><el-icon><Lock /></el-icon></span>
        </div>
        <div v-if="loading && !wallet" class="skeleton" style="height: 36px; width: 55%; margin-top: 10px" />
        <div v-else class="bc-value smaller">{{ formatUsd(wallet?.frozen_micros ?? 0) }}</div>
        <div class="bc-note">Frozen for in-flight tasks; refunded if they fail</div>
      </div>
      <div class="bal-card">
        <div class="bc-top">
          <span class="bc-label">Total balance</span>
          <span class="bc-icon total"><el-icon><Coin /></el-icon></span>
        </div>
        <div v-if="loading && !wallet" class="skeleton" style="height: 36px; width: 55%; margin-top: 10px" />
        <div v-else class="bc-value smaller">{{ formatUsd(totalBalance) }}</div>
        <div class="bc-note">Available + on hold · all amounts in USD</div>
      </div>
    </div>

    <!-- Grant info -->
    <div class="grant-note">
      <el-icon class="gn-icon" :size="20"><Present /></el-icon>
      <div>
        <strong>How credits work</strong>
        <p>
          Credits are granted by the platform team — there is no self-service top-up. When a task is submitted its
          estimated price moves from Available to On hold, is settled on success, and is returned automatically if the
          task fails or is canceled. Need more credits? Contact the platform team and reference your account email.
        </p>
      </div>
    </div>

    <!-- Ledger -->
    <section class="panel ledger-panel">
      <div class="panel-head">
        <div>
          <h3>Transaction history</h3>
          <p class="muted">Immutable ledger of every grant, hold, settlement, refund and adjustment.</p>
        </div>
        <el-select v-model="typeFilter" class="type-filter" placeholder="All types" size="default">
          <el-option label="All types" value="" />
          <el-option v-for="t in ledgerTypes" :key="t" :label="t" :value="t" />
        </el-select>
      </div>

      <el-alert v-if="ledgerError" type="error" show-icon :closable="false" class="mx-20 mb-12">
        <template #title>
          {{ ledgerError }}
          <el-button size="small" text type="primary" @click="loadLedger">Retry</el-button>
        </template>
      </el-alert>

      <div v-if="loadingLedger && !entries.length" class="px-20 pb-20">
        <div v-for="i in 5" :key="i" class="skeleton" style="height: 42px; margin-bottom: 10px" />
      </div>

      <div v-else-if="!filteredEntries.length" class="empty-wrap">
        <EmptyState
          icon="Coin"
          :title="typeFilter ? 'No entries of this type' : 'No transactions yet'"
          :description="
            typeFilter
              ? 'Try another transaction type or clear the filter.'
              : 'Once credits are granted to your wallet and you start generating, every movement will be listed here.'
          "
          compact
        >
          <el-button v-if="typeFilter" @click="typeFilter = ''">Clear filter</el-button>
          <router-link v-else to="/app/create/image"><el-button type="primary">Start creating</el-button></router-link>
        </EmptyState>
      </div>

      <div v-else class="table-scroll">
        <el-table :data="filteredEntries" style="width: 100%">
          <el-table-column label="Type" width="112">
            <template #default="{ row }">
              <span class="ltype" :class="'lt-' + row.type">
                <span class="lt-dot" />{{ row.type }}
              </span>
            </template>
          </el-table-column>
          <el-table-column label="Available change" width="150" align="right">
            <template #default="{ row }">
              <span class="delta" :class="deltaClass(row.available_delta_micros)">
                {{ signedUsd(row.available_delta_micros) }}
              </span>
            </template>
          </el-table-column>
          <el-table-column label="On-hold change" width="140" align="right">
            <template #default="{ row }">
              <span class="delta" :class="deltaClass(row.frozen_delta_micros)">
                {{ signedUsd(row.frozen_delta_micros) }}
              </span>
            </template>
          </el-table-column>
          <el-table-column label="Balance after" width="150" align="right">
            <template #default="{ row }">
              <div class="after">
                <span class="after-main">{{ formatUsd(row.balance_after_available) }}</span>
                <span class="after-sub">available</span>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="Note / Reference" min-width="220">
            <template #default="{ row }">
              <div class="note-cell">
                <span class="note-text">{{ row.note || '—' }}</span>
                <span v-if="row.reference_type || row.reference_id" class="note-ref mono">
                  {{ row.reference_type || 'ref' }} · {{ shortId(row.reference_id, 12) }}
                </span>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="Date" width="172">
            <template #default="{ row }">
              <span class="muted date-cell">{{ formatDate(row.created_at) }}</span>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <div v-if="total > 0" class="pager">
        <span class="muted pager-info">
          Showing {{ pageStart }}–{{ pageEnd }} of {{ total }} entr{{ total === 1 ? 'y' : 'ies' }}
          <template v-if="typeFilter"> · filtered by “{{ typeFilter }}” on this page</template>
        </span>
        <el-pagination
          v-model:current-page="page"
          :page-size="pageSize"
          :total="total"
          background
          layout="prev, pager, next"
          @current-change="loadLedger"
        />
      </div>
    </section>

    <!-- Legend -->
    <div class="legend">
      <span class="lg-item"><span class="ltype lt-grant"><span class="lt-dot" />grant</span> credits added to your wallet</span>
      <span class="lg-item"><span class="ltype lt-freeze"><span class="lt-dot" />freeze</span> price held when a task is submitted</span>
      <span class="lg-item"><span class="ltype lt-settle"><span class="lt-dot" />settle</span> held amount charged on success</span>
      <span class="lg-item"><span class="ltype lt-refund"><span class="lt-dot" />refund</span> held amount returned</span>
      <span class="lg-item"><span class="ltype lt-adjust"><span class="lt-dot" />adjust</span> manual correction by the platform team</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Refresh, Lock, Coin, Present } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import { webApi } from '@/api'
import { errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import type { LedgerEntry, Wallet } from '@/types'
import { formatDate, formatUsd, shortId } from '@/utils/money'

const auth = useAuthStore()

const wallet = ref<Wallet | null>(null)
const entries = ref<LedgerEntry[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 15
const loading = ref(false)
const loadingLedger = ref(false)
const error = ref('')
const ledgerError = ref('')
const typeFilter = ref('')

const ledgerTypes = ['grant', 'freeze', 'settle', 'refund', 'adjust']

const totalBalance = computed(() => (wallet.value?.available_micros ?? 0) + (wallet.value?.frozen_micros ?? 0))
const filteredEntries = computed(() => (typeFilter.value ? entries.value.filter((e) => e.type === typeFilter.value) : entries.value))

const pageStart = computed(() => (total.value === 0 ? 0 : (page.value - 1) * pageSize + 1))
const pageEnd = computed(() => Math.min(total.value, page.value * pageSize))

function signedUsd(micros: number): string {
  const m = Number(micros) || 0
  if (m === 0) return '$0.00'
  return `${m > 0 ? '+' : '−'}${formatUsd(Math.abs(m))}`
}
function deltaClass(micros: number): string {
  const m = Number(micros) || 0
  if (m > 0) return 'is-plus'
  if (m < 0) return 'is-minus'
  return 'is-zero'
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    wallet.value = await webApi.wallet()
    auth.setWallet(wallet.value)
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
  await loadLedger()
}

async function loadLedger() {
  loadingLedger.value = true
  ledgerError.value = ''
  try {
    const res = await webApi.ledger({ page: page.value, page_size: pageSize })
    entries.value = res?.items || []
    total.value = res?.total ?? entries.value.length
    if (entries.value.length === 0 && page.value > 1 && total.value > 0) {
      page.value = Math.max(1, Math.ceil(total.value / pageSize))
      const res2 = await webApi.ledger({ page: page.value, page_size: pageSize })
      entries.value = res2?.items || []
      total.value = res2?.total ?? entries.value.length
    }
  } catch (e) {
    ledgerError.value = errorMessage(e)
  } finally {
    loadingLedger.value = false
  }
}

onMounted(async () => {
  await load()
})
</script>

<style scoped>
.mb-20 {
  margin-bottom: 20px;
}
.mb-12 {
  margin-bottom: 12px;
}
.mx-20 {
  margin-left: 20px;
  margin-right: 20px;
}
.px-20 {
  padding-left: 20px;
  padding-right: 20px;
}
.pb-20 {
  padding-bottom: 20px;
}
.retry-btn {
  margin-left: 8px;
}
.bal-grid {
  display: grid;
  grid-template-columns: 1.4fr 1fr 1fr;
  gap: 18px;
}
.bal-card {
  padding: 22px;
  border-radius: 20px;
  background: var(--surface-glass);
  border: 1px solid var(--border-1);
  box-shadow: var(--shadow-card);
  min-width: 0;
}
.bal-main {
  background:
    radial-gradient(420px 200px at 100% 0%, rgba(147, 172, 156, 0.22), transparent 70%),
    linear-gradient(150deg, rgba(230, 162, 60, 0.16), rgba(23, 21, 18, 0.85) 60%);
  border-color: rgba(230, 162, 60, 0.28);
  position: relative;
  overflow: hidden;
}
.bc-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}
.bc-label {
  font-size: 12px;
  font-weight: 700;
  letter-spacing: 0.1em;
  text-transform: uppercase;
  color: var(--text-3);
}
.bc-currency {
  font-size: 11px;
  font-weight: 750;
  padding: 3px 10px;
  border-radius: 999px;
  background: rgba(0, 0, 0, 0.28);
  border: 1px solid var(--border-2);
  color: var(--text-2);
  letter-spacing: 0.06em;
}
.bc-icon {
  width: 30px;
  height: 30px;
  border-radius: 9px;
  display: grid;
  place-items: center;
  font-size: 15px;
}
.bc-icon.hold {
  background: rgba(227, 178, 100, 0.13);
  color: #fcd34d;
}
.bc-icon.total {
  background: rgba(147, 172, 156, 0.13);
  color: #7dd3fc;
}
.bc-value {
  margin-top: 14px;
  font-size: 40px;
  font-weight: 780;
  letter-spacing: -0.035em;
  font-variant-numeric: tabular-nums;
  line-height: 1.1;
  color: #fff;
}
.bc-value.smaller {
  font-size: 30px;
}
.bc-note {
  margin-top: 8px;
  font-size: 12.5px;
  color: var(--text-3);
}
.grant-note {
  display: flex;
  gap: 13px;
  align-items: flex-start;
  margin-top: 18px;
  padding: 16px 18px;
  border-radius: 16px;
  background: linear-gradient(100deg, rgba(230, 162, 60, 0.08), rgba(147, 172, 156, 0.08));
  border: 1px solid var(--border-2);
}
.gn-icon {
  color: var(--coral-soft);
  margin-top: 2px;
  flex-shrink: 0;
}
.grant-note strong {
  font-size: 14px;
  color: var(--text-1);
}
.grant-note p {
  margin-top: 4px;
  font-size: 13px;
  color: var(--text-2);
  line-height: 1.6;
}
.ledger-panel {
  margin-top: 20px;
  overflow: hidden;
}
.panel-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 14px;
  padding: 20px 22px 14px;
  flex-wrap: wrap;
}
.panel-head h3 {
  font-size: 17px;
  font-weight: 680;
}
.panel-head p {
  margin-top: 3px;
  font-size: 13px;
}
.type-filter {
  width: 150px;
}
.table-scroll {
  overflow-x: auto;
  padding: 0 10px 12px;
}
.empty-wrap {
  padding: 0 20px 16px;
}
.ltype {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 10px;
  border-radius: 999px;
  font-size: 11.5px;
  font-weight: 700;
  text-transform: capitalize;
  border: 1px solid transparent;
  white-space: nowrap;
}
.lt-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
}
.lt-grant {
  color: #6ee7b7;
  background: rgba(157, 194, 163, 0.1);
  border-color: rgba(157, 194, 163, 0.26);
}
.lt-freeze {
  color: #fcd34d;
  background: rgba(227, 178, 100, 0.1);
  border-color: rgba(227, 178, 100, 0.26);
}
.lt-settle {
  color: #c4b5fd;
  background: rgba(147, 172, 156, 0.12);
  border-color: rgba(147, 172, 156, 0.3);
}
.lt-refund {
  color: #7dd3fc;
  background: rgba(147, 172, 156, 0.1);
  border-color: rgba(147, 172, 156, 0.26);
}
.lt-adjust {
  color: #fda4af;
  background: rgba(242, 189, 109, 0.1);
  border-color: rgba(242, 189, 109, 0.28);
}
.delta {
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}
.delta.is-plus {
  color: #9dc2a3;
}
.delta.is-minus {
  color: #dd7c68;
}
.delta.is-zero {
  color: var(--text-4);
  font-weight: 500;
}
.after {
  display: inline-flex;
  flex-direction: column;
  align-items: flex-end;
  line-height: 1.25;
}
.after-main {
  font-weight: 620;
  font-variant-numeric: tabular-nums;
}
.after-sub {
  font-size: 10.5px;
  color: var(--text-4);
  text-transform: uppercase;
  letter-spacing: 0.06em;
}
.note-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.note-text {
  font-size: 13.5px;
  color: var(--text-1);
  word-break: break-word;
}
.note-ref {
  font-size: 11px;
  color: var(--text-4);
}
.date-cell {
  font-size: 12.5px;
  white-space: nowrap;
}
.pager {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 6px 22px 20px;
  gap: 12px;
  flex-wrap: wrap;
}
.pager-info {
  font-size: 13px;
}
.legend {
  display: flex;
  flex-wrap: wrap;
  gap: 10px 22px;
  margin-top: 16px;
  font-size: 12px;
  color: var(--text-3);
}
.lg-item {
  display: inline-flex;
  align-items: center;
  gap: 7px;
}
@media (max-width: 960px) {
  .bal-main { grid-column: 1 / -1; }
  .bal-card { padding: 16px; }
  .bal-card .bc-value.smaller { font-size: 24px; overflow-wrap: anywhere; }
  .bal-grid {
    gap: 10px;
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .bc-value {
    font-size: 34px;
  }
}
</style>
