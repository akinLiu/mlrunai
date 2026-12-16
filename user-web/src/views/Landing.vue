<template>
  <div class="landing">
    <!-- Nav -->
    <header class="nav">
      <div class="nav-inner">
        <router-link to="/" class="brand">
          <BrandMark :size="26" />
          <span class="brand-name">{{ platformName }}</span>
        </router-link>
        <nav class="nav-links" aria-label="Primary">
          <a href="#models">Models</a>
          <a href="#how">Process</a>
          <a href="#pricing">Pricing</a>
        </nav>
        <div class="nav-actions">
          <template v-if="auth.isAuthenticated">
            <router-link to="/app" class="btn btn-primary">Open studio <ArrowRight :size="15" /></router-link>
          </template>
          <template v-else>
            <router-link to="/login" class="nav-signin">Sign in</router-link>
            <router-link to="/register" class="btn btn-primary">Get started <ArrowRight :size="15" /></router-link>
          </template>
        </div>
      </div>
    </header>

    <!-- Announcement -->
    <div v-if="config?.announcement" class="announce-wrap">
      <div class="announce">
        <span class="announce-tag">Notice</span>
        <span class="announce-text">{{ config.announcement }}</span>
      </div>
    </div>

    <!-- Hero -->
    <section class="hero">
      <div class="hero-inner">
        <div class="hero-copy">
          <div class="hero-eyebrow">
            <span class="eyebrow">Image &amp; video · One studio</span>
          </div>
          <h1 class="hero-title display">
            From words<br />
            to <em>worlds.</em>
          </h1>
          <p class="hero-sub">
            Create images and videos from a prompt. Compare models, see the cost before you generate, and keep every take in one library.
          </p>
          <div class="hero-cta">
            <router-link v-if="!auth.isAuthenticated" to="/register" class="btn btn-primary btn-lg">
              Start creating <ArrowRight :size="16" />
            </router-link>
            <router-link v-else to="/app/create/image" class="btn btn-primary btn-lg">
              Open Image Studio <ArrowRight :size="16" />
            </router-link>
            <a href="#models" class="btn btn-ghost btn-lg">Explore models</a>
          </div>
          <dl class="hero-stats">
            <div class="stat">
              <dt>Models</dt>
              <dd>{{ models.length || '—' }}</dd>
            </div>
            <div class="stat">
              <dt>Versions</dt>
              <dd>{{ allVersions.length || '—' }}</dd>
            </div>
            <div class="stat">
              <dt>From</dt>
              <dd>{{ lowestPrice !== null ? formatUsd(lowestPrice) : '—' }}</dd>
            </div>
            <div class="stat">
              <dt>Billing</dt>
              <dd>USD</dd>
            </div>
          </dl>
        </div>

        <div class="showcase">
          <img src="/orbit.jpg" alt="Astronaut with sunset reflected in her visor" fetchpriority="high" />
          <div class="mode" role="group" aria-label="Example prompt type">
            <button v-for="kind in kinds" :key="kind" :aria-pressed="mode === kind" @click="mode = kind">
              <component :is="kind === 'image' ? ImageIcon : Clapperboard" :size="15" />
              {{ modalityLabel(kind) }}
            </button>
          </div>
          <div class="caption">
            <span class="eyebrow">Example prompt</span>
            <p aria-live="polite">{{ orbit[mode] }}</p>
            <router-link :to="'/app/create/' + mode + '?example=orbit'" class="remix">
              Use prompt <ArrowUpRight :size="16" />
            </router-link>
          </div>
        </div>
      </div>
    </section>

    <!-- Error strip -->
    <div v-if="error" class="api-error-wrap">
      <div class="api-error">
        <TriangleAlert :size="17" />
        <div>
          <strong>Live catalog unavailable.</strong>
          <span> {{ error }} You can still browse this page and sign in once the service is back.</span>
        </div>
        <button type="button" class="link-btn" @click="load">Retry</button>
      </div>
    </div>

    <!-- Models -->
    <section id="models" class="section">
      <div class="section-head">
        <div class="section-lead">
          <div class="eyebrow">01 — Model catalog</div>
          <h2 class="section-h2 display">Explore models.</h2>
          <p class="section-p">
            Compare prices and availability for each model version.
          </p>
        </div>
        <div v-if="modalities.length > 1" class="modality-tabs">
          <button
            v-for="m in modalities"
            :key="m"
            type="button"
            class="mod-tab"
            :class="{ active: activeModality === m || activeModality === 'all' }"
            @click="activeModality = activeModality === m ? 'all' : m"
          >
            {{ modalityLabel(m) }}
            <span class="mod-count">{{ countByModality(m) }}</span>
          </button>
        </div>
      </div>

      <!-- Loading -->
      <div v-if="loading" class="model-grid">
        <div v-for="i in 4" :key="i" class="model-card skeleton-card">
          <div class="skeleton" style="height: 12px; width: 30%" />
          <div class="skeleton" style="height: 24px; width: 58%; margin-top: 16px" />
          <div class="skeleton" style="height: 12px; width: 92%; margin-top: 16px" />
          <div class="skeleton" style="height: 12px; width: 68%; margin-top: 8px" />
          <div class="skeleton" style="height: 44px; width: 100%; margin-top: 24px" />
        </div>
      </div>

      <!-- Error empty -->
      <div v-else-if="error && !models.length" class="models-fallback">
        <Unplug :size="24" />
        <h3 class="display">We couldn't load the catalog</h3>
        <p>{{ error }}</p>
        <button type="button" class="btn btn-primary" @click="load">Try again</button>
      </div>

      <!-- Empty -->
      <div v-else-if="!filteredModels.length" class="models-fallback">
        <PackageOpen :size="24" />
        <h3 class="display">No models published yet</h3>
        <p>The platform team is still configuring the catalog. Check back soon.</p>
      </div>

      <!-- Cards -->
      <div v-else class="model-groups">
        <div v-for="group in groupedFiltered" :key="group.modality" class="model-group">
          <div class="group-label">
            <component :is="group.modality === 'video' ? Clapperboard : ImageIcon" :size="14" />
            <span>{{ modalityLabel(group.modality) }} models</span>
            <span class="group-rule" />
            <span>{{ group.models.length }}</span>
          </div>
          <div class="model-grid">
            <article v-for="m in group.models" :key="m.id" class="model-card fade-up">
              <div class="mc-top">
                <span class="mc-vendor">{{ m.vendor }}</span>
                <span v-if="anyAvailable(m)" class="mc-live"><span class="live-dot" />Available</span>
                <span v-else class="mc-offline">Not configured</span>
              </div>
              <h3 class="mc-name">{{ m.name }}</h3>
              <p class="mc-desc">{{ m.description || 'Generative model available through the platform.' }}</p>
              <div class="mc-versions">
                <div v-for="v in m.versions" :key="v.id" class="mc-version">
                  <div class="mc-v-main">
                    <span class="mc-v-label">{{ v.label || v.version }}</span>
                    <span class="mc-v-tag" :class="{ ok: v.available }">{{ v.available ? 'Ready' : 'Off' }}</span>
                  </div>
                  <div class="mc-v-price">
                    <span class="mc-price">{{ formatUsd(v.base_price_micros) }}</span>
                  </div>
                </div>
              </div>
              <div class="mc-foot">
                <span class="mc-from">
                  From <strong>{{ formatUsd(minPrice(m)) }}</strong>
                </span>
                <router-link
                  :to="auth.isAuthenticated ? `/app/create/${m.modality === 'video' ? 'video' : 'image'}` : '/register'"
                  class="mc-link"
                >
                  Create
                  <ArrowUpRight :size="15" />
                </router-link>
              </div>
            </article>
          </div>
        </div>
      </div>
    </section>

    <!-- How it works -->
    <section id="how" class="section how">
      <div class="section-lead">
        <div class="eyebrow">02 — Process</div>
        <h2 class="section-h2 display">Three moves from thought to frame.</h2>
      </div>
      <div class="steps">
        <div class="step-card">
          <div class="step-num display">01</div>
          <h3>Choose a model</h3>
          <p>Compare image and video models, versions and base prices. Only versions with a live supplier channel can be submitted.</p>
        </div>
        <div class="step-card">
          <div class="step-num display">02</div>
          <h3>Write &amp; tune</h3>
          <p>Compose the prompt, adjust size, duration or resolution, and attach a reference image. The estimate updates as you go.</p>
        </div>
        <div class="step-card">
          <div class="step-num display">03</div>
          <h3>Render &amp; collect</h3>
          <p>Images land in seconds; video renders asynchronously. Follow status, preview results and pull files from your library.</p>
        </div>
      </div>
    </section>

    <!-- Pricing -->
    <section id="pricing" class="section pricing">
      <div class="section-lead">
        <div class="eyebrow">03 — Pricing</div>
        <h2 class="section-h2 display">Pay for the frame, not a seat.</h2>
        <p class="section-p">
          No subscriptions. Credits sit in your wallet, and each task freezes its estimated price until it
          completes. Failed tasks are refunded automatically.
        </p>
      </div>
      <div class="price-grid">
        <div class="price-card">
          <div class="pc-name">Image generation</div>
          <div class="pc-price">
            <span class="pc-amount display">{{ imageFrom !== null ? formatUsd(imageFrom) : '—' }}</span>
            <span class="pc-unit">/ image job</span>
          </div>
          <ul class="pc-list">
            <li><Check :size="14" /> {{ imageModelsCount }} image model{{ imageModelsCount === 1 ? '' : 's' }} in catalog</li>
            <li><Check :size="14" /> Sizes from standard to high-resolution</li>
            <li><Check :size="14" /> Save results straight into projects</li>
            <li><Check :size="14" /> Optional reference image input</li>
          </ul>
          <router-link :to="auth.isAuthenticated ? '/app/create/image' : '/register'" class="btn btn-ghost pc-btn">
            Start creating images
          </router-link>
        </div>
        <div class="price-card featured">
          <div class="pc-ribbon">Most used</div>
          <div class="pc-name">Video generation</div>
          <div class="pc-price">
            <span class="pc-amount display">{{ videoFrom !== null ? formatUsd(videoFrom) : '—' }}</span>
            <span class="pc-unit">/ video job</span>
          </div>
          <ul class="pc-list">
            <li><Check :size="14" /> {{ videoModelsCount }} video model{{ videoModelsCount === 1 ? '' : 's' }} in catalog</li>
            <li><Check :size="14" /> Price scales with duration &amp; resolution</li>
            <li><Check :size="14" /> Async rendering with live status</li>
            <li><Check :size="14" /> MP4 output ready to download</li>
          </ul>
          <router-link :to="auth.isAuthenticated ? '/app/create/video' : '/register'" class="btn btn-primary pc-btn">
            Start creating video
          </router-link>
        </div>
        <div class="price-card">
          <div class="pc-name">Developer API</div>
          <div class="pc-price">
            <span class="pc-amount pc-amount-text display">Same rates</span>
            <span class="pc-unit">via API keys</span>
          </div>
          <ul class="pc-list">
            <li><Check :size="14" /> REST API with API key authentication</li>
            <li><Check :size="14" /> Per-key model allowlists &amp; spend limits</li>
            <li><Check :size="14" /> Shared wallet with your studio balance</li>
            <li><Check :size="14" /> Idempotent task submission</li>
          </ul>
          <router-link :to="auth.isAuthenticated ? '/app/docs/api' : '/register'" class="btn btn-ghost pc-btn">
            Explore the API
          </router-link>
        </div>
      </div>
      <p class="pricing-note">
        Prices shown are base prices from the live catalog; final task price may include parameter adjustments shown
        before you submit. Credits are granted by the platform team.
      </p>
    </section>

    <!-- CTA -->
    <section class="cta-band">
      <div class="cta-inner crop-marks">
        <div class="eyebrow">Open the darkroom</div>
        <h2 class="cta-title display">Your next great frame<br />is one prompt away.</h2>
        <p>Create an account, get credits from the platform team, and start rendering in minutes.</p>
        <div class="hero-cta center">
          <router-link :to="auth.isAuthenticated ? '/app' : '/register'" class="btn btn-primary btn-lg">
            {{ auth.isAuthenticated ? 'Open studio' : 'Get started' }} <ArrowRight :size="16" />
          </router-link>
          <router-link v-if="!auth.isAuthenticated" to="/login" class="btn btn-ghost btn-lg">Sign in</router-link>
        </div>
      </div>
    </section>

    <footer class="footer">
      <div class="footer-inner">
        <div class="footer-brand">
          <BrandMark :size="22" />
          <strong>{{ platformName }}</strong>
          <span>Image &amp; video studio.</span>
        </div>
        <div class="footer-links">
          <a href="#models">Models</a>
          <a href="#pricing">Pricing</a>
          <router-link to="/login">Sign in</router-link>
          <router-link to="/register">Create account</router-link>
        </div>
        <div class="footer-copy">© {{ year }} {{ platformName }} · USD</div>
      </div>
    </footer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import {
  ArrowRight,
  ArrowUpRight,
  Check,
  Image as ImageIcon,
  Clapperboard,
  TriangleAlert,
  Unplug,
  PackageOpen,
} from 'lucide-vue-next'
import BrandMark from '@/components/BrandMark.vue'
import { publicApi } from '@/api'
import { errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { formatUsd } from '@/utils/money'
import type { Model, ModelVersion, PublicConfig } from '@/types'

import { orbit } from '@/utils/examples'

const kinds = ['image', 'video'] as const
const mode = ref<typeof kinds[number]>('image')
const auth = useAuthStore()
const config = ref<PublicConfig | null>(null)
const models = ref<Model[]>([])
const loading = ref(true)
const error = ref('')
const activeModality = ref('all')
const year = new Date().getFullYear()

const platformName = computed(() => config.value?.platform_name || 'MLRun AI')

const allVersions = computed<{ model: Model; version: ModelVersion }[]>(() => {
  const out: { model: Model; version: ModelVersion }[] = []
  for (const m of models.value) for (const v of m.versions || []) out.push({ model: m, version: v })
  return out
})

const modalities = computed(() => {
  const set = new Set<string>()
  for (const m of models.value) if (m.modality) set.add(m.modality)
  return Array.from(set).sort((a, b) => (a === 'image' ? -1 : b === 'image' ? 1 : a.localeCompare(b)))
})

const filteredModels = computed(() => {
  if (activeModality.value === 'all') return models.value
  return models.value.filter((m) => m.modality === activeModality.value)
})

const groupedFiltered = computed(() => {
  const order = ['image', 'video']
  const groups = new Map<string, Model[]>()
  for (const m of filteredModels.value) {
    const k = m.modality || 'other'
    if (!groups.has(k)) groups.set(k, [])
    groups.get(k)!.push(m)
  }
  return Array.from(groups.entries())
    .sort((a, b) => {
      const ia = order.indexOf(a[0])
      const ib = order.indexOf(b[0])
      return (ia === -1 ? 99 : ia) - (ib === -1 ? 99 : ib) || a[0].localeCompare(b[0])
    })
    .map(([modality, list]) => ({ modality, models: list }))
})

function countByModality(m: string) {
  return models.value.filter((x) => x.modality === m).length
}

function modalityLabel(m: string) {
  if (m === 'image') return 'Image'
  if (m === 'video') return 'Video'
  return m ? m.charAt(0).toUpperCase() + m.slice(1) : 'Other'
}

function anyAvailable(m: Model) {
  return (m.versions || []).some((v) => v.available)
}

function minPrice(m: Model): number {
  const available = (m.versions || []).filter((v) => v.available)
  const pool = available.length ? available : m.versions || []
  if (!pool.length) return 0
  return Math.min(...pool.map((v) => Number(v.base_price_micros) || 0))
}

const imageFrom = computed(() => {
  const prices = allVersions.value.filter((x) => x.model.modality === 'image').map((x) => Number(x.version.base_price_micros) || 0)
  return prices.length ? Math.min(...prices) : null
})
const videoFrom = computed(() => {
  const prices = allVersions.value.filter((x) => x.model.modality === 'video').map((x) => Number(x.version.base_price_micros) || 0)
  return prices.length ? Math.min(...prices) : null
})
const lowestPrice = computed(() => {
  const prices = allVersions.value.map((x) => Number(x.version.base_price_micros) || 0)
  return prices.length ? Math.min(...prices) : null
})
const imageModelsCount = computed(() => models.value.filter((m) => m.modality === 'image').length)
const videoModelsCount = computed(() => models.value.filter((m) => m.modality === 'video').length)

async function load() {
  loading.value = true
  error.value = ''
  const results = await Promise.allSettled([publicApi.config(), publicApi.models()])
  const [cfgRes, modelsRes] = results
  if (cfgRes.status === 'fulfilled') config.value = cfgRes.value
  if (modelsRes.status === 'fulfilled') {
    models.value = modelsRes.value?.items || []
  } else {
    error.value = errorMessage(modelsRes.reason)
  }
  if (cfgRes.status === 'rejected' && modelsRes.status === 'fulfilled') {
    error.value = ''
  }
  loading.value = false
}

onMounted(load)
</script>

<style scoped>
.landing {
  min-height: 100vh;
  color: var(--text-1);
  overflow-x: clip;
  background: var(--bg-1);
}

/* ---------- Buttons ---------- */
.btn {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 38px;
  padding: 0 16px;
  border-radius: var(--radius-sm);
  font-family: var(--font-sans);
  font-size: 13.5px;
  font-weight: 550;
  letter-spacing: -0.005em;
  border: 1px solid transparent;
  cursor: pointer;
  transition: background 0.15s ease, border-color 0.15s ease, color 0.15s ease, transform 0.15s ease;
  white-space: nowrap;
}
.btn:active {
  transform: translateY(1px);
}
.btn-primary {
  background: var(--accent);
  border-color: var(--accent);
  color: var(--accent-ink);
}
.btn-primary:hover {
  background: var(--accent-hi);
  border-color: var(--accent-hi);
  color: var(--accent-ink);
}
.btn-ghost {
  background: transparent;
  border-color: var(--border-2);
  color: var(--text-1);
}
.btn-ghost:hover {
  border-color: var(--border-strong);
  background: rgba(243, 239, 228, 0.05);
  color: var(--text-1);
}
.btn-lg {
  height: 46px;
  padding: 0 22px;
  font-size: 14.5px;
}

/* ---------- Nav ---------- */
.nav {
  position: sticky;
  top: 0;
  z-index: 60;
  background: rgba(17, 16, 14, 0.88);
  backdrop-filter: blur(14px);
  -webkit-backdrop-filter: blur(14px);
  border-bottom: 1px solid var(--border-1);
}
.nav-inner {
  max-width: 1240px;
  margin: 0 auto;
  padding: 0 36px;
  height: 66px;
  display: flex;
  align-items: center;
  gap: 36px;
}
.brand {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  color: var(--text-1);
}
.brand-name {
  font-family: var(--font-display);
  font-size: 23px;
  letter-spacing: -0.01em;
  line-height: 1;
  padding-bottom: 2px;
}
.nav-links {
  display: flex;
  gap: 28px;
  font-size: 13.5px;
  font-weight: 500;
}
.nav-links a {
  color: var(--text-2);
  position: relative;
  padding: 4px 0;
}
.nav-links a::after {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  bottom: -2px;
  height: 1px;
  background: var(--accent);
  transform: scaleX(0);
  transform-origin: left;
  transition: transform 0.2s ease;
}
.nav-links a:hover {
  color: var(--text-1);
}
.nav-links a:hover::after {
  transform: scaleX(1);
}
.nav-actions {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 18px;
}
.nav-signin {
  color: var(--text-2);
  font-weight: 500;
  font-size: 13.5px;
}
.nav-signin:hover {
  color: var(--text-1);
}

/* ---------- Announcement ---------- */
.announce-wrap {
  max-width: 1240px;
  margin: 16px auto 0;
  padding: 0 36px;
}
.announce {
  display: flex;
  align-items: baseline;
  gap: 14px;
  padding: 10px 0;
  border-top: 1px solid var(--border-1);
  border-bottom: 1px solid var(--border-1);
  font-size: 13px;
  color: var(--text-2);
}
.announce-tag {
  font-family: var(--font-mono);
  font-size: 10px;
  letter-spacing: 0.16em;
  text-transform: uppercase;
  color: var(--accent);
  flex-shrink: 0;
}
.announce-text {
  white-space: pre-wrap;
  word-break: break-word;
}

/* ---------- Hero ---------- */
.hero {
  max-width: 1240px;
  margin: 0 auto;
  padding: 56px 36px 64px;
}
.hero-inner {
  display: grid;
  grid-template-columns: minmax(0, 0.96fr) minmax(0, 1.04fr);
  gap: 72px;
  align-items: center;
}
.hero-eyebrow {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 26px;
}
.hero-eyebrow::before {
  content: '';
  width: 24px;
  height: 1px;
  background: var(--accent);
}
.hero-title {
  font-size: clamp(60px, 7.6vw, 106px);
  color: var(--ivory);
  margin-left: -3px;
}
.hero-title em {
  color: var(--accent-hi);
  font-style: italic;
}
.hero-sub {
  margin-top: 28px;
  max-width: 470px;
  color: var(--text-2);
  font-size: 16px;
  line-height: 1.68;
}
.hero-cta {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  margin-top: 34px;
}
.hero-cta.center {
  justify-content: center;
}
.hero-stats {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 0;
  margin: 36px 0 0;
  border-top: 1px solid var(--border-1);
  max-width: 560px;
}
.stat {
  padding: 16px 16px 0 0;
}
.stat + .stat {
  padding-left: 18px;
  border-left: 1px solid var(--border-1);
}
.stat dt {
  font-family: var(--font-mono);
  font-size: 9.5px;
  letter-spacing: 0.16em;
  text-transform: uppercase;
  color: var(--text-3);
}
.stat dd {
  margin: 6px 0 0;
  font-family: var(--font-mono);
  font-size: clamp(15px, 1.5vw, 20px);
  font-weight: 500;
  letter-spacing: -0.02em;
  color: var(--text-1);
  font-variant-numeric: tabular-nums;
}

.showcase {
  isolation: isolate;
  position: relative;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  align-items: flex-start;
  aspect-ratio: 1;
  width: 100%;
  min-height: 440px;
  padding: clamp(18px, 2vw, 30px);
  overflow: hidden;
  border-radius: 20px;
  background: var(--bg-3);
}
.showcase img, .showcase::after {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
  z-index: -2;
}
.showcase::after {
  content: '';
  z-index: -1;
  background: linear-gradient(transparent 42%, rgba(5,7,9,.65) 72%, #07090b 100%);
  box-shadow: inset 0 0 0 1px #ffffff20;
  border-radius: inherit;
}
.mode {
  display: flex;
  padding: 4px;
  background: #101010ad;
  backdrop-filter: blur(16px);
  border: 1px solid #ffffff35;
  border-radius: 30px;
}
.mode button, .remix {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  color: white;
  font: 550 14px var(--font-sans);
  min-height: 36px;
}
.mode button {
  border: none;
  background: transparent;
  padding: 0 15px;
  border-radius: inherit;
  cursor: pointer;
}
.mode button:hover { background: #ffffff20; }
.mode button[aria-pressed=true] { background: var(--ivory); color: var(--bg-0); }
.caption p {
  margin: 8px 0;
  color: white;
  font-size: 16px;
  line-height: 1.45;
  max-width: 440px;
  text-shadow: 0 1px 6px #000;
}
.caption .eyebrow, .remix { color: var(--accent-hi); }
.remix:hover { color: white; }
.section { scroll-margin-top: 66px; }

/* ---------- Error strip ---------- */
.api-error-wrap {
  max-width: 1240px;
  margin: 0 auto 8px;
  padding: 0 36px;
}
.api-error {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 16px;
  border: 1px solid rgba(227, 178, 100, 0.3);
  background: rgba(227, 178, 100, 0.06);
  color: var(--text-2);
  font-size: 13px;
}
.api-error svg {
  color: var(--warning);
  flex-shrink: 0;
}
.api-error strong {
  color: var(--text-1);
  margin-right: 4px;
}
.api-error .link-btn {
  margin-left: auto;
}
.link-btn {
  background: transparent;
  border: none;
  border-bottom: 1px solid currentColor;
  padding: 0 0 1px;
  color: var(--accent-hi);
  font-family: var(--font-sans);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
}

/* ---------- Sections ---------- */
.section {
  max-width: 1240px;
  margin: 0 auto;
  padding: 78px 36px;
  border-top: 1px solid var(--border-1);
}
.section-head {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 32px;
  margin-bottom: 40px;
  flex-wrap: wrap;
}
.section-lead {
  max-width: 620px;
}
.section-h2 {
  font-size: clamp(34px, 4vw, 52px);
  color: var(--ivory);
  margin-top: 16px;
}
.section-p {
  margin-top: 16px;
  color: var(--text-2);
  font-size: 14.5px;
  line-height: 1.65;
  max-width: 540px;
}
.modality-tabs {
  display: inline-flex;
  border: 1px solid var(--border-2);
  border-radius: var(--radius-sm);
  overflow: hidden;
}
.mod-tab {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 34px;
  padding: 0 14px;
  background: transparent;
  border: none;
  color: var(--text-2);
  font-family: var(--font-mono);
  font-size: 11px;
  letter-spacing: 0.1em;
  text-transform: uppercase;
  cursor: pointer;
  transition: background 0.14s ease, color 0.14s ease;
}
.mod-tab + .mod-tab {
  border-left: 1px solid var(--border-2);
}
.mod-tab:hover {
  color: var(--text-1);
}
.mod-tab.active {
  background: var(--accent);
  color: var(--accent-ink);
}
.mod-count {
  opacity: 0.65;
}

.model-group + .model-group {
  margin-top: 44px;
}
.group-label {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 16px;
  font-family: var(--font-mono);
  font-size: 10.5px;
  letter-spacing: 0.14em;
  text-transform: uppercase;
  color: var(--text-3);
}
.group-label svg {
  color: var(--accent);
}
.group-rule {
  flex: 1;
  height: 1px;
  background: var(--border-1);
}
.model-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
  gap: 16px;
}
.model-card {
  display: flex;
  flex-direction: column;
  padding: 22px 22px 18px;
  background: var(--bg-2);
  border: 1px solid var(--border-1);
  border-radius: var(--radius-md);
  transition: border-color 0.18s ease, background 0.18s ease;
}
.model-card:hover {
  border-color: var(--border-strong);
  background: var(--bg-3);
}
.skeleton-card .skeleton {
  display: block;
}
.mc-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}
.mc-vendor {
  font-family: var(--font-mono);
  font-size: 10px;
  letter-spacing: 0.14em;
  text-transform: uppercase;
  color: var(--text-3);
}
.mc-live,
.mc-offline {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-family: var(--font-mono);
  font-size: 9.5px;
  letter-spacing: 0.1em;
  text-transform: uppercase;
}
.mc-live {
  color: var(--success);
}
.mc-offline {
  color: var(--text-4);
}
.live-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--success);
}
.mc-name {
  margin-top: 14px;
  font-size: 20px;
  font-weight: 600;
  letter-spacing: -0.025em;
  color: var(--text-1);
}
.mc-desc {
  margin-top: 8px;
  font-size: 13px;
  line-height: 1.6;
  color: var(--text-3);
  min-height: 41px;
}
.mc-versions {
  margin-top: 18px;
  border-top: 1px solid var(--border-1);
}
.mc-version {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 0;
  border-bottom: 1px solid var(--border-1);
}
.mc-v-main {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.mc-v-label {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-1);
}
.mc-v-tag {
  font-family: var(--font-mono);
  font-size: 9.5px;
  letter-spacing: 0.1em;
  text-transform: uppercase;
  color: var(--text-4);
}
.mc-v-tag.ok {
  color: var(--success);
}
.mc-price {
  font-family: var(--font-mono);
  font-size: 13px;
  color: var(--text-1);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}
.mc-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 16px;
  padding-top: 2px;
}
.mc-from {
  font-size: 12.5px;
  color: var(--text-3);
}
.mc-from strong {
  font-family: var(--font-mono);
  font-weight: 500;
  color: var(--text-1);
  margin-left: 4px;
}
.mc-link {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 13px;
  font-weight: 550;
  color: var(--accent-hi);
}
.mc-link:hover {
  color: var(--text-1);
}
.models-fallback {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 10px;
  padding: 56px 20px;
  border: 1px dashed var(--border-2);
  color: var(--text-3);
}
.models-fallback h3 {
  font-size: 26px;
  color: var(--ivory);
}
.models-fallback p {
  font-size: 13.5px;
  max-width: 420px;
  margin-bottom: 10px;
}

/* ---------- How it works ---------- */
.how .steps {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 0;
  margin-top: 44px;
  border-top: 1px solid var(--border-2);
}
.step-card {
  padding: 30px 32px 8px 0;
}
.step-card + .step-card {
  padding-left: 32px;
  border-left: 1px solid var(--border-1);
}
.step-num {
  font-size: 56px;
  color: var(--accent);
  line-height: 1;
}
.step-card h3 {
  margin-top: 22px;
  font-size: 18px;
  font-weight: 600;
}
.step-card p {
  margin-top: 10px;
  font-size: 14px;
  line-height: 1.65;
  color: var(--text-2);
  max-width: 330px;
}

/* ---------- Pricing ---------- */
.price-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 16px;
  margin-top: 40px;
  align-items: stretch;
}
.price-card {
  position: relative;
  display: flex;
  flex-direction: column;
  padding: 28px 26px 26px;
  background: var(--bg-2);
  border: 1px solid var(--border-1);
  border-radius: var(--radius-md);
}
.price-card.featured {
  border-color: rgba(230, 162, 60, 0.45);
  background: linear-gradient(180deg, rgba(230, 162, 60, 0.06), transparent 42%), var(--bg-2);
}
.pc-ribbon {
  position: absolute;
  top: -1px;
  right: -1px;
  padding: 5px 11px;
  background: var(--accent);
  color: var(--accent-ink);
  font-family: var(--font-mono);
  font-size: 9.5px;
  letter-spacing: 0.14em;
  text-transform: uppercase;
}
.pc-name {
  font-family: var(--font-mono);
  font-size: 10.5px;
  letter-spacing: 0.16em;
  text-transform: uppercase;
  color: var(--text-3);
}
.pc-price {
  display: flex;
  align-items: baseline;
  gap: 8px;
  margin-top: 18px;
  padding-bottom: 20px;
  border-bottom: 1px solid var(--border-1);
}
.pc-amount {
  font-size: 48px;
  color: var(--ivory);
  line-height: 1;
}
.pc-amount-text {
  font-size: 38px;
}
.pc-unit {
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--text-3);
}
.pc-list {
  list-style: none;
  margin: 20px 0 28px;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 11px;
  flex: 1;
}
.pc-list li {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  font-size: 13.5px;
  color: var(--text-2);
  line-height: 1.5;
}
.pc-list svg {
  color: var(--accent);
  flex-shrink: 0;
  margin-top: 3px;
}
.pc-btn {
  justify-content: center;
  width: 100%;
}
.pricing-note {
  margin-top: 20px;
  font-size: 12.5px;
  color: var(--text-3);
  max-width: 640px;
}

/* ---------- CTA ---------- */
.cta-band {
  border-top: 1px solid var(--border-1);
  background: var(--bg-0);
}
.cta-inner {
  max-width: 860px;
  margin: 0 auto;
  padding: 96px 36px 104px;
  text-align: center;
}
.cta-title {
  margin-top: 18px;
  font-size: clamp(42px, 5.6vw, 72px);
  color: var(--ivory);
}
.cta-inner p {
  margin: 22px auto 0;
  color: var(--text-2);
  font-size: 15px;
  max-width: 440px;
}

/* ---------- Footer ---------- */
.footer {
  border-top: 1px solid var(--border-1);
  background: var(--bg-0);
}
.footer-inner {
  max-width: 1240px;
  margin: 0 auto;
  padding: 28px 36px;
  display: flex;
  align-items: center;
  gap: 28px;
  flex-wrap: wrap;
}
.footer-brand {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  color: var(--text-2);
  font-size: 13px;
}
.footer-brand strong {
  font-family: var(--font-display);
  font-weight: 400;
  font-size: 18px;
  color: var(--text-1);
}
.footer-links {
  display: flex;
  gap: 22px;
  margin-left: auto;
  font-size: 13px;
}
.footer-links a {
  color: var(--text-3);
}
.footer-links a:hover {
  color: var(--text-1);
}
.footer-copy {
  font-family: var(--font-mono);
  font-size: 10.5px;
  letter-spacing: 0.06em;
  color: var(--text-4);
}

/* ---------- Responsive ---------- */
@media (max-width: 1020px) {
  .hero-inner { gap: 30px; }
  .stat + .stat { padding-left: 8px; }
  .stat { padding-right: 4px; }
  .price-grid {
    grid-template-columns: 1fr;
  }
  .how .steps {
    grid-template-columns: 1fr;
  }
  .step-card,
  .step-card + .step-card {
    padding: 26px 0 26px;
    border-left: none;
    border-bottom: 1px solid var(--border-1);
  }
  .step-card p {
    max-width: 480px;
  }
}
@media (max-width: 760px) {
  .nav-inner,
  .announce-wrap,
  .hero,
  .section,
  .api-error-wrap,
  .cta-inner,
  .footer-inner {
    padding-left: 20px;
    padding-right: 20px;
  }
  .nav-links {
    display: none;
  }
  .hero {
    padding-top: 52px;
    padding-bottom: 60px;
  }
  .hero-inner { grid-template-columns: minmax(0, 1fr); }
  .hero-title { font-size: clamp(58px, 15vw, 86px); }
  .hero-stats { display: none; }
  .hero-eyebrow { margin-bottom: 18px; }
  .hero-sub, .hero-cta { margin-top: 20px; }
  .showcase { min-height: 405px; }
  .caption p { font-size: 14px; }
  .nav-inner, .nav-actions { gap: 10px; }
  .btn, .btn-lg { padding-inline: 12px; }
  .section-head { flex-direction: column; align-items: flex-start; gap: 18px; }
  .section {
    padding-top: 56px;
    padding-bottom: 56px;
  }
  .footer-links {
    margin-left: 0;
  }
}
</style>
