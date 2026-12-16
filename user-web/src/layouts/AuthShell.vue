<template>
  <div class="auth-shell">
    <aside class="auth-aside">
      <router-link to="/" class="aside-brand">
        <BrandMark :size="28" />
        <span class="brand-name">{{ brandName }}</span>
      </router-link>

      <div class="aside-body">
        <div class="aside-kicker">{{ kicker }}</div>
        <h1 class="aside-title display">{{ headline }}</h1>
        <p class="aside-text">{{ sub }}</p>

      </div>

      <router-link to="/" class="aside-back">
        <ArrowLeft :size="15" />
        Back to home
      </router-link>
    </aside>

    <main class="auth-main">
      <div class="auth-mobile-brand">
        <router-link to="/" class="aside-brand">
          <BrandMark :size="26" />
          <span class="brand-name">{{ brandName }}</span>
        </router-link>
      </div>
      <div class="auth-card fade-up">
        <slot />
      </div>
      <div class="auth-foot">© {{ year }} {{ brandName }} · All prices in USD</div>
    </main>
  </div>
</template>

<script setup lang="ts">
import { ArrowLeft } from 'lucide-vue-next'
import BrandMark from '@/components/BrandMark.vue'

withDefaults(
  defineProps<{
    kicker?: string
    headline?: string
    sub?: string
  }>(),
  {
    kicker: 'The studio',
    headline: 'Where ideas become images and motion.',
    sub: 'Sign in to your studio to generate, organize and ship visuals with the best generative models.',
  },
)

const brandName = 'MLRun AI'
const year = new Date().getFullYear()
</script>

<style scoped>
.auth-shell {
  min-height: 100vh;
  display: grid;
  grid-template-columns: minmax(400px, 47%) 1fr;
  background: var(--bg-1);
}
.auth-aside {
  position: relative;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  padding: 34px 46px 30px;
  background: linear-gradient(#09090999, transparent 24%, #0b0b0b30 42%, #090909ef 84%), url(/orbit.jpg) center / cover;
  border-right: 1px solid var(--border-1);
}
.aside-brand {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 10px;
  color: var(--text-1);
  align-self: flex-start;
}
.brand-name {
  font-family: var(--font-display);
  font-weight: 400;
  font-size: 22px;
  letter-spacing: -0.01em;
}
.aside-body {
  position: relative;
  flex: 1;
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
  padding: 40px 0 56px;
  max-width: 480px;
}
.aside-kicker {
  font-family: var(--font-mono);
  font-size: 11px;
  letter-spacing: 0.16em;
  text-transform: uppercase;
  color: var(--accent);
  margin-bottom: 20px;
}
.aside-kicker::before {
  content: '';
  display: inline-block;
  width: 22px;
  height: 1px;
  background: var(--accent);
  vertical-align: middle;
  margin-right: 10px;
}
.aside-title {
  font-size: clamp(38px, 4.2vw, 58px);
  color: var(--ivory);
}
.aside-text {
  margin-top: 20px;
  color: var(--text-2);
  font-size: 15px;
  line-height: 1.65;
  max-width: 400px;
}
.aside-back {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  color: var(--text-3);
  font-size: 13px;
  font-weight: 500;
  align-self: flex-start;
}
.aside-back:hover {
  color: var(--text-1);
}
.auth-main {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 40px 28px;
  position: relative;
}
.auth-mobile-brand {
  display: none;
  margin-bottom: 28px;
}
.auth-card {
  width: 100%;
  max-width: 400px;
}
.auth-foot {
  position: absolute;
  bottom: 24px;
  font-family: var(--font-mono);
  font-size: 10.5px;
  letter-spacing: 0.06em;
  color: var(--text-4);
}
@media (max-width: 900px) {
  .auth-shell {
    grid-template-columns: 1fr;
  }
  .auth-aside {
    display: none;
  }
  .auth-mobile-brand {
    display: block;
  }
  .auth-main {
    justify-content: flex-start;
    padding: 28px 20px 72px;
  }
  .auth-foot {
    position: static;
    margin-top: 32px;
  }
}
</style>
