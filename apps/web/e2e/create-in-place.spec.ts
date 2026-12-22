import { expect, test } from '@playwright/test'

// A customer and an item that don't exist yet are created from inside a new
// invoice, which is then issued without leaving the form.
test('create a customer, an item and a unit from a new invoice', async ({ page }) => {
  await page.goto('/auth/sign-up')
  await page.getByLabel(/Nama Anda/).fill('Uji Coba')
  await page.getByLabel(/^Email$/).fill(`create-${Date.now()}@example.test`)
  await page.getByLabel(/Kata sandi/).fill('rahasia-sekali-123')
  await page.getByLabel(/Nama usaha/).fill('Toko Uji')
  await page.getByRole('button', { name: /Buat akun/ }).click()
  await expect(page).toHaveURL(/\/b\/[0-9a-f-]{36}/, { timeout: 20_000 })
  const id = /\/b\/([0-9a-f-]{36})/.exec(page.url())![1]!
  await page.goto(`/b/${id}/sales/invoices/new`)
  const dialog = page.getByRole('dialog')

  const customer = page.getByLabel('Pelanggan', { exact: true })
  await customer.click()
  await customer.fill('PT Pelanggan Baru')
  await page.getByRole('option', { name: /Buat pelanggan/ }).click()
  await dialog.getByLabel('Nama').press('Enter')
  await expect(dialog).toHaveCount(0)
  await expect(customer).toHaveValue('PT Pelanggan Baru')

  const item = page.getByPlaceholder(/Pilih barang/).first()
  // The quantity box must stay clear of the item picker, beside or below it.
  const itemBox = (await item.boundingBox())!
  const qtyBox = (await page.getByLabel('Jumlah').boundingBox())!
  expect(qtyBox.x > itemBox.x + itemBox.width || qtyBox.y >= itemBox.y + itemBox.height).toBe(true)
  await item.click()
  await item.fill('Semen 50kg')
  await page.keyboard.press('Enter')
  await dialog.getByLabel('Harga jual').fill('75000')
  // A stocked item has nothing in stock yet: say so before the invoice is refused.
  await dialog.getByRole('radio', { name: 'Catat stok' }).click()
  await expect(dialog.getByText(/masih 0/)).toBeVisible()
  await dialog.getByRole('radio', { name: 'Tanpa stok' }).click()
  const unit = dialog.getByLabel('Satuan dasar')
  await unit.click()
  await unit.fill('SAKKU')
  await page.getByRole('option', { name: /Buat satuan/ }).click()
  await expect(unit).toHaveValue('SAKKU')
  await dialog.getByRole('button', { name: 'Simpan dan pakai' }).click()
  await expect(dialog).toHaveCount(0)
  await expect(item).toHaveValue('Semen 50kg')
  // Focus is back on the picker, with its list closed.
  await expect(page.getByRole('option')).toHaveCount(0)

  await page.getByRole('button', { name: 'Terbitkan', exact: true }).click()
  await expect(page).toHaveURL(/invoices\/[0-9a-f-]{36}$/)
  await expect(page.getByText('Semen 50kg').first()).toBeVisible()
})
