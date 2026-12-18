import { createFileRoute, redirect } from '@tanstack/react-router'

// Pembelian opens on the bills list.
export const Route = createFileRoute('/b/$businessId/purchases/')({
  beforeLoad: ({ params }) => {
    throw redirect({ to: '/b/$businessId/purchases/bills', params })
  },
})
