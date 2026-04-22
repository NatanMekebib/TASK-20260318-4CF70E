<script setup>
defineProps({
  offset: { type: Number, default: 0 },
  limit: { type: Number, default: 25 },
  count: { type: Number, default: 0 }
})
defineEmits(['prev', 'next'])
</script>

<template>
  <div class="pager">
    <span class="muted small">Showing {{ offset + (count === 0 ? 0 : 1) }}–{{ offset + count }}</span>
    <div class="hstack">
      <button class="btn secondary" :disabled="offset === 0" @click="$emit('prev')">Previous</button>
      <button class="btn secondary" :disabled="count < limit" @click="$emit('next')">Next</button>
    </div>
  </div>
</template>

<style scoped>
.pager { display: flex; justify-content: space-between; align-items: center; margin-top: 1rem; }
</style>
