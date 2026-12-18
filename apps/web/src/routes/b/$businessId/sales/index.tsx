import { createFileRoute, redirect } from '@tanstack/react-router'

// /sales opens the invoice list.
export const Route = createFileRoute('/b/$businessId/sales/')({
  beforeLoad: ({ params }) => {
    throw redirect({ to: '/b/$businessId/sales/invoices', params })
  },
})
