import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '@/stores/auth'

const routes = [
  { path: '/login', name: 'login', component: () => import('@/pages/LoginPage.vue'), meta: { public: true } },
  {
    path: '/',
    component: () => import('@/layouts/ShellLayout.vue'),
    children: [
      { path: '', name: 'home', component: () => import('@/pages/HomePage.vue') },
      { path: 'candidates', name: 'candidates', component: () => import('@/pages/CandidatesPage.vue'), meta: { permission: 'candidates.read' } },
      { path: 'candidates/:id', name: 'candidate-detail', component: () => import('@/pages/CandidateDetailPage.vue'), meta: { permission: 'candidates.read' } },
      { path: 'positions', name: 'positions', component: () => import('@/pages/PositionsPage.vue'), meta: { permission: 'positions.read' } },
      { path: 'positions/:id', name: 'position-detail', component: () => import('@/pages/PositionDetailPage.vue'), meta: { permission: 'positions.read' } },
      { path: 'parties', name: 'parties', component: () => import('@/pages/PartiesPage.vue'), meta: { permission: 'parties.read' } },
      { path: 'qualifications', name: 'qualifications', component: () => import('@/pages/QualificationsPage.vue'), meta: { permission: 'qualifications.read' } },
      { path: 'purchases', name: 'purchases', component: () => import('@/pages/PurchasesPage.vue'), meta: { permission: 'purchases.read' } },
      { path: 'cases', name: 'cases', component: () => import('@/pages/CasesPage.vue'), meta: { permission: 'cases.read' } },
      { path: 'cases/:id', name: 'case-detail', component: () => import('@/pages/CaseDetailPage.vue'), meta: { permission: 'cases.read' } },
      { path: 'audit', name: 'audit', component: () => import('@/pages/AuditPage.vue'), meta: { permission: 'audit.read' } },
      { path: 'admin', name: 'admin', component: () => import('@/pages/AdminPage.vue'), meta: { permission: 'users.read' } }
    ]
  },
  { path: '/:pathMatch(.*)*', name: 'not-found', component: () => import('@/pages/NotFoundPage.vue') }
]

const router = createRouter({ history: createWebHistory(), routes })

router.beforeEach((to) => {
  const auth = useAuthStore()
  if (to.meta.public) {
    if (auth.isAuthenticated && to.name === 'login') return { name: 'home' }
    return true
  }
  if (!auth.isAuthenticated) {
    return { name: 'login', query: { redirect: to.fullPath } }
  }
  if (to.meta.permission && !auth.can(to.meta.permission)) {
    return { name: 'home' }
  }
  return true
})

export default router
