<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowLeft, House } from '@element-plus/icons-vue'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const router = useRouter()

const homeTarget = computed(() => (auth.isAuthenticated ? '/' : '/login'))
const homeLabel = computed(() => (auth.isAuthenticated ? 'Back to dashboard' : 'Go to sign in'))
</script>

<template>
  <div class="notfound-page">
    <div class="notfound-card">
      <div class="notfound-code">404</div>
      <h1 class="notfound-title">Page not found</h1>
      <p class="notfound-text">
        The page you are looking for does not exist, was moved, or you may not have access to it. Check the address, or
        head back to familiar ground.
      </p>
      <div class="notfound-actions">
        <el-button :icon="ArrowLeft" @click="router.back()">Go back</el-button>
        <el-button type="primary" :icon="House" @click="router.replace(homeTarget)">{{ homeLabel }}</el-button>
      </div>
    </div>
  </div>
</template>
