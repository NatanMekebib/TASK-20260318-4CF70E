<script setup>
import { onMounted } from 'vue'
import { RouterView } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import FeedbackHost from '@/components/FeedbackHost.vue'

const auth = useAuthStore()

onMounted(async () => {
  await auth.hydrate()
})
</script>

<template>
  <RouterView />
  <FeedbackHost />
</template>
