<script setup>
defineProps({ title: String, subtitle: String })
</script>

<template>
  <header class="page-header">
    <div>
      <h2>{{ title }}</h2>
      <p v-if="subtitle" class="muted small">{{ subtitle }}</p>
    </div>
    <div class="hstack">
      <slot name="actions" />
    </div>
  </header>
</template>

<style scoped>
.page-header { display: flex; justify-content: space-between; align-items: flex-end; margin-bottom: 1.25rem; }
.page-header h2 { margin: 0; }
</style>
