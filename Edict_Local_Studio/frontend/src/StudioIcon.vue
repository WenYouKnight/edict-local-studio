<script setup lang="ts">
const paths = {
  "home": "M3 9 12 2l9 7v12h-6v-8H9v8H3Z",
  "board": "M3 4h18v16H3z M9 4v16m6-16v16",
  "file": "M5 3h10l4 4v14H5z M14 3v5h5M9 12h6m-6 4h5",
  "ticket": "M3 6h18v4a2 2 0 0 0 0 4v4H3v-4a2 2 0 0 0 0-4ZM15 6v2m0 3v2m0 3v2",
  "log": "M14 5 4 15l-1 5 5-1L20 7l-4-4-2 2 4 4M13 20h8",
  "flow": "M9 4h6v5H9zM12 9v4m-7 3v-3h14v3M2 16h6v5H2zm14 0h6v5h-6z",
  "test": "M20 12a8 8 0 1 1-6-8M8 11l4 4 9-10",
  "spark": "M10 3c0 6-3 9-8 9 5 0 8 3 8 9 0-6 3-9 8-9-5 0-8-3-8-9ZM19 2v6m-3-3h6",
  "report": "M4 4v16h17M9 15v-4m5 4V5m5 10V8",
  "settings": "M4 7h7m4 0h5M4 17h3m4 0h9M15 7a2 2 0 1 0-4 0 2 2 0 1 0 4 0M11 17a2 2 0 1 0-4 0 2 2 0 1 0 4 0",
  "folder": "M3 6h7l2 2h9v12H3zM3 11h18",
  "clip": "M9 14l7-7a2 2 0 0 1 3 3L9 20a4 4 0 0 1-6-6L14 3a6 6 0 0 1 8 8L12 21",
  "list": "M4 6h1m4 0h11M4 12h1m4 0h11M4 18h1m4 0h11",
  "refresh": "M20 10a8 8 0 1 0-1 7M20 4v6h-6"
}
defineProps<{name:keyof typeof paths}>()
</script>
<template>
 <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path :d="paths[name]"/></svg>
</template>
