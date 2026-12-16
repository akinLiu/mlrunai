<template>
  <div class="nf-page">
    <div class="nf-card crop-marks">
      <div class="nf-code display">404</div>
      <div class="eyebrow">Frame not found</div>
      <h1 class="display">This page drifted off the canvas.</h1>
      <p class="nf-sub">
        The page you're looking for doesn't exist, was moved, or the link is incomplete. Head back to familiar ground.
      </p>
      <div class="nf-actions">
        <router-link to="/" class="btn btn-ghost">
          <House :size="15" /> Back to home
        </router-link>
        <router-link to="/app" class="btn btn-primary">
          <LayoutGrid :size="15" /> Open dashboard
        </router-link>
      </div>
      <div class="nf-links">
        <router-link to="/app/create/image">Image Studio</router-link>
        <span class="sep">/</span>
        <router-link to="/app/create/video">Video Studio</router-link>
        <span class="sep">/</span>
        <router-link to="/app/docs/api">API Reference</router-link>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { House, LayoutGrid } from 'lucide-vue-next'
</script>

<style scoped>
.nf-page {
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: 32px 20px;
  background: var(--bg-0);
}
.nf-card {
  width: 100%;
  max-width: 560px;
  padding: 48px 40px 36px;
  text-align: center;
}
.nf-code {
  font-size: clamp(84px, 16vw, 132px);
  color: var(--accent);
  line-height: 0.9;
  margin-bottom: 18px;
}
.nf-card h1 {
  font-size: 32px;
  color: var(--ivory);
  margin-top: 12px;
}
.nf-sub {
  font-size: 14px;
  color: var(--text-2);
  line-height: 1.65;
  max-width: 400px;
  margin: 12px auto 28px;
}
.nf-actions {
  display: flex;
  justify-content: center;
  gap: 10px;
  flex-wrap: wrap;
}
.nf-actions .btn {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 38px;
  padding: 0 16px;
  border-radius: 4px;
  font-size: 13.5px;
  font-weight: 550;
  border: 1px solid transparent;
}
.nf-actions .btn-primary {
  background: var(--accent);
  color: var(--accent-ink);
}
.nf-actions .btn-ghost {
  border-color: var(--border-2);
  color: var(--text-1);
}
.nf-links {
  margin-top: 32px;
  padding-top: 18px;
  border-top: 1px solid var(--border-1);
  font-family: var(--font-mono);
  font-size: 11px;
  letter-spacing: 0.06em;
  color: var(--text-4);
  display: flex;
  justify-content: center;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.nf-links a {
  color: var(--text-2);
}
.nf-links a:hover {
  color: var(--accent-hi);
}
.sep {
  color: var(--text-4);
}
@media (max-width: 520px) {
  .nf-card {
    padding: 36px 20px 28px;
  }
}
</style>
