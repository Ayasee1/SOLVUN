import { createFileRoute } from '@tanstack/react-router'
import { PaymentFeeSettings } from '@/features/settings/payment-fees'

export const Route = createFileRoute('/_authenticated/settings/payment-fees')({
  component: PaymentFeeSettings,
})
