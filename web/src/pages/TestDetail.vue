<script setup>
import TestView from '../components/test/TestView.vue'
defineProps({ id: String })
</script>

<template><TestView :id="id" /></template>
