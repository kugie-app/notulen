import { expect, test } from '@playwright/test'

test('the marketing site can fill in email and company', async ({ page }) => {
  await page.goto('/sign-up?email=sari%2Btoko%40maju.id&company=PT%20Maju%20%26%20Co&redirect=%2Fportfolio')
  await expect(page.getByLabel(/^Email$/)).toHaveValue('sari+toko@maju.id')
  await expect(page.getByLabel(/Nama usaha|Business name/)).toHaveValue('PT Maju & Co')
  // Personal details leave the address bar; where to go next stays, on the sign-in link too.
  await expect(page).toHaveURL(/\/auth\/sign-up\?redirect=%2Fportfolio$/)
  await expect(page.getByRole('link', { name: 'Masuk', exact: true })).toHaveAttribute('href', '/auth/sign-in?redirect=%2Fportfolio')
  await page.reload()
  await expect(page.getByLabel(/^Email$/)).toHaveValue('')
})
